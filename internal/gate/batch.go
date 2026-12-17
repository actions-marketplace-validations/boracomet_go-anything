package gate

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

// The batch check (rust-anything's `batch_check.rs`): the recorded cases and the held-out inputs
// call the port once per item, so a batch class whose index (the port's own `<Fn>Index`)
// answers something else would pass them. Each such batch must answer what calling its function
// once per item answers:
//
//   - on the recorded cases: the cases of the function that returned are grouped by the other
//     arguments, each group is one batch, and every item must give its recorded result; a case
//     that threw is a batch of one, which must throw an error that agrees, as diff compares them;
//   - its rank must be the indexes of the run's results at least min, best first, at a min below,
//     in the middle of and above the results;
//   - on fresh items, with the other arguments of recorded groups (gate only): every item's
//     result must be the port's when it is called on that item, or the batch must fail with the
//     error of the first item that fails.
//
// `diff` runs the first two (DiffBatches, its `Batch <Index> (<fn>):` lines), gate all three
// (its `batch` check). The batch is the one the library builds (the generated `batch` package),
// run by a program written into the port module and run with `go run`. As in the reference, a
// batch over the default index is not checked: it calls the port once per item, which the
// recorded cases already checked.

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

// batchTally is how one custom index answered.
type batchTally struct {
	plan                                                                      codegen.BatchPlan
	groups, cases, passed, failed, rankChecks, rankFailed, fresh, freshFailed int
	skipped                                                                   int
	mismatches                                                                []string      // as gate shows them
	structured                                                                []jsonv.Value // as diff writes them
}

// customBatches checks that port.go and the manifest agree on every batch's index, and returns
// the batches that run the port's own index. A disagreement is returned as a Check.
func customBatches(moduleDir string, plans []codegen.BatchPlan) ([]codegen.BatchPlan, *Check) {
	src, err := os.ReadFile(filepath.Join(moduleDir, core.PortFile))
	if err != nil {
		c := fail("batch", err.Error())
		return nil, &c
	}
	var custom []codegen.BatchPlan
	for _, p := range plans {
		index, ranks, err := codegen.FindIndex(src, p)
		if err != nil {
			c := Check{Name: "batch", Status: Fail, Detail: err.Error(), Fix: fmt.Sprintf("give %s the signatures above, then `%s refresh %s`", p.IndexName(), core.Name, moduleDir)}
			return nil, &c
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
			return nil, &c
		}
		if p.Index != "" {
			custom = append(custom, p)
		}
	}
	return custom, nil
}

