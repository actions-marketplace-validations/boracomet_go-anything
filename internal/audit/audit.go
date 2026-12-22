// Package audit is the append-only log of what runs in production and every gate that was run:
// one JSON line per change in `<repo>/go/audit.jsonl`.
//
// `gate` appends an entry for every run, passed or failed; `enable`, `disable` and the app
// commands of later milestones append theirs through Record. The file is only ever appended to:
// nothing here rewrites or trims it. An entry holds the time in UTC, the command, the unit and
// the port module, what changed, the go-anything version and the repository's git commit; never
// a user name, an email address or an absolute path, so it can be committed with the port.
//
// It is rust-anything's `audit.rs`: same fields, with `crate` and `crate_dir` named `module` and
// `module_dir`.
package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// File is the log, relative to the repository.
const File = core.AuditFile

// Entry is one line of the log.
type Entry struct {
	// Time is UTC, to the second: `2026-11-28T10:15:03Z`.
	Time string `json:"time"`
	// Command is the go-anything command that made the change: `gate`, `enable`, `disable`.
	Command string `json:"command"`
	// Change is `on`, `off`, `gate`, `wire` or `lift`.
	Change string `json:"change"`
	Unit   string `json:"unit,omitempty"`
	// Module is the port module's name (`textkit-go`); ModuleDir its folder, relative to the
	// repository.
	Module    string `json:"module,omitempty"`
	ModuleDir string `json:"module_dir,omitempty"`
	// Functions: for `on`, the ones that run in Go now; for `off`, the ones back in the original.
	Functions []string `json:"functions,omitempty"`
	// Files are the source files a switch edited, relative to the repository.
	Files []string `json:"files,omitempty"`
	// Forced marks a switch made with --force: the recorded cases were not checked first.
	Forced bool `json:"forced,omitempty"`
	// Selection is `only` or `partial` when a switch covered a subset.
	Selection   string `json:"selection,omitempty"`
	SkippedGate bool   `json:"skipped_gate,omitempty"`
	// Cases: recorded cases matched (the last diff for `on`, gate's behavior check for `gate`).
	Cases   *Count      `json:"cases,omitempty"`
	Gate    *GateResult `json:"gate,omitempty"`
	Routes  []string    `json:"routes,omitempty"`
	Units   []string    `json:"units,omitempty"`
	Version string      `json:"version"`
	Commit  string      `json:"commit,omitempty"`
	// Notes is what the verdict leaned on besides its checks: a loosened comparison, an
	// `--accept-*` flag, the `// recorded-literal:` and `// INFALLIBLE:` marks.
	Notes []string `json:"notes,omitempty"`
}

// Count is matched recorded cases out of the total.
type Count struct {
	Matched int `json:"matched"`
	Total   int `json:"total"`
}

// GateResult is gate's verdict in the log: the counts, never the details.
type GateResult struct {
	Passed       bool `json:"passed"`
	ChecksPassed int  `json:"checks_passed"`
	Checks       int  `json:"checks"`
	// Failed names the checks that failed.
	Failed []string `json:"failed,omitempty"`
	// KnownFailures counts listed cases that still fail when every check passed: a gate that
	// passed with them is not a clean pass (Passed is false).
	KnownFailures int `json:"known_failures,omitempty"`
}

// Log is the whole file as read.
type Log struct {
	File string `json:"file"`
	// Entries are oldest first, as appended.
	Entries []Entry `json:"entries"`
	// Unreadable counts lines that are not an entry (a torn write, a hand edit); they are skipped.
	Unreadable int `json:"unreadable"`
}

// RepoOf is the repository a path stands for: a port module made by `bridge` stands for its
// original's repository, any other folder for itself.
func RepoOf(path string) string {
	if m, err := core.ReadManifest(path); err == nil {
		if root, err := m.OriginalRoot(path); err == nil {
			return root
		}
	}
	return path
}

// Read loads the repository's log. A repository with none reads as empty and nothing is
// written. A port module folder reads its original's repository.
func Read(path string) (*Log, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("no folder %s", path)
	}
	repo := canonical(RepoOf(path))
	file := filepath.Join(repo, filepath.FromSlash(File))
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("reading %s: %w", file, err)
	}
	log := &Log{File: file, Entries: []Entry{}}
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		e, ok := decode(line)
		if !ok {
			log.Unreadable++
			continue
		}
		log.Entries = append(log.Entries, e)
	}
	return log, nil
}

