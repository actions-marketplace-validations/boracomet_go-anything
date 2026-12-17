// Package app is `app record` and `app replay` for command-line apps, in any language: the
// program is a black box (rust-anything's `app.rs`).
//
// `Record` runs the original on cases (the app's own documented examples, an `--inputs` file,
// semantic traps) twice, marks what differs between the two runs as noise, and writes each case
// as trycmd files in `<repo>/go/app-cases/`. `Replay` runs any build against those files and
// reports what differs. A server (`--http`) is recorded and replayed through the Server seam in
// server.go, which another package implements.
package app

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/effects"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Names on disk, rust-anything's with Go's: `rust/app-cases` is `go/app-cases`, and
// `rust-anything.json` is `go-anything.json`.
const (
	CasesDir   = core.GoDir + "/app-cases"
	ConfigFile = core.ManifestFile
	ReportFile = "replay-report.md"
	// MetaFile is what `app record` wrote for each case: a digest of its files and the fields
	// whose `[..]` and `...` lines are the recording's own wildcards.
	MetaFile = "go-anything.cases.json"
	// FallbackEnv names the file a front door appends one line to per fallback to the original.
	FallbackEnv = "GO_ANYTHING_FALLBACK_LOG"
	// JournalEnv makes a front door journal its fallbacks; it is never passed to a case.
	JournalEnv = "GO_ANYTHING_FALLBACK_JOURNAL"
	// AllowDroppedEnv accepts a recording that lost cases to timeouts.
	AllowDroppedEnv = "GO_ANYTHING_ALLOW_DROPPED"

	Schema     = "go-anything/app-cases@1"
	metaSchema = "go-anything-cases/1"
	// MaxTraps caps the semantic-trap cases of one recording.
	MaxTraps = 300
	// FreshDir is the snapshot of the `--fresh` paths, inside the cases folder.
	FreshDir   = "files"
	removedExt = "removed"
	// EffectsExt is the file a case's side effects are stored in (`--effects`).
	EffectsExt     = effects.Ext
	maxInputFile   = 1 << 20
	defaultTimeout = 30
)

// BuiltinNormalizers are the normalizers known by name.
var BuiltinNormalizers = []string{"timestamps", "uuids", "key-order"}

// Config is `go/app-cases/go-anything.json`: how to run the original, and how its output is
// compared. `app record` writes it and `app replay` reads it on every run.
type Config struct {
	Schema      string            `json:"schema"`
	Name        string            `json:"name"`
	Run         []string          `json:"run"`
	Normalize   []string          `json:"normalize,omitempty"`
	Normalizers map[string]string `json:"normalizers,omitempty"`
	TimeoutSecs uint64            `json:"timeout_secs"`
	// HTTP is set when the app is a server: its cases are requests, in `http/`. It is kept as
	// written, for the Server implementation to read.
	HTTP json.RawMessage `json:"http,omitempty"`
	// FloatTolerance lets numbers in the output match within this share of the larger magnitude.
	FloatTolerance *float64 `json:"float_tolerance,omitempty"`
	// FloatFiles are written files of raw floats, by path: compared value by value.
	FloatFiles map[string]string `json:"float_files,omitempty"`
	// Unordered names, per case, the outputs whose line order the original's own runs disagreed
	// on: their lines must match in any order.
	Unordered map[string][]string `json:"unordered,omitempty"`
	// AcrossLines names, per case, the outputs in which a saved normalizer matched a line break.
	AcrossLines map[string][]string `json:"across_lines,omitempty"`
	// Effects are the side-effect sinks and database commands (`--effects`, `--db-dump`, ...).
	Effects *effects.Config `json:"effects,omitempty"`
	// Fresh are repository paths copied (from the snapshot in `files/`) into the working
	// directory before every case; a path ending in `/` gives its contents.
	Fresh []string `json:"fresh,omitempty"`
	// Stderr is how a failing CLI case's standard error is compared: "" or "exact" byte for byte,
	// "status-only" only that error text is there where the original printed some.
	Stderr string `json:"stderr,omitempty"`
	// ErrorBodies is the same for the body of a server's answer with status 400 or above.
	ErrorBodies string `json:"error_bodies,omitempty"`
	// Recorded are the cases the last `app record` wrote, so the next one removes those it no
	// longer writes and leaves cases written by hand alone.
	Recorded []string `json:"recorded,omitempty"`
}

// Error text comparison modes (`app record --stderr`, `--error-bodies`).
const (
	ErrorTextExact      = "exact"
	ErrorTextStatusOnly = "status-only"
)

// ParseErrorText checks a mode; the flag it came from names it in the error.
func ParseErrorText(flag, mode string) (string, error) {
	switch mode {
	case ErrorTextExact, ErrorTextStatusOnly:
		return mode, nil
	}
	return "", fmt.Errorf("--%s is `exact` or `status-only`, not `%s`", flag, mode)
}

