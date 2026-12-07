package recording

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/jsonv"
)

const fnvOffset, fnvPrime = 0xcbf29ce484222325, 0x100000001b3

// Fingerprint is FNV-1a over the unit's files and the repository files they import, directly or
// not (ImportedClosure), each as its path relative to the repository, a 0 byte, its contents and
// a 0 byte, in path order; and how many files that is. ok is false when the unit is not there.
//
// A block `enable` added to a file is left out of its hash (block.Original), so switching a unit
// on or off never makes its recording look stale.
func Fingerprint(moduleDir string, m *core.Manifest) (hash string, files int, ok bool) {
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return "", 0, false
	}
	unit := filepath.Join(root, m.Unit)
	st, err := os.Stat(unit)
	if err != nil {
		return "", 0, false
	}
	var list []string
	if !st.IsDir() {
		list = []string{unit}
	} else {
		goDir := filepath.Join(root, core.GoDir)
		_ = filepath.WalkDir(unit, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				switch d.Name() {
				case "node_modules", "target", ".git", "__pycache__":
					return filepath.SkipDir
				}
				if path == goDir {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				list = append(list, path)
			}
			return nil
		})
	}
	list = ImportedClosure(m.Language, root, list)
	sort.Strings(list)
	h := uint64(fnvOffset)
	eat := func(b []byte) {
		for _, c := range b {
			h ^= uint64(c)
			h *= fnvPrime
		}
	}
	for _, file := range list {
		rel, err := filepath.Rel(root, file)
		if err != nil {
			rel = file
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return "", 0, false
		}
		eat([]byte(filepath.ToSlash(rel)))
		eat([]byte{0})
		// The file as the original wrote it: a block `enable` put there is not a change.
		eat([]byte(block.Original(string(data))))
		eat([]byte{0})
	}
	return fmt.Sprintf("%016x", h), len(list), true
}

// lines splits text as Rust's `str::lines` does: on "\n", a trailing "\r" removed, no final
// empty line.
func lines(text []byte) [][]byte {
	var out [][]byte
	for len(text) > 0 {
		i := bytes.IndexByte(text, '\n')
		var line []byte
		if i < 0 {
			line, text = text, nil
		} else {
			line, text = text[:i], text[i+1:]
		}
		out = append(out, bytes.TrimSuffix(line, []byte("\r")))
	}
	return out
}

// CasesHash is FNV-1a over the first n lines of cases.jsonl, each with its line end.
func CasesHash(text []byte, n int) string {
	h := uint64(fnvOffset)
	for i, line := range lines(text) {
		if i >= n {
			break
		}
		for _, c := range append(append([]byte(nil), line...), '\n') {
			h ^= uint64(c)
			h *= fnvPrime
		}
	}
	return fmt.Sprintf("%016x", h)
}

// Loosened is what the comparison allowed when the recording was made.
type Loosened struct {
	FloatTolerance *float64 `json:"float_tolerance"`
	IgnoreKeyOrder bool     `json:"ignore_key_order"`
	Messages       bool     `json:"messages"`
}

// LeftOutFile lists the inputs `record` left out, and why, inside the port module's work folder.
const LeftOutFile = ".go-anything/left-out.json"

// Left is an input that is not in the recording, and why.
type Left struct {
	Fn   string      `json:"fn"`
	Args jsonv.Value `json:"args"`
	Why  string      `json:"why"`
}

// RecordedFrom is recorded-from.json: what the recording was made from, with rust-anything's
// fields. `gate` reads it to refuse a stale or altered recording; a missing file fails closed.
type RecordedFrom struct {
	Unit        string   `json:"unit"`
	Files       int      `json:"files"`
	Fingerprint string   `json:"fingerprint"`
	Loosened    Loosened `json:"loosened"`
	Cases       int      `json:"cases"`
	CasesHash   string   `json:"cases_hash"`
	// Generated counts the inputs `record` ran (recorded, timed out or dropped); Dropped the
	// ones it lost because the original ended the run on them. Inputs the original ran too long
	// on are neither recorded nor dropped: the original does this itself.
	Generated int `json:"generated"`
	Dropped   int `json:"dropped"`
	// Explored is what state exploration found and recorded for each class (internal/explore's
	// Summary list), absent when no class was explored.
	Explored json.RawMessage `json:"explored,omitempty"`
}

// SaveRecordedFrom writes recorded-from.json in one step from the fingerprint taken before the
// recording ran, the comparison settings, and the hash of cases.jsonl as it is now.
func SaveRecordedFrom(moduleDir string, m *core.Manifest, fingerprint string, files int, r RecordedFrom) error {
	r.Unit, r.Files, r.Fingerprint = m.Unit, files, fingerprint
	r.Loosened = Loosened{IgnoreKeyOrder: m.IgnoreKeyOrder, Messages: m.Messages}
	if m.FloatTolerance != 0 {
		tol := m.FloatTolerance
		r.Loosened.FloatTolerance = &tol
	}
	if text, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile)); err == nil {
		r.Cases = len(lines(text))
		r.CasesHash = CasesHash(text, r.Cases)
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(moduleDir, fmt.Sprintf(".%s.%d.tmp", core.RecordedFromFile, os.Getpid()))
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(moduleDir, core.RecordedFromFile))
}

