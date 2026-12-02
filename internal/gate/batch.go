package gate

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

// The batch check (rust-anything's `batch_check.rs`): `diff` and the held-out inputs call the
// port once per item, so a batch class whose index answers something else would pass them. Each
// batch must answer what calling its function once per item answers:
//
//   - on the recorded cases: the cases of the function that returned are grouped by the other
//     arguments, each group is one batch, and every item must give its recorded result; a case
//     that threw is a batch of one, which must throw an error that agrees, as diff compares them;
//   - its rank must be the indexes of the run's results at least min, best first, at a min below,
//     in the middle of and above the results;
//   - on fresh items, with the other arguments of recorded groups: every item's result must be
//     the port's when it is called on that item, or the batch must fail with the error of the
//     first item that fails.
//
// The batch is the one the library builds (the generated `batch` package, over the default
// index or the port's own), run by a program gate writes into the port module and runs with
// `go run`. The reference checks only a port's own index; a default index is checked too, here,
// because Go lets a port that keeps state between calls answer differently on all cores.

// BatchFreshItems is how many fresh items each fresh batch gets.
const BatchFreshItems = 48

// batchFreshGroups is how many groups of recorded other arguments get fresh items.
const batchFreshGroups = 4

// batchShown is how many mismatches the check lists.
const batchShown = 5

type batchGroup struct {
	fixed    []jsonv.Value
	items    []jsonv.Value
	expected []core.Case // what each item answered, in order
	single   bool        // a case that threw: a batch of its own
	fresh    bool
}

// batchArgs is the case's arguments by the function's parameters, nil when one is missing (a
// default the caller left out).
func batchArgs(c core.Case, f codegen.Func) []jsonv.Value {
	out := make([]jsonv.Value, len(f.Params))
	for i, p := range f.Params {
		switch {
		case i < len(c.Args):
			out[i] = c.Args[i]
		case c.Kwargs != nil:
			v, ok := c.Kwargs.Get(p.Name)
			if !ok {
				return nil
			}
			out[i] = v
		default:
			return nil
		}
	}
	return out
}