// runBatches runs the batches of custom (some of all, the manifest's batches) on the recorded
// cases, and with rng on fresh items too.
func runBatches(ctx context.Context, moduleDir string, m *core.Manifest, all, custom []codegen.BatchPlan, cases []core.Case, mopts mismatch.Options, rng *recording.Rng) ([]batchTally, error) {
	var jobs []jsonv.Value
	type ref struct {
		plan  int // into tallies
		group batchGroup
		n     int // the group's number among the plan's groups, or its error case's
	}
	var refs []ref
	tallies := make([]batchTally, len(custom))
	for ci, p := range custom {
		tallies[ci].plan = p
		pi := 0
		for i, q := range all {
			if q.Batch == p.Batch {
				pi = i
			}
		}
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
		if rng != nil {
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
		}
		groupN, errorN := 0, 0
		for _, g := range groups {
			jobs = append(jobs, jsonv.ObjectValue(
				jsonv.Member{Key: "batch", Value: jsonv.IntValue(int64(pi))},
				jsonv.Member{Key: "items", Value: jsonv.ArrayValue(g.items...)},
				jsonv.Member{Key: "fixed", Value: jsonv.ArrayValue(g.fixed...)},
				jsonv.Member{Key: "fresh", Value: jsonv.BoolValue(g.fresh)},
			))
			n := groupN
			switch {
			case g.single:
				n = errorN
				errorN++
			case !g.fresh:
				groupN++
			}
			refs = append(refs, ref{ci, *g, n})
		}
	}
	if len(jobs) == 0 {
		return tallies, nil
	}

	answers, err := runBatchProgram(ctx, moduleDir, m, jobs)
	if err != nil {
		return nil, err
	}
	str := func(key, value string) jsonv.Member { return jsonv.Member{Key: key, Value: jsonv.StringValue(value)} }
	for k, r := range refs {
		t := &tallies[r.plan]
		p := t.plan
		name := p.Class
		other := shownArgs(r.group.fixed)
		// bad keeps a mismatch: msg for gate, and fields (a "kind" first, when there is one)
		// for diff; a fresh item's mismatch has no fields, diff runs no fresh items.
		bad := func(msg string, fields ...jsonv.Member) {
			t.mismatches = append(t.mismatches, msg)
			if fields == nil {
				return
			}
			ms := []jsonv.Member{str("fn", p.Func.Export.Name), str("index", p.Index)}
			if fields[0].Key == "kind" {
				ms = append(ms, fields[0])
				fields = fields[1:]
			}
			if r.group.single {
				ms = append(ms, jsonv.Member{Key: "error_case", Value: jsonv.IntValue(int64(r.n))})
			} else {
				ms = append(ms, jsonv.Member{Key: "group", Value: jsonv.IntValue(int64(r.n))})
			}
			t.structured = append(t.structured, jsonv.ObjectValue(append(ms, fields...)...))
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
				bad(fmt.Sprintf("%s(fresh | %s): %s", name, other, msg.Str()))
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
						bad(fmt.Sprintf("%s(%s | %s): expected %s, got %s", name, item, other, want.OK.String(), results[slot].String()),
							str("item", item), str("other_args", other), str("expected", want.OK.String()), str("actual", results[slot].String()))
					}
				case want.OK != nil:
					t.failed++
					bad(fmt.Sprintf("%s(%s | %s): expected %s, got %s", name, item, other, want.OK.String(), shownAnswer(run)),
						str("item", item), str("other_args", other), str("expected", want.OK.String()), str("actual", shownAnswer(run)))
				default:
					if batchErrorsAgree(m.Language, want, run, mopts) {
						t.passed++
					} else {
						t.failed++
						bad(fmt.Sprintf("%s(%s | %s): expected the error %s, got %s", name, item, other, shownError(want), shownAnswer(run)),
							str("item", item), str("other_args", other), str("expected", "the error "+shownError(want)), str("actual", shownAnswer(run)))
					}
				}
				slot++
			}
			if length, ok := a.Get("length"); ok {
				bad(fmt.Sprintf("%s(%s): %s", name, other, length.Str()),
					str("other_args", other), str("expected", fmt.Sprintf("%d results", len(r.group.items))), str("actual", length.Str()))
			}
		}
		if checks, ok := a.Get("rank_checks"); ok {
			n, _ := checks.Int()
			t.rankChecks += int(n)
			rankBad, _ := a.Get("rank_bad")
			for _, msg := range rankBad.Items() {
				t.rankFailed++
				fields := []jsonv.Member{str("kind", "rank"), str("other_args", other)}
				if sm := rankMessage.FindStringSubmatch(msg.Str()); sm != nil {
					fields = append(fields, str("min", sm[1]), str("expected", sm[2]), str("actual", sm[3]))
				} else {
					fields = append(fields, str("actual", msg.Str()))
				}
				bad(fmt.Sprintf("%s(%s): %s", name, other, msg.Str()), fields...)
			}
		}
	}
	return tallies, nil
}

// tooManyLeftOut is whether the cases a batch's types cannot hold are more than a tenth of the
// recorded ones: such a batch proves little, as Maskito's 80 error cases of 3,347 said "80/80 match".
func tooManyLeftOut(skipped, compared int) bool { return skipped*10 > compared+skipped }

// rankMessage reads a rank mismatch of the check program: its min, expected and actual.
var rankMessage = regexp.MustCompile(`^rank\(min=(.*?)\): expected (\[[^\]]*\]), got (.*)$`)

