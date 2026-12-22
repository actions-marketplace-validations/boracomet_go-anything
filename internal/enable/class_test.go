package enable_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
	"github.com/boracomet/go-anything/internal/harness"
)

const (
	counterPy = "class Counter:\n    def __init__(self) -> None:\n        self._n = 0\n\n    def bump(self, by: int) -> int:\n        self._n += by\n        return self._n\n"
	counterTS = "export class Counter {\n  #n = 0\n  bump(by: number): number {\n    this.#n += by\n    return this.#n\n  }\n}\n"

	counterKept = "Counter: a class, kept in the original (enable switches functions only)"
)

// A unit with only classes ended in "nothing to switch on in counter-go: " and nothing after it.
func TestAUnitWithOnlyClassesSaysWhatStaysInTheOriginal(t *testing.T) {
	for file, source := range map[string]string{"counter.py": counterPy, "counter.ts": counterTS} {
		_, dir, m := penUnit(t, map[string]string{file: source}, file)
		if len(m.Classes) != 1 || len(m.Exports) != 0 {
			t.Fatalf("%s: %+v", file, m)
		}
		if _, err := enable.Enable(dir, enable.Options{}); err == nil || err.Error() != "nothing to switch on in counter-go: "+counterKept {
			t.Errorf("%s: %v", file, err)
		}
		if _, _, err := enable.SelectMatching(m, &harness.Outcome{}, enable.Counts{}, nil); err == nil || !strings.HasSuffix(err.Error(), "("+counterKept+")") {
			t.Errorf("%s: --partial: %v", file, err)
		}
	}
}

func TestEnableListsTheClassItLeavesInTheOriginal(t *testing.T) {
	enabletest.Need(t, "python3")
	_, dir, m := penUnit(t, map[string]string{"counter.py": counterPy + "\n\ndef twice(n: int) -> int:\n    return n * 2\n"}, "counter.py")
	penStandInPython(t, dir, m, "twice")
	on, err := enable.Enable(dir, enable.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(on.Functions, []string{"twice"}) || !slices.Equal(on.Skipped, []string{counterKept}) {
		t.Errorf("%+v", on)
	}
	penDisable(t, dir)
}