// batchCheck runs the batch check; nil when the module has no batch.
func batchCheck(ctx context.Context, moduleDir string, m *core.Manifest, cases []core.Case, opts Options) *Check {
	plans, err := codegen.PlanBatches(m)
	if err != nil {
		c := Check{Name: "batch", Status: Fail, Detail: err.Error(), Fix: fmt.Sprintf("fix the batch in %s, or drop it, then `%s refresh %s`", core.ManifestFile, core.Name, moduleDir)}
		return &c
	}
	if len(plans) == 0 {
		return nil
	}
	src, err := os.ReadFile(filepath.Join(moduleDir, core.PortFile))
	if err != nil {
		c := fail("batch", err.Error())
		return &c
	}
	for _, p := range plans {
		index, ranks, err := codegen.FindIndex(src, p)
		if err != nil {
			c := Check{Name: "batch", Status: Fail, Detail: err.Error(), Fix: fmt.Sprintf("give %s the signatures above, then `%s refresh %s`", p.IndexName(), core.Name, moduleDir)}
			return &c
		}
		if index != p.Index || ranks != p.IndexRanks {
			what := fmt.Sprintf("%s defines %s for the batch of `%s`, which the manifest does not record: the library runs the default index", core.PortFile, index, p.Func.Export.Name)
			switch {
			case index == "":
				what = fmt.Sprintf("the manifest records %s for the batch of `%s`, which %s no longer defines", p.Index, p.Func.Export.Name, core.PortFile)
			case index == p.Index:
				what = fmt.Sprintf("%s's Rank in %s and the manifest disagree for the batch of `%s`", index, core.PortFile, p.Func.Export.Name)
			}
			c := Check{Name: "batch", Status: Fail, Detail: what, Fix: fmt.Sprintf("%s refresh %s", core.Name, moduleDir)}
			return &c
		}
	}

	seed := uint64(time.Now().UnixNano())
	if opts.HeldOutSeed != nil {
		seed = *opts.HeldOutSeed
	}
	rng := recording.NewRng(seed ^ 0xba7c4)
	var jobs []jsonv.Value
	type ref struct {
		plan  int
		group batchGroup
	}
	var refs []ref
	for pi, p := range plans {
		var groups []*batchGroup
		byKey := map[string]*batchGroup{}
		for _, c := range cases {
			if c.IsScenario() || c.Fn != p.Func.Export.Name {
				continue
			}
			args := batchArgs(c, p.Func)
			if args == nil {
				continue
			}
			var fixed []jsonv.Value
			for i, a := range args {
				if i != p.Item {
					fixed = append(fixed, a)
				}
			}
			if c.OK == nil {
				groups = append(groups, &batchGroup{fixed: fixed, items: []jsonv.Value{args[p.Item]}, expected: []core.Case{c}, single: true})
				continue
			}
			key := jsonv.ArrayValue(fixed...).String()
			g, ok := byKey[key]
			if !ok {
				g = &batchGroup{fixed: fixed}
				byKey[key] = g
				groups = append(groups, g)
			}
			g.items = append(g.items, args[p.Item])
			g.expected = append(g.expected, c)
		}
		freshCount := 0
		for _, g := range append([]*batchGroup(nil), groups...) {
			if g.single || freshCount >= batchFreshGroups {
				continue
			}
			freshCount++
			f := &batchGroup{fixed: g.fixed, fresh: true}
			for range BatchFreshItems {
				f.items = append(f.items, recording.RandomValue(p.ItemType(), rng))
			}
			// Recorded items too, shuffled in among the fresh ones.
			for i, it := range g.items {
				if i%3 == 0 {
					f.items = append(f.items, it)
				}
			}
			groups = append(groups, f)
		}
		for _, g := range groups {
			jobs = append(jobs, jsonv.ObjectValue(
				jsonv.Member{Key: "batch", Value: jsonv.IntValue(int64(pi))},
				jsonv.Member{Key: "items", Value: jsonv.ArrayValue(g.items...)},
				jsonv.Member{Key: "fixed", Value: jsonv.ArrayValue(g.fixed...)},
				jsonv.Member{Key: "fresh", Value: jsonv.BoolValue(g.fresh)},
			))
			refs = append(refs, ref{pi, *g})
		}
	}

	answers, err := runBatchProgram(ctx, moduleDir, m, jobs)
	if err != nil {
		c := Check{Name: "batch", Status: Fail, Detail: "the batch check could not run: " + lastLines(err.Error(), 15),
			Fix: fmt.Sprintf("fix the error above, then `%s gate %s` again", core.Name, moduleDir)}
		return &c
	}
	mopts := mismatch.Options{FloatTolerance: m.FloatTolerance, IgnoreKeyOrder: m.IgnoreKeyOrder, Messages: m.Messages}
	type tally struct {
		groups, cases, passed, failed, rankChecks, rankFailed, fresh, freshFailed, skipped int
		mismatches                                                                         []string
	}
	tallies := make([]tally, len(plans))
	for k, r := range refs {
		t := &tallies[r.plan]
		p := plans[r.plan]
		name := p.Class
		bad := func(msg string) {
			t.mismatches = append(t.mismatches, msg)
		}
		a := answers[k]
		if _, ok := a.Get("skipped"); ok {
			t.skipped += len(r.group.items)
			continue
		}
		decodedV, _ := a.Get("decoded")
		run, _ := a.Get("run")
		if !r.group.fresh {
			t.groups++
		}
		if r.group.fresh {
			freshBad, _ := a.Get("fresh_bad")
			n := 0
			for _, d := range decodedV.Items() {
				if d.Bool() {
					n++
				}
			}
			t.fresh += n
			for _, msg := range freshBad.Items() {
				t.freshFailed++
				bad(fmt.Sprintf("%s(fresh | %s): %s", name, shownArgs(r.group.fixed), msg.Str()))
			}
		} else {
			var results []jsonv.Value
			runOK, ok := run.Get("ok")
			if ok {
				results = runOK.Items()
			}
			slot := 0
			for i, d := range decodedV.Items() {
				if !d.Bool() {
					t.skipped++
					continue
				}
				t.cases++
				want := r.group.expected[i]
				item := r.group.items[i].String()
				switch {
				case want.OK != nil && ok && slot < len(results):
					if mismatch.Same(*want.OK, results[slot], mopts) {
						t.passed++
					} else {
						t.failed++
						bad(fmt.Sprintf("%s(%s | %s): expected %s, got %s", name, item, shownArgs(r.group.fixed), want.OK.String(), results[slot].String()))
					}
				case want.OK != nil:
					t.failed++
					bad(fmt.Sprintf("%s(%s | %s): expected %s, got %s", name, item, shownArgs(r.group.fixed), want.OK.String(), shownAnswer(run)))
				default:
					if batchErrorsAgree(m.Language, want, run, mopts) {
						t.passed++
					} else {
						t.failed++
						bad(fmt.Sprintf("%s(%s | %s): expected the error %s, got %s", name, item, shownArgs(r.group.fixed), shownError(want), shownAnswer(run)))
					}
				}
				slot++
			}
			if length, ok := a.Get("length"); ok {
				bad(fmt.Sprintf("%s(%s): %s", name, shownArgs(r.group.fixed), length.Str()))
			}
		}
		if checks, ok := a.Get("rank_checks"); ok {
			n, _ := checks.Int()
			t.rankChecks += int(n)
			rankBad, _ := a.Get("rank_bad")
			for _, msg := range rankBad.Items() {
				t.rankFailed++
				bad(fmt.Sprintf("%s(%s): %s", name, shownArgs(r.group.fixed), msg.Str()))
			}
		}
	}

	passed := true
	var lines, shown []string
	for i, p := range plans {
		t := tallies[i]
		index := p.Index
		if index == "" {
			index = p.Base + "DefaultIndex"
		}
		line := fmt.Sprintf("Batch %s (%s): %d/%d cases match across %s", index, p.Func.Export.Name, t.passed, t.cases, countOf(t.groups, "group"))
		if t.failed > 0 {
			line += fmt.Sprintf(" (%d failed)", t.failed)
		}
		if t.rankChecks > 0 {
			line += fmt.Sprintf(", %d/%d rank checks match", t.rankChecks-t.rankFailed, t.rankChecks)
		}
		line += fmt.Sprintf(", %s answer as the port called once per item", countOf(t.fresh, "fresh item"))
		if t.freshFailed > 0 {
			line += fmt.Sprintf(" (%d differ)", t.freshFailed)
		}
		if t.skipped > 0 {
			line += fmt.Sprintf("; %d not checked (their arguments do not decode into the port's types)", t.skipped)
		}
		if t.cases == 0 && t.fresh == 0 {
			line += "; nothing was checked: record cases of `" + p.Func.Export.Name + "` first"
			passed = false
		}
		if t.failed+t.rankFailed+t.freshFailed > 0 {
			passed = false
		}
		lines = append(lines, line)
		for _, msg := range t.mismatches {
			if len(shown) < batchShown {
				shown = append(shown, "  "+msg)
			}
		}
	}
	detail := strings.Join(append(lines, shown...), "\n")
	if !passed {
		c := Check{Name: "batch", Status: Fail, Detail: detail,
			Fix: fmt.Sprintf("make each batch's index in %s answer what calling its function once per item answers (the mismatches above), then `%s gate %s` again; seed %d replays the fresh items (--held-out-seed)", core.PortFile, core.Name, moduleDir, seed)}
		return &c
	}
	c := pass("batch", detail)
	return &c
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func shownArgs(fixed []jsonv.Value) string {
	var parts []string
	for _, f := range fixed {
		parts = append(parts, f.String())
	}
	return strings.Join(parts, ", ")
}

func shownAnswer(run jsonv.Value) string {
	if v, ok := run.Get("error"); ok {
		return "the error " + v.Str()
	}
	if v, ok := run.Get("panic"); ok {
		return "a panic: " + v.Str()
	}
	if v, ok := run.Get("ok"); ok {
		return "results " + v.String()
	}
	return "nothing"
}

func shownError(c core.Case) string {
	if c.Error == nil {
		return "?"
	}
	if c.ErrorType != nil {
		return *c.ErrorType + ": " + *c.Error
	}
	return *c.Error
}

// batchErrorsAgree is whether a batch of one threw what the original threw on its item, by the
// rules diff compares errors with (harness's errorsAgree): Python, the same class (and message
// with --messages), or the bindings refusing an argument; TS/JS, a built-in class must be itself,
// a class of the original's own may come back as a plain Error. A panic never agrees.
func batchErrorsAgree(lang core.Lang, want core.Case, run jsonv.Value, o mismatch.Options) bool {
	got, ok := run.Get("error")
	if !ok || want.Error == nil {
		return false
	}
	text := got.Str()
	class, message, found := strings.Cut(text, ": ")
	if lang == core.LangPython {
		if strings.HasPrefix(text, "TypeError: argument '") {
			return true
		}
		if o.Messages {
			return *want.Error == text
		}
		return want.ErrorClass() == class && found
	}
	// TS/JS: the wrapper rebuilds "Class: message" as that built-in class, or an Error named
	// Class; text without a class is a plain Error.
	if !found {
		class, message = "Error", text
	}
	builtIn := map[string]bool{"Error": true, "TypeError": true, "RangeError": true, "SyntaxError": true, "ReferenceError": true, "URIError": true, "EvalError": true, "AggregateError": true}
	if !builtIn[class] {
		class = "Error"
	}
	if want.ErrorType != nil {
		wantClass := *want.ErrorType
		if builtIn[wantClass] && class != wantClass || !builtIn[wantClass] && class != "Error" {
			return false
		}
	}
	return !o.Messages || *want.Error == message
}

// runBatchProgram writes the check program into the port module, runs it on the jobs and reads
// one answer per job.
func runBatchProgram(ctx context.Context, moduleDir string, m *core.Manifest, jobs []jsonv.Value) ([]jsonv.Value, error) {
	program, err := codegen.BatchCheckGo(m)
	if err != nil {
		return nil, err
	}
	work := filepath.Join(moduleDir, ".go-anything")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(work, "batchcheck-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), program, 0o644); err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(moduleDir, dir)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "go", "run", "./"+filepath.ToSlash(rel))
	cmd.Dir = moduleDir
	cmd.Stdin = strings.NewReader(jsonv.ArrayValue(jobs...).String())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go run %s: %v\n%s", rel, err, stderr.String())
	}
	out, err := jsonv.Parse(stdout.Bytes())
	if err != nil || len(out.Items()) != len(jobs) {
		return nil, fmt.Errorf("the batch check program answered %d bytes that are not one answer per job (%v)\n%s", stdout.Len(), err, stderr.String())
	}
	return out.Items(), nil
}
