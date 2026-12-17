package harness

import (
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func j(t *testing.T, s string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The rules of rust-anything's drivers for when a thrown error agrees with the recorded one.
func TestErrorsAgree(t *testing.T) {
	byClass, withMessages := mismatch.Options{}, mismatch.Options{Messages: true}
	for _, c := range []struct {
		lang  core.Lang
		e, a  string
		o     mismatch.Options
		agree bool
		why   string
	}{
		{core.LangPython, `{"error":"ValueError: x"}`, `{"error":"ValueError: y"}`, byClass, true, "same class"},
		{core.LangPython, `{"error":"ValueError: x"}`, `{"error":"TypeError: whatever"}`, byClass, false, "other class"},
		{core.LangPython, `{"error":"ValueError: x"}`, `{"error":"TypeError: argument 's': bad"}`, byClass, true, "the bindings refusing an argument"},
		{core.LangPython, `{"error":"ValueError: x"}`, `{"error":"ValueError: y"}`, withMessages, false, "other message with --messages"},
		{core.LangPython, `{"error":"ValueError: x"}`, `{"error":"ValueError: x"}`, withMessages, true, "same message with --messages"},
		{core.LangPython, `{"error":"ValueError: x"}`, `{"error":"TypeError: argument 's': bad"}`, withMessages, true, "argument refusal with --messages"},
		{core.LangPython, `{"error":"ValueError: x"}`, `{"error":"GoPanic: go-anything: not ported: f"}`, byClass, false, "a panic"},
		{core.LangTS, `{"error":"x","error_type":"RangeError"}`, `{"error":"x","error_type":"RangeError"}`, byClass, true, "same built-in"},
		{core.LangTS, `{"error":"x","error_type":"RangeError"}`, `{"error":"x","error_type":"Error"}`, byClass, false, "a built-in must be itself"},
		{core.LangTS, `{"error":"x","error_type":"EmptyError"}`, `{"error":"x","error_type":"Error"}`, byClass, true, "the original's own class as a plain Error"},
		{core.LangTS, `{"error":"x","error_type":"EmptyError"}`, `{"error":"x","error_type":"TypeError"}`, byClass, false, "another class"},
		{core.LangTS, `{"error":"x"}`, `{"error":"y","error_type":"TypeError"}`, byClass, true, "an untyped recording"},
		{core.LangTS, `{"error":"x","error_type":"Error"}`, `{"error":"y","error_type":"Error"}`, withMessages, false, "other message with --messages"},
		{core.LangTS, `{"error":"x","error_type":"Error"}`, `{"error":"x","error_type":"GoPanic"}`, byClass, false, "a panic"},
	} {
		if got := errorsAgree(c.lang, j(t, c.e), j(t, c.a), c.o); got != c.agree {
			t.Errorf("%s %s: errorsAgree = %v", c.lang, c.why, got)
		}
	}
}

func TestALegacyCaseIsComparedByItsResultOnly(t *testing.T) {
	ok := j(t, "1")
	legacy := core.Case{Fn: "f", Args: []jsonv.Value{}, OK: &ok}
	posted := legacy
	posted.Post = true
	result := outcome{Result: j(t, `{"ok":1,"stdout":"printed\n","args_after":[[2]]}`)}
	out := compare(&core.Manifest{Language: core.LangPython}, []core.Case{legacy, posted}, []outcome{result, result}, mismatch.Options{}, nil)
	if out.Passed != 1 || out.Legacy != 1 || out.Failed != 1 || out.Mismatches[0].At.Channel != "arguments after the call" || len(out.Notes) != 1 {
		t.Fatalf("%+v", out)
	}
}

func TestKnownDiffsExplainOnlyTheirOwnCase(t *testing.T) {
	ok := j(t, "1")
	c := core.Case{Fn: "f", Args: []jsonv.Value{j(t, "5")}, OK: &ok, Post: true}
	got := outcome{Result: j(t, `{"ok":2}`)}
	entry := j(t, `{"fn":"f","args":[5],"actual":{"ok":2},"reason":"x"}`)
	other := j(t, `{"fn":"f","args":[5],"actual":{"ok":3},"reason":"x"}`)
	m := &core.Manifest{Language: core.LangPython}
	if out := compare(m, []core.Case{c}, []outcome{got}, mismatch.Options{}, []jsonv.Value{entry}); out.Accepted != 1 || out.Failed != 0 {
		t.Fatalf("%+v", out)
	}
	out := compare(m, []core.Case{c}, []outcome{got}, mismatch.Options{}, []jsonv.Value{other})
	if out.Accepted != 0 || out.Failed != 1 || len(out.StaleKnown) != 1 {
		t.Fatalf("another wrong result passed: %+v", out)
	}
	r := out.Report()
	if r.OK() || len(r.StaleKnown) != 1 || r.Mismatches[0].ID == "" {
		t.Fatalf("%+v", r)
	}
}

func TestTheHarnessIsInstalled(t *testing.T) {
	if _, err := core.TheHarness(); err != nil {
		t.Fatal(err)
	}
}

// Upstream 5.3.0 (#1773 family): a missing export fails the diff even when a known-diffs entry lists
// the same input.
func TestGapAMissingExportIsNeverExplainedByAKnownDiff(t *testing.T) {
	ok := j(t, "1")
	c := core.Case{Fn: "f", Args: []jsonv.Value{j(t, "5")}, OK: &ok, Post: true}
	got := outcome{Result: j(t, `{"missing":true}`)}
	entry := j(t, `{"fn":"f","args":[5],"actual":{"missing":true,"why":"f is not ported"},"reason":"x"}`)
	out := compare(&core.Manifest{Language: core.LangPython}, []core.Case{c}, []outcome{got}, mismatch.Options{}, []jsonv.Value{entry})
	if out.Failed != 1 || out.Accepted != 0 {
		t.Fatalf("a missing export was accepted: %+v", out)
	}
}
