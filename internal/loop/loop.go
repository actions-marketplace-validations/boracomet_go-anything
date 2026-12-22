// Package loop is `go`, the hot-path loop in one command (rust-anything's `go.rs`; a Go package
// cannot be called `go`): profile the workload, bridge the outermost portable hot function,
// record it with the calls the workload makes, hand the port to an agent, then build, diff, gate
// and bench it, and switch it on with `enable` only when every case matches, gate passes and the
// port is not slower as its callers call it. Run it again after porting by hand: every finished
// step is kept (the port module, a recording that is not stale, a port with no stubs left).
package loop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/agentruns"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/fromtests"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/profile"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
	"github.com/boracomet/go-anything/internal/walk"
)

// DefaultMinCases is the bar under which a recording says too little: a port checked against a
// dozen cases, half of them exceptions, says nothing about the original.
const DefaultMinCases = 20

// DefaultRounds is how many agent turns `go --agent` takes by default.
const DefaultRounds = 3

// Options are `go`'s flags.
type Options struct {
	Root    string
	Command []string
	Lang    core.Lang
	// Agent is `claude`, `codex`, or a command that reads the prompt on stdin; empty stops at the
	// task.
	Agent string
	// Function is ported instead of the profile's pick.
	Function string
	// Count is the number of generated cases per function.
	Count int
	// Rounds are agent turns: the first port, then one per failed diff or gate; nil is the
	// default, DefaultRounds.
	Rounds *int
	// MinCases is the number of recorded cases that did not throw, at least, before the port goes
	// to an agent or is switched on.
	MinCases int
	// StopOnRepeat ends an agent run at two consecutive complete failed comparisons with
	// identical mismatches, port source and built library (`--stop-on-repeat`; needs Agent).
	StopOnRepeat bool
	// Progress receives each step as `go: <step>` (stderr on the command line); the agent's and
	// the workload's output go there too.
	Progress io.Writer
	// Version is the go-anything version written to the audit log.
	Version string
}

// Stage is where a run stopped.
type Stage string

const (
	// WaitingForPort: the task is written; port port/port.go and run `go` again.
	WaitingForPort Stage = "waiting_for_port"
	// Mismatch: recorded cases still differ after the agent's turns.
	Mismatch Stage = "mismatch"
	// GateFailed: every case matches but a gate check fails.
	GateFailed Stage = "gate_failed"
	// Thin: too few recorded cases that did not throw to trust a port against.
	Thin Stage = "thin"
	// On: everything passed and the unit is switched on.
	On Stage = "on"
	// Passed: everything passed; the unit is switched with the shadow module instead.
	Passed Stage = "passed"
	// Slower: everything matches, but `bench` times the port slower than the original as its
	// callers call it, so it stays off.
	Slower Stage = "slower"
)

// Verdict says whether a stage is an answer of "no": the command then exits 1.
func (s Stage) Verdict() bool {
	switch s {
	case Mismatch, GateFailed, Slower, Thin:
		return true
	}
	return false
}

// Outcome is what a run did and where it stopped.
type Outcome struct {
	Stage     Stage           `json:"stage"`
	Pick      Pick            `json:"pick"`
	ModuleDir string          `json:"module_dir"`
	Task      string          `json:"task"`
	Cases     *int            `json:"cases,omitempty"`
	Matched   *int            `json:"matched,omitempty"`
	Recording *RecordingFacts `json:"recording,omitempty"`
	// Speedup is `bench`'s geometric-mean speedup, call included, once every check passed.
	Speedup      *float64 `json:"speedup,omitempty"`
	FailedChecks []string `json:"failed_checks"`
	Steps        []string `json:"steps"`
	Next         string   `json:"next"`
}

// saved is last-go.json: the outcome with the stamp of the port it ran on.
type saved struct {
	state.Stamp
	*Outcome
}

func intp(n int) *int { return &n }

