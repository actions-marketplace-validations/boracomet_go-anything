// Package equiv compares two ports of one unit with each other, without the original: the port of
// a module with a reference port, for example the plain one a faster one replaces
// (rust-anything's src/equiv.rs). `mutate --hunt` compares each surviving change with the port
// through it.
package equiv

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/shrink"
)

// shrinkTime is how long one mismatch is made smaller at most.
const shrinkTime = 10 * time.Second

// Side is one of the two ports.
type Side struct {
	M *core.Manifest
	// Ask runs inputs through the port, one answer each. Every call starts the port afresh.
	Ask func(ctx context.Context, inputs []recording.Input) ([]harness.Answer, error)
}

// SideOf is the built port module in dir.
func SideOf(dir string, m *core.Manifest, nodeArgs []string) Side {
	return Side{M: m, Ask: func(ctx context.Context, inputs []recording.Input) ([]harness.Answer, error) {
		return harness.AskPort(harness.WithMaxStops(ctx, maxStops), dir, inputs, nodeArgs)
	}}
}

// maxStops is how many inputs may end a port's process, or run past the time limit, before the
// comparison gives up: each costs a restart, and most a wait of the whole limit.
const maxStops = 5

// Answered are the inputs a reference answers the same way twice, with its answers.
type Answered struct {
	Cases []core.Case
	// Unsteady counts the inputs it answered differently the second time, Unanswered the ones it
	// ended or timed out on.
	Unsteady, Unanswered int
	// at holds the place of each case among the inputs that were asked about.
	at []int
}

// ask is Ask for inputs every one of whose functions the port must have.
func (s Side) ask(ctx context.Context, inputs []recording.Input) ([]harness.Answer, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	got, err := s.Ask(ctx, inputs)
	if err != nil {
		return nil, err
	}
	if len(got) != len(inputs) {
		return nil, fmt.Errorf("the replay answered %d of %d inputs", len(got), len(inputs))
	}
	for i, a := range got {
		if _, missing := a.Result.Get("missing"); missing && a.Left == "" {
			return nil, fmt.Errorf("a port does not provide %s, so the two cannot be compared", inputs[i].Name())
		}
	}
	return got, nil
}

// Answered asks the reference about the inputs twice and keeps the ones it is steady on.
func (s Side) Answered(ctx context.Context, inputs []recording.Input) (*Answered, error) {
	first, err := s.ask(ctx, inputs)
	if err != nil {
		return nil, err
	}
	out := &Answered{}
	var kept []recording.Input
	var cases []core.Case
	var at []int
	for i, a := range first {
		if a.Left != "" {
			out.Unanswered++
			continue
		}
		kept = append(kept, inputs[i])
		cases = append(cases, harness.CaseOf(s.M, inputs[i], a))
		at = append(at, i)
	}
	second, err := s.ask(ctx, kept)
	if err != nil {
		return nil, err
	}
	for i, a := range second {
		if a.Left == "" && said(harness.CaseOf(s.M, kept[i], a)) == said(cases[i]) {
			out.Cases = append(out.Cases, cases[i])
			out.at = append(out.at, at[i])
		} else {
			out.Unsteady++
		}
	}
	return out, nil
}

// said is what a call did, written out: the same text is the same answer, key order and number
// spelling included.
func said(c core.Case) string { return harness.Expected(c).String() }

// Difference is an input the two ports part on.
type Difference struct {
	// Index is the input's place in Answered.Cases.
	Index int
	// Answer is what the port did; its Left is set when it did not answer.
	Answer harness.Answer
	// kind tells this difference from others of the same function, "" when the port did not
	// answer or was not steady.
	kind string
}

// Compared is what a port did with the inputs a reference answered.
type Compared struct {
	Differ []Difference
	// WithinRules counts the answers that are not identical and still count as a match by the
	// comparison rules of the module (float tolerance, key order, error messages).
	WithinRules int
}

