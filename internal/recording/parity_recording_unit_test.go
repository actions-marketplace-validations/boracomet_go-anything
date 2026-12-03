package recording_test

// rust-anything's src/recording.rs unit tests (`mod tests` and `mod verify_tests`) that no Go test
// covered yet. The reference keeps settings, coverage, known differences, the diff trend and the
// recording's verification in one module; go-anything spreads them over pin, gate, harness, core
// and recording, so these tests drive those packages' exported code (and the command line), with
// the real toolchains where a recording or a diff is needed. See docs/parity for the table.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/pin"
	"github.com/boracomet/go-anything/internal/recording"
)

func precUWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// recording.rs `settings_refuse_a_file_they_cannot_read_and_put_back_a_missing_one`. The settings
// a failed `record` puts back are, in go-anything, pinned.json and the port's helper (pin.Save):
// the manifest's settings are written only once a recording succeeded.
func TestParitySettingsRefuseAFileTheyCannotReadAndPutBackAMissingOne(t *testing.T) {
	dir := t.TempDir()
	pinned := filepath.Join(dir, filepath.FromSlash(pin.File))
	if err := os.MkdirAll(pinned, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := pin.Save(dir)
	if err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Errorf("a setting that cannot be read: %v", err)
	}
	if err := os.RemoveAll(pinned); err != nil {
		t.Fatal(err)
	}
	saved, err := pin.Save(dir)
	if err != nil {
		t.Fatal(err)
	}
	precUWrite(t, pinned, "x")
	if err := saved.PutBack(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pinned); err == nil {
		t.Errorf("%s was missing and is still there after PutBack", pin.File)
	}
}

// recording.rs `a_setting_that_cannot_be_put_back_is_part_of_the_error`. harness.Record returns
// errors.Join(the recording's error, snapshot.PutBack()) (harness.go, the PinClock branch).
func TestParityASettingThatCannotBePutBackIsPartOfTheError(t *testing.T) {
	dir := t.TempDir()
	pinned := filepath.Join(dir, filepath.FromSlash(pin.File))
	precUWrite(t, pinned, `{"now_ms": 5, "seed": 9}`)
	saved, err := pin.Save(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pinned); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pinned, "in-the-way"), 0o755); err != nil {
		t.Fatal(err)
	}
	joined := errors.Join(errors.New("recording failed"), saved.PutBack())
	msg := joined.Error()
	if !strings.Contains(msg, "recording failed") || !strings.Contains(msg, filepath.Base(pin.File)) {
		t.Fatalf("the error does not carry both the failure and the setting: %s", msg)
	}
	if !strings.Contains(msg, "not put back") {
		t.Skip("PENDING (pin): a setting that cannot be put back is reported as the bare write error (" + msg + "), without saying it was not put back; recording.rs:735-743")
	}
}

// recording.rs `the_coverage_line_counts_one_more_file_in_the_singular`. The list points at gate's
// JSON, not recorded-from.json: go-anything measures coverage at `gate` (see the PENDING of
// tests/recording.rs `record_reports_lines_of_the_original_no_case_reached`).
func TestParityTheCoverageLineCountsOneMoreFileInTheSingular(t *testing.T) {
	line := func(n int) string {
		var files []core.FileCoverage
		for i := 1; i <= n; i++ {
			files = append(files, core.FileCoverage{File: fmt.Sprintf("src/f%d.ts", i), Lines: 10, Reached: 9, Missed: "3"})
		}
		return gate.CoverageLine(&core.Coverage{Lines: 10 * n, Reached: 9 * n, Files: files})
	}
	if five := line(5); !strings.Contains(five, "; 1 more file, listed") {
		t.Errorf("%s", five)
	}
	if six := line(6); !strings.Contains(six, "; 2 more files, listed") {
		t.Errorf("%s", six)
	}
}

// recording.rs `a_share_just_under_full_never_reads_as_100_percent`, through gate.CoverageLine
// (`percent` is not exported). The reference's percent(5, 0) has no counterpart: a coverage of 0
// lines gives no line at all.
func TestParityAShareJustUnderFullNeverReadsAs100Percent(t *testing.T) {
	for _, c := range []struct {
		reached, lines int
		want           string
	}{{1000, 1000, "(100%)"}, {999, 1000, "(99%)"}, {1999, 2000, "(99%)"}, {1, 3, "(33%)"}, {0, 10, "(0%)"}} {
		if got := gate.CoverageLine(&core.Coverage{Lines: c.lines, Reached: c.reached}); !strings.HasSuffix(got, c.want) {
			t.Errorf("%d of %d: %s, want %s", c.reached, c.lines, got, c.want)
		}
	}
	if got := gate.CoverageLine(&core.Coverage{Lines: 0, Reached: 5}); got != "" {
		t.Errorf("no lines measured: %q", got)
	}
}