// Run is `go`.
func Run(ctx context.Context, opts Options) (*Outcome, error) {
	if opts.Rounds != nil && *opts.Rounds < 1 {
		return nil, errors.New("`--rounds` must be at least 1")
	}
	if opts.Rounds != nil && opts.Agent == "" {
		return nil, errors.New("`--rounds` needs `--agent`: rounds are agent turns")
	}
	if opts.StopOnRepeat && opts.Agent == "" {
		return nil, errors.New("`--stop-on-repeat` needs `--agent`")
	}
	if opts.Count <= 0 {
		opts.Count = 200
	}
	if opts.MinCases < 0 {
		opts.MinCases = DefaultMinCases
	}
	if opts.Progress == nil {
		opts.Progress = os.Stderr
	}
	if opts.Version == "" {
		opts.Version = "dev"
	}
	var steps []string
	say := func(line string) {
		fmt.Fprintf(opts.Progress, "go: %s\n", line)
		steps = append(steps, line)
	}

	report, err := profile.ProfileFor(ctx, "go", opts.Root, opts.Command, opts.Lang)
	if err != nil {
		return nil, err
	}
	root, err := walk.ResolveRoot(opts.Root)
	if err != nil {
		return nil, err
	}
	lang := report.Language
	pick, err := choose(report, opts.Function)
	if err != nil {
		return nil, err
	}
	say(fmt.Sprintf("profiled `%s` (%.0f ms): porting `%s` (%s:%d), %s",
		strings.Join(opts.Command, " "), float64(report.TotalMs), pick.Function, pick.File, pick.Line, pick.Why))

	name := ModuleName(pick.Function)
	moduleDir := filepath.Join(root, core.GoDir, name)
	if _, err := os.Stat(filepath.Join(moduleDir, core.ManifestFile)); err == nil {
		m, err := core.ReadManifest(moduleDir)
		if err != nil {
			return nil, err
		}
		if err := checkKept(moduleDir, m, pick); err != nil {
			return nil, err
		}
		say("kept the port module at " + moduleDir)
	} else {
		keep, err := others(root, lang, pick.File, pick.Function)
		if err != nil {
			return nil, err
		}
		var batch []string
		if pick.Batch != nil {
			batch = []string{*pick.Batch}
		}
		out, err := bridge.Bridge(bridge.Options{Root: root, Unit: pick.File, Lang: lang, Out: moduleDir, Name: name, Keep: keep, Batch: batch})
		if err != nil {
			return nil, err
		}
		var names []string
		for _, e := range out.Manifest.Exports {
			names = append(names, e.Name)
		}
		say(fmt.Sprintf("bridged %s (%s) at %s", strings.Join(names, ", "), out.Manifest.Kind, out.ModuleDir))
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}

	var facts RecordingFacts
	if _, err := os.Stat(filepath.Join(moduleDir, core.CasesFile)); err != nil || recording.Stale(moduleDir, m) != "" {
		captured := 0
		inputs := ""
		c, err := fromtests.Run(moduleDir, opts.Command)
		if err != nil {
			return nil, err
		}
		defer c.Remove()
		if err := fromtests.Publish(moduleDir, c.Inputs); err != nil {
			return nil, err
		}
		captured = c.Calls()
		say(capturedLine(captured))
		if captured == 0 {
			if why := compiledFrom(report, pick.File); why != "" {
				say(why)
			}
		}
		if notice := c.CappedNotice(); notice != "" {
			say(notice)
		}
		if captured > 0 {
			inputs = c.Inputs
		}
		rec, err := harness.Record(ctx, moduleDir, harness.RecordOptions{Cases: opts.Count, Inputs: inputs})
		if err != nil {
			if hint := recordFromCompiled(report, pick.File, moduleDir, root, err); hint != "" {
				return nil, fmt.Errorf("%w\n%s", err, hint)
			}
			return nil, err
		}
		facts = RecordingFacts{Cases: rec.Cases, Generated: intp(max(rec.Cases-captured, 0)), Threw: rec.Errors}
		if captured > 0 {
			facts.Captured = intp(captured)
		}
		say(recordedLine(facts))
		if rec.PersonalData != nil {
			say("Warning: " + rec.PersonalData.Warning + ".")
		}
	} else {
		// A recording kept from an earlier run is believed only while it is the one `record`
		// wrote: a missing fingerprint file or an edited case is not "kept", it is refused.
		var problems []string
		if why := recording.CasesTampered(moduleDir); why != "" {
			problems = append(problems, why)
		}
		if _, err := os.Stat(filepath.Join(moduleDir, core.RecordedFromFile)); err != nil {
			problems = append(problems, core.RecordedFromFile+" is missing, so the recording cannot be verified: record again")
		}
		if len(problems) > 0 {
			return nil, fmt.Errorf("the recorded cases in %s cannot be kept:\n%s", moduleDir, strings.Join(problems, "\n"))
		}
		facts = keptFacts(moduleDir)
		say(fmt.Sprintf("kept the recorded cases (%s, %d threw in the original)", count(facts.Cases, "case"), facts.Threw))
	}

	taskPath := filepath.Join(moduleDir, TaskFile)
	outcome := func(stage Stage, cases, matched *int, failed []string, next string) *Outcome {
		if failed == nil {
			failed = []string{}
		}
		o := &Outcome{Stage: stage, Pick: *pick, ModuleDir: moduleDir, Task: taskPath, Cases: cases, Matched: matched,
			Recording: &facts, FailedChecks: failed, Steps: steps, Next: next}
		state.Save(moduleDir, state.LastGo, saved{state.NewStamp(moduleDir, "go"), o})
		return o
	}

	okCases := max(facts.Cases-facts.Threw, 0)
	if okCases < opts.MinCases {
		return outcome(Thin, intp(facts.Cases), nil,
			[]string{fmt.Sprintf("%s recorded (%d threw in the original), %d that did not; at least %d are needed: a port checked against so few says little about it.",
				count(facts.Cases, "case"), facts.Threw, okCases, opts.MinCases)},
			fmt.Sprintf("Record more inputs for `%s`: `%s record %s --inputs <file>` with JSONL cases {\"fn\": \"%s\", \"args\": [...]} that do not throw (real arguments from the workload, edge cases), or a higher `--count`, then run the same `go` again. `--min-cases` lowers the bar when the function has few possible inputs.",
				pick.Function, core.Name, shownPath(moduleDir), pick.Function)), nil
	}

	if returned := gate.ReturnedInstances(moduleDir, m); len(returned) > 0 {
		// No port can pass that check, so no agent is asked for one.
		if on, err := enable.IsEnabled(moduleDir); err == nil && !on {
			return outcome(GateFailed, intp(facts.Cases), nil, []string{"gate check `instance results` fails: " + gate.InstancesDetail(returned)},
				fmt.Sprintf("Leave `%s` in the original: no port can give its callers the class. Run `%s go` with `--function` for another function, or move the part that computes the value into a function of its own and port that one.",
					pick.Function, core.Name)), nil
		}
	}

	task := Task(root, moduleDir, pick, opts.Command)
	if err := os.WriteFile(taskPath, []byte(task), 0o644); err != nil {
		return nil, fmt.Errorf("writing %s: %w", taskPath, err)
	}

	prompt := task
	rounds := 0
	if opts.Agent != "" {
		rounds = DefaultRounds
		if opts.Rounds != nil {
			rounds = *opts.Rounds
		}
	}
	round := 0
	recordRun := func(e agentruns.Entry) {
		e.Function, e.Language = pick.Function, string(m.Language)
		if err := agentruns.Record(moduleDir, opts.Version, e); err != nil {
			say("the agent's usage could not be recorded: " + err.Error())
		}
	}
	previousKey := ""
	needPort := len(stubs(moduleDir)) > 0
	portFile := filepath.Join(moduleDir, core.PortFile)
	var cases, matched int
	for {
		if needPort {
			if opts.Agent == "" || round >= rounds {
				say("wrote " + taskPath)
				agent := ""
				if round > 0 {
					agent = opts.Agent
				}
				failed, next := waitingForPort(pick.Function, portFile, taskPath, agent, round)
				return outcome(WaitingForPort, nil, nil, failed, next), nil
			}
			if gate.BaselineLost(moduleDir) {
				return outcome(GateFailed, nil, nil,
					[]string{fmt.Sprintf("%s is missing although the last gate here had it, so tests `%s` removes would not be noticed.", gate.BaselineFile, opts.Agent)},
					fmt.Sprintf("Restore the file, or ask the owner of the port to run `%s gate %s --accept-missing-baseline \"<reason>\"`, then run the same `%s go` again. The port was not handed to `%s`.",
						core.Name, shownPath(moduleDir), core.Name, opts.Agent)), nil
			}
			round++
			say(fmt.Sprintf("handing the port to `%s` (turn %d of %d)", opts.Agent, round, rounds))
			st, used, err := handOver(opts.Agent, moduleDir, prompt, opts.Progress)
			used.Round = round
			if used.Agent != "" {
				recordRun(used)
			}
			if err != nil {
				return nil, err
			}
			if !st.Success() {
				return nil, fmt.Errorf("`%s` failed (%s)", opts.Agent, st)
			}
			if left := stubs(moduleDir); len(left) > 0 {
				say("the agent left stubs in " + core.PortFile)
				previousKey = ""
				prompt = task + "\n\n" + core.PortFile + " still has `panic(\"" + core.StubMarker + ": ...\")` stubs or functions that only panic (" +
					strings.Join(left, ", ") + "). Finish them.\n"
				continue
			}
		}
		checked, err := check(ctx, moduleDir, opts.Version, say)
		if err != nil {
			return nil, err
		}
		if len(checked.problems) == 0 {
			cases, matched = checked.cases, checked.matched
			break
		}
		repeated := opts.StopOnRepeat && checked.key != "" && checked.key == previousKey
		previousKey = ""
		if opts.StopOnRepeat {
			previousKey = checked.key
		}
		if repeated && round < rounds {
			say(fmt.Sprintf("stopped after %d agent turns: two consecutive checks found the same failure on the same port and library", round))
			return outcome(Mismatch, intp(checked.cases), intp(checked.matched), checked.problems,
				fmt.Sprintf("No progress. Inspect the mismatch in %s before retrying. The unit stays off.", shownPath(moduleDir))), nil
		}
		if round >= rounds {
			stage := checked.stage
			if stage == "" {
				stage = GateFailed
				if checked.matched < checked.cases {
					stage = Mismatch
				}
			}
			return outcome(stage, intp(checked.cases), intp(checked.matched), checked.problems,
				fmt.Sprintf("Fix the port (%s), then run the same `%s go` again. The unit stays off.", taskPath, core.Name)), nil
		}
		prompt = task + "\n\nYour last port does not pass yet. Fix it:\n\n" + strings.Join(checked.problems, "\n\n") + "\n"
		needPort = true
	}

	if round > 0 {
		recordRun(agentruns.Entry{Finished: true})
	}
	rows, err := harness.Bench(ctx, moduleDir, core.BenchOptions{MinMs: 200})
	if err != nil {
		return nil, err
	}
	speedup := harness.VerdictOf(rows, m.Language).Speedup
	say(fmt.Sprintf("bench: %s as its callers call it, call included", harness.SpeedPhrase(speedup)))
	if speedup < 1 {
		o := outcome(Slower, intp(cases), intp(matched), nil, SlowerAdvice(pick, speedup))
		o.Speedup = &speedup
		state.Save(moduleDir, state.LastGo, saved{state.NewStamp(moduleDir, "go"), o})
		return o, nil
	}

	var o *Outcome
	if enable.Supported(m) == nil {
		on, err := enable.Enable(moduleDir, enable.Options{})
		if err != nil {
			return nil, err
		}
		if lerr := enable.Log(moduleDir, "go", on, audit.Entry{Cases: &audit.Count{Matched: matched, Total: cases}}); lerr != nil {
			say("the audit log could not be written: " + lerr.Error())
		}
		verb := "run"
		if len(on.Functions) == 1 {
			verb = "runs"
		}
		say(fmt.Sprintf("switched on: %s %s in Go now (%s); `%s disable %s` turns it off",
			strings.Join(on.Functions, ", "), verb, strings.Join(on.Files, ", "), core.Name, shownPath(moduleDir)))
		o = outcome(On, intp(cases), intp(matched), nil,
			fmt.Sprintf("Measure it: `%s report %s` writes REPORT.md and card.svg.", core.Name, shownPath(moduleDir)))
	} else {
		o = outcome(Passed, intp(cases), intp(matched), nil,
			fmt.Sprintf("Every case matches and gate passes. Switch it in with the shadow module (`%s shadow %s`), then `%s report` it.",
				core.Name, shownPath(moduleDir), core.Name))
	}
	o.Speedup = &speedup
	state.Save(moduleDir, state.LastGo, saved{state.NewStamp(moduleDir, "go"), o})
	return o, nil
}

