package shrink

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// longerThan is a port that is wrong on texts longer than n, as a replay reports it.
func longerThan(n int, asked *int) func(context.Context, []core.Case) (*core.DiffReport, error) {
	return func(_ context.Context, cases []core.Case) (*core.DiffReport, error) {
		*asked += len(cases)
		rep := &core.DiffReport{Total: len(cases)}
		for i, c := range cases {
			if text := c.Args[0].Str(); len(text) > n {
				rep.Mismatches = append(rep.Mismatches, core.Mismatch{Index: i, Fn: c.Fn, Where: "return", Path: "$", Kind: "value", Case: "x", Detail: "wrong on " + text})
			}
		}
		return rep, nil
	}
}

func TestAFailingCaseIsReplayedSmallerUntilItNoLongerFails(t *testing.T) {
	m := unit(core.LangTS, function("f", "s", "string"))
	failing := core.Case{Fn: "f", Args: call(t, "f", `["The quick brown fox jumps"]`).Args}
	asked := 0
	replay := longerThan(5, &asked)
	first := core.Mismatch{Fn: "f", Where: "return", Path: "$", Kind: "value", Case: "x"}
	s := Failing(context.Background(), m, t.TempDir(), failing, first, replay)
	if s == nil || len(s.Case.Args[0].Str()) != 6 || s.Detail != "wrong on "+s.Case.Args[0].Str() || s.Case.Fn != "f" {
		t.Fatalf("%+v", s)
	}
	if !strings.HasPrefix(s.Text(), "made smaller from ") || !strings.Contains(s.Text(), "not the smallest possible") {
		t.Error(s.Text())
	}
	// Another kind of difference is another bug.
	other := first
	other.Kind = "type"
	if s := Failing(context.Background(), m, t.TempDir(), failing, other, replay); s != nil {
		t.Errorf("%+v", s)
	}
	// What any input shows is not searched for, and an error gives none.
	asked = 0
	for _, no := range []core.Mismatch{{Fn: "f", Where: "return", Path: "$", Kind: "value"}, {Fn: "f", Where: "return", Kind: "no response", Case: "x"}} {
		if s := Failing(context.Background(), m, t.TempDir(), failing, no, replay); s != nil || asked != 0 {
			t.Errorf("%+v after %d inputs", s, asked)
		}
	}
	broken := func(context.Context, []core.Case) (*core.DiffReport, error) { return nil, errors.New("node is gone") }
	if s := Failing(context.Background(), m, t.TempDir(), failing, first, broken); s != nil {
		t.Errorf("%+v", s)
	}
}