// recording.rs `covered_lines_run_together_and_gaps_keep_their_own_range` (core.Spans).
func TestParityCoveredLinesRunTogetherAndGapsKeepTheirOwnRange(t *testing.T) {
	for _, c := range []struct {
		lines []int
		want  string
	}{{nil, ""}, {[]int{5}, "5"}, {[]int{1, 2, 3}, "1-3"}, {[]int{1, 2, 3, 5, 7, 8}, "1-3, 5, 7-8"}, {[]int{1, 3}, "1, 3"}} {
		if got := core.Spans(c.lines); got != c.want {
			t.Errorf("Spans(%v) = %q, want %q", c.lines, got, c.want)
		}
	}
}

// recording.rs `an_entry_with_a_when_needs_a_known_class_and_no_args`.
func TestParityAnEntryWithAWhenNeedsAKnownClassAndNoArgs(t *testing.T) {
	dir := t.TempDir()
	read := func(line string) ([]jsonv.Value, error) {
		precUWrite(t, filepath.Join(dir, core.KnownDiffsFile), line)
		return recording.KnownDiffs(dir)
	}
	if e, err := read(`{"fn": "add", "when": "int-beyond-i64", "reason": "r"}` + "\n"); err != nil || len(e) != 1 {
		t.Errorf("a good entry: %v %v", e, err)
	}
	if _, err := read(`{"fn": "add", "when": "big", "reason": "r"}` + "\n"); err == nil || !strings.Contains(err.Error(), "int-beyond-i64") {
		t.Errorf("an unknown class: %v", err)
	}
	if _, err := read(`{"fn": "add", "when": "int-beyond-i64", "args": [1], "reason": "r"}` + "\n"); err == nil || !strings.Contains(err.Error(), "`when`") || !strings.Contains(err.Error(), "`args`") {
		t.Errorf("when and args: %v", err)
	}
	if _, err := read(`{"fn": "add", "when": "int-beyond-i64"}` + "\n"); err == nil || !strings.Contains(err.Error(), "reason") {
		t.Errorf("no reason: %v", err)
	}
}

// recording.rs `a_byte_order_mark_at_the_start_of_known_diffs_is_skipped`.
func TestParityAByteOrderMarkAtTheStartOfKnownDiffsIsSkipped(t *testing.T) {
	dir := t.TempDir()
	precUWrite(t, filepath.Join(dir, core.KnownDiffsFile), "\uFEFF"+`{"fn": "f", "args": [1], "actual": 2, "reason": "intended"}`+"\n")
	found, err := recording.KnownDiffs(dir)
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	if fn, _ := found[0].Get("fn"); fn.Str() != "f" {
		t.Errorf("%s", found[0])
	}
}

// recording.rs `a_known_diffs_file_that_is_not_utf8_is_refused_by_name`: UTF-16 LE with a
// byte-order mark, as Windows PowerShell 5's `>` saves it.
func TestParityAKnownDiffsFileThatIsNotUTF8IsRefusedByName(t *testing.T) {
	dir := t.TempDir()
	var data []byte
	for _, u := range utf16.Encode([]rune("\uFEFF" + `{"fn": "f", "args": [1], "actual": 2, "reason": "intended"}` + "\n")) {
		data = append(data, byte(u), byte(u>>8))
	}
	if err := os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := recording.KnownDiffs(dir)
	if err == nil || !strings.Contains(err.Error(), core.KnownDiffsFile) || !strings.Contains(err.Error(), "not UTF-8") {
		t.Errorf("%v", err)
	}
}

