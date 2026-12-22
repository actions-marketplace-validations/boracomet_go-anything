package shrink

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

// Limit is how long one failing input is made smaller at most.
const Limit = 10 * time.Second

// Kind names a difference by the function, the place and the kind of what differs, so that a
// smaller input shows the same one. A step of a scenario is named by its method: its number
// changes when an earlier call is left out.
func Kind(in recording.Input, fn string, at mismatch.At) string {
	if n, ok := strings.CutPrefix(at.Channel, "call "); ok && in.Class != "" {
		at.Channel = "constructor"
		if i, err := strconv.Atoi(n); err == nil && i > 0 && i <= len(in.Calls) {
			name, _ := in.Calls[i-1].Get("method")
			at.Channel = "." + name.Str()
		}
	}
	return mismatch.Groups([]mismatch.Located{{Fn: fn, At: at}})[0].ID
}

// Smaller is a smaller input than the one that failed, with the same difference.
type Smaller struct {
	Case core.Case
	// Detail is what differs on it.
	Detail string
	*Shrunk
}

// Text says how the input was found.
func (s *Smaller) Text() string {
	end := "the search ended early, so a smaller one may exist"
	if s.Complete {
		end = "the smallest one the search found, not the smallest possible"
	}
	return fmt.Sprintf("made smaller from %d to %d characters; %s", s.FromChars, s.ToChars, end)
}

// Failing looks for a smaller input on which the port differs from the original as it does on
// failing, for at most Limit. replay runs both sides. It is nil when there is none, and for a
// function the port lacks or a call that never answers: any input shows those.
func Failing(ctx context.Context, m *core.Manifest, root string, failing core.Case, found core.Mismatch, replay func(context.Context, []core.Case) (*core.DiffReport, error)) *Smaller {
	if found.Case == "" || found.Kind == "no response" {
		return nil
	}
	kind := func(in recording.Input, mm core.Mismatch) string {
		at := mismatch.At{Channel: mm.Where, Kind: mm.Kind}
		if mm.Path != "" {
			at.Path = &mm.Path
		}
		return Kind(in, mm.Fn, at)
	}
	start := recording.Input{Fn: failing.Fn, Args: failing.Args, Kwargs: failing.Kwargs}
	if failing.IsScenario() {
		start = recording.Input{Class: failing.Class, Ctor: failing.Ctor, Calls: failing.Calls}
	}
	want := kind(start, found)
	end := time.Now().Add(Limit)
	ctx, stop := context.WithDeadline(ctx, end.Add(Limit)) // a round under way may finish
	defer stop()
	details := map[string]string{}
	same := func(batch []recording.Input) ([]bool, error) {
		cases := make([]core.Case, len(batch))
		for i, in := range batch {
			cases[i] = core.Case{Fn: in.Fn, Args: in.Args, Kwargs: in.Kwargs, Class: in.Class, Ctor: in.Ctor, Calls: in.Calls}
		}
		rep, err := replay(ctx, cases)
		if err != nil {
			return nil, err
		}
		out := make([]bool, len(batch))
		for _, mm := range rep.Mismatches {
			if mm.Case != "" && mm.Index < len(batch) && kind(batch[mm.Index], mm) == want {
				out[mm.Index] = true
				details[string(cases[mm.Index].Line())] = mm.Detail
			}
		}
		return out, nil
	}
	s, err := Search(Of(m, root), start, DefaultLimits(), func() bool { return !time.Now().Before(end) }, same)
	if err != nil || !s.Changed {
		return nil
	}
	in := s.Input
	c := core.Case{Fn: in.Fn, Args: in.Args, Kwargs: in.Kwargs, Class: in.Class, Ctor: in.Ctor, Calls: in.Calls}
	return &Smaller{Case: c, Detail: details[string(c.Line())], Shrunk: s}
}