// requiredKeys are the fields an entry cannot do without. In rust-anything's `Entry` they are the
// ones with no serde default, so a line lacking one (`{}`, `null`, a hand edit) is not an entry.
var requiredKeys = []string{"time", "command", "change", "version"}

// decode reads one line of the log as an entry. It reports false for anything that is not one:
// not a JSON object, a required field missing or null, a field of the wrong type, a negative
// count.
func decode(line []byte) (Entry, bool) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(line, &keys); err != nil {
		return Entry{}, false
	}
	for _, k := range requiredKeys {
		if raw, ok := keys[k]; !ok || string(raw) == "null" {
			return Entry{}, false
		}
	}
	var e Entry
	if err := json.Unmarshal(line, &e); err != nil {
		return Entry{}, false
	}
	if e.Cases != nil && (e.Cases.Matched < 0 || e.Cases.Total < 0) {
		return Entry{}, false
	}
	if e.Gate != nil && (e.Gate.ChecksPassed < 0 || e.Gate.Checks < 0) {
		return Entry{}, false
	}
	return e, true
}

// marshal is the entry as one line with its newline. `<`, `>` and `&` stay as written, as they do
// in rust-anything's log, so a note that quotes code reads the same in the file.
func marshal(e Entry) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Append writes one line. A file whose last line was torn gets a newline first, so the new entry
// stays readable; nothing already in the file changes. The file is locked from that check to
// the write, so another process's line cannot come between them.
func Append(repo string, e Entry) error {
	line, err := marshal(e)
	if err != nil {
		return err
	}
	return AppendLine(filepath.Join(repo, filepath.FromSlash(File)), line)
}

// AppendLine appends one line, given with its newline, to a file of lines the way Append does,
// for the other append-only records of go/.
func AppendLine(path string, line []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("opening %s: %w", path, err)
	}
	defer f.Close()
	unlock, err := lock(f)
	if err != nil {
		return fmt.Errorf("locking %s: %w", path, err)
	}
	defer unlock()
	if info, err := f.Stat(); err == nil && info.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], info.Size()-1); err != nil && err != io.EOF {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		if last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// Clock is where Record takes the time from; tests replace it.
var Clock = time.Now

// Record stamps the entry with the time, the version and the repository's commit, and appends
// it. The change it records has already happened, so a log that cannot be written is the
// caller's warning, not a reason to undo anything: the error is returned for it to print.
func Record(repo, version string, e Entry) error {
	repo = canonical(repo)
	e.Time = UTC(Clock())
	e.Version = version
	e.Commit = Commit(repo)
	return Append(repo, e)
}

// UTC formats a time as `YYYY-MM-DDTHH:MM:SSZ`.
func UTC(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

// Commit is the repository's HEAD commit, or "" when it is not a git repository or has none.
func Commit(repo string) string {
	cmd := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "HEAD")
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	hash := strings.TrimSpace(string(out))
	if len(hash) < 40 {
		return ""
	}
	for _, c := range hash {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return ""
		}
	}
	return hash
}

// Relative is path relative to the repository, with `/` on every OS; `../` where it is outside.
func Relative(repo, path string) string {
	rel, err := filepath.Rel(canonical(repo), canonical(path))
	if err != nil {
		return filepath.Base(path) // never an absolute path in the log
	}
	return filepath.ToSlash(rel)
}

func canonical(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// ModuleEntry is the base of an entry about a port module: the repository, and the unit, module
// and folder as the manifest names them. ok is false when moduleDir is not a port module.
func ModuleEntry(moduleDir string) (repo string, e Entry, ok bool) {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return "", Entry{}, false
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return "", Entry{}, false
	}
	root = canonical(root)
	return root, Entry{
		Unit:      m.Unit,
		Module:    m.ModuleName,
		ModuleDir: Relative(root, moduleDir),
	}, true
}