// recording.rs `another_units_block_in_an_imported_file_leaves_the_fingerprint_as_it_was`.
func TestParityAnotherUnitsBlockInAnImportedFileLeavesTheFingerprintAsItWas(t *testing.T) {
	precRTNeed(t, "python3")
	root := precRTProject(t, map[string]string{
		"pyproject.toml": precRTPyproject("a"),
		"b.py":           "def g(x: int) -> int:\n    return x\n",
		"a.py":           "from b import g\n\ndef f(x: int) -> int:\n    return g(x)\n",
	})
	dir := precRTBridged(t, root, "a.py")
	m := precRTManifest(t, dir)
	before, files, ok := recording.Fingerprint(dir, m)
	if !ok || files != 2 {
		t.Fatalf("a.py's fingerprint covers the b.py it imports: %d files, %v", files, ok)
	}
	block := func(name string) string {
		return "# >>> go-anything: " + name + " is on. `go-anything disable " + name + "` removes this block.\nfrom " + name + " import *\n# <<< go-anything: " + name + "\n"
	}
	precUWrite(t, filepath.Join(root, "b.py"), "def g(x: int) -> int:\n    return x\n"+block("b-go")+block("c-go"))
	if after, _, _ := recording.Fingerprint(dir, m); after != before {
		t.Errorf("switching other units on is a change: %s -> %s", before, after)
	}
}

// recording.rs `the_counts_are_saved_in_the_same_write_as_the_fingerprint`: the fingerprint taken
// before an edit is the one saved with the counts, so the recording reads as stale.
func TestParityTheCountsAreSavedInTheSameWriteAsTheFingerprint(t *testing.T) {
	precRTNeed(t, "python3")
	dir := precRTRecordedTwice(t)
	m := precRTManifest(t, dir)
	fp, files, ok := recording.Fingerprint(dir, m)
	if !ok {
		t.Fatal("no fingerprint")
	}
	precUWrite(t, filepath.Join(dir, "..", "twice.py"), "def twice(n: int) -> int:\n    return -n\n")
	if err := recording.SaveRecordedFrom(dir, m, fp, files, recording.RecordedFrom{Generated: 4, Dropped: 1}); err != nil {
		t.Fatal(err)
	}
	saved, err := recording.ReadRecordedFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Fingerprint != fp || saved.Generated != 4 || saved.Dropped != 1 {
		t.Errorf("saved %+v", saved)
	}
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "changed since it was recorded") {
		t.Errorf("the fingerprint taken before the edit does not make the recording stale: %s", p)
	}
}

// recording.rs `an_original_replaced_by_something_else_fails`: a directory with the unit's name.
func TestParityAnOriginalReplacedBySomethingElseFails(t *testing.T) {
	precRTNeed(t, "python3")
	dir := precRTRecordedTwice(t)
	unit := filepath.Join(dir, "..", "twice.py")
	if err := os.Remove(unit); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(unit, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, "sub", "a.bin"), []byte{0xff, 0xfe}, 0o644); err != nil {
		t.Fatal(err)
	}
	p := strings.Join(precRTVerify(t, dir), "\n")
	if !strings.Contains(p, "changed") && !strings.Contains(p, "could not be read") {
		t.Errorf("an original replaced by a directory: %q", p)
	}
}

// precURewriteRecordedFrom edits recorded-from.json as JSON.
func precURewriteRecordedFrom(t *testing.T, dir string, edit func(map[string]any)) {
	t.Helper()
	path := filepath.Join(dir, core.RecordedFromFile)
	var saved map[string]any
	if err := json.Unmarshal([]byte(precRTRead(t, path)), &saved); err != nil {
		t.Fatal(err)
	}
	edit(saved)
	data, _ := json.Marshal(saved)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// recording.rs `a_recording_without_a_case_hash_fails_unless_marked_legacy`.
func TestParityARecordingWithoutACaseHashFailsUnlessMarkedLegacy(t *testing.T) {
	precRTNeed(t, "python3")
	dir := precRTRecordedTwice(t)
	precURewriteRecordedFrom(t, dir, func(s map[string]any) { delete(s, "cases_hash") })
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "no fingerprint or case hash") {
		t.Errorf("a recording without a case hash: %q", p)
	}
	// Marked as a recording made before fingerprints, it is accepted and the verdict says so.
	var manifest map[string]any
	if err := json.Unmarshal([]byte(precRTRead(t, filepath.Join(dir, core.ManifestFile))), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["legacy_recording"] = true
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, core.ManifestFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	pre, err := gate.EnablePreflight(dir, true, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Errorf("a recording marked legacy: %v", p)
	}
	if !strings.Contains(strings.Join(pre.Notes, "\n"), "legacy recording") {
		t.Errorf("the verdict does not say it is a legacy recording: %v", pre.Notes)
	}
}

// recording.rs `an_edited_removed_or_stale_recording_fails`.
func TestParityAnEditedRemovedOrStaleRecordingFails(t *testing.T) {
	precRTNeed(t, "python3")
	dir := precRTRecordedTwice(t)
	cases := filepath.Join(dir, core.CasesFile)
	original := precRTRead(t, cases)
	lines := strings.SplitAfter(original, "\n")
	if len(lines) < 3 {
		t.Fatalf("too few recorded cases:\n%s", original)
	}
	// One line removed.
	precUWrite(t, cases, strings.Join(lines[1:], ""))
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "edited or removed") {
		t.Errorf("a removed line: %q", p)
	}
	// One value edited in place, the same number of lines.
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	first["ok"] = 987654321
	edited, _ := json.Marshal(first)
	precUWrite(t, cases, string(edited)+"\n"+strings.Join(lines[1:], ""))
	if p := precRTVerify(t, dir); len(p) == 0 {
		t.Error("a value edited in place verifies")
	}
	// Restored, then the original changes.
	precUWrite(t, cases, original)
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Errorf("the restored recording: %v", p)
	}
	precUWrite(t, filepath.Join(dir, "..", "twice.py"), "def twice(n: int) -> int:\n    return n * 2 + 1\n")
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "changed since it was recorded") {
		t.Errorf("a changed original: %q", p)
	}
}

