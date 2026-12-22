package harness

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

const (
	wide      = `{"$int":"9223372036854775808"}`
	refusedN  = `{"error":"TypeError: argument 'n': integer 9223372036854775808 does not fit int64"}`
	wideEntry = `{"fn":"f","when":"int-beyond-int64","reason":"callers pass small numbers"}`
)

// compareOne compares one call of `f(args)` that returned expected in the original.
func compareOne(t *testing.T, args, expected, actual, entry string) *Outcome {
	t.Helper()
	ok := j(t, expected)
	c := core.Case{Fn: "f", Args: j(t, args).Items(), OK: &ok, Post: true}
	return compare(&core.Manifest{Language: core.LangPython}, []core.Case{c}, []outcome{{Result: j(t, actual)}}, mismatch.Options{}, []jsonv.Value{j(t, entry)})
}

func TestTheWideIntEntryAcceptsARefusalAndNothingElse(t *testing.T) {
	for _, entry := range []string{wideEntry, strings.Replace(wideEntry, "int64", "i64", 1)} {
		for _, c := range []struct {
			why, args, expected, actual string
			accepted                    bool
		}{
			{"the int64 parameter refused it", `[` + wide + `]`, `5`, refusedN, true},
			{"an item of a list was refused", `[[1,` + wide + `]]`, `5`, `{"error":"TypeError: argument 'n': item 1: integer 9223372036854775808 does not fit int64"}`, true},
			{"a bare number from --inputs", `[9223372036854775808]`, `5`, refusedN, true},
			{"a keyword argument", `[1,{"n":` + wide + `}]`, `5`, refusedN, true},
			{"the port says OverflowError", `[` + wide + `]`, `5`, `{"error":"OverflowError: too large"}`, true},
			{"the original's result holds one", `[1]`, wide, `{"ok":-9223372036854775808}`, true},

			{"the port ran and answered wrong", `[` + wide + `]`, `5`, `{"ok":6}`, false},
			{"the port panicked", `[` + wide + `]`, `5`, `{"error":"GoPanic: index out of range"}`, false},
			{"the port panicked where the result is wide", `[1]`, wide, `{"error":"GoPanic: index out of range"}`, false},
			{"the port raised another error", `[` + wide + `]`, `5`, `{"error":"ValueError: no"}`, false},
			{"another argument was refused", `[` + wide + `,"x"]`, `5`, `{"error":"TypeError: argument 'm': expected an integer, got a string"}`, false},
			{"another integer was refused", `[` + wide + `]`, `5`, `{"error":"TypeError: argument 'n': integer 9223372036854775809 does not fit int64"}`, false},
			{"a small argument", `[3]`, `5`, `{"error":"OverflowError: too large"}`, false},
			{"a small argument, a wrong answer", `[3]`, `5`, `{"ok":6}`, false},
		} {
			out := compareOne(t, c.args, c.expected, c.actual, entry)
			if (out.Accepted == 1) != c.accepted || (out.Failed == 0) != c.accepted {
				t.Errorf("%s: accepted %d, failed %d", c.why, out.Accepted, out.Failed)
			}
		}
	}
}

// An entry for f says nothing of g, and a run with no answer is never accepted.
func TestTheWideIntEntryIsForItsOwnFunctionAndForAnAnswer(t *testing.T) {
	if out := compareOne(t, `[`+wide+`]`, `5`, refusedN, strings.Replace(wideEntry, `"f"`, `"g"`, 1)); out.Accepted != 0 || len(out.StaleKnown) != 1 {
		t.Errorf("%+v", out)
	}
	big := j(t, wide)
	c := core.Case{Fn: "f", Args: j(t, `[1]`).Items(), OK: &big, Post: true}
	out := compare(&core.Manifest{Language: core.LangPython}, []core.Case{c}, []outcome{{Left: "timed out"}}, mismatch.Options{}, []jsonv.Value{j(t, wideEntry)})
	if out.Accepted != 0 || out.Failed != 1 {
		t.Errorf("a port that timed out was accepted: %+v", out)
	}
}

// A class scenario is accepted for its first call that differs, not for a wide integer in another.
func TestTheWideIntEntryReadsTheStepThatDiffers(t *testing.T) {
	scenario := func(actual string) *Outcome {
		c := core.Case{Class: "C", Ctor: []jsonv.Value{}, Calls: j(t, `[{"args":[1],"method":"add"},{"args":[`+wide+`],"method":"add"}]`).Items(),
			Results: j(t, `[{"ok":null},{"ok":1},{"ok":7}]`).Items()}
		return compare(&core.Manifest{Language: core.LangPython}, []core.Case{c}, []outcome{{Result: j(t, `{"results":`+actual+`}`)}}, mismatch.Options{},
			[]jsonv.Value{j(t, strings.Replace(wideEntry, `"f"`, `"C"`, 1))})
	}
	if out := scenario(`[{"ok":null},{"ok":1},` + refusedN + `]`); out.Accepted != 1 {
		t.Errorf("the refused call was not accepted: %+v", out)
	}
	if out := scenario(`[{"ok":null},{"ok":2},` + refusedN + `]`); out.Accepted != 0 {
		t.Errorf("a wrong answer before it was accepted: %+v", out)
	}
	if out := scenario(`[{"ok":null},{"ok":1},{"ok":8}]`); out.Accepted != 0 {
		t.Errorf("a wrong answer to it was accepted: %+v", out)
	}
}

func TestTheHintCountsOnlyRefusedIntegersAndNamesTheWayOut(t *testing.T) {
	none := strings.Replace(wideEntry, `"f"`, `"g"`, 1)
	if out := compareOne(t, `[`+wide+`]`, `5`, `{"ok":6}`, none); len(out.refused) != 0 {
		t.Errorf("a wrong answer counted as a refusal: %v", out.refused)
	}
	if out := compareOne(t, `[`+wide+`]`, `5`, refusedN, wideEntry); len(out.refused) != 0 {
		t.Errorf("an accepted refusal still gets the hint: %v", out.refused)
	}
	out := compareOne(t, `[`+wide+`]`, `5`, refusedN, none)
	hint := wideIntNote(core.LangPython, "go/m-go", out.refused)
	for _, want := range []string{"1 case differs", "`f`", "*big.Int", "go-anything refresh go/m-go", `{"fn": "f", "when": "int-beyond-int64", "reason": `, core.KnownDiffsFile} {
		if !strings.Contains(hint, want) {
			t.Errorf("the hint lacks %q: %s", want, hint)
		}
	}
	if hint := wideIntNote(core.LangRuby, "go/m-go", out.refused); strings.Contains(hint, "big.Int") {
		t.Errorf("*big.Int crosses for Python only: %s", hint)
	}
	if wideIntNote(core.LangPython, "go/m-go", nil) != "" {
		t.Error("a hint without a refusal")
	}
}
