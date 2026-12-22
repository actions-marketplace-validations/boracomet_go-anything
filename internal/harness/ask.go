package harness

import (
	"context"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// Answer is what a port did with one input: what its driver wrote, or why there is no answer
// ("timed out", or how the process ended).
type Answer struct {
	Result jsonv.Value
	Left   string
}

// AskPort runs inputs through a built port module, without the original: what `equiv` and
// `mutate --hunt` compare two ports with.
func AskPort(ctx context.Context, moduleDir string, inputs []recording.Input, nodeArgs []string) ([]Answer, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	if err := checkBuilt(moduleDir, m); err != nil {
		return nil, err
	}
	got, err := runSide(ctx, moduleDir, m, port, inputs, nodeArgs)
	if err != nil {
		return nil, err
	}
	out := make([]Answer, len(got))
	for i, o := range got {
		out[i] = Answer(o)
	}
	return out, nil
}

// CaseOf is the line of cases.jsonl an input and the answer to it make, as if the port that gave
// the answer were the original. The answer is one with a Result that names no missing function.
func CaseOf(m *core.Manifest, in recording.Input, a Answer) core.Case {
	return recordedCase(m, in, a.Result)
}

// InputOf is the input that replays a recorded case.
func InputOf(c core.Case) recording.Input { return inputOf(c) }

// Expected is what a case says the call did, in the shape a mismatch shows it.
func Expected(c core.Case) jsonv.Value { return expectedOf(c) }

// Actual is what a port did with a case, in the same shape.
func Actual(c core.Case, a Answer) jsonv.Value { return actualOf(c, outcome(a)) }

// CompareAnswers compares a port's answers to cases with the comparison rules the manifest saves
// (`record`'s tolerance, key order and messages). No known difference is accepted. The mismatches
// name their case by its position.
func CompareAnswers(m *core.Manifest, cases []core.Case, answers []Answer) (*Outcome, error) {
	opts, err := options(m, core.DiffOptions{})
	if err != nil {
		return nil, err
	}
	results := make([]outcome, len(answers))
	for i, a := range answers {
		results[i] = outcome(a)
	}
	return compare(m, cases, results, opts, nil), nil
}

type maxStopsKey struct{}

// WithMaxStops is ctx with a run given up, with an error, once more than n inputs ended a side's
// process or ran past the time limit. Without it a run goes on through every input.
func WithMaxStops(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, maxStopsKey{}, n)
}

func tooManyStops(ctx context.Context, stops int) bool {
	n, ok := ctx.Value(maxStopsKey{}).(int)
	return ok && stops > n
}
