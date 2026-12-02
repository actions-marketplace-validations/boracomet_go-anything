package audit

// The tests of rust-anything's src/audit.rs (`#[cfg(test)]`, from line 470) that audit_test.go
// does not carry, and the cases a hand-edited or crashed log can hold.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// The reference's `a_torn_line_is_closed_before_the_next_entry_and_read_skips_it`: the bytes
// already in the file are kept as they were, the new entry starts on a line of its own, and read
// returns both entries and counts the torn line.
func TestATornLineIsClosedAndEverythingBeforeItStaysAsWritten(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, File)
	entry := Entry{Command: "gate", Change: "gate", Version: "1.0.0"}
	if err := Append(repo, entry); err != nil {
		t.Fatal(err)
	}
	torn := readFile(t, file) + `{"time":`
	if err := os.WriteFile(file, []byte(torn), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Append(repo, entry); err != nil {
		t.Fatal(err)
	}
	if after := readFile(t, file); !strings.HasPrefix(after, torn) {
		t.Fatalf("the earlier bytes changed:\n%s\nafter:\n%s", torn, after)
	}
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(log.Entries, []Entry{entry, entry}) || log.Unreadable != 1 {
		t.Errorf("entries %+v, unreadable %d", log.Entries, log.Unreadable)
	}
}

// A hand edit or a crash can leave a line that is JSON but not an entry. The reference's serde
// reads such a line as unreadable: only the four fields with no default are required.
func TestALineThatIsNotAnEntryIsUnreadable(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, File)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	good := `{"time":"","command":"gate","change":"gate","version":"1.0.0","future_field":[1]}`
	lines := []string{
		good,
		`{}`,
		`null`,
		`[1,2]`,
		`"text"`,
		`{"time":"t","command":"gate","change":"gate"}`,                                                // no version
		`{"time":null,"command":"gate","change":"gate","version":"1"}`,                                 // null is not a string
		`{"time":"t","command":"gate","change":"gate","version":"1","cases":{"matched":-1,"total":2}}`, // a count is not negative
		`{"time":"t","command":"gate","change":"gate","version":"1","forced":"yes"}`,                   // wrong type
		good,
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Entries) != 2 || log.Unreadable != 8 {
		t.Errorf("entries %d, unreadable %d, want 2 and 8", len(log.Entries), log.Unreadable)
	}
	if text := Text(log); !strings.Contains(text, "8 lines in") || !strings.Contains(text, "were skipped") {
		t.Errorf("the text does not say 8 lines were skipped:\n%s", text)
	}
}

// The reference's `a_commit_that_is_not_ascii_is_shown_without_a_panic`: the commit shown is its
// first twelve characters, and a character is never cut in two.
func TestACommitThatIsNotASCIIIsShownWhole(t *testing.T) {
	log := &Log{File: File, Entries: []Entry{{Change: "gate", Commit: "aaaaaaaaaaa€bbb"}}}
	text := Text(log)
	if !strings.Contains(text, "commit aaaaaaaaaaa€\n") {
		t.Errorf("text:\n%s", text)
	}
	if !utf8.ValidString(text) {
		t.Errorf("the text is not valid UTF-8: %q", text)
	}
	short := &Log{File: File, Entries: []Entry{{Change: "gate", Commit: "abc"}}}
	if !strings.Contains(Text(short), "commit abc\n") {
		t.Errorf("a short commit:\n%s", Text(short))
	}
}

// The reference's `gate_entries_name_the_failed_checks_and_count_cases`, with its JSON shape: the
// fields a log reader (and a committed log) rely on.
func TestGateEntriesNameTheFailedChecksAndCountCases(t *testing.T) {
	failed := Entry{
		Change: "gate",
		Cases:  &Count{Matched: 880, Total: 900},
		Gate: &GateResult{Passed: false, ChecksPassed: 12, Checks: 14,
			Failed: []string{"behavior", "literals"}},
	}
	if got, want := Summary(failed), "gate FAILED (behavior, literals), 12/14 checks, 880/900 cases"; got != want {
		t.Errorf("summary %q, want %q", got, want)
	}
	data, err := json.Marshal(failed)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got["gate"].(map[string]any)["failed"], []any{"behavior", "literals"}) {
		t.Errorf("gate.failed = %v", got["gate"])
	}
	if !reflect.DeepEqual(got["cases"], map[string]any{"matched": 880.0, "total": 900.0}) {
		t.Errorf("cases = %v", got["cases"])
	}
	if _, has := got["forced"]; has {
		t.Errorf("forced is written when false: %s", data)
	}
}