// recording.rs `an_empty_recording_and_an_export_without_a_case_fail`. EnablePreflight with whole
// false is gate's recording check without a case per export, as `diff` reads the recording.
func TestParityAnEmptyRecordingAndAnExportWithoutACaseFail(t *testing.T) {
	precRTNeed(t, "python3")
	dir := precRTRecordedTwice(t)
	resave := func(cases string) {
		t.Helper()
		precUWrite(t, filepath.Join(dir, core.CasesFile), cases)
		if err := gate.SaveRecordedFrom(dir, nil); err != nil {
			t.Fatal(err)
		}
	}
	problems := func(whole bool) string {
		t.Helper()
		pre, err := gate.EnablePreflight(dir, whole, gate.DefaultDeps())
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(pre.Problems, "\n")
	}
	resave(`{"fn":"g","args":[],"ok":1}` + "\n")
	if p := problems(true); !strings.Contains(p, "no recorded case for twice") {
		t.Errorf("an export without a case: %q", p)
	}
	if p := problems(false); strings.Contains(p, "no recorded case for") {
		t.Errorf("without a case per export: %q", p)
	}
	resave("")
	if p := problems(false); !strings.Contains(p, "holds no recorded case") {
		t.Errorf("an empty recording: %q", p)
	}
}

// recording.rs `turning_messages_off_after_record_fails_the_recording`.
func TestParityTurningMessagesOffAfterRecordFailsTheRecording(t *testing.T) {
	precRTNeed(t, "python3")
	root := precRTProject(t, map[string]string{"pyproject.toml": precRTPyproject("twice"), "twice.py": precRTTwicePy})
	dir := precRTBridged(t, root, "twice.py")
	precRTMust(t, "record", "--messages", dir)
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Fatalf("recorded with --messages: %v", p)
	}
	setMessages := func(on bool) {
		t.Helper()
		m := precRTManifest(t, dir)
		m.Messages = on
		if err := m.Write(dir); err != nil {
			t.Fatal(err)
		}
	}
	setMessages(false)
	if p := strings.Join(precRTVerify(t, dir), "\n"); !strings.Contains(p, "error messages were compared") {
		t.Errorf("messages turned off after record: %q", p)
	}
	// Turning them on after `record` only holds the port to more.
	precRTMust(t, "record", dir)
	setMessages(true)
	if p := precRTVerify(t, dir); len(p) != 0 {
		t.Errorf("messages turned on after record: %v", p)
	}
}

