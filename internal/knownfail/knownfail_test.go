package knownfail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseReadsEntriesAndRefusesTheRest(t *testing.T) {
	es, err := Parse("\xef\xbb\xbf# c\n\ngrade 00000000000000AA  # grade(1)\n  other 00000000000000bb\n")
	if err != nil || len(es) != 2 || es[0].ID() != "grade 00000000000000aa" || es[1].Line != 4 {
		t.Fatalf("%+v %v", es, err)
	}
	for text, want := range map[string]string{
		"grade":                                  "line 1",
		"grade 123":                              "not a case hash",
		"grade zzzzzzzzzzzzzzzz":                 "not a case hash",
		"a 00000000000000aa b":                   "line 1",
		"a 00000000000000aa\na 00000000000000AA": "line 2: `a 00000000000000AA` is listed on line 1",
	} {
		if _, err := Parse(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}

func TestAnIncompleteRunNeverShowsAnEntryAsFixed(t *testing.T) {
	es, _ := Parse("a 00000000000000aa\nb 00000000000000bb\n")
	items := []Item{{Fn: "a", Case: "00000000000000aa"}, {Fn: "a", Case: ""}}
	if r := Classify(es, items, true); r.KnownFailing != 1 || len(r.Fixed) != 1 || r.Fixed[0].Line != 2 {
		t.Errorf("%+v", r)
	}
	if r := Classify(es, items, false); len(r.Fixed) != 0 {
		t.Errorf("fixed from an incomplete run: %+v", r)
	}
}

func TestWritePruneAndHistory(t *testing.T) {
	dir := t.TempDir()
	n, err := Write(dir, []Item{{Fn: "a", Case: "00000000000000aa", Preview: "a(1)\n2"}, {Fn: "a", Case: "00000000000000aa"}, {Fn: "b", Case: "00000000000000bb"}, {Fn: "m"}})
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	text, _ := os.ReadFile(filepath.Join(dir, File))
	if !strings.Contains(string(text), "a 00000000000000aa  # a(1) 2") {
		t.Errorf("%s", text)
	}
	es, _ := Read(dir)
	if _, err := Prune(dir, []Fixed{{Line: es[0].Line, Entry: "a 00000000000000aa  # stale text"}}); err == nil {
		t.Error("pruned a line that changed")
	}
	if k, err := Prune(dir, []Fixed{{Line: es[0].Line, Entry: es[0].Written}}); err != nil || k != 1 {
		t.Fatalf("%d %v", k, err)
	}
	after, _ := Read(dir)
	if len(after) != 1 || after[0].Fn != "b" {
		t.Errorf("%+v", after)
	}
	if k, _ := Prune(dir, []Fixed{{Line: after[0].Line, Entry: after[0].Written}}); k != 1 {
		t.Fatal(k)
	}
	if _, err := os.Stat(filepath.Join(dir, File)); err == nil {
		t.Error("an empty list is left behind")
	}
	for i := 0; i < HistoryRuns+3; i++ {
		if err := Append(dir, Run{At: "t", Total: i}); err != nil {
			t.Fatal(err)
		}
	}
	runs, _ := ReadHistory(dir)
	if len(runs) != HistoryRuns || runs[len(runs)-1].Total != HistoryRuns+2 {
		t.Errorf("%d runs, last %+v", len(runs), runs[len(runs)-1])
	}
}
