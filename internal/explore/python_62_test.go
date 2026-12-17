package explore

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
)

func TestParity62ExplorePythonFormatAndFloatToleranceKeyOrder(t *testing.T) {
	one, _ := jsonv.Parse([]byte(`{"ok":{"a":1,"b":2}}`))
	other, _ := jsonv.Parse([]byte(`{"ok":{"b":2,"a":1}}`))
	// FloatTolerance alone must not ignore object key order.
	cmp := Compare{FloatTolerance: 1e-6}
	if cmp.answer(one).String() == cmp.answer(other).String() {
		t.Fatal("FloatTolerance should preserve object key order when IgnoreKeyOrder is false")
	}

	// Python class path formatting uses Python syntax (no `new`, True/False/None).
	undef, _ := jsonv.Parse([]byte(`{"$undefined":true}`))
	g := &Graph{
		Class:   "Toggle",
		Compare: Compare{Python: true},
		Domain: Domain{
			Ctors: [][]jsonv.Value{{jsonv.BoolValue(false)}},
			Calls: []Call{{Method: "name", Args: []jsonv.Value{jsonv.NullValue(), undef}}},
		},
		States:    []State{{ID: 0, Ctor: 0, Path: []int{0}}},
		Bounds:    Bounds{States: 3, Depth: 4},
		StoppedBy: []Bound{BoundStates, BoundDepth},
	}
	if got := g.PathText(g.States[0]); got != "Toggle(False).name(None, None)" {
		t.Fatalf("Python PathText: got %q", got)
	}
	if line := ExploreSummaryLine(g.Summary()); !strings.Contains(line, "`--states`") || !strings.Contains(line, "`--depth`") {
		t.Fatalf("ExploreSummaryLine should name --states and --depth: %q", line)
	}
}