// shownPath is path relative to the working folder when it is under it.
func shownPath(path string) string {
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return path
}

// SlowerAdvice is what to do when every case matches but the port, called as its callers call
// it, loses.
func SlowerAdvice(p *Pick, speedup float64) string {
	caller := "its caller"
	if p.Caller != nil {
		caller = fmt.Sprintf("`%s` (%s)", p.Caller[0], p.Caller[1])
	}
	lost := harness.SpeedPhrase(speedup)
	if p.Batch != nil {
		return fmt.Sprintf("Every case matches, but called once per item the port is %s than the original, so it stays off. "+
			"The speed is in the batch: in %s, build `%sBatch` once over the items and call it per query (the wrapper lists its methods), "+
			"or port %s with it. Then `%s enable` and `%s report`.",
			lost, caller, codegen.GoExported(batchFunction(p)), caller, core.Name, core.Name)
	}
	return fmt.Sprintf("Every case matches, but the port is %s than the original as %s calls it: each call into Go costs more than its work. "+
		"It stays off. Port %s with it (`%s go --function <name>`), or keep it in the original.", lost, caller, caller, core.Name)
}

// batchFunction is the function of the pick's batch spec (`function:param`).
func batchFunction(p *Pick) string {
	if p.Batch == nil {
		return p.Function
	}
	if f, _, ok := strings.Cut(*p.Batch, ":"); ok && f != "" {
		return f
	}
	return p.Function
}