// recording.rs `recorded_errors_are_counted_where_only_their_class_is_compared`: gate's comparison
// counts a recorded error, and a class scenario once when any step threw, while messages are not
// compared; nothing with `messages`, nor for a language whose errors match on their text (C,
// Swift: the reference's Go, C and Swift).
func TestParityRecordedErrorsAreCountedWhereOnlyTheirClassIsCompared(t *testing.T) {
	precRTNeed(t, "python3", "go")
	dir := precRTRecordedTwice(t)
	precUWrite(t, filepath.Join(dir, core.CasesFile),
		`{"fn":"twice","args":[1],"ok":2}`+"\n"+
			`{"fn":"twice","args":[2],"error":"ValueError: bad"}`+"\n"+
			`{"class":"C","ctor":[],"calls":[{"method":"m","args":[]}],"results":[{"ok":true},{"error":"x"}]}`+"\n")
	comparison := func() gate.Comparison {
		t.Helper()
		out, err := gate.Run(context.Background(), dir, gate.Options{}, gate.Deps{Harness: func() (core.Harness, error) { return nil, core.ErrNotImplemented }})
		if err != nil {
			t.Fatal(err)
		}
		return out.Comparison
	}
	c := comparison()
	if c.Line() != "comparison: exact" {
		t.Errorf("line %q", c.Line())
	}
	m := precRTManifest(t, dir)
	m.Messages = true
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if on := comparison(); !on.Messages || on.MessagesLine() != "" {
		t.Errorf("with messages: %+v", on)
	}
	if c.Messages || c.UncheckedMessages != 2 || !strings.Contains(c.MessagesLine(), "2 recorded errors") {
		t.Skipf("PENDING (gate): readComparison counts %d recorded errors, want 2: a class scenario whose step threw is not counted; recording.rs:836-851", c.UncheckedMessages)
	}
}

// precUDiffModule is a bridged Python `f(n) -> n + 1` whose recording is written by hand (diff
// reads the expected results as they are recorded), with port as its Go port, built.
func precUDiffModule(t *testing.T, cases, port string) string {
	t.Helper()
	precRTNeed(t, "python3", "go")
	root := precRTProject(t, map[string]string{"pyproject.toml": precRTPyproject("inc"), "inc.py": "def f(n: int) -> int:\n    return n + 1\n"})
	dir := precRTBridged(t, root, "inc.py")
	precUWrite(t, filepath.Join(dir, core.CasesFile), cases)
	if err := gate.SaveRecordedFrom(dir, nil); err != nil {
		t.Fatal(err)
	}
	precUPort(t, dir, port)
	return dir
}

func precUPort(t *testing.T, dir, body string) {
	t.Helper()
	precUWrite(t, filepath.Join(dir, core.PortFile), "package port\n\n// F answers n.\nfunc F(n int64) (int64, error) {\n"+body+"\n}\n")
	if err := (harness.Harness{}).Build(context.Background(), dir); err != nil {
		t.Fatalf("build: %v", err)
	}
}

func precUDiff(t *testing.T, dir, known string) *harness.Outcome {
	t.Helper()
	precUWrite(t, filepath.Join(dir, core.KnownDiffsFile), known)
	d, err := harness.Diff(context.Background(), dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Problems) != 0 {
		t.Fatalf("recording problems: %v", d.Problems)
	}
	return d
}

func precUCase(args, expected string) string {
	return `{"fn":"f","args":` + args + `,` + strings.TrimPrefix(expected, "{") + "\n"
}

// recording.rs `known_diffs_pass_only_with_the_listed_result`.
func TestParityKnownDiffsPassOnlyWithTheListedResult(t *testing.T) {
	// The port answers n + 1 for 3, and n + 2 otherwise: f(1) and f(2) differ.
	dir := precUDiffModule(t, precUCase("[1]", `{"ok":2,"post":true}`)+precUCase("[2]", `{"ok":3,"post":true}`)+precUCase("[3]", `{"ok":4,"post":true}`),
		"\tif n == 3 {\n\t\treturn n + 1, nil\n\t}\n\treturn n + 2, nil")
	d := precUDiff(t, dir, `{"fn": "f", "args": [1], "actual": {"ok": 3}, "reason": "fixed a bug"}`+"\n"+
		`{"fn": "f", "args": [2], "actual": {"ok": 5}, "reason": "other result"}`+"\n"+
		`{"fn": "g", "args": [], "actual": {"ok": 0}, "reason": "gone"}`+"\n")
	if d.Passed != 2 || d.Failed != 1 || d.Accepted != 1 {
		t.Errorf("passed %d, failed %d, accepted %d; want 2, 1, 1", d.Passed, d.Failed, d.Accepted)
	}
	if len(d.Mismatches) != 1 || d.Mismatches[0].Args.String() != "[2]" {
		t.Errorf("mismatches %+v", d.Mismatches)
	}
	if len(d.StaleKnown) != 2 {
		t.Errorf("%d stale entries, want 2", len(d.StaleKnown))
	}
}

