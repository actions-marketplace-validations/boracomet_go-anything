package explore

import (
	"fmt"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// The unit tests run the search on simulated classes (rust-anything's `explore.rs` tests): no
// node, no python. lru is the LRU cache of the end-to-end tests, in Go.

var lruClass = core.Class{Name: "Lru",
	Constructor: []core.Param{{Name: "capacity", TSType: "number"}},
	Methods: []core.Export{
		{Name: "get", Params: []core.Param{{Name: "key", TSType: "string"}}},
		{Name: "set", Params: []core.Param{{Name: "key", TSType: "string"}, {Name: "value", TSType: "number"}}},
		{Name: "size"},
	}}

type entry struct {
	key   string
	value jsonv.Value
}

func ok(v jsonv.Value) jsonv.Value { return jsonv.ObjectValue(jsonv.Member{Key: "ok", Value: v}) }

// lru answers a scenario as the TS class would; stale makes get keep the old order; hidden adds a
// counter no call shows.
func lru(stale, hidden bool) Runner {
	return func(inputs []recording.Input) ([]*Line, error) {
		out := make([]*Line, len(inputs))
		for i, in := range inputs {
			capacity, _ := in.Ctor[0].Float()
			if capacity < 0 {
				out[i] = &Line{Results: []jsonv.Value{jsonv.ObjectValue(
					jsonv.Member{Key: "error", Value: jsonv.StringValue("capacity")},
					jsonv.Member{Key: "error_type", Value: jsonv.StringValue("RangeError")})}}
				continue
			}
			var items []entry
			hits := int64(0)
			line := &Line{Results: []jsonv.Value{ok(jsonv.BoolValue(true))}}
			snap := func() {
				var pairs []jsonv.Value
				for _, e := range items {
					pairs = append(pairs, jsonv.ArrayValue(jsonv.StringValue(e.key), e.value))
				}
				members := []jsonv.Member{{Key: "items", Value: jsonv.ArrayValue(pairs...)}, {Key: "capacity", Value: in.Ctor[0]}}
				if hidden {
					members = append(members, jsonv.Member{Key: "hits", Value: jsonv.IntValue(hits)})
				}
				v := jsonv.ObjectValue(members...)
				line.State = &v
			}
			find := func(k string) int {
				for j, e := range items {
					if e.key == k {
						return j
					}
				}
				return -1
			}
			for c, call := range in.Calls {
				if in.Snapshot != nil && *in.Snapshot == c {
					snap()
				}
				method, _ := call.Get("method")
				args, _ := call.Get("args")
				switch method.Str() {
				case "get":
					j := find(args.Items()[0].Str())
					if j < 0 {
						line.Results = append(line.Results, ok(jsonv.ObjectValue(jsonv.Member{Key: "$undefined", Value: jsonv.BoolValue(true)})))
						continue
					}
					hits++
					e := items[j]
					if !stale {
						items = append(append(items[:j:j], items[j+1:]...), e)
					}
					line.Results = append(line.Results, ok(e.value))
				case "set":
					k := args.Items()[0].Str()
					if j := find(k); j >= 0 {
						items = append(items[:j:j], items[j+1:]...)
					}
					items = append(items, entry{k, args.Items()[1]})
					if float64(len(items)) > capacity {
						items = items[1:]
					}
					line.Results = append(line.Results, ok(jsonv.NullValue()))
				case "size":
					line.Results = append(line.Results, ok(jsonv.IntValue(int64(len(items)))))
				}
			}
			if in.Snapshot != nil && *in.Snapshot == len(in.Calls) {
				snap()
			}
			out[i] = line
		}
		return out, nil
	}
}

func explored(t *testing.T, d Domain, b Bounds, run Runner) *Graph {
	t.Helper()
	g, err := Explore("Lru", d, b, run)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestTheLruHas37StatesAnd370CheckedTransitions(t *testing.T) {
	d := BuildDomain(lruClass, nil, nil, nil, DefaultValues())
	if len(d.Ctors) != 3 || len(d.Calls) != 10 {
		t.Fatalf("%+v", d)
	}
	g := explored(t, d, DefaultBounds(), lru(false, false))
	s := g.Summary()
	if s.States != 37 || s.Transitions != 370 || s.Checked != 370 || s.Scenarios != 1143 || s.Deepest != 2 || len(s.StoppedBy) != 0 || s.Alike != 0 {
		t.Fatalf("%+v", s)
	}
	// Every scenario starts from a constructor, and none is the start of another.
	scenarios := g.Scenarios()
	seen := map[string]bool{}
	for _, in := range scenarios {
		if in.Snapshot != nil {
			t.Fatal("a recorded scenario asks for a snapshot")
		}
		seen[scenarioKey(in.Class, in.Ctor, in.Calls)] = true
	}
	for _, in := range scenarios {
		for n := range len(in.Calls) {
			if seen[scenarioKey(in.Class, in.Ctor, in.Calls[:n])] {
				t.Fatalf("a prefix was kept: %v", in.Calls[:n])
			}
		}
	}
	// The stale cache answers every scenario's first call after a transition as the right one
	// does, and some scenario tells them apart.
	right, _ := lru(false, false)(scenarios)
	wrong, _ := lru(true, false)(scenarios)
	differ := 0
	for i := range scenarios {
		if jsonv.ArrayValue(right[i].Results...).String() != jsonv.ArrayValue(wrong[i].Results...).String() {
			differ++
		}
	}
	if differ == 0 {
		t.Fatal("no scenario tells the stale cache apart")
	}
}

func TestBoundsAreNamedWhenTheyStopTheSearch(t *testing.T) {
	d := BuildDomain(lruClass, nil, nil, nil, DefaultValues())
	g := explored(t, d, Bounds{States: 5, Depth: 8}, lru(false, false))
	if s := g.Summary(); s.States != 5 || len(s.StoppedBy) != 1 || s.StoppedBy[0] != BoundStates {
		t.Fatalf("%+v", s)
	}
	if !strings.Contains(SummaryLine(g.Summary()), "; stopped at 5 states (`--explore-states`): more states exist") {
		t.Fatal(SummaryLine(g.Summary()))
	}
	unknown := 0
	for _, tr := range g.Transitions {
		if tr.To == nil {
			unknown++
		}
	}
	if unknown == 0 {
		t.Fatal("transitions past the state bound lead nowhere")
	}
	g = explored(t, d, Bounds{States: 100, Depth: 1}, lru(false, false))
	if s := g.Summary(); s.Deepest != 1 || len(s.StoppedBy) != 1 || s.StoppedBy[0] != BoundDepth {
		t.Fatalf("%+v", s)
	}
	g = explored(t, d, Bounds{States: 0, Depth: 8}, lru(false, false))
	if len(g.States) != 0 || len(g.Scenarios()) != 0 {
		t.Fatalf("explored with 0 states: %+v", g.Summary())
	}
}

func TestAConstructorThatThrowsIsOneStateAndRecorded(t *testing.T) {
	d := BuildDomain(lruClass, nil, nil, nil, DefaultValues())
	d.Ctors = append([][]jsonv.Value{{jsonv.IntValue(-1)}}, d.Ctors...)
	g := explored(t, d, DefaultBounds(), lru(false, false))
	if g.States[0].Failed == nil || len(g.States) != 38 {
		t.Fatalf("%d states, first %+v", len(g.States), g.States[0])
	}
	found := false
	for _, in := range g.Scenarios() {
		found = found || (len(in.Calls) == 0 && in.Ctor[0].String() == "-1")
	}
	if !found {
		t.Fatal("the throwing constructor is not recorded")
	}
	if !strings.Contains(g.Report(), "S0    new Lru(-1)  -> throws {\"error\":\"capacity\",\"error_type\":\"RangeError\"}") {
		t.Fatal(g.Report())
	}
}

func TestCallsThatCouldNotBeRecordedAreCounted(t *testing.T) {
	d := BuildDomain(lruClass, nil, nil, nil, DefaultValues())
	base := lru(false, false)
	run := func(inputs []recording.Input) ([]*Line, error) {
		out, err := base(inputs)
		for i, in := range inputs {
			if n := len(in.Calls); n > 0 {
				if m, _ := in.Calls[n-1].Get("method"); m.Str() == "size" {
					out[i] = nil
				}
			}
		}
		return out, err
	}
	g := explored(t, d, DefaultBounds(), run)
	s := g.Summary()
	if s.Unrecorded == 0 || !strings.Contains(SummaryLine(s), "transitions could not be recorded") {
		t.Fatalf("%+v", s)
	}
}

func TestStatesNoCallTellsApartAreCountedAndIgnoreMergesThem(t *testing.T) {
	d := BuildDomain(lruClass, nil, nil, nil, DefaultValues())
	g := explored(t, d, DefaultBounds(), lru(false, true))
	g.Compare = Compare{}
	if g.Alike() == 0 || !strings.Contains(g.Report(), "list such fields under \"ignore\" in explore.json") {
		t.Fatalf("%d alike\n%s", g.Alike(), g.Report())
	}
	d.Ignore = []string{"hits"}
	g = explored(t, d, DefaultBounds(), lru(false, true))
	if g.Alike() != 0 || len(g.States) != 37 {
		t.Fatalf("with hits ignored: %d alike, %d states", g.Alike(), len(g.States))
	}
}

func TestTheDotGraphHasOneEdgePerPairOfStates(t *testing.T) {
	d := BuildDomain(lruClass, nil, nil, nil, DefaultValues())
	g := explored(t, d, DefaultBounds(), lru(false, false))
	dot := g.Dot()
	if !strings.HasPrefix(dot, "digraph \"Lru\" {\n  S0 [label=\"S0\\nnew Lru(0.0)\\n{\\\"items\\\":[],\\\"capacity\\\":0.0}\",style=filled];\n") || !strings.HasSuffix(dot, "}\n") {
		t.Fatal(dot)
	}
	edges := map[string]int{}
	for _, line := range strings.Split(dot, "\n") {
		if from, rest, ok := strings.Cut(strings.TrimSpace(line), " -> "); ok {
			to, _, _ := strings.Cut(rest, " ")
			edges[from+">"+to]++
		}
	}
	for pair, n := range edges {
		if n != 1 {
			t.Fatalf("%s has %d edges", pair, n)
		}
	}
	// S0 (capacity 0) stays S0 under every call: one edge with all ten labels.
	if !strings.Contains(dot, "  S0 -> S0 [label=\"get(\\\"a\\\")\\nget(\\\"b\\\")\\nget(\\\"c\\\")\\nset(\\\"a\\\", 0.0)") {
		t.Fatal(dot)
	}
}

func TestAnswersAreComparedAsDiffComparesThem(t *testing.T) {
	err := func(msg, typ string) jsonv.Value {
		m := []jsonv.Member{{Key: "error", Value: jsonv.StringValue(msg)}}
		if typ != "" {
			m = append(m, jsonv.Member{Key: "error_type", Value: jsonv.StringValue(typ)})
		}
		return jsonv.ObjectValue(m...)
	}
	ts := Compare{}
	if ts.answer(err("a", "RangeError")).String() == ts.answer(err("a", "TypeError")).String() {
		t.Fatal("two built-in classes are one")
	}
	if ts.answer(err("a", "CacheError")).String() != ts.answer(err("b", "Error")).String() {
		t.Fatal("a class of the original's own is a plain Error to diff")
	}
	if (Compare{Messages: true}).answer(err("a", "Error")).String() == (Compare{Messages: true}).answer(err("b", "Error")).String() {
		t.Fatal("--messages compares the text")
	}
	py := Compare{Python: true}
	if py.answer(err("KeyError: 'a'", "")).String() != py.answer(err("KeyError: 'b'", "")).String() {
		t.Fatal("python errors by class")
	}
	one, _ := jsonv.Parse([]byte(`{"ok":{"b":1,"a":2.0}}`))
	other, _ := jsonv.Parse([]byte(`{"ok":{"a":2,"b":1}}`))
	if ts.answer(one).String() == ts.answer(other).String() {
		t.Fatal("key order is compared by default")
	}
	if (Compare{IgnoreKeyOrder: true}).answer(one).String() != (Compare{IgnoreKeyOrder: true}).answer(other).String() {
		t.Fatal("ignored key order")
	}
}

func TestFreshValuesComeFromTheSeed(t *testing.T) {
	a, b := FreshValues(7), FreshValues(7)
	if fmt.Sprint(a) != fmt.Sprint(b) || len(a.Strings) != 3 || len(a.Ints) != 3 || len(a.Floats) != 3 {
		t.Fatalf("%+v %+v", a, b)
	}
	differ := false
	for seed := uint64(1); seed < 20 && !differ; seed++ {
		differ = fmt.Sprint(FreshValues(seed)) != fmt.Sprint(a)
	}
	if !differ {
		t.Fatal("every seed draws the same values")
	}
}

func TestSmallValuesOfShapes(t *testing.T) {
	for _, c := range []struct{ ts, want string }{
		{"string", `["a","b","c"]`},
		{"number", `[0.0,1.0,2.0]`},
		{"int", `[0,1,2]`},
		{"boolean", `[false,true]`},
		{"'x' | 'y' | 'z' | 'w' | 'v'", `["x","y","z","w"]`},
		{"string[]", `[[],["a"]]`},
		{"[string, number]", `[["a",0.0],["b",1.0]]`},
		{"{ a: string; b?: boolean }", `[{"a":"a"},{"a":"b","b":true}]`},
		{"string | null", `["a","b","c",null]`},
	} {
		got := jsonv.ArrayValue(small(recording.ParseShape(c.ts), nil, 0, DefaultValues())...).String()
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.ts, got, c.want)
		}
	}
	// An optional parameter is also left out; a trailing one is dropped, not passed as undefined.
	lists := tuples([]core.Param{{Name: "a", TSType: "boolean"}, {Name: "b", TSType: "boolean", Optional: true}}, nil, 6, DefaultValues())
	if got := fmt.Sprint(lists); !strings.Contains(got, "[false]") || len(lists) != 6 {
		t.Fatalf("%v", lists)
	}
}
