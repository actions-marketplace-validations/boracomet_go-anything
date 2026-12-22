package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/effects"
)

// `app record --dumped data/app.db` (rust-anything's `dumped.rs`): a SQLite file a CLI's cases
// write is compared by what `--db-dump` prints, not by its bytes. Two SQLite versions write
// another header for the same rows, so a correct port with its own SQLite would fail every case
// that writes. The setting takes a comparison away, so a recording has to show that the dump puts
// one in its place: checkDumped refuses it without `--db-dump`, and judgeDumped refuses a file
// that is not SQLite and a dump that never shows what the cases changed.

// The files SQLite keeps beside a database.
const walSuffix = "-wal"

var sqliteCompanions = []string{walSuffix, "-shm", "-journal"}

// sqliteMagic starts every SQLite file that is not empty.
var sqliteMagic = []byte("SQLite format 3\x00")

// DumpedFile is what a recording found out about one `--dumped` file.
type DumpedFile struct {
	Path string `json:"path"`
	// Written is how many cases wrote the file.
	Written int `json:"written"`
	// DumpUnchanged are the cases whose write the dump did not show: nothing compares it.
	DumpUnchanged []string `json:"dump_unchanged,omitempty"`
}

// Lines is what `app record` says about the file.
func (d DumpedFile) Lines() []string {
	if d.Written == 0 {
		return []string{fmt.Sprintf("No case wrote %s, so --dumped has nothing to compare there: check the path, which is relative to the folder the case runs in.", d.Path)}
	}
	out := []string{fmt.Sprintf("Compared by its content, not byte for byte: %s (--dumped), written in %s. --db-dump is the only check of its rows.", d.Path, countOf(d.Written, "case"))}
	if len(d.DumpUnchanged) > 0 {
		out = append(out, fmt.Sprintf("Warning: the --db-dump command does not show what changed in %s in %s: what those cases wrote there is not compared. Make the command print every table.", d.Path, strings.Join(d.DumpUnchanged, ", ")))
	}
	return out
}

// DumpedReplayLine says which files a replay did not compare byte for byte; "" for none.
func DumpedReplayLine(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return fmt.Sprintf("Not compared byte for byte: %s (--dumped). --db-dump compares the content.", strings.Join(paths, ", "))
}

// ParseDumped checks the paths of `--dumped`: relative, inside the folder a case runs in.
func ParseDumped(given []string) ([]string, error) {
	var out []string
	for _, g := range given {
		clean := path.Clean(filepath.ToSlash(g))
		if g == "" || clean == "." || path.IsAbs(clean) || filepath.IsAbs(g) || slices.Contains(strings.Split(filepath.ToSlash(g), "/"), "..") {
			return nil, fmt.Errorf("--dumped `%s`: give a relative path inside the folder the case runs in, such as data/app.db", g)
		}
		if !slices.Contains(out, clean) {
			out = append(out, clean)
		}
	}
	return out, nil
}

// checkDumped refuses a configuration whose `--dumped` files nothing would compare.
func checkDumped(fx *effects.Config, server bool) error {
	if fx == nil || len(fx.Dumped) == 0 {
		return nil
	}
	paths := strings.Join(fx.Dumped, ", ")
	if server {
		return fmt.Errorf("--dumped (%s) is for a CLI, and this recording is for a server, whose files are compared only through --db-dump anyway: leave it out, or clear a saved one with --no-dumped", paths)
	}
	if fx.DBDump == nil {
		return fmt.Errorf("--dumped (%s) stops the byte comparison of that file, so a command has to show its content: add --db-dump \"sqlite3 %s .dump\", or clear the setting with --no-dumped", paths, fx.Dumped[0])
	}
	return nil
}

// DumpGuards are the `--dumped` files of a saved recording that a new `--db-dump` command would
// judge from now on: nil when none is saved, or when the command is the saved one. The command is
// their only comparison, so changing it is as much of a decision as `--dumped` itself.
func DumpGuards(repo, dbDump string) []string {
	config, err := LoadConfig(repo)
	if err != nil || config == nil || config.Effects == nil {
		return nil
	}
	if saved := config.Effects.DBDump; saved != nil && *saved == dbDump {
		return nil
	}
	return config.Effects.Dumped
}

// foldDumped makes a run's files read the same whatever journal mode wrote a `--dumped` database:
// its companions are neither written nor removed files, and a change still in the write-ahead log
// is a write of the database itself.
func foldDumped(work string, dumped []string, files map[string][]byte, removed []string) []string {
	for _, p := range dumped {
		logged := len(files[p+walSuffix]) > 0
		for _, suffix := range sqliteCompanions {
			delete(files, p+suffix)
			removed = slices.DeleteFunc(removed, func(gone string) bool { return gone == p+suffix })
		}
		if _, wrote := files[p]; logged && !wrote {
			if data, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(p))); err == nil {
				files[p] = data
			}
		}
	}
	return removed
}

// heldFile is a `--dumped` database at one moment: the file and its write-ahead log, nil for one
// that is not there.
type heldFile struct {
	path      string
	file, log []byte
}