// counted writes a count with its noun: "1 unit", "2 units".
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Summary is one line on what the entry changed, for `log`.
func Summary(e Entry) string {
	count := func(c *Count) string {
		if c == nil {
			return ""
		}
		return fmt.Sprintf("%d/%d", c.Matched, c.Total)
	}
	var out string
	switch e.Change {
	case "on":
		if len(e.Files) == 0 {
			// No file was written: the unit was on already.
			out = "switched on (it was already on)"
			break
		}
		out = "switched on"
		if e.Selection != "" {
			out += fmt.Sprintf(" (--%s)", e.Selection)
		}
		switch {
		case e.Forced && e.Cases != nil:
			out += ", FORCED, last diff " + count(e.Cases)
		case e.Forced:
			out += ", FORCED, never diffed"
		case e.Cases != nil:
			out += ", " + count(e.Cases) + " cases match"
		}
	case "off":
		if len(e.Files) == 0 {
			out = "switched off (it was not on)"
		} else {
			out = "switched off"
		}
	case "gate":
		switch g := e.Gate; {
		case g == nil:
			out = "gate"
		case g.Passed:
			out = fmt.Sprintf("gate passed, %d/%d checks", g.ChecksPassed, g.Checks)
		case g.KnownFailures > 0:
			out = fmt.Sprintf("gate passed with %s, %d/%d checks (not a clean pass)", counted(g.KnownFailures, "known failure"), g.ChecksPassed, g.Checks)
		default:
			out = fmt.Sprintf("gate FAILED (%s), %d/%d checks", strings.Join(g.Failed, ", "), g.ChecksPassed, g.Checks)
		}
	case "wire":
		out = "wired to " + strings.Join(e.Routes, ", ")
		if e.SkippedGate {
			out += ", gate SKIPPED"
		}
	case "lift":
		out = "lifted to pure Go (" + counted(len(e.Units), "unit") + ")"
	default:
		out = e.Change
	}
	switch {
	case e.Change == "gate" && e.Cases != nil:
		out += ", " + count(e.Cases) + " cases"
	case (e.Change == "wire" || e.Change == "lift") && e.Cases != nil:
		out += ", replay " + count(e.Cases)
	}
	return out
}

// Text is `log`'s text: a line per entry, then what it switched and where it ran.
func Text(l *Log) string {
	var b strings.Builder
	if len(l.Entries) == 0 && l.Unreadable == 0 {
		fmt.Fprintf(&b, "No changes logged yet in %s.\n", l.File)
	}
	for _, e := range l.Entries {
		where := e.ModuleDir
		if where == "" {
			where = "go/app"
		}
		fmt.Fprintf(&b, "%s  %s  %s  %s\n", e.Time, e.Command, where, Summary(e))
		if len(e.Functions) > 0 {
			label := "in Go"
			if e.Change == "off" {
				label = "back in the original"
			}
			fmt.Fprintf(&b, "    %s: %s\n", label, strings.Join(e.Functions, ", "))
		}
		if len(e.Units) > 0 {
			fmt.Fprintf(&b, "    units: %s\n", strings.Join(e.Units, ", "))
		}
		for _, n := range e.Notes {
			fmt.Fprintf(&b, "    note: %s\n", n)
		}
		commit := ""
		if e.Commit != "" {
			// 12 characters, not bytes: a hand-edited commit that is not ASCII stays valid text.
			runes := []rune(e.Commit)
			commit = ", commit " + string(runes[:min(12, len(runes))])
		}
		fmt.Fprintf(&b, "    %s %s%s\n", core.Name, e.Version, commit)
	}
	if l.Unreadable > 0 {
		verb := "were"
		noun := "lines"
		if l.Unreadable == 1 {
			verb, noun = "was", "line"
		}
		if len(l.Entries) == 0 {
			// Every line failed: not "no changes yet" (upstream #1753).
			fmt.Fprintf(&b, "No entry in %s could be read: %d %s %s skipped.\n", l.File, l.Unreadable, noun, verb)
		} else {
			fmt.Fprintf(&b, "%d %s in %s could not be read and %s skipped.\n", l.Unreadable, noun, l.File, verb)
		}
	}
	return b.String()
}

// LastSwitch is a port's last switch (`enable`, `disable`, ...), for `map`. Gate results stay in
// the log: a failed gate does not switch anything off.
func LastSwitch(entries []Entry, moduleDir, module string) *Entry {
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Change == "gate" {
			continue
		}
		if e.ModuleDir == moduleDir {
			return &entries[i]
		}
		for _, u := range e.Units {
			if u == module {
				return &entries[i]
			}
		}
	}
	return nil
}
