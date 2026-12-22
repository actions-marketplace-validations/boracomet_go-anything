package gate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

const counterClass = `

class Counter:
    def __init__(self, label: str) -> None:
        self._label = label
        self._n = 0

    def describe(self, by: float) -> str:
        self._n += by
        return self._label + "=" + str(self._n)
`

const counterManifest = `"classes": [{"name": "Counter", "file": "textkit.py", "line": 20,
    "constructor": [{"name": "label", "ts_type": "string", "optional": false, "rest": false}],
    "methods": [{"name": "describe", "file": "textkit.py", "line": 25,
      "params": [{"name": "by", "ts_type": "number", "optional": false, "rest": false}], "returns": "string"}]}]`

const counterScenario = `{"class":"Counter","ctor":["constructed with"],"calls":[{"args":[12345.5],"method":"describe"},{"args":["not a number"],"method":"describe"}],"results":[{"ok":true},{"ok":"constructed with=12345.5"},{"error":"TypeError: unsupported operand"}]}` + "\n"

// newPortWithClass is the fixture with a bridged class in its manifest and its original, and
// scenario ("" for none) after the functions' recorded cases.
func newPortWithClass(t *testing.T, scenario string) string {
	t.Helper()
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(repo, "textkit.py"), readFile(t, filepath.Join(repo, "textkit.py"))+counterClass)
	replace(t, mod, core.ManifestFile, `"classes": null`, counterManifest)
	cases := filepath.Join(mod, core.CasesFile)
	writeFile(t, cases, readFile(t, cases)+scenario)
	rerecord(t, mod)
	return mod
}

// `gate` said "no recorded case for Counter" for every bridged class, whatever `record` wrote.
func TestGateFindsTheRecordedScenariosOfAClass(t *testing.T) {
	out := runGate(t, newPortWithClass(t, counterScenario), gateOpts(), withHarness(&fakeHarness{}))
	wantPassed(t, out, "recording")
	wantPassed(t, out, "coverage")

	out = runGate(t, newPortWithClass(t, ""), gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "no recorded case for Counter:")
	wantRefused(t, out, "coverage", "1 of the unit's exports have no recorded case: Counter")
}

func TestThePreflightOfEnableFindsTheRecordedScenariosOfAClass(t *testing.T) {
	problems := func(mod string) string {
		t.Helper()
		pre, err := EnablePreflight(mod, true, Deps{})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(pre.Problems, "\n")
	}
	if got := problems(newPortWithClass(t, counterScenario)); got != "" {
		t.Errorf("a class with a recorded scenario has problems:\n%s", got)
	}
	if got := problems(newPortWithClass(t, "")); !strings.Contains(got, "no recorded case for Counter:") {
		t.Errorf("a class without a scenario is not a problem:\n%s", got)
	}
}

// What a scenario constructs with, passes and gets back are recorded values, as a function's
// arguments and result are; the names of its methods and its error texts are not.
func TestTheValuesOfAScenarioAreRecordedValues(t *testing.T) {
	c, err := core.ParseCase([]byte(strings.ReplaceAll(counterScenario, "describe", "describeIt")))
	if err != nil {
		t.Fatal(err)
	}
	rec := loadRecorded([]core.Case{c})
	for _, s := range []string{"constructed with", "not a number", "constructed with=12345.5"} {
		if !rec.strings[s] {
			t.Errorf("%q is not a recorded value", s)
		}
	}
	if !rec.numbers[bits(12345.5)] {
		t.Error("12345.5 is not a recorded value")
	}
	if len(rec.strings) != 3 {
		t.Errorf("recorded strings: %v", rec.strings)
	}
}
