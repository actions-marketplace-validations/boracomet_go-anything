// Package knownfail is `known-failures.txt`: the recorded cases a port does not match yet, so a
// port can land a function at a time. It is rust-anything's `known_failures.rs` (MIT) with Go as
// the target.
//
// One case per line, `<function> <case>`, where the case is the hash `diff --redact` prints for
// its arguments. The list is keyed by case, so a listed case never hides another case of the
// same function. Nothing here changes a verdict by itself: `diff` only reports the list, and
// `gate` counts it only when it is given `--accept-known-failures`, and then never as a clean
// pass. A listed case that no longer fails is reported (and fails the gate) until its line is
// deleted, so the list only shrinks by hand and progress is not lost silently.
package knownfail

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// File is the list, in the port module.
const File = "known-failures.txt"

// History keeps the counts of each gate run, relative to the port module.
const History = ".go-anything/progress.jsonl"

// HistoryRuns is how many runs History keeps; older ones are dropped.
const HistoryRuns = 100

const header = `# Cases the port does not match yet, one "<function> <case>" per line; the case is the hash
# "go-anything diff --redact" prints for its arguments. "diff" reports a listed case that
# fails as a known failure and "gate --accept-known-failures N" counts it as one, never as a
# pass. A listed case that passes fails the gate until its line is deleted ("diff
# --prune-known-failures" deletes every such line).
`

// Entry is one line of the list.
type Entry struct {
	Line int // from 1
	Fn   string
	Case string
	// Written is the line as written, without surrounding space.
	Written string
}

// ID is "<function> <case>", as the gate baseline keeps an entry.
func (e Entry) ID() string { return e.Fn + " " + e.Case }

// Fixed is a listed case that did not fail in a run: its line has to go.
type Fixed struct {
	Line  int    `json:"line"`
	Entry string `json:"entry"` // the line as written
}

// Message names the line to delete.
func (f Fixed) Message() string {
	return fmt.Sprintf("%s:%d: `%s` no longer fails (it passes, or the recording no longer has it): delete this line", File, f.Line, f.Entry)
}

// Redacted is f without the comment after the entry, which shows the case's arguments.
func (f Fixed) Redacted() Fixed {
	f.Entry = strings.TrimSpace(strings.SplitN(f.Entry, "#", 2)[0])
	return f
}

// Read is the entries of the list in dir; none when there is no file.
func Read(dir string) ([]Entry, error) {
	_, entries, err := read(dir)
	return entries, err
}

func read(dir string) (string, []Entry, error) {
	path := filepath.Join(dir, File)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	entries, err := Parse(string(data))
	if err != nil {
		return "", nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return string(data), entries, nil
}

// Parse reads the text of a list. Blank lines and lines starting with `#` are skipped and a `#`
// after an entry starts a comment. Anything else that is not `<function> <16 hex digits>` is
// refused with its line, as is a case listed twice.
func Parse(text string) ([]Entry, error) {
	text = strings.TrimPrefix(text, "\xef\xbb\xbf")
	var entries []Entry
	seen := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for line := 1; sc.Scan(); line++ {
		raw := sc.Text()
		body, _, _ := strings.Cut(raw, "#")
		body = strings.TrimSpace(body)
		if body == "" {
			continue
		}
		words := strings.Fields(body)
		if len(words) != 2 {
			return nil, fmt.Errorf("line %d: `%s` is not `<function> <case>` (the case is the 16-digit hash `diff --redact` prints)", line, body)
		}
		name, kase := words[0], strings.ToLower(words[1])
		if len(kase) != 16 || strings.Trim(kase, "0123456789abcdef") != "" {
			return nil, fmt.Errorf("line %d: `%s` is not a case hash (16 hex digits, as `diff --redact` prints)", line, words[1])
		}
		if first, ok := seen[name+" "+kase]; ok {
			return nil, fmt.Errorf("line %d: `%s %s` is listed on line %d already", line, name, words[1], first)
		}
		seen[name+" "+kase] = line
		entries = append(entries, Entry{Line: line, Fn: name, Case: kase, Written: strings.TrimSpace(raw)})
	}
	return entries, sc.Err()
}

// Item is one failing case of a run. Case is empty for an answer that cannot be listed: the port
// lacks the function, which is not a failure of a case.
type Item struct {
	Fn, Case string
	// Preview is a short look at the arguments for the comment after a written entry.
	Preview string
}

// Result is how a run's failing cases stand against the list.
type Result struct {
	// Known[i] says item i is listed.
	Known []bool
	// KnownFailing counts the listed items that fail.
	KnownFailing int
	// Fixed are the listed cases that did not fail. Empty when the run was incomplete (see
	// Classify).
	Fixed []Fixed
}

// Classify matches the failing items of a run against the entries. complete says the run
// replayed every case and found every export: only then does the absence of a failure show that
// an entry was fixed, so an incomplete run reports none.
func Classify(entries []Entry, items []Item, complete bool) Result {
	r := Result{Known: make([]bool, len(items))}
	index := map[string]int{}
	for n, e := range entries {
		index[e.ID()] = n
	}
	used := make([]bool, len(entries))
	for i, it := range items {
		if it.Case == "" {
			continue
		}
		if n, ok := index[it.Fn+" "+strings.ToLower(it.Case)]; ok {
			used[n], r.Known[i] = true, true
			r.KnownFailing++
		}
	}
	if complete {
		for n, e := range entries {
			if !used[n] {
				r.Fixed = append(r.Fixed, Fixed{Line: e.Line, Entry: e.Written})
			}
		}
	}
	return r
}

// Listing is the text of a list holding every failing case in items once, and how many.
func Listing(items []Item) (string, int) {
	var b strings.Builder
	b.WriteString(header)
	seen := map[string]bool{}
	for _, it := range items {
		if it.Case == "" || it.Fn == "" || strings.ContainsAny(it.Fn, " \t\r\n#") || seen[it.Fn+" "+it.Case] {
			continue
		}
		seen[it.Fn+" "+it.Case] = true
		fmt.Fprintf(&b, "%s %s  # %s\n", it.Fn, it.Case, oneLine(it.Preview))
	}
	return b.String(), len(seen)
}

func oneLine(s string) string {
	r := []rune(strings.NewReplacer("\n", " ", "\r", " ").Replace(s))
	if len(r) > 60 {
		return string(r[:60]) + "..."
	}
	return string(r)
}

// Write replaces the list with every failing case in items, or removes the file when none fails;
// it returns how many cases it lists. The caller says items is the whole of a complete run.
func Write(dir string, items []Item) (int, error) {
	text, n := Listing(items)
	path := filepath.Join(dir, File)
	if n == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return 0, err
		}
		return 0, nil
	}
	return n, writeFile(path, []byte(text))
}