// batchCheck runs gate's batch check: every index of the port's own, on the recorded cases and
// on fresh items. nil when no batch runs an index of the port's own.
func batchCheck(ctx context.Context, moduleDir string, m *core.Manifest, cases []core.Case, opts Options) *Check {
	plans, err := codegen.PlanBatches(m)
	if err != nil {
		c := Check{Name: "batch", Status: Fail, Detail: err.Error(), Fix: fmt.Sprintf("fix the batch in %s, or drop it, then `%s refresh %s`", core.ManifestFile, core.Name, moduleDir)}
		return &c
	}
	if len(plans) == 0 {
		return nil
	}
	custom, bad := customBatches(moduleDir, plans)
	if bad != nil {
		return bad
	}
	if len(custom) == 0 {
		return nil
	}
	seed := uint64(time.Now().UnixNano())
	if opts.HeldOutSeed != nil {
		seed = *opts.HeldOutSeed
	}
	mopts := mismatch.Options{FloatTolerance: m.FloatTolerance, IgnoreKeyOrder: m.IgnoreKeyOrder, Messages: m.Messages}
	tallies, err := runBatches(ctx, moduleDir, m, plans, custom, cases, mopts, recording.NewRng(seed^0xba7c4))
	if err != nil {
		c := Check{Name: "batch", Status: Fail, Detail: "the batch check could not run: " + lastLines(err.Error(), 15),
			Fix: fmt.Sprintf("fix the error above, then `%s gate %s` again", core.Name, moduleDir)}
		return &c
	}
	passed := true
	var lines, shown []string
	for _, t := range tallies {
		p := t.plan
		line := fmt.Sprintf("Batch %s (%s): %d/%d cases match across %s", p.Index, p.Func.Export.Name, t.passed, t.cases, countOf(t.groups, "group"))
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
			if tooManyLeftOut(t.skipped, t.cases) {
				line += ": more than a tenth of the recorded cases is left out, so the batch is not checked against the recording"
				passed = false
			}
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

func init() { harness.SetBatchChecker(DiffBatches) }

// DiffBatches is the batch check `diff` runs (rust-anything's `batch_check::run_or_report`):
// every index of the port's own on the recorded cases, no fresh items. A batch over the default
// index is left out: it runs the port once per item, which the recorded cases already checked.
func DiffBatches(ctx context.Context, moduleDir string, m *core.Manifest, cases []core.Case, mopts mismatch.Options) []harness.BatchDiff {
	plans, err := codegen.PlanBatches(m)
	if err != nil {
		return []harness.BatchDiff{{Function: "*", Index: "BatchIndex", Error: err.Error()}}
	}
	if len(plans) == 0 {
		return nil
	}
	custom, bad := customBatches(moduleDir, plans)
	if bad != nil {
		return []harness.BatchDiff{{Function: "*", Index: "BatchIndex", Error: bad.Detail}}
	}
	if len(custom) == 0 {
		return nil
	}
	tallies, err := runBatches(ctx, moduleDir, m, plans, custom, cases, mopts, nil)
	if err != nil {
		detail := lastLines(err.Error(), 15)
		summary, _, _ := strings.Cut(detail, "\n")
		out := make([]harness.BatchDiff, len(custom))
		for i, p := range custom {
			out[i] = harness.BatchDiff{Function: p.Func.Export.Name, Index: p.Index, Error: summary}
			if i == 0 {
				out[i].Error = detail
			}
		}
		return out
	}
	out := make([]harness.BatchDiff, len(tallies))
	for i, t := range tallies {
		out[i] = harness.BatchDiff{
			Function: t.plan.Func.Export.Name, Index: t.plan.Index,
			Groups: t.groups, Cases: t.cases, Passed: t.passed, Failed: t.failed,
			RankChecks: t.rankChecks, RankPassed: t.rankChecks - t.rankFailed, RankFailed: t.rankFailed,
			Mismatches: t.structured,
		}
	}
	return out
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
// rules diff compares errors with (the language's Language.ErrorTextAgrees). A panic never
// agrees.
func batchErrorsAgree(lang core.Lang, want core.Case, run jsonv.Value, o mismatch.Options) bool {
	got, ok := run.Get("error")
	if !ok || want.Error == nil {
		return false
	}
	l, ok := Languages.Lookup(lang)
	return ok && l.ErrorTextAgrees(want, got.Str(), o)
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
	out, err := answersOf(stdout.Bytes())
	if err != nil || len(out.Items()) != len(jobs) {
		return nil, fmt.Errorf("the batch check program answered %d bytes that are not one answer per job (%v)\n%s", stdout.Len(), err, stderr.String())
	}
	return out.Items(), nil
}

// answersOf reads the program's answers, the JSON array it writes last: what the port printed
// before it (an index's Run may print, rust-anything's batch check allows it) is skipped.
func answersOf(stdout []byte) (jsonv.Value, error) {
	out, err := jsonv.Parse(stdout)
	if err == nil {
		return out, nil
	}
	for i := 1; i < len(stdout); i++ {
		if stdout[i] != '[' {
			continue
		}
		if v, e := jsonv.Parse(stdout[i:]); e == nil && v.Kind() == jsonv.Array {
			return v, nil
		}
	}
	return out, err
}