// StderrStatusOnly is whether a failing case's standard error only has to be there.
func (c *Config) StderrStatusOnly() bool { return c.Stderr == ErrorTextStatusOnly }

// ErrorBodiesStatusOnly is whether the body of an error answer only has to be there.
func (c *Config) ErrorBodiesStatusOnly() bool { return c.ErrorBodies == ErrorTextStatusOnly }

// NewConfig is an empty configuration for an app called name.
func NewConfig(name string) *Config {
	return &Config{Schema: Schema, Name: name, TimeoutSecs: defaultTimeout}
}

// IsServer reports a server recording.
func (c *Config) IsServer() bool { return len(c.HTTP) > 0 && string(c.HTTP) != "null" }

// SpecCasesDir is the cases folder of an app started spec first (`new`): the user's approved
// examples, in the same format as a recording.
const SpecCasesDir = "spec/cases"

// IsNewApp says whether root is an app started by `new` (rust-anything's `spec::is_new_app`):
// its cases are in spec/cases, and it has no recording of an original.
func IsNewApp(root string) bool {
	st, err := os.Stat(filepath.Join(root, filepath.FromSlash(SpecCasesDir), ConfigFile))
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	st, err = os.Stat(filepath.Join(root, filepath.FromSlash(CasesDir)))
	return err != nil || !st.IsDir()
}

// Dir is the cases folder of a repository: spec/cases for an app started by `new`.
func Dir(repo string) string {
	if IsNewApp(repo) {
		return filepath.Join(repo, filepath.FromSlash(SpecCasesDir))
	}
	return filepath.Join(repo, filepath.FromSlash(CasesDir))
}

// LoadConfig reads the saved settings; nil when there are none.
func LoadConfig(repo string) (*Config, error) {
	path := filepath.Join(Dir(repo), ConfigFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	c := &Config{TimeoutSecs: defaultTimeout}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return c, nil
}

// Save writes the settings, indented, with a final newline.
func (c *Config) Save(repo string) error {
	dir := Dir(repo)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, ConfigFile), append(data, '\n'))
}

// CaseEntry is what `app record` kept of one case.
type CaseEntry struct {
	// Digest is SHA-256 over the case's files as `app record` wrote them.
	Digest string `json:"digest"`
	// Wild names the fields whose `[..]` and `...` lines are the recording's noise: `stdout`,
	// `stderr`, `effects`, `file <path>`.
	Wild []string `json:"wild"`
}

// CaseMeta is `go-anything.cases.json`.
type CaseMeta struct {
	Schema string `json:"schema"`
	// Original is what the original ran on when it was recorded: `runtime` (the interpreter's
	// version line), when it is known.
	Original map[string]string    `json:"original,omitempty"`
	Cases    map[string]CaseEntry `json:"cases"`
}

func loadMeta(dir string) (*CaseMeta, error) {
	path := filepath.Join(dir, MetaFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var m CaseMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parsing %s: record again with `%s app record`: %w", path, core.Name, err)
	}
	if m.Cases == nil {
		m.Cases = map[string]CaseEntry{}
	}
	return &m, nil
}

func (m *CaseMeta) save(dir string) error {
	m.Schema = metaSchema
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, MetaFile), append(data, '\n'))
}

// wildIn reports whether replay reads `[..]` and `...` lines as wildcards in field of a case:
// a case `app record` wrote reads them only where it made them; a legacy or hand-written case
// (no entry) reads them everywhere.
func wildIn(entry *CaseEntry, field string) bool {
	return entry == nil || slices.Contains(entry.Wild, field)
}

// fileField is the name of a written file's field.
func fileField(path string) string { return "file " + filepath.ToSlash(path) }

// caseFiles are what each case's files are called after its name.
var caseFiles = []string{"toml", "stdin", "stdout", "stderr", removedExt, EffectsExt, "body", "in", "out"}

// caseDigest fingerprints everything that makes up one case: its `.toml`, input and expected
// output, as rust-anything does (each part as length-prefixed label and bytes).
func caseDigest(dir, name string) string {
	h := sha256.New()
	feed := func(label string, data []byte) {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(label)))
		h.Write(n[:])
		h.Write([]byte(label))
		binary.LittleEndian.PutUint64(n[:], uint64(len(data)))
		h.Write(n[:])
		h.Write(data)
	}
	for _, ext := range caseFiles {
		path := filepath.Join(dir, name+"."+ext)
		st, err := os.Stat(path)
		switch {
		case err != nil:
		case st.Mode().IsRegular():
			data, _ := os.ReadFile(path)
			feed(ext, data)
		case st.IsDir():
			for _, file := range walkFiles(path) {
				rel, _ := filepath.Rel(path, file)
				data, _ := os.ReadFile(file)
				feed(ext+"/"+filepath.ToSlash(rel), data)
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func writeAtomic(path string, data []byte) error {
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// safeRelative reports a path that stays inside the folder it is joined to.
func safeRelative(p string) bool {
	if p == "" || strings.HasPrefix(p, "-") || filepath.IsAbs(p) {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
