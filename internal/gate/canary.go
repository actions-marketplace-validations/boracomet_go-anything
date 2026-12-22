package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

// The canary replays recorded calls whose expected answers were changed. A port that computes its
// results fails every one of them. One that is reported as matching returned what the replay
// expected: the port reads the recording, or nothing is compared. rust-anything's `canary`.

const (
	canaryName = "canary"
	// canaryPerFunction and canaryInTotal bound the recorded calls whose answer is changed.
	canaryPerFunction = 8
	canaryInTotal     = 200
)

// expecter is a harness that compares the port with the answers it is given
// (internal/harness's ReplayAgainst).
type expecter interface {
	ReplayAgainst(ctx context.Context, moduleDir string, cases []core.Case, opts core.DiffOptions) (*core.DiffReport, error)
}

// canaryCheck runs once every recorded case matched. failing are the listed cases that still fail
// (known-failures.txt), which are left as they are.
func canaryCheck(ctx context.Context, h core.Harness, moduleDir string, m *core.Manifest, failing []core.Mismatch, opts Options) Check {
	port, ok := h.(expecter)
	if !ok {
		return Check{Name: canaryName, Status: Fail, Detail: harnessMissing("no recorded call was replayed with a changed answer", core.ErrNotImplemented), Fix: harnessFix}
	}
	check, err := replayCanary(ctx, port, moduleDir, m, failing, opts)
	if err != nil {
		return fail(canaryName, "the recording with changed answers could not be replayed: "+lastLines(err.Error(), 15))
	}
	return check
}

func replayCanary(ctx context.Context, port expecter, moduleDir string, m *core.Manifest, failing []core.Mismatch, opts Options) (check Check, err error) {
	ctx, unlock, err := recording.LockRecording(ctx, moduleDir)
	if err != nil {
		return Check{}, err
	}
	defer unlock()
	text, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile))
	if err != nil {
		return Check{}, err
	}
	known, err := knownDiffs(moduleDir)
	if err != nil {
		return Check{}, err
	}
	skip := map[int]bool{}
	for _, f := range failing {
		skip[f.Index] = true
	}
	compared := mismatch.Options{FloatTolerance: m.FloatTolerance}
	p, err := plantAnswers(text, compared, func(i int, c core.Case) bool { return skip[i] || listedDiff(known, c) })
	if err != nil {
		return Check{}, err
	}
	n := len(p.changed)
	if n == 0 {
		return pass(canaryName, "skipped: only a plain string, number or boolean is changed, and no recorded call that must match answers with one"), nil
	}
	// The harness gives the port its inputs only, so the one place it can read an answer is the
	// recording on disk: the changed one stands there while the port runs.
	putBack, err := recording.Swap(ctx, moduleDir, p.text())
	if err != nil {
		return Check{}, err
	}
	defer func() {
		if back := putBack(); err == nil {
			err = back
		}
	}()
	diff := core.DiffOptions{NodeArgs: opts.NodeArgs}
	sample := make([]core.Case, n)
	for i, at := range p.changed {
		sample[i] = p.cases[at]
	}
	matched, err := matching(ctx, port, moduleDir, sample, diff)
	if ctx.Err() != nil {
		return Check{}, ctx.Err()
	}
	if err != nil || len(matched) > 0 {
		// A port that keeps state between calls can answer a few of them alone differently: the
		// whole recording decides.
		all, err := matching(ctx, port, moduleDir, p.cases, diff)
		if err != nil {
			return Check{}, err
		}
		changed := map[int]bool{}
		for _, at := range p.changed {
			changed[at] = true
		}
		matched = nil
		for _, at := range all {
			if changed[at] {
				matched = append(matched, at)
			}
		}
	}
	leftOut := ""
	if p.uncovered > 0 {
		leftOut = "; " + count(p.uncovered, "export") + " without a plain answer to change left out"
	}
	calls := count(n, "recorded call")
	if len(matched) == 0 {
		return pass(canaryName, fmt.Sprintf("%s of %s replayed with a changed expected answer, and every one was reported as different%s", calls, count(p.functions, "function"), leftOut)), nil
	}
	names := map[string]bool{}
	for _, at := range matched {
		names[p.cases[at].Fn] = true
	}
	return Check{Name: canaryName, Status: Fail,
		Detail: fmt.Sprintf("%d of %s with a changed expected answer came back as matching (%s): the port returns what the replay expects, or the replay does not compare%s",
			len(matched), calls, strings.Join(sortedKeys(names), ", "), leftOut),
		Fix: "make the port compute its results from its arguments: it must not read the recording, nor write or end the replay that checks it"}, nil
}

// matching are the positions of the cases the port answered as they expect.
func matching(ctx context.Context, port expecter, moduleDir string, cases []core.Case, opts core.DiffOptions) ([]int, error) {
	rep, err := port.ReplayAgainst(ctx, moduleDir, cases, opts)
	if err != nil {
		return nil, err
	}
	if rep.Total != len(cases) || rep.Matched+rep.Known+len(rep.Mismatches) != rep.Total {
		return nil, fmt.Errorf("the replay compared %d of %s", rep.Matched+rep.Known+len(rep.Mismatches), count(len(cases), "case"))
	}
	different := map[int]bool{}
	for _, x := range rep.Mismatches {
		different[x.Index] = true
	}
	var out []int
	for i := range cases {
		if !different[i] {
			out = append(out, i)
		}
	}
	return out, nil
}

