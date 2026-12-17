package cases

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

const recordingText = `{"fn":"add","args":[1,2],"ok":3}
{"fn":"add","args":[1,2],"ok":3,"from":{"source":"tests"}}
{"fn":"add","args":[1,"x"],"error":"TypeError: bad operand\nsecond line with a secret"}
{"fn":"add","args":[{"$num":"NaN"},[1,2.5]],"ok":{"$num":"NaN"}}
{"class":"Stack","ctor":[2],"calls":[{"args":["a"],"method":"push"}],"results":[{"ok":true},{"error":"full","error_type":"RangeError"}]}

`

func write(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSummariesCutErrorsAndCountSources(t *testing.T) {
	cs, err := Read(write(t, recordingText))
	if err != nil {
		t.Fatal(err)
	}
	ss := Summaries(cs)
	if len(ss) != 2 || ss[0].Name != "Stack" || ss[1].Name != "add" {
		t.Fatalf("summaries: %+v", ss)
	}
	add := ss[1]
	if add.Cases != 4 || add.Threw != 1 || add.TopErrors[0].Error != "TypeError: bad operand..." {
		t.Fatalf("add: %+v", add)
	}
	if strings.Contains(strings.Join(SummaryLines(ss), "\n"), "secret") {
		t.Fatal("only the first line of an error may be printed")
	}
	if add.Sources["tests"] != 1 || add.Sources["unknown"] != 3 {
		t.Fatalf("sources: %v", add.Sources)
	}
	if ss[0].Threw != 1 || ss[0].TopErrors[0].Error != "RangeError: full" {
		t.Fatalf("class: %+v", ss[0])
	}
}

func TestStatsKindsAndMarkers(t *testing.T) {
	cs, _ := Read(write(t, recordingText))
	st := ComputeStats(cs, Summaries(cs))
	add := st[1]
	if add.Args[0]["integer"] != 3 || add.Args[0]["$num"] != 1 || add.Args[1]["array"] != 1 || add.Items[1]["float"] != 1 {
		t.Fatalf("args: %+v items: %+v", add.Args, add.Items)
	}
	if add.Markers["$num"] != (Placed{Args: 1, Results: 1}) || add.Errors["error"] != 1 {
		t.Fatalf("markers/errors: %+v %+v", add.Markers, add.Errors)
	}
	if st[0].Kind != "class" || st[0].Methods["push"] != 1 {
		t.Fatalf("class: %+v", st[0])
	}
}

func TestWarningWhenMostCasesThrow(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 6; i++ {
		b.WriteString(`{"fn":"f","args":[` + string(rune('0'+i)) + `],"error":"ValueError: no"}` + "\n")
	}
	cs, _ := Read(write(t, b.String()))
	w := Warnings(Summaries(cs))
	if len(w) != 1 || !strings.Contains(w[0], "6 of its 6") {
		t.Fatalf("warnings: %v", w)
	}
}

func TestMissingAndBrokenRecording(t *testing.T) {
	if _, err := Read(t.TempDir()); err == nil || !strings.Contains(err.Error(), "record") {
		t.Fatalf("missing: %v", err)
	}
	if _, err := Read(write(t, "{\"fn\":\"a\"\n")); err == nil {
		t.Fatal("a broken line must be an error")
	}
}

func TestMinimizeDropsOnlyExactDuplicatesAndRehashes(t *testing.T) {
	dir := write(t, recordingText)
	m, err := Minimize(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	// Line 2 repeats line 1 apart from its source; nothing else repeats.
	if len(m.Dropped) != 1 || m.Dropped[0].Line != 2 || m.Dropped[0].SameAs != 1 {
		t.Fatalf("dropped: %+v", m.Dropped)
	}
	before, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	if string(before) != recordingText {
		t.Fatal("without --write nothing may change")
	}
	rf := recording.RecordedFrom{Cases: 5, CasesHash: recording.CasesHash([]byte(recordingText), 5)}
	if err := recording.SaveRecordedFromRaw(dir, &rf); err != nil {
		t.Fatal(err)
	}
	m, err = Minimize(dir, true)
	if err != nil || !m.Written || m.Kept != 4 {
		t.Fatalf("write: %+v %v", m, err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	want := strings.Replace(recordingText, `{"fn":"add","args":[1,2],"ok":3,"from":{"source":"tests"}}`+"\n", "", 1)
	want = strings.Replace(want, "\n\n", "\n", 1)
	if string(after) != want {
		t.Fatalf("kept lines must stay byte for byte:\n%s", after)
	}
	got, _ := recording.ReadRecordedFrom(dir)
	if got.Cases != 4 || got.CasesHash != recording.CasesHash(after, 4) {
		t.Fatalf("recorded-from not refreshed: %+v", got)
	}
	if msg := recording.CasesTampered(dir); msg != "" {
		t.Fatalf("a minimized recording must not read as tampered: %s", msg)
	}
}

func TestMinimizeKeepsDifferentOutcomes(t *testing.T) {
	// Same arguments, different answer (a stateful original): both stay.
	dir := write(t, `{"fn":"n","args":[],"ok":1}`+"\n"+`{"fn":"n","args":[],"ok":2}`+"\n")
	m, err := Minimize(dir, true)
	if err != nil || m.Written || len(m.Dropped) != 0 {
		t.Fatalf("%+v %v", m, err)
	}
}
