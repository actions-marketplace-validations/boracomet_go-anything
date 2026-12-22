package gate

import (
	"context"
	"time"

	"github.com/boracomet/go-anything/internal/askagain"
	"github.com/boracomet/go-anything/internal/core"
)

// asker is a harness that asks the original every recorded input again (internal/harness's
// AskAgain): the gate then tells an original that changed from a port that is wrong.
type asker interface {
	AskAgain(ctx context.Context, moduleDir string, o askagain.Options) (*askagain.Outcome, error)
}

// asksOriginal is whether gate asks this language's original again: the ones rust-anything
// compares on inputs the recording does not hold. `drift` asks every language.
func asksOriginal(lang core.Lang) bool {
	return lang == core.LangTS || lang == core.LangPython
}

// askLimit is how long the original has to answer every recorded input; a test lowers it.
var askLimit = askagain.Limit

// originalQuestion asks the original once per gate, only when the answer matters: the recorded
// cases differ, or they do not and the held-out check has compared new inputs
// (rust-anything's `gate.rs`, `ask_original_again`).
type originalQuestion struct {
	h         core.Harness
	moduleDir string
	m         *core.Manifest
	opts      Options
	out       *Outcome
	asked     bool
}

// ask fills Outcome.Original, or says in a note why it is not known whether the original changed.
func (q *originalQuestion) ask(ctx context.Context) *askagain.Now {
	if q.asked || q.opts.HeldOutCases == 0 {
		return q.out.Original
	}
	h, ok := q.h.(asker)
	if !ok {
		return nil
	}
	q.asked = true
	const unknown = "the original was not asked its recorded inputs again, so whether it changed is not known: "
	if !asksOriginal(q.m.Language) {
		q.out.Notes = append(q.out.Notes, unknown+"gate asks TypeScript, JavaScript and Python originals; `"+core.Name+" drift "+q.moduleDir+"` asks this one")
		return nil
	}
	seed := uint64(time.Now().UnixNano())
	if q.opts.HeldOutSeed != nil {
		seed = *q.opts.HeldOutSeed
	}
	found, err := h.AskAgain(ctx, q.moduleDir, askagain.Options{NodeArgs: q.opts.NodeArgs, Limit: askLimit, Seed: seed})
	if err != nil {
		q.out.Notes = append(q.out.Notes, unknown+lastLines(err.Error(), 1))
		return nil
	}
	q.out.Original = &found.Original
	return q.out.Original
}

// behavior is the failed check of the recorded cases, naming the original first when that is
// what changed.
func (q *originalQuestion) behavior(ctx context.Context, c Check) Check {
	if now := q.ask(ctx); now != nil && now.Changed > 0 {
		c.Detail = now.ChangedLine() + "\n" + c.Detail
		c.Fix = now.Fix(q.moduleDir, q.m)
	}
	return c
}

// heldOut is the held-out check with what the original answers now: an original that changed or
// varies fails it even when no difference was found in the port.
func (q *originalQuestion) heldOut(ctx context.Context, c Check) Check {
	now := q.ask(ctx)
	if now == nil {
		return c
	}
	problem := now.Problem()
	switch {
	case problem == "":
		if line := now.Line(); line != "" && c.Passed() {
			c.Detail += "; " + line
		}
	case c.Passed():
		c.Status = Fail
		c.Detail = problem + "\nno difference was found in the port: " + c.Detail
		c.Fix = now.Fix(q.moduleDir, q.m)
	case now.Changed > 0:
		c.Detail = problem + "\n" + c.Detail
		if c.differs {
			c.Detail += "\nThese inputs were compared with the original as it is now, so its change can be the cause here too"
		}
		c.Fix = now.Fix(q.moduleDir, q.m)
	default:
		c.Detail += "\n" + problem
	}
	return c
}