// The reference's `a_forced_switch_says_so_and_the_map_skips_gates`.
func TestAForcedSwitchSaysSoAndTheMapSkipsGates(t *testing.T) {
	on := Entry{Change: "on", ModuleDir: "go/a-go", Files: []string{"a.py"}, Forced: true,
		Cases: &Count{Matched: 7, Total: 10}}
	if got, want := Summary(on), "switched on, FORCED, last diff 7/10"; got != want {
		t.Errorf("forced: %q, want %q", got, want)
	}
	again := on
	again.Files = nil
	if got, want := Summary(again), "switched on (it was already on)"; got != want {
		t.Errorf("again: %q, want %q", got, want)
	}
	partial := Entry{Change: "on", Files: []string{"a.py"}, Selection: "only", Cases: &Count{Matched: 3, Total: 3}}
	if got, want := Summary(partial), "switched on (--only), 3/3 cases match"; got != want {
		t.Errorf("partial: %q, want %q", got, want)
	}
	if got, want := Summary(Entry{Change: "off", Files: []string{"a.py"}}), "switched off"; got != want {
		t.Errorf("off: %q, want %q", got, want)
	}
	wire := Entry{Change: "wire", Routes: []string{"GET /a", "POST /b"}, SkippedGate: true, Cases: &Count{Matched: 4, Total: 5}}
	if got, want := Summary(wire), "wired to GET /a, POST /b, gate SKIPPED, replay 4/5"; got != want {
		t.Errorf("wire: %q, want %q", got, want)
	}
	gate := Entry{Change: "gate", ModuleDir: "go/a-go"}
	lift := Entry{Change: "lift", Units: []string{"b-go"}}
	entries := []Entry{on, gate, lift}
	if got := LastSwitch(entries, "go/a-go", "a-go"); got == nil || !reflect.DeepEqual(*got, on) {
		t.Errorf("a-go: %v", got)
	}
	if got := LastSwitch(entries, "go/b-go", "b-go"); got == nil || !reflect.DeepEqual(*got, lift) {
		t.Errorf("b-go: %v", got)
	}
	if got := LastSwitch(entries, "go/c-go", "c-go"); got != nil {
		t.Errorf("c-go: %v", got)
	}
}

// The reference's `lift_summary_uses_singular_for_one_unit`.
func TestLiftSummaryUsesSingularForOneUnit(t *testing.T) {
	one := Entry{Change: "lift", Units: []string{"src/a.ts"}, Cases: &Count{Matched: 1, Total: 1}}
	if got, want := Summary(one), "lifted to pure Go (1 unit), replay 1/1"; got != want {
		t.Errorf("one: %q, want %q", got, want)
	}
	two := Entry{Change: "lift", Units: []string{"src/a.ts", "src/b.ts"}}
	if got, want := Summary(two), "lifted to pure Go (2 units)"; got != want {
		t.Errorf("two: %q, want %q", got, want)
	}
}

// An entry's note can quote code; the line keeps `<`, `>` and `&` as written (the reference's
// serde_json does not escape them) and still reads back whole.
func TestANoteWithMarkupIsWrittenAsItIs(t *testing.T) {
	repo := t.TempDir()
	note := "a < b && c > d"
	if err := Append(repo, Entry{Command: "gate", Change: "gate", Version: "1", Notes: []string{note}}); err != nil {
		t.Fatal(err)
	}
	if text := readFile(t, filepath.Join(repo, File)); !strings.Contains(text, note) {
		t.Errorf("the note was rewritten:\n%s", text)
	}
	log, err := Read(repo)
	if err != nil || len(log.Entries) != 1 || log.Entries[0].Notes[0] != note {
		t.Errorf("read back: %+v, %v", log, err)
	}
}