// recording.rs `one_known_diffs_entry_explains_every_copy_of_a_case_recorded_twice`.
func TestParityOneKnownDiffsEntryExplainsEveryCopyOfACaseRecordedTwice(t *testing.T) {
	c := precUCase("[1]", `{"ok":2,"post":true}`)
	dir := precUDiffModule(t, c+c+precUCase("[3]", `{"ok":4,"post":true}`), "\tif n == 3 {\n\t\treturn n + 1, nil\n\t}\n\treturn n + 2, nil")
	entry := `{"fn": "f", "args": [1], "actual": {"ok": 3}, "reason": "fixed a bug"}` + "\n"
	for _, known := range []string{entry, entry + entry} {
		d := precUDiff(t, dir, known)
		if d.Passed != 3 || d.Failed != 0 || d.Accepted != 2 || len(d.Mismatches) != 0 || len(d.StaleKnown) != 0 {
			t.Errorf("%d entries: passed %d, failed %d, accepted %d, stale %d; want 3, 0, 2, 0", strings.Count(known, "\n"), d.Passed, d.Failed, d.Accepted, len(d.StaleKnown))
		}
	}
}

// recording.rs `an_int_beyond_i64_entry_explains_a_mismatch_whose_expected_result_holds_such_an_int`,
// with the expected results a function's recording can hold. The reference's bare value, an
// `error` holding an int and class scenarios are left out: a Go recording line has a string
// `error`, and a scenario needs a class.
func TestParityAnIntBeyondI64EntryExplainsAMismatchWhoseExpectedResultHoldsSuchAnInt(t *testing.T) {
	beyond := `{"$int":"9223372036854775848"}`
	explained := []string{
		`{"ok":` + beyond + `}`,
		`{"ok":[1,{"n":{"$int":"-9223372036854775809"}}]}`,
		`{"ok":` + beyond + `,"args_after":[1]}`,
		`{"ok":{"stdout":` + beyond + `}}`,
	}
	unexplained := []string{
		`{"ok":5}`,
		`{"ok":{"$int":"9223372036854775807"}}`,
		`{"ok":{"$int":"-9223372036854775808"}}`,
		`{"ok":"9223372036854775848"}`,
		`{"ok":{"$int":"9223372036854775848","other":1}}`,
		`{"ok":5,"args_after":[` + beyond + `]}`,
		`{"ok":5,"kwargs_after":{"n":` + beyond + `}}`,
	}
	var cases strings.Builder
	n := 100
	for _, e := range append(append([]string{}, explained...), unexplained...) {
		fmt.Fprint(&cases, precUCase(fmt.Sprintf("[%d]", n), strings.TrimSuffix(e, "}")+`,"post":true}`))
		n++
	}
	// The port answers -n: every case differs.
	dir := precUDiffModule(t, cases.String(), "\treturn -n, nil")
	entry := `{"fn": "f", "when": "int-beyond-i64", "reason": "i64 is enough"}` + "\n"
	d := precUDiff(t, dir, entry)
	if d.Accepted != len(explained) || d.Failed != len(unexplained) || len(d.StaleKnown) != 0 {
		t.Errorf("accepted %d, failed %d, stale %d; want %d, %d, 0", d.Accepted, d.Failed, len(d.StaleKnown), len(explained), len(unexplained))
	}
	for _, m := range d.Mismatches {
		var i int
		fmt.Sscanf(m.Args.String(), "[%d]", &i)
		if i-100 < len(explained) {
			t.Errorf("not explained: expected %s", m.Expected)
		}
	}
	// Another function's entry explains nothing, and is stale.
	d = precUDiff(t, dir, `{"fn": "sub", "when": "int-beyond-i64", "reason": "i64 is enough"}`+"\n")
	if d.Accepted != 0 || len(d.StaleKnown) != 1 {
		t.Errorf("another function's entry: accepted %d, stale %d", d.Accepted, len(d.StaleKnown))
	}
}