// ReadRecordedFrom loads recorded-from.json.
func ReadRecordedFrom(moduleDir string) (*RecordedFrom, error) {
	data, err := os.ReadFile(filepath.Join(moduleDir, core.RecordedFromFile))
	if err != nil {
		return nil, err
	}
	var r RecordedFrom
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", core.RecordedFromFile, err)
	}
	return &r, nil
}

// Stale says why the recording no longer describes the original: the unit's files changed since
// `record`. "" when they did not, or when there is nothing to compare.
func Stale(moduleDir string, m *core.Manifest) string {
	saved, err := ReadRecordedFrom(moduleDir)
	if err != nil {
		return ""
	}
	now, _, ok := Fingerprint(moduleDir, m)
	if !ok || saved.Fingerprint == now {
		return ""
	}
	return fmt.Sprintf("%s changed since it was recorded: re-run `%s record %s` so the port is checked against what the original does now",
		m.Unit, core.Name, moduleDir)
}

// CasesTampered says why cases.jsonl is no longer what `record` wrote: its recorded lines were
// edited or removed (lines appended after them are fine). "" when it is intact.
func CasesTampered(moduleDir string) string {
	saved, err := ReadRecordedFrom(moduleDir)
	if err != nil || saved.CasesHash == "" {
		return ""
	}
	text, _ := os.ReadFile(filepath.Join(moduleDir, core.CasesFile))
	if len(lines(text)) < saved.Cases || CasesHash(text, saved.Cases) != saved.CasesHash {
		return fmt.Sprintf("%s changed since `record` wrote it: its %d recorded lines were edited or removed (appending cases is fine); record again instead of editing the recording",
			core.CasesFile, saved.Cases)
	}
	return ""
}

// IntBeyondInt64 is the one `when` a known-diffs entry may name: every mismatch of `fn` whose
// original result holds a Python int outside int64 ({"$int": "..."}).
const IntBeyondInt64 = "int-beyond-i64"

// KnownDiffs reads known-diffs.jsonl: `{"fn", "args", "actual", "reason"}` per line, `actual`
// being the port's result as `diff --json` prints it, or `{"fn", "when", "reason"}` for a class
// of inputs. An entry without a reason is refused. A missing file is no entries.
func KnownDiffs(moduleDir string) ([]jsonv.Value, error) {
	path := filepath.Join(moduleDir, core.KnownDiffsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%s is not UTF-8 (UTF-16 from PowerShell?): save it as UTF-8", path)
	}
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	var entries []jsonv.Value
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 1<<30)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		e, err := jsonv.Parse([]byte(line))
		if err != nil || e.Kind() != jsonv.Object {
			return nil, fmt.Errorf("%s:%d: not a JSON object", path, n)
		}
		has := func(k string) bool { _, ok := e.Get(k); return ok }
		if when, ok := e.Get("when"); ok {
			switch {
			case !has("fn"):
				return nil, fmt.Errorf("%s:%d: an entry needs `fn`", path, n)
			case when.Str() != IntBeyondInt64:
				return nil, fmt.Errorf("%s:%d: `when` can only be %q", path, n, IntBeyondInt64)
			case has("args") || has("actual"):
				return nil, fmt.Errorf("%s:%d: an entry with `when` covers a class of inputs: drop its `args` and `actual`", path, n)
			}
		} else {
			for _, k := range []string{"fn", "args", "actual"} {
				if !has(k) {
					return nil, fmt.Errorf("%s:%d: an entry needs `%s`", path, n, k)
				}
			}
		}
		if r, _ := e.Get("reason"); strings.TrimSpace(r.Str()) == "" {
			return nil, fmt.Errorf("%s:%d: an entry needs a `reason`: why the port is meant to differ here", path, n)
		}
		entries = append(entries, e)
	}
	return entries, sc.Err()
}

// EntryLabel names an entry in a message: `f(args)`, or `f when int-beyond-i64`.
func EntryLabel(e jsonv.Value) string {
	fn, _ := e.Get("fn")
	if when, ok := e.Get("when"); ok {
		return fn.Str() + " when " + when.Str()
	}
	args, _ := e.Get("args")
	return fn.Str() + "(" + args.String() + ")"
}

// HoldsIntBeyondInt64 reports a {"$int": digits} outside int64 anywhere in v.
func HoldsIntBeyondInt64(v jsonv.Value) bool {
	switch v.Kind() {
	case jsonv.Object:
		if m := v.Members(); len(m) == 1 && m[0].Key == "$int" {
			digits := m[0].Value.Str()
			if _, err := strconv.ParseInt(digits, 10, 64); err == nil {
				return false
			}
			d := strings.TrimPrefix(digits, "-")
			return d != "" && strings.Trim(d, "0123456789") == ""
		}
		for _, m := range v.Members() {
			if HoldsIntBeyondInt64(m.Value) {
				return true
			}
		}
	case jsonv.Array:
		for _, x := range v.Items() {
			if HoldsIntBeyondInt64(x) {
				return true
			}
		}
	}
	return false
}
