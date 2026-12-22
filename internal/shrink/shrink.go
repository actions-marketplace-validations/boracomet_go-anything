// Package shrink makes a failing input smaller. The caller runs the original and the port: this
// package only proposes smaller inputs (candidates.go) and keeps the ones the caller says still
// show the same mismatch (rust-anything's src/shrink.rs).
package shrink

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// Limits bound a search.
type Limits struct {
	// Rounds is how many times the checker is called at most, the last check of the result not
	// counted.
	Rounds int
	// Batch is how many inputs one call of the checker gets; the first holds the starting input
	// too.
	Batch int
}

// DefaultLimits are 20 rounds of 64 inputs.
func DefaultLimits() Limits { return Limits{Rounds: 20, Batch: 64} }

// Stop is why a search ended.
type Stop string

const (
	// Smallest: every smaller input this package proposes was tried and none shows the mismatch.
	Smallest Stop = "smallest"
	// NotAllTried: the same, but a large input has more smaller ones than are proposed.
	NotAllTried Stop = "not-all-tried"
	// Rounds: Limits.Rounds were used up.
	Rounds Stop = "rounds"
	// Time: the caller's time was up.
	Time Stop = "time"
	// NotReproduced: the input itself did not show the mismatch again.
	NotReproduced Stop = "not-reproduced"
	// DependsOnOrder: the smaller input showed the mismatch only after other inputs, so it is not
	// used.
	DependsOnOrder Stop = "depends-on-order"
	// Unsupported: inputs of this unit cannot be made smaller, and Shrunk.Note says why.
	Unsupported Stop = "unsupported"
)

// Shrunk is what a search found.
type Shrunk struct {
	// Input is the smallest input found, or the one given.
	Input     recording.Input
	Changed   bool
	FromChars int
	ToChars   int
	Rounds    int
	// Tried counts the inputs the checker was asked about.
	Tried int
	// Complete is Stopped == Smallest.
	Complete bool
	Stopped  Stop
	Note     string
}

// Signatures are the signatures of a unit: what a call may leave out, and which values its
// arguments take.
type Signatures struct {
	m     *core.Manifest
	types map[string][]recording.LocalType
}

// Of reads the types each file of the unit can name from root, the original's repository.
func Of(m *core.Manifest, root string) *Signatures {
	s := &Signatures{m: m, types: map[string][]recording.LocalType{}}
	add := func(file string) {
		if _, ok := s.types[file]; !ok {
			s.types[file] = recording.TypesOf(m, root, file)
		}
	}
	for _, e := range m.Exports {
		add(e.File)
	}
	for _, c := range m.Classes {
		add(c.File)
	}
	return s
}

// Search looks for the smallest input that still shows the mismatch start shows.
//
// same gets a batch of inputs and says for each, in order, whether it shows that mismatch: the
// original answers it the same way twice, the port differs, and the difference is in the same
// group. An input the original cannot answer is false. Its error ends the search.
//
// The first batch asks about start too, and the result is asked about once more alone, so an
// original that answers at random, or a state left by another input, does not give a smaller
// input.
func Search(s *Signatures, start recording.Input, limits Limits, expired func() bool, same func([]recording.Input) ([]bool, error)) (*Shrunk, error) {
	if limits.Rounds < 1 || limits.Batch < 2 {
		return nil, errors.New("shrinking needs at least 1 round and 2 inputs in a batch")
	}
	given := start.Value()
	out := &Shrunk{Input: start, FromChars: chars(given), Stopped: Unsupported}
	out.ToChars = out.FromChars
	next, err := s.candidates(given)
	if err != nil {
		out.Note = err.Error()
		return out, nil
	}
	ask := func(batch []jsonv.Value) ([]bool, error) {
		inputs := make([]recording.Input, len(batch))
		for i, v := range batch {
			inputs[i] = inputOf(v)
		}
		answers, err := same(inputs)
		if err == nil && len(answers) != len(batch) {
			err = fmt.Errorf("the checker answered %d of %d inputs", len(answers), len(batch))
		}
		return answers, err
	}
	best := given
	seen := map[string]bool{}
	waiting := next.cases
	for {
		first := out.Rounds == 0
		if !first && len(waiting) == 0 {
			out.Stopped = Smallest
			if next.truncated {
				out.Stopped = NotAllTried
			}
			break
		}
		if out.Rounds == limits.Rounds {
			out.Stopped = Rounds
			break
		}
		if expired() {
			out.Stopped = Time
			break
		}
		var batch []jsonv.Value
		skip := 0
		if first {
			batch, skip = append(batch, given), 1
		}
		n := min(limits.Batch-len(batch), len(waiting))
		batch = append(batch, waiting[:n]...)
		waiting = waiting[n:]
		answers, err := ask(batch)
		if err != nil {
			return nil, err
		}
		out.Rounds++
		out.Tried += len(batch)
		if first && !answers[0] {
			out.Stopped = NotReproduced
			break
		}
		for _, v := range batch {
			seen[v.String()] = true
		}
		// The smallest inputs come first, so the first that shows the mismatch is the one to go on
		// from.
		for i, yes := range answers[skip:] {
			if !yes {
				continue
			}
			best = batch[skip+i]
			if next, err = s.candidates(best); err != nil {
				return nil, err
			}
			waiting = nil
			for _, v := range next.cases {
				if !seen[v.String()] {
					waiting = append(waiting, v)
				}
			}
			break
		}
	}
	if changed := best.String() != given.String(); changed {
		answers, err := ask([]jsonv.Value{best})
		if err != nil {
			return nil, err
		}
		if answers[0] {
			out.Input, out.Changed, out.ToChars = inputOf(best), true, chars(best)
		} else {
			out.Stopped = DependsOnOrder
		}
	}
	out.Complete = out.Stopped == Smallest
	return out, nil
}

// inputOf reads back what recording.Input.Value wrote.
func inputOf(v jsonv.Value) recording.Input {
	if class, ok := v.Get("class"); ok {
		ctor, _ := v.Get("ctor")
		calls, _ := v.Get("calls")
		return recording.Input{Class: class.Str(), Ctor: items(ctor), Calls: items(calls)}
	}
	fn, _ := v.Get("fn")
	args, _ := v.Get("args")
	in := recording.Input{Fn: fn.Str(), Args: items(args)}
	if kw, ok := v.Get("kwargs"); ok {
		in.Kwargs = &kw
	}
	return in
}

// items are an array's items, never nil: a nil list of arguments would be written as null.
func items(v jsonv.Value) []jsonv.Value {
	if got := v.Items(); got != nil {
		return got
	}
	return []jsonv.Value{}
}

// parts are the members of an input that hold its arguments.
var parts = []string{"args", "kwargs", "ctor", "calls"}

// chars is how long the arguments of an input are, written as JSON.
func chars(input jsonv.Value) int {
	n := 0
	for _, k := range parts {
		if v, ok := input.Get(k); ok {
			n += utf8.RuneCountInString(v.String())
		}
	}
	return n
}
