package core

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Coverage is how much of the original's code the recorded cases ran: lines that hold code, and
// the ones that ran when the cases were replayed on the original (rust-anything's
// `recorded-from.json` "coverage" member, `{"lines", "reached", "files": [...]}`).
type Coverage struct {
	Lines   int            `json:"lines"`
	Reached int            `json:"reached"`
	Files   []FileCoverage `json:"files"`
}

// FileCoverage is the coverage of one file of the original.
type FileCoverage struct {
	File    string `json:"file"` // relative to the original's repository, with `/`
	Lines   int    `json:"lines"`
	Reached int    `json:"reached"`
	// Missed is the lines that never ran as ranges: `3, 7-9`.
	Missed string `json:"missed"`
}

// Spans writes line numbers (ascending) as ranges: `3, 7-9`.
func Spans(lines []int) string {
	sort.Ints(lines)
	var out []string
	for i := 0; i < len(lines); {
		j := i
		for j+1 < len(lines) && lines[j+1] == lines[j]+1 {
			j++
		}
		if i == j {
			out = append(out, fmt.Sprint(lines[i]))
		} else {
			out = append(out, fmt.Sprintf("%d-%d", lines[i], lines[j]))
		}
		i = j + 1
	}
	return strings.Join(out, ", ")
}

type nodeArgsKey struct{}

// WithNodeArgs carries extra arguments for the `node` processes a harness starts (`gate
// --node-arg=--import=tsx`): the context is the one channel from a command to the harness that
// does not change the Harness interface for every caller.
func WithNodeArgs(ctx context.Context, args []string) context.Context {
	if len(args) == 0 {
		return ctx
	}
	return context.WithValue(ctx, nodeArgsKey{}, append([]string(nil), args...))
}

// NodeArgs is what WithNodeArgs put in ctx.
func NodeArgs(ctx context.Context) []string {
	args, _ := ctx.Value(nodeArgsKey{}).([]string)
	return args
}