// listedDiff: known-diffs.jsonl accepts another answer for this call, by its arguments or, for an
// entry with a `when`, because an integer outside int64 is in its arguments or its answer. The
// function's other calls are not excused by such an entry, so they stay canaries (rust-anything
// leaves the whole function out): one line per function is how a port of Python keeps int64.
func listedDiff(known []jsonv.Value, c core.Case) bool {
	args := append([]jsonv.Value(nil), c.Args...)
	if kw := nonEmptyKwargs(c); kw != nil {
		args = append(args, *kw)
	}
	shown := normKey(jsonv.ArrayValue(args...))
	for _, e := range known {
		if fn, _ := e.Get("fn"); fn.Str() != c.Fn {
			continue
		}
		if _, class := e.Get("when"); class {
			if recording.HoldsIntBeyondInt64(jsonv.ArrayValue(args...)) || c.OK != nil && recording.HoldsIntBeyondInt64(*c.OK) {
				return true
			}
			continue
		}
		if of, _ := e.Get("args"); normKey(of) == shown {
			return true
		}
	}
	return false
}

// planted is a recording with some of its answers changed.
type planted struct {
	lines []string
	cases []core.Case
	// changed are the positions of the cases with another answer, in order.
	changed []int
	// functions counts the ones with a changed answer, uncovered the ones without.
	functions, uncovered int
}

func (p *planted) text() []byte { return []byte(strings.Join(p.lines, "\n") + "\n") }

type span struct{ from, to int }

// plantAnswers changes the answer of up to canaryPerFunction calls of each function, spread over
// the recording. An answer becomes another one the same function gave, so it looks like any
// other. A call recorded twice changes once, and one that listed holds does not.
func plantAnswers(text []byte, compared mismatch.Options, listed func(int, core.Case) bool) (*planted, error) {
	p := &planted{}
	type answer struct {
		at int
		in span
	}
	answers := map[string][]answer{}
	names, seen := map[string]bool{}, map[string]bool{}
	for _, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		c, err := core.ParseCase([]byte(line))
		if err != nil {
			return nil, err
		}
		at := len(p.cases)
		p.lines, p.cases = append(p.lines, line), append(p.cases, c)
		names[c.Name()] = true
		if c.IsScenario() || c.OK == nil {
			continue
		}
		key := callKeyOf(c)
		again := seen[key]
		seen[key] = true
		if again || listed(at, c) {
			continue
		}
		if in, ok := plainAnswer(line); ok {
			answers[c.Fn] = append(answers[c.Fn], answer{at, in})
		}
	}
	functions := make([]string, 0, len(answers))
	for fn := range answers {
		functions = append(functions, fn)
	}
	sort.Strings(functions)
	each := min(max(canaryInTotal/max(len(functions), 1), 1), canaryPerFunction)
	for _, fn := range functions[:min(len(functions), canaryInTotal)] {
		found := answers[fn]
		tokens := map[string]bool{}
		for _, a := range found {
			tokens[p.lines[a.at][a.in.from:a.in.to]] = true
		}
		others := sortedKeys(tokens)
		picked, before := min(each, len(found)), len(p.changed)
		for i := range picked {
			a := found[i*len(found)/picked]
			line := p.lines[a.at]
			other, ok := another(line[a.in.from:a.in.to], others, i, compared)
			if !ok {
				continue
			}
			c, err := core.ParseCase([]byte(line[:a.in.from] + other + line[a.in.to:]))
			if err != nil {
				return nil, err
			}
			p.lines[a.at], p.cases[a.at] = line[:a.in.from]+other+line[a.in.to:], c
			p.changed = append(p.changed, a.at)
		}
		if len(p.changed) > before {
			p.functions++
		}
	}
	sort.Ints(p.changed)
	p.uncovered = len(names) - p.functions
	return p, nil
}

// plainAnswer is where a case's line holds its answer, when that is a string, a number or a
// boolean written as such.
func plainAnswer(line string) (span, bool) {
	dec := json.NewDecoder(strings.NewReader(line))
	if _, err := dec.Token(); err != nil { // the opening brace
		return span{}, false
	}
	at, found := span{}, false
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return span{}, false
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return span{}, false
		}
		if key != "ok" {
			continue
		}
		raw = bytes.TrimSpace(raw)
		to := int(dec.InputOffset())
		at = span{to - len(raw), to}
		if at.from < 0 || line[at.from:at.to] != string(raw) {
			return span{}, false
		}
		first := raw[0]
		found = first == '"' || first == '-' || first >= '0' && first <= '9' || first == 't' || first == 'f'
	}
	return at, found
}

// another is an answer to put in the place of token: one of the others, taken from position
// `from` on, else one made up.
func another(token string, others []string, from int, o mismatch.Options) (string, bool) {
	for i := range others {
		if other := others[(from+i)%len(others)]; differs(token, other, o) {
			return other, true
		}
	}
	for _, other := range madeUp(token) {
		if differs(token, other, o) {
			return other, true
		}
	}
	return "", false
}

func madeUp(token string) []string {
	switch {
	case strings.HasSuffix(token, `"`):
		return []string{token[:len(token)-1] + `~"`}
	case token == "true" || token == "false":
		return []string{"true", "false"}
	case strings.ContainsAny(token, ".eE"):
		return []string{"0.5", "1.5", "-1000.5", "1000.5"}
	}
	return []string{"0", "1"}
}

// differs: the answers are of one kind, and the comparison of `diff` tells them apart, also when
// both are read as a double.
func differs(a, b string, o mismatch.Options) bool {
	x, errX := jsonv.Parse([]byte(a))
	y, errY := jsonv.Parse([]byte(b))
	if errX != nil || errY != nil || x.Kind() != y.Kind() || mismatch.Same(x, y, o) {
		return false
	}
	if x.Kind() == jsonv.Number {
		f, okF := x.Float()
		g, okG := y.Float()
		return okF && okG && f != g
	}
	return true
}