func holdDumped(work string, dumped []string) []heldFile {
	out := make([]heldFile, len(dumped))
	for i, p := range dumped {
		full := filepath.Join(work, filepath.FromSlash(p))
		out[i].path = p
		out[i].file, _ = os.ReadFile(full)
		out[i].log, _ = os.ReadFile(full + walSuffix)
	}
	return out
}

func (h heldFile) digest() [sha256.Size]byte {
	sum := sha256.New()
	for _, part := range [][]byte{h.file, h.log} {
		var n [9]byte
		if part != nil {
			n[0] = 1
		}
		binary.LittleEndian.PutUint64(n[1:], uint64(len(part)))
		sum.Write(n[:])
		sum.Write(part)
	}
	return [sha256.Size]byte(sum.Sum(nil))
}

// putBack writes the database as it was held; one that was not there becomes an empty file,
// which SQLite reads as an empty database.
func (h heldFile) putBack(work string) error {
	full := filepath.Join(work, filepath.FromSlash(h.path))
	for _, suffix := range sqliteCompanions {
		os.Remove(full + suffix)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(full, h.file, 0o644); err != nil {
		return err
	}
	if h.log != nil {
		return os.WriteFile(full+walSuffix, h.log, 0o644)
	}
	return nil
}

// dumpProbe is one write of a `--dumped` file seen while recording: the state before and after
// it, the dump after it, and the case's effects as they would read with the earlier state dumped.
type dumpProbe struct {
	path          string
	sqlite        bool
	before, after [sha256.Size]byte
	dump          string
	earlier       []byte // nil when the earlier state could not be dumped
}

// probeDumped dumps each `--dumped` file the case wrote once more, as it was before the case:
// a dump that prints the same then and now does not show the write. asEffects turns a dump into
// the case's effects text.
func probeDumped(work, repo string, sinks *effects.Sinks, written map[string][]byte, before, after []heldFile, dump string, asEffects func(string) []byte) ([]dumpProbe, error) {
	var probes []dumpProbe
	for i, was := range before {
		if _, wrote := written[was.path]; !wrote {
			continue
		}
		is := after[i]
		if err := was.putBack(work); err != nil {
			return nil, err
		}
		earlier := sinks.Dump(work, repo)
		if err := is.putBack(work); err != nil {
			return nil, err
		}
		p := dumpProbe{
			path: was.path, sqlite: len(is.file) == 0 || bytes.HasPrefix(is.file, sqliteMagic),
			before: was.digest(), after: is.digest(), dump: dump,
		}
		if effects.DumpFailure([]byte(earlier)) == "" {
			p.earlier = asEffects(earlier)
		}
		probes = append(probes, p)
	}
	return probes, nil
}

// seenCase is a recorded case as judgeDumped reads it: its probes, and its settled effects with
// how they are compared.
type seenCase struct {
	name            string
	probes          []dumpProbe
	effects         []byte
	unordered, wild bool
}

// judgeDumped says for each `--dumped` file how many cases wrote it and which of those writes the
// dump did not show. It refuses a file that is not SQLite, and a dump that shows none of them.
func judgeDumped(fx *effects.Config, n *Normalizers, cases []seenCase) ([]DumpedFile, error) {
	if fx == nil {
		return nil, nil
	}
	type write struct {
		seen *seenCase
		dumpProbe
		text string // the dump as it is compared
	}
	var out []DumpedFile
	for _, p := range fx.Dumped {
		var writes []write
		for i := range cases {
			for _, probe := range cases[i].probes {
				if probe.path == p {
					writes = append(writes, write{&cases[i], probe, n.canonical(n.apply(probe.dump))})
				}
			}
		}
		file := DumpedFile{Path: p, Written: len(writes)}
		for _, w := range writes {
			if !w.sqlite {
				return nil, fmt.Errorf("--dumped %s: the file case %s wrote is not a SQLite file. Leave out --dumped for it, and it is compared byte for byte. Nothing was written", p, w.seen.name)
			}
			// Another case that started from the same rows and left others tells what the dump
			// shows: another dump is a dump that shows them, the same one does not.
			same, another := false, false
			for _, o := range writes {
				if o.before == w.before && o.after != w.after {
					same = same || o.text == w.text
					another = another || o.text != w.text
				}
			}
			shown := another
			if w.earlier != nil {
				shown = compareWith(n, w.seen.effects, w.earlier, false, w.seen.unordered, w.seen.wild) != ""
			}
			if !shown || same {
				file.DumpUnchanged = append(file.DumpUnchanged, w.seen.name)
			}
		}
		if len(writes) > 0 && len(file.DumpUnchanged) == len(writes) {
			return nil, fmt.Errorf("the --db-dump command `%s` does not show what changed in %s (%s wrote it): with --dumped nothing would compare that file. Use a command that prints its rows, such as --db-dump \"sqlite3 %s .dump\", and record again. Nothing was written", *fx.DBDump, p, countOf(len(writes), "case"), p)
		}
		out = append(out, file)
	}
	return out, nil
}

// countOf is `1 case` or `3 cases`.
func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