// Compare asks the port about the inputs the reference answered. An answer that is not identical
// is a difference when the module's comparison rules refuse it, when the port does not give it
// again, or when there is none.
func (s Side) Compare(ctx context.Context, ref *Answered) (*Compared, error) {
	inputs := recordedInputs(ref.Cases)
	first, err := s.ask(ctx, inputs)
	if err != nil {
		return nil, err
	}
	if len(first) == 0 {
		return &Compared{}, nil
	}
	compared, err := harness.CompareAnswers(s.M, ref.Cases, first)
	if err != nil {
		return nil, err
	}
	refused := map[int]string{}
	for _, m := range compared.Mismatches {
		refused[m.Index] = kindOf(inputs[m.Index], m.Fn, m.At)
	}
	var changed, allowed []int
	for i, a := range first {
		if a.Left != "" {
			changed = append(changed, i)
		} else if said(harness.CaseOf(s.M, inputs[i], a)) != said(ref.Cases[i]) {
			changed = append(changed, i)
			if _, no := refused[i]; !no {
				allowed = append(allowed, i)
			}
		}
	}
	if len(allowed) > 0 {
		// Within the rules by luck is not a match: a port that answers at random passes the
		// tolerance some of the time.
		again := make([]recording.Input, 0, len(inputs))
		var at []int
		for i, a := range first {
			if a.Left == "" {
				again = append(again, inputs[i])
				at = append(at, i)
			}
		}
		second, err := s.ask(ctx, again)
		if err != nil {
			return nil, err
		}
		for k, a := range second {
			i := at[k]
			if _, no := refused[i]; no || !slices.Contains(allowed, i) {
				continue
			}
			if a.Left != "" || said(harness.CaseOf(s.M, inputs[i], a)) != said(harness.CaseOf(s.M, inputs[i], first[i])) {
				refused[i] = ""
			}
		}
	}
	out := &Compared{}
	for _, i := range changed {
		kind, no := refused[i]
		if first[i].Left == "" && !no {
			out.WithinRules++
			continue
		}
		out.Differ = append(out.Differ, Difference{Index: i, Answer: first[i], kind: kind})
	}
	return out, nil
}

// kindOf names a difference by the function, the place and the kind of what differs, so that a
// smaller input shows the same one. A step of a scenario is named by its method: its number
// changes when an earlier call is left out.
func kindOf(in recording.Input, fn string, at mismatch.At) string {
	if n, ok := strings.CutPrefix(at.Channel, "call "); ok && in.Class != "" {
		at.Channel = "constructor"
		if i, err := strconv.Atoi(n); err == nil && i > 0 && i <= len(in.Calls) {
			name, _ := in.Calls[i-1].Get("method")
			at.Channel = "." + name.Str()
		}
	}
	return mismatch.Groups([]mismatch.Located{{Fn: fn, At: at}})[0].ID
}

// Smaller looks for a smaller input on which the port differs from the reference in the same way
// as on ref.Cases[d.Index], and gives that input when there is none. also, when not nil, says
// whether a difference still is one the caller is after.
func Smaller(ctx context.Context, reference, port Side, signatures *shrink.Signatures, ref *Answered, d Difference, also func(core.Case, harness.Answer) bool) recording.Input {
	start := harness.InputOf(ref.Cases[d.Index])
	if d.kind == "" || d.Answer.Left != "" {
		return start
	}
	end := time.Now().Add(shrinkTime)
	same := func(batch []recording.Input) ([]bool, error) {
		asked, err := reference.Answered(ctx, batch)
		if err != nil {
			return nil, err
		}
		found, err := port.Compare(ctx, asked)
		if err != nil {
			return nil, err
		}
		out := make([]bool, len(batch))
		for _, f := range found.Differ {
			if f.kind == d.kind && (also == nil || also(asked.Cases[f.Index], f.Answer)) {
				out[asked.at[f.Index]] = true
			}
		}
		return out, nil
	}
	found, err := shrink.Search(signatures, start, shrink.DefaultLimits(), func() bool { return !time.Now().Before(end) }, same)
	if err != nil {
		return start
	}
	return found.Input
}