// Prune deletes the lines of fixed, keeping every other line and comment. It refuses when the
// file changed since the run that found them.
func Prune(dir string, fixed []Fixed) (int, error) {
	if len(fixed) == 0 {
		return 0, nil
	}
	text, entries, err := read(dir)
	if err != nil {
		return 0, err
	}
	current := map[int]string{}
	for _, e := range entries {
		current[e.Line] = e.Written
	}
	drop := map[int]bool{}
	for _, f := range fixed {
		if current[f.Line] != f.Entry {
			return 0, fmt.Errorf("%s changed before pruning: review the file and run diff again", File)
		}
		drop[f.Line] = true
	}
	var kept strings.Builder
	for i, l := range strings.SplitAfter(text, "\n") {
		if !drop[i+1] {
			kept.WriteString(l)
		}
	}
	if len(entries) == len(drop) && strings.TrimSpace(stripComments(kept.String())) == "" {
		// Nothing is left but the header: remove the file, as Write does when nothing fails.
		return len(drop), os.Remove(filepath.Join(dir, File))
	}
	return len(drop), writeFile(filepath.Join(dir, File), []byte(kept.String()))
}

func stripComments(s string) string {
	var b strings.Builder
	for _, l := range strings.Split(s, "\n") {
		l, _, _ = strings.Cut(l, "#")
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return b.String()
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Run is the counts of one gate run, a line of History.
type Run struct {
	At           string `json:"at"`
	Commit       string `json:"commit,omitempty"`
	Passing      int    `json:"passing"`
	KnownFailing int    `json:"known_failing"`
	Failing      int    `json:"failing"`
	Total        int    `json:"total"`
	// Result is "failed", "passed" or "passed with N known failures".
	Result string `json:"result"`
}

// Line is `passing 80, known-failing 15, failing 5 of 100 cases`.
func (r Run) Line() string {
	return fmt.Sprintf("passing %d, known-failing %d, failing %d of %d cases", r.Passing, r.KnownFailing, r.Failing, r.Total)
}

// Append adds a run to History and drops the oldest beyond HistoryRuns.
func Append(dir string, r Run) error {
	runs, _ := ReadHistory(dir)
	runs = append(runs, r)
	if len(runs) > HistoryRuns {
		runs = runs[len(runs)-HistoryRuns:]
	}
	var b strings.Builder
	for _, x := range runs {
		line, err := json.Marshal(x)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	path := filepath.Join(dir, filepath.FromSlash(History))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeFile(path, []byte(b.String()))
}

// ReadHistory is the runs kept, oldest first; none when there is no file. A line that cannot be
// read is skipped.
func ReadHistory(dir string) ([]Run, error) {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(History)))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, l := range strings.Split(string(data), "\n") {
		var r Run
		if strings.TrimSpace(l) != "" && json.Unmarshal([]byte(l), &r) == nil {
			runs = append(runs, r)
		}
	}
	return runs, nil
}