// checkKept refuses a port module of this name that ports another file or lacks the function: a
// function of the same name in another file would otherwise reuse the first one's module and
// recorded cases.
func checkKept(moduleDir string, m *core.Manifest, p *Pick) error {
	norm := func(s string) string { return strings.TrimPrefix(filepath.ToSlash(s), "./") }
	if norm(m.Unit) != norm(p.File) {
		return fmt.Errorf("%s ports %s, not %s: a function of the same name in another file does not share its port module or its recorded cases. Move that module aside, or port the function you meant with `--function`",
			moduleDir, m.Unit, p.File)
	}
	var names []string
	for _, e := range m.Exports {
		if e.Name == p.Function {
			return nil
		}
		names = append(names, e.Name)
	}
	return fmt.Errorf("%s exists for other functions (%s); move it aside or pass --function", moduleDir, strings.Join(names, ", "))
}

// others are the other exported functions and classes of the file, kept in the original so the
// port module ports one. A function `bridge` keeps in the original anyway is left to `bridge`,
// which records its own reason.
func others(root string, lang core.Lang, file, function string) ([]string, error) {
	p, err := core.PluginFor(lang)
	if err != nil {
		return nil, err
	}
	ux, err := p.Exports(root, file)
	if err != nil {
		return nil, err
	}
	var out []string
	add := func(name string) {
		if name != function {
			out = append(out, name+": not hot in the profiled run; `go` ports one function")
		}
	}
	for _, e := range ux.Exports {
		add(e.Name)
	}
	for _, c := range ux.Classes {
		add(c.Name)
	}
	return out, nil
}