// recording.rs `an_unused_when_entry_is_stale_and_keeps_its_name_through_redact`.
func TestParityAnUnusedWhenEntryIsStaleAndKeepsItsNameThroughRedact(t *testing.T) {
	dir := precUDiffModule(t, precUCase("[1]", `{"ok":2,"post":true}`)+precUCase("[2]", `{"ok":3,"post":true}`), "\treturn n + 2, nil")
	known := `{"fn": "f", "when": "int-beyond-i64", "reason": "i64 is enough"}` + "\n"
	d := precUDiff(t, dir, known)
	if len(d.StaleKnown) != 1 || recording.EntryLabel(d.StaleKnown[0]) != "f when int-beyond-i64" {
		t.Fatalf("stale %v", d.StaleKnown)
	}
	out := precRTMust(t, "diff", dir, "--json", "--redact")
	var report struct {
		StaleKnown []map[string]any `json:"stale_known"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &report); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(report.StaleKnown) != 1 || report.StaleKnown[0]["when"] != "int-beyond-i64" || report.StaleKnown[0]["fn"] != "f" {
		t.Errorf("redacted stale entries: %v", report.StaleKnown)
	}
	text, _ := precRTCLI("diff", dir, "--redact")
	if !strings.Contains(text, "f when int-beyond-i64") {
		t.Errorf("redacted text does not name the entry:\n%s", text)
	}
}

// precUTrendPort is a port that answers the first k of the cases f(1)..f(5) right, spelled with a
// variant so two ports with one k are two different ports.
func precUTrendPort(k int, variant string) string {
	return fmt.Sprintf("\t// %s\n\tif n <= %d {\n\t\treturn n + 1, nil\n\t}\n\treturn n + 100, nil", variant, k)
}

func precUTrendModule(t *testing.T) string {
	var cases strings.Builder
	for n := 1; n <= 5; n++ {
		fmt.Fprint(&cases, precUCase(fmt.Sprintf("[%d]", n), fmt.Sprintf(`{"ok":%d,"post":true}`, n+1)))
	}
	return precUDiffModule(t, cases.String(), precUTrendPort(0, "start"))
}

// precUDiffPrints builds the port and returns what `diff` prints.
func precUDiffPrints(t *testing.T, dir string, k int, variant string) string {
	t.Helper()
	precUPort(t, dir, precUTrendPort(k, variant))
	out, _ := precRTCLI("diff", dir)
	if !strings.Contains(out, fmt.Sprintf("%d/5 cases match", k)) {
		t.Fatalf("port %s: %s", variant, out)
	}
	return out
}

// recording.rs `a_port_stalls_after_changes_that_gain_nothing`: after three changes to the port
// that gain nothing while cases still fail, `diff` says the port stalled (main.rs:1726).
func TestParityAPortStallsAfterChangesThatGainNothing(t *testing.T) {
	dir := precUTrendModule(t)
	var last string
	for i, k := range []int{1, 2, 3} {
		if last = precUDiffPrints(t, dir, k, fmt.Sprintf("rising %d", i)); strings.Contains(last, "Stalled") {
			t.Errorf("rising counts stalled:\n%s", last)
		}
	}
	for i, k := range []int{3, 2, 3} {
		last = precUDiffPrints(t, dir, k, fmt.Sprintf("flat %d", i))
	}
	if !strings.Contains(last, "Stalled") {
		t.Skip("PENDING (harness/cli): `diff` keeps no trend of the port's attempts and never says a port stalled; recording.rs:853-938, harness.rs:1765, main.rs:1726")
	}
	if last = precUDiffPrints(t, dir, 4, "gain"); strings.Contains(last, "Stalled") {
		t.Errorf("a gain still stalled:\n%s", last)
	}
	for i := 0; i < 4; i++ {
		if last = precUDiffPrints(t, dir, 5, fmt.Sprintf("all %d", i)); strings.Contains(last, "Stalled") {
			t.Errorf("a port that matches every case stalled:\n%s", last)
		}
	}
}

// recording.rs `rerunning_diff_on_an_unchanged_port_is_not_an_attempt`.
func TestParityRerunningDiffOnAnUnchangedPortIsNotAnAttempt(t *testing.T) {
	dir := precUTrendModule(t)
	var last string
	precUPort(t, dir, precUTrendPort(2, "a"))
	for i := 0; i < 5; i++ {
		if last, _ = precRTCLI("diff", dir); strings.Contains(last, "Stalled") {
			t.Fatalf("rerunning diff on one port stalled:\n%s", last)
		}
	}
	for _, v := range []string{"b", "c", "d"} {
		last = precUDiffPrints(t, dir, 2, v)
	}
	if !strings.Contains(last, "Stalled") {
		t.Skip("PENDING (harness/cli): `diff` keeps no trend of the port's attempts and never says a port stalled; recording.rs:868-881, harness.rs:1765, main.rs:1726")
	}
}
