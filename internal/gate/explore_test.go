package gate

import (
	"context"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// exploringHarness is a fake harness that also explores classes again (as internal/harness's
// ExploredInputs does): it answers two scenarios of a class, and records the seed and bounds it
// was asked with.
type exploringHarness struct {
	*fakeHarness
	seed   uint64
	bounds explore.Bounds
}

func (h *exploringHarness) ExploredInputs(ctx context.Context, moduleDir string, seed uint64, b explore.Bounds, nodeArgs []string) ([]core.Case, error) {
	h.seed, h.bounds = seed, b
	call := jsonv.ObjectValue(jsonv.Member{Key: "args", Value: jsonv.ArrayValue(jsonv.StringValue("a"))}, jsonv.Member{Key: "method", Value: jsonv.StringValue("get")})
	return []core.Case{
		{Class: "Lru", Ctor: []jsonv.Value{jsonv.IntValue(2)}, Calls: []jsonv.Value{call}},
		{Class: "Lru", Ctor: []jsonv.Value{jsonv.IntValue(1)}, Calls: []jsonv.Value{call, call}},
	}, nil
}

// gate's held-out check puts the runs a harness explores again with values from the seed after the
// fresh inputs, counts them apart, and fails on one that differs.
func TestHeldOutAddsTheClassesExploredAgainWithValuesFromTheSeed(t *testing.T) {
	_, mod := newPort(t)
	h := &exploringHarness{fakeHarness: &fakeHarness{}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	c := checkOf(t, out, "held-out")
	if c.Status != Pass || !strings.Contains(c.Detail, " fresh, 2 explored and ") {
		t.Fatalf("held-out: %+v", c)
	}
	if h.seed != splitmix(7)|0x100 || h.bounds != explore.DefaultBounds() {
		t.Fatalf("explored with seed %d, bounds %+v", h.seed, h.bounds)
	}
	scenarios := 0
	for _, in := range h.replayed {
		if in.IsScenario() {
			scenarios++
		}
	}
	if scenarios != 2 {
		t.Fatalf("%d scenarios replayed", scenarios)
	}

	h.replay = func(inputs []core.Case) (*core.DiffReport, error) {
		at := -1
		for i, in := range inputs {
			if in.IsScenario() && at < 0 {
				at = i
			}
		}
		return &core.DiffReport{Total: len(inputs), Matched: len(inputs) - 1, Mismatches: []core.Mismatch{
			{Index: at, Fn: "Lru", Where: "call 1", Detail: "expected 1, got null"},
		}}, nil
	}
	out = runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, "held-out", "1 of 2 explored", `Lru[[2],[{"args":["a"],"method":"get"}]]: expected 1, got null`)
}