type checkResult struct {
	cases, matched int
	problems       []string
	stage          Stage
	// key identifies a complete failed comparison (retryKey); "" when there is none.
	key string
}

// check builds, diffs and gates: the cases, how many match, and what still fails.
func check(ctx context.Context, moduleDir, version string, say func(string)) (*checkResult, error) {
	// A batch uses the port's own index once the port defines one: refresh before building.
	if m, err := core.ReadManifest(moduleDir); err == nil && len(m.Batches) > 0 {
		if _, err := bridge.Refresh(moduleDir); err != nil {
			say("refresh failed")
			return &checkResult{problems: []string{fmt.Sprintf("`%s refresh` fails:\n%s", core.Name, err)}, stage: GateFailed}, nil
		}
	}
	if _, err := build.Build(ctx, moduleDir); err != nil {
		say("the build failed")
		return &checkResult{problems: []string{"The build fails:\n" + err.Error()}, stage: GateFailed}, nil
	}
	d, err := harness.Diff(ctx, moduleDir, core.DiffOptions{})
	if err != nil {
		return nil, err
	}
	say(diffLine(d))
	if d.Failed > 0 || len(d.Missing) > 0 || d.Total == 0 {
		r := &checkResult{cases: d.Total, matched: d.Passed, problems: []string{differences(d)}, stage: Mismatch}
		if m, err := core.ReadManifest(moduleDir); err == nil {
			r.key = retryKey(moduleDir, m, d)
		}
		return r, nil
	}
	if d.Accepted > 0 {
		// A difference somebody accepted is a decision for a person; the port is not switched on
		// over it, and an agent that wrote the entries does not get to make it.
		return &checkResult{cases: d.Total, matched: d.Passed - min(d.Accepted, d.Passed), stage: Mismatch, problems: []string{fmt.Sprintf(
			"%d of %d cases are accepted as known differences (%s), not matches: `go` does not switch a unit on over them. Make the port match, or read the entries and run `%s gate` with `--accept-known-diffs %d` and `enable` yourself. Do not create or edit %s.",
			d.Accepted, d.Total, core.KnownDiffsFile, core.Name, d.Accepted, core.KnownDiffsFile)}}, nil
	}
	gopts := gate.DefaultOptions()
	gopts.Version = version
	g, err := gate.Run(ctx, moduleDir, gopts, gate.DefaultDeps())
	if err != nil {
		return nil, err
	}
	var failed []string
	for _, c := range g.Checks {
		if !c.Passed() {
			failed = append(failed, fmt.Sprintf("gate check `%s` fails: %s", c.Name, c.Detail))
		}
	}
	say(gateLine(len(failed)))
	r := &checkResult{cases: d.Total, matched: d.Passed, problems: failed}
	if len(failed) > 0 {
		r.stage = GateFailed
	}
	return r, nil
}

