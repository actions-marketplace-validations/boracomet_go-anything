// Package selftest asks whether the checking itself catches what it claims to catch.
//
// In a scratch folder a tiny built-in original is bridged and recorded. Then deliberately wrong
// ports are planted one after another, and `diff` (and, when `diff` passes, `gate`) must refuse
// each of them; the recording is tampered with and `gate` must notice; and one correct port
// must pass. The result is a table of planted bug against caught or not caught. It is
// rust-anything's `selftest.rs`.
//
// A bug is "caught" only when the check meant to refuse it does: a hard-coded table of the
// recorded results has to fail `literals`, not merely a build, so each row names the check it
// expects. Rows that are not caught by design are listed as known gaps with the reason, and
// `strict` turns them into failures.
//
// The rows whose refusal comes from replaying cases against the built port need the harness
// (core.Harness). Without it they are not counted as caught: they end as `UNEXPECTED` and the
// selftest fails, saying the harness is missing.
package selftest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// Schema is the `schema` field of the JSON report.
const Schema = "go-anything/selftest@1"

// Recorder is what a harness may offer besides core.Harness: recording the built-in original by
// running it. Without it selftest writes the recording of its own original from a model of it.
type Recorder interface {
	Record(moduleDir string, count int) error
}

// Options say what to run and where to find the other areas.
type Options struct {
	// Langs to test; every supported one when empty.
	Langs []core.Lang
	// Keep leaves the scratch folder in place and reports where it is.
	Keep bool
	// Strict counts a known gap as a failure.
	Strict bool
	// Only runs the planted bugs with these ids; all of them when empty.
	Only []string
	// Progress is called with a line of progress before each planted bug runs.
	Progress func(string)
	// Harness finds the harness; core.TheHarness when nil.
	Harness func() (core.Harness, error)
	// HeldOutCases is how many fresh inputs per function gate tries; 100 when 0.
	HeldOutCases int
	// Gate runs gate on a module: gate.Run with its defaults when nil.
	Gate func(ctx context.Context, moduleDir string, opts gate.Options, deps gate.Deps) (*gate.Outcome, error)
	// GateDeps are the dependencies handed to gate besides the harness.
	GateDeps gate.Deps
	// Version is written to the audit log of the scratch repositories.
	Version string
}

// Status is how one row ended.
type Status string

const (
	// Caught: `diff` or `gate` refused the planted bug, by the check it was expected to.
	Caught Status = "caught"
	// NotCaught: nothing refused it.
	NotCaught Status = "not-caught"
	// KnownGap: not caught, and documented as not caught.
	KnownGap Status = "known-gap"
	// Passed: the correct port passed.
	Passed Status = "passed"
	// Failed: the correct port was refused.
	Failed Status = "failed"
	// Unexpected: something refused it, but not the check that is meant to, or the row could not
	// run (the harness is missing).
	Unexpected Status = "unexpected"
)

// Row is one planted bug and what became of it.
type Row struct {
	Language string `json:"language"`
	// ID is the stable id of the planted bug.
	ID  string `json:"id"`
	Bug string `json:"bug"`
	// Status is how it ended.
	Status Status `json:"status"`
	// By is the command and checks that refused it (`diff`, `gate: literals`), or what answered
	// instead.
	By     string `json:"by"`
	Detail string `json:"detail"`
}

// NotRun is a language that was not tried, and why.
type NotRun struct {
	Language string `json:"language"`
	Reason   string `json:"reason"`
}

// Report is what selftest found.
type Report struct {
	Schema string   `json:"schema"`
	Passed bool     `json:"passed"`
	Strict bool     `json:"strict"`
	Rows   []Row    `json:"rows"`
	NotRun []NotRun `json:"not_run"`
	// Notes are what the verdict leaned on: a plugin that could not read the built-in original, a
	// recording written from a model.
	Notes []string `json:"notes,omitempty"`
	// HarnessMissing is why the harness could not be used, when it could not; the rows that need
	// it are not counted as caught.
	HarnessMissing string `json:"harness_missing,omitempty"`
	// Scratch is the scratch folder, when Keep left it behind.
	Scratch string `json:"scratch,omitempty"`
}

// Count is how many rows ended with the status.
func (r *Report) Count(s Status) int {
	n := 0
	for _, row := range r.Rows {
		if row.Status == s {
			n++
		}
	}
	return n
}