// compiledFrom is why no call was captured when the workload runs a script compiled from the
// picked file: calls are captured in the source, which that run never loads. "" when it runs no
// such script.
func compiledFrom(report *profile.Report, file string) string {
	scripts := compiledScripts(report, file)
	if len(scripts) == 0 {
		return ""
	}
	return fmt.Sprintf("the workload runs `%s`, compiled from `%s`, and calls are captured in `%s` itself, "+
		"so none were seen: to record real calls, run the workload from the source (for example through `npx tsx`)",
		strings.Join(scripts, "`, `"), file, file)
}

// compiledScripts are the scripts the workload ran that were compiled from file.
func compiledScripts(report *profile.Report, file string) []string {
	var scripts []string
	for _, m := range report.SourceMaps {
		for _, s := range m.Sources {
			if s == file {
				scripts = append(scripts, m.Script)
				break
			}
		}
	}
	return scripts
}

// recordFromCompiled is what to run when Node could not load the picked TypeScript source (a
// CommonJS package with `export` in its `.ts` files) while the workload ran a script compiled
// from it: record that script, as the workload runs it. "" when the error is another one or no
// single script is known.
func recordFromCompiled(report *profile.Report, file, moduleDir, root string, err error) string {
	text := err.Error()
	if !(strings.Contains(text, "Failed to load the ES module") ||
		strings.Contains(text, "Unexpected token 'export'") ||
		strings.Contains(text, "Cannot use import statement outside a module")) {
		return ""
	}
	scripts := compiledScripts(report, file)
	if len(scripts) != 1 {
		return ""
	}
	script := scripts[0]
	if !filepath.IsAbs(script) {
		script = filepath.Join(root, filepath.FromSlash(script))
	}
	return fmt.Sprintf("Node could not load `%s` as it is: the workload runs `%s`, compiled from it. Record from that script, "+
		"then run `go` again (it keeps the recording): `%s record %s --module %s`",
		file, scripts[0], core.Name, shownPath(moduleDir), shownPath(script))
}