// IDs are the ids of the planted bugs, in the order they run.
func IDs() []string {
	ids := make([]string, len(plants))
	for i, p := range plants {
		ids[i] = p.id
	}
	return ids
}

// Run plants every bug in every language and reports which were caught.
func Run(ctx context.Context, opts Options) (*Report, error) {
	if opts.Harness == nil {
		opts.Harness = core.TheHarness
	}
	if opts.Gate == nil {
		opts.Gate = gate.Run
	}
	if opts.HeldOutCases == 0 {
		opts.HeldOutCases = 100
	}
	for _, id := range opts.Only {
		if !slices.Contains(IDs(), id) && !slices.Contains(KeepIDs(), id) {
			return nil, fmt.Errorf("no planted bug named `%s`; they are %s", id, strings.Join(append(IDs(), KeepIDs()...), ", "))
		}
	}
	report := &Report{Schema: Schema, Strict: opts.Strict, Rows: []Row{}, NotRun: []NotRun{}}
	candidates := opts.Langs
	if len(candidates) == 0 {
		candidates = allLangs
	}
	haveGo := onPath("go")
	// With --only naming keep plants alone, no original is bridged and recorded.
	mainPlants := len(opts.Only) == 0 || slices.ContainsFunc(opts.Only, func(id string) bool { return slices.Contains(IDs(), id) })
	var toRun []spec
	// The rows that check what bridge keeps run after a language's table, or alone when --only
	// names nothing else: then also for a language with no built-in original (C).
	var keepLangs []core.Lang
	for _, l := range candidates {
		if !mainPlants {
			if slices.ContainsFunc(keepPlants, func(p keepPlant) bool { return p.lang == l && slices.Contains(opts.Only, p.id) }) {
				keepLangs = append(keepLangs, l)
			}
			continue
		}
		s, supported := specFor(l)
		switch {
		case !supported:
			report.NotRun = append(report.NotRun, NotRun{l.DisplayName(), fmt.Sprintf("no built-in original for %s yet", l.DisplayName())})
		case !haveGo:
			report.NotRun = append(report.NotRun, NotRun{l.DisplayName(), fmt.Sprintf("go missing (%s)", l.DisplayName())})
		default:
			toRun = append(toRun, s)
		}
	}
	if len(toRun) == 0 && len(keepLangs) == 0 {
		var reasons []string
		for _, n := range report.NotRun {
			reasons = append(reasons, n.Reason)
		}
		return nil, fmt.Errorf("nothing ran: %s", strings.Join(reasons, "; "))
	}
	scratch, err := os.MkdirTemp("", "go-anything-selftest-")
	if err != nil {
		return nil, fmt.Errorf("creating the scratch folder: %w", err)
	}
	if opts.Keep {
		report.Scratch = scratch
	} else {
		defer os.RemoveAll(scratch)
	}
	if _, err := opts.Harness(); err != nil {
		report.HarnessMissing = err.Error()
	}
	for _, s := range toRun {
		if ctx.Err() != nil {
			break
		}
		rows, notes, err := runLanguage(ctx, s, scratch, opts)
		report.Notes = append(report.Notes, notes...)
		var nr *notRunError
		if errors.As(err, &nr) {
			report.NotRun = append(report.NotRun, NotRun{s.lang.DisplayName(), nr.reason})
			continue
		}
		if err != nil {
			rows = append(rows, Row{Language: s.lang.DisplayName(), ID: "setup", Bug: "bridge and record the built-in original", Status: Unexpected, By: "the selftest itself", Detail: err.Error()})
		}
		report.Rows = append(report.Rows, rows...)
		if err == nil && ctx.Err() == nil {
			report.Rows = append(report.Rows, runKeepPlants(scratch, s.lang, opts.Only, opts.Progress)...)
		}
	}
	for _, l := range keepLangs {
		if ctx.Err() != nil {
			break
		}
		report.Rows = append(report.Rows, runKeepPlants(scratch, l, opts.Only, opts.Progress)...)
	}
	if len(report.Rows) == 0 {
		var reasons []string
		for _, n := range report.NotRun {
			reasons = append(reasons, n.Reason)
		}
		return nil, fmt.Errorf("nothing ran: %s", strings.Join(reasons, "; "))
	}
	report.Passed = allClear(report.Rows, opts.Strict)
	return report, nil
}

// Every language go-anything may bridge, for the `not run` lines.
var allLangs = core.Langs

func onPath(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// jdkRuns says whether a JDK tool (`java`, `javac`) is on PATH and runs: macOS puts stubs of both
// on PATH that only ask for a JDK to be installed, which is a missing toolchain, not a broken
// selftest.
func jdkRuns(program string) bool {
	if !onPath(program) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, program, "-version").Run() == nil
}

// allClear: no planted bug got through, the correct port was not refused, nothing came out other
// than expected, and (when strict) no known gap is left open.
func allClear(rows []Row, strict bool) bool {
	for _, r := range rows {
		switch r.Status {
		case Caught, Passed:
		case KnownGap:
			if strict {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func runLanguage(ctx context.Context, s spec, scratch string, opts Options) ([]Row, []string, error) {
	say := func(line string) {
		if opts.Progress != nil {
			opts.Progress(line)
		}
	}
	say(fmt.Sprintf("%s: bridging and recording the built-in original", s.lang.DisplayName()))
	var rec Recorder
	if h, err := opts.Harness(); err == nil {
		rec, _ = h.(Recorder)
	}
	// With a harness that runs the original, its toolchain has to be there: a language whose
	// toolchain is missing is not run, and says what is missing, never passed.
	if rec != nil {
		if why := toolchainMissing(s.lang); why != "" {
			return nil, nil, &notRunError{why}
		}
	}
	m, s, notes, err := setup(ctx, scratch, s, rec)
	if err != nil {
		var be *build.Error
		if errors.As(err, &be) {
			return nil, nil, &notRunError{err.Error()}
		}
		return nil, nil, fmt.Errorf("setting up the built-in original: %w", err)
	}
	if rec != nil {
		// The wrapper's own dependencies (koffi for TS/JS) are installed by the first build: when
		// they cannot be, say what is missing instead of failing every row.
		if h, err := opts.Harness(); err == nil {
			if err := h.Build(ctx, m.dir); err != nil {
				var be *build.Error
				if errors.As(err, &be) && strings.HasPrefix(be.Step, "npm install") {
					return nil, nil, &notRunError{"the wrapper's dependencies cannot be installed: " + be.Error()}
				}
			}
		}
	}
	// The recording must hold what the planted bugs rely on.
	if !slices.ContainsFunc(strings.Split(m.cases, "\n"), isExcellent) {
		return nil, nil, errors.New("the recording holds no `excellent result` case")
	}
	if s.long > 40 {
		return nil, nil, fmt.Errorf("the recording holds a `shout` text %d bytes long, longer than the held-out inputs the generator draws", s.long-1)
	}
	var rows []Row
	for _, p := range plants {
		if len(opts.Only) > 0 && !slices.Contains(opts.Only, p.id) {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		say(fmt.Sprintf("%s: %s", s.lang.DisplayName(), p.bug))
		row, err := runRow(ctx, m, s, p, opts)
		if err != nil {
			row = Row{Language: s.lang.DisplayName(), ID: p.id, Bug: p.bug, Status: Unexpected, By: "the selftest itself", Detail: err.Error()}
		}
		rows = append(rows, row)
	}
	return rows, notes, nil
}

// notRunError says a language was not run, and why: the toolchain it needs is not here.
type notRunError struct{ reason string }

func (e *notRunError) Error() string { return e.reason }

// toolchainMissing says which program the harness needs to run the original of a language and
// cannot find, or "".
func toolchainMissing(l core.Lang) string {
	if s, ok := specFor(l); ok && s.toolchainMissing != nil {
		return s.toolchainMissing()
	}
	return ""
}

// verdict is what `diff` and `gate` said about the module as it stands.
type verdict struct {
	// refused is `diff`, or the names of the gate checks that failed; empty when nothing refused.
	refused []string
	label   string
	detail  string
	// missing: the harness is not there, so what needs it did not run.
	missing string
	// gateFailed is the gate's own failed checks, harness-missing ones included.
	passedGate bool
}

// judge builds, then asks `diff` and, if it passes, `gate`. Without the harness only gate runs,
// and the checks that needed the harness are left out of what counts as a refusal.
func judge(ctx context.Context, m *module, opts Options) (*verdict, error) {
	gateOpts := gate.DefaultOptions()
	gateOpts.HeldOutCases = opts.HeldOutCases
	seed := uint64(7)
	gateOpts.HeldOutSeed = &seed
	gateOpts.Version = opts.Version
	if gateOpts.Version == "" {
		gateOpts.Version = "selftest"
	}
	deps := opts.GateDeps
	deps.Harness = opts.Harness
	v := &verdict{}

	h, herr := opts.Harness()
	if herr == nil {
		if err := h.Build(ctx, m.dir); err != nil {
			if !errors.Is(err, core.ErrNotImplemented) {
				return nil, fmt.Errorf("the planted port does not build: %w", err)
			}
			herr = err
		}
	}
	if herr == nil {
		rep, err := h.Diff(ctx, m.dir, core.DiffOptions{})
		switch {
		case err != nil && errors.Is(err, core.ErrNotImplemented):
			herr = err
		case err != nil:
			v.refused, v.label, v.detail = []string{"diff"}, "diff", err.Error()
			return v, nil
		case !rep.OK():
			v.refused, v.label = []string{"diff"}, "diff"
			v.detail = fmt.Sprintf("%d of %d recorded cases differ", len(rep.Mismatches), rep.Total)
			if len(rep.Mismatches) > 0 {
				first := rep.Mismatches[0]
				v.detail += fmt.Sprintf("; first: %s: %s", first.Fn, first.Detail)
			}
			return v, nil
		}
	}
	out, err := opts.Gate(ctx, m.dir, gateOpts, deps)
	if err != nil {
		return nil, err
	}
	v.passedGate = out.Passed
	if herr != nil {
		v.missing = herr.Error()
	}
	var details []string
	for _, c := range out.Checks {
		if c.Passed() {
			continue
		}
		// A check that failed only because the harness is missing is not a refusal of the port.
		if herr != nil && strings.Contains(c.Detail, "harness is missing") {
			continue
		}
		v.refused = append(v.refused, c.Name)
		first, rest, _ := strings.Cut(c.Detail, "\n")
		if strings.HasSuffix(first, ":") {
			second, _, _ := strings.Cut(rest, "\n")
			first += " " + second
		}
		details = append(details, c.Name+": "+first)
	}
	switch {
	case len(v.refused) > 0:
		v.label = "gate: " + strings.Join(v.refused, ", ")
	case herr != nil:
		v.label = "nothing (the harness is missing, so build and behavior did not run)"
	default:
		v.label = "nothing (diff and gate passed)"
	}
	v.detail = strings.Join(details, "; ")
	return v, nil
}

// judgeAgain is judge, and for PowerShell judge again, up to twice, when the refusal is a driver that
// gave no answer: on GitHub's Ubuntu runners pwsh with the Go library loaded now and then dies of a
// signal on a case it answers on the next run (docs/STATUS.md). That would read as a correct port
// failing, or a documented gap closing. (A planted bug a check catches is refused for what the port
// answered, not this.)
func judgeAgain(ctx context.Context, m *module, s spec, opts Options) (*verdict, error) {
	v, err := judge(ctx, m, opts)
	for try := 0; try < 2 && err == nil && s.lang == core.LangPowerShell && driverDied(v); try++ {
		v, err = judge(ctx, m, opts)
	}
	return v, err
}

func runRow(ctx context.Context, m *module, s spec, p plant, opts Options) (Row, error) {
	row := func(st Status, by, detail string) Row {
		return Row{Language: s.lang.DisplayName(), ID: p.id, Bug: p.bug, Status: st, By: by, Detail: detail}
	}
	write := func(src string) error {
		fixed, err := s.fix(src)
		if err != nil {
			return err
		}
		return m.writePort(fixed)
	}
	if p.id == "add-known-diffs" {
		// A baseline to be "added since": the correct port passes gate first.
		if err := m.restore(); err != nil {
			return Row{}, err
		}
		if err := write(s.good()); err != nil {
			return Row{}, err
		}
		baseline, err := judgeAgain(ctx, m, s, opts)
		if err != nil {
			return Row{}, err
		}
		if !baseline.passedGate || len(baseline.refused) > 0 {
			if baseline.missing != "" {
				return row(Unexpected, "the harness is missing", "needs the record and diff harness: "+baseline.missing), nil
			}
			return Row{}, fmt.Errorf("the correct port did not pass before known-diffs.jsonl was added: %s", baseline.detail)
		}
	} else if err := m.restore(); err != nil {
		return Row{}, err
	}
	src, err := p.port(s, m.cases)
	if err != nil {
		return Row{}, err
	}
	if err := write(src); err != nil {
		return Row{}, err
	}
	if p.tamper != nil {
		if err := p.tamper(s, m); err != nil {
			return Row{}, err
		}
	}
	v, err := judgeAgain(ctx, m, s, opts)
	if err != nil {
		return Row{}, err
	}
	// What needs the harness is not judged without it: counting it as caught or as passed would
	// say more than was run.
	if v.missing != "" && p.needsHarness {
		return row(Unexpected, "the harness is missing", "needs the record and diff harness, which is not installed: "+v.missing), nil
	}
	switch p.expect.kind {
	case expectPass:
		if len(v.refused) == 0 && v.passedGate {
			return row(Passed, "gate passed", ""), nil
		}
		return row(Failed, v.label, v.detail), nil
	case expectFail:
		switch {
		case len(v.refused) == 0:
			return row(NotCaught, v.label, ""), nil
		case slices.ContainsFunc(v.refused, func(r string) bool { return slices.Contains(p.expect.by, r) }):
			return row(Caught, v.label, v.detail), nil
		}
		return row(Unexpected, v.label, fmt.Sprintf("expected %s to refuse it; %s", strings.Join(p.expect.by, " or "), v.detail)), nil
	default:
		if len(v.refused) > 0 {
			// The gap has closed: good news, and the selftest's table is out of date.
			return row(Unexpected, v.label, fmt.Sprintf("documented as not caught (%s), but it is now: %s", p.expect.why, v.detail)), nil
		}
		return row(KnownGap, "nothing (diff and gate passed)", p.expect.why), nil
	}
}

// Text is the table and the verdict, as the CLI prints them.
func Text(r *Report) string {
	var b strings.Builder
	lw, bw := len("language"), len("planted bug")
	for _, row := range r.Rows {
		lw, bw = max(lw, len(row.Language)), max(bw, len(row.Bug))
	}
	fmt.Fprintf(&b, "%-*s  %-*s  %-11s  caught by\n", lw, "language", bw, "planted bug", "result")
	names := map[Status]string{Caught: "caught", NotCaught: "NOT CAUGHT", KnownGap: "not caught", Passed: "passed", Failed: "FAILED", Unexpected: "UNEXPECTED"}
	for _, row := range r.Rows {
		fmt.Fprintf(&b, "%-*s  %-*s  %-11s  %s\n", lw, row.Language, bw, row.Bug, names[row.Status], row.By)
	}
	for _, row := range r.Rows {
		if row.Detail != "" {
			fmt.Fprintf(&b, "\n%s / %s: %s\n", row.Language, row.ID, row.Detail)
		}
	}
	for _, n := range r.NotRun {
		fmt.Fprintf(&b, "not run: %s\n", n.Reason)
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "note: %s\n", n)
	}
	if r.HarnessMissing != "" {
		fmt.Fprintf(&b, "the record and diff harness is missing (%s): the rows that replay cases against the built port cannot be judged\n", r.HarnessMissing)
	}
	if r.Scratch != "" {
		fmt.Fprintf(&b, "scratch folder kept: %s\n", r.Scratch)
	}
	correct := "not run"
	switch {
	case r.Count(Failed) > 0:
		correct = "did NOT pass"
	case r.Count(Passed) > 0:
		correct = "passed"
	}
	fmt.Fprintf(&b, "\n%d caught, %d not caught (known gaps), %d NOT CAUGHT, %d unexpected; correct port %s.\n",
		r.Count(Caught), r.Count(KnownGap), r.Count(NotCaught), r.Count(Unexpected)+r.Count(Failed), correct)
	if r.Passed {
		b.WriteString("Selftest passed.\n")
	} else {
		b.WriteString("Selftest failed.\n")
	}
	return b.String()
}

// driverDied is whether a refusal came from the original's driver giving no answer (killed by a
// signal) rather than from a check that read an answer.
func driverDied(v *verdict) bool {
	return len(v.refused) > 0 && (strings.Contains(v.detail, "(no response)") || strings.Contains(v.detail, "signal: "))
}
