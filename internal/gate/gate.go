package gate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/exportgaps"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

// Options is what a caller says out loud to get past a check that fails closed. Each is printed
// in the verdict and written to the audit log.
type Options struct {
	// AcceptKnownDiffs (`--accept-known-diffs N`): the caller has read the entries of
	// known-diffs.jsonl (N of them), so the cases they accept count as matches.
	AcceptKnownDiffs *int
	// AcceptKnownFailures (`--accept-known-failures N`): the caller has read known-failures.txt
	// and N is how many entries were added since the last passing gate (all of them when there
	// is none). Without it the list is not read into the verdict. With it the listed cases that
	// fail count as known failures: the gate then says `passed with N known failures`, never a
	// clean pass.
	AcceptKnownFailures *int
	// AcceptSmallerRecording: the recording has fewer cases than at the last passing gate, and
	// that is meant.
	AcceptSmallerRecording bool
	// AcceptDropped (`--accept-dropped N`): `record` could not record N of the cases it generated
	// and the caller has looked at them.
	AcceptDropped *uint64
	// AcceptMissingBaseline (`--accept-missing-baseline REASON`): the tests baseline is gone although
	// the last gate here had it, and why that is meant.
	AcceptMissingBaseline string
	// Base (`--base REF`): also compare what the gate checks with this commit; see trust.go.
	Base string
	// AcceptTrustChanges (`--accept-trust-changes SHA256`): the digests of the lists `--base`
	// printed that someone has read.
	AcceptTrustChanges []string
	// Build (`--build COMMAND`) runs the build of a port written by hand; see appport.go.
	Build string
	// NodeArgs (`--node-arg`) are extra arguments for the node processes the harness starts.
	NodeArgs []string
	// HeldOutCases is how many fresh inputs per function, and as many perturbed ones, the
	// held-out check runs after behavior passes; 0 turns it off.
	HeldOutCases int
	// HeldOutSeed draws the held-out inputs from this seed, to replay a failure; the clock
	// otherwise, on every run.
	HeldOutSeed *uint64
	// Version is the go-anything version written to the audit log.
	Version string
	// OnCheck, when set, is called with each check as soon as it is known (`--json-events`).
	OnCheck func(Check)
	// NoAudit skips the audit log and the baseline: for tests of a single check.
	NoAudit bool
}

// DefaultOptions are the options of a plain `gate <module>`.
func DefaultOptions() Options { return Options{HeldOutCases: HeldOutCases, Version: "dev"} }

// Deps are what gate reaches outside itself through. Every field has a working default.
type Deps struct {
	// Harness answers with the installed harness, or core.ErrNotImplemented.
	Harness func() (core.Harness, error)
	// Original reads the original's source.
	Original Original
	// Runner runs the Go toolchain.
	Runner Runner
}

// DefaultDeps are the real harness seam, the tree-sitter reader and the real toolchain.
func DefaultDeps() Deps {
	return Deps{Harness: core.TheHarness, Original: SourceOriginal{}, Runner: ExecRunner{}}
}

func (d Deps) filled() Deps {
	def := DefaultDeps()
	if d.Harness == nil {
		d.Harness = def.Harness
	}
	if d.Original == nil {
		d.Original = def.Original
	}
	if d.Runner == nil {
		d.Runner = def.Runner
	}
	return d
}

// Run runs every check on the port module at moduleDir and appends the result to the
// repository's audit log. An error is returned only when there is nothing to gate: the folder is
// not a port module.
func Run(ctx context.Context, moduleDir string, opts Options, deps Deps) (*Outcome, error) {
	deps = deps.filled()
	abs, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	moduleDir = abs
	if repo, module := appPort(moduleDir); module != "" {
		return runAppPort(ctx, repo, module, opts, deps)
	}
	if err := refuseDir(moduleDir); err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	if opts.Build != "" {
		return nil, errors.New(buildForAppPorts)
	}
	out := &Outcome{Schema: Schema, Version: opts.Version, Module: m.ModuleName, Notes: []string{}}
	// Neither a gate killed during the canary's replay nor a killed `fuzz` can put its files back;
	// do it before the recording is read, so every check below sees the recording as it was.
	if msg, err := recording.RecoverSwapped(moduleDir); err != nil {
		out.Notes = append(out.Notes, "the recording an interrupted `gate` had changed could not be put back: "+err.Error())
	} else if msg != "" {
		out.Notes = append(out.Notes, msg)
	}
	if msg, err := fuzz.RecoverInterrupted(moduleDir); err != nil {
		out.Notes = append(out.Notes, "the recording could not be restored from the copy an interrupted `fuzz` left: "+err.Error())
	} else if msg != "" {
		out.Notes = append(out.Notes, msg)
	}
	out.Port = state.PortVersion(moduleDir)
	rel := relativizer(moduleDir, m)
	add := func(c Check) {
		c.Detail, c.Fix = rel(c.Detail), rel(c.Fix)
		out.Checks = append(out.Checks, c)
		if opts.OnCheck != nil {
			opts.OnCheck(c)
		}
	}
	addIf := func(c *Check) {
		if c != nil {
			add(*c)
		}
	}
	base := readBaseline(moduleDir)

	// What the tool generates is not the port: it is known by where it is and left out of the
	// checks about the port's own code, as rust-anything's `is_generated`. One whose contents are
	// not what this go-anything writes (an older bridge's, or changed by hand) is named.
	expected, genErr := generatedFiles(m)
	if genErr != nil {
		out.Notes = append(out.Notes, "what bridge generates could not be worked out from the manifest, so main.go, wire.go and goany/ are read as port code: "+genErr.Error())
	}
	files := loadGoFiles(moduleDir, expected)
	if changed := differsFromGenerated(files, expected); len(changed) > 0 {
		add(Check{Name: "generated", Status: Fail,
			Detail: "files that bridge writes are not what this go-anything writes there (an older bridge wrote them, or they were changed; they are not read as port code): " + strings.Join(changed, ", "),
			Fix:    fmt.Sprintf("`%s refresh %s` writes them again (`record --pin-clock` the pinned helper); port code belongs in %s", core.Name, moduleDir, core.PortFile)})
	}
	if problems := parseProblems(files); len(problems) > 0 {
		add(Check{Name: "parse", Status: Fail, Detail: "files of the port that cannot be read as Go:\n" + strings.Join(problems, "\n"),
			Fix: "fix the syntax errors, then gate again"})
	}

	// The recording, read once. A recording that cannot be read is the recording check's to fail.
	casesPath := filepath.Join(moduleDir, core.CasesFile)
	var cases []core.Case
	var casesErr error
	_, statErr := os.Stat(casesPath)
	haveCases := statErr == nil
	if haveCases {
		cases, casesErr = core.ReadCases(moduleDir)
	}

	// What the Go toolchain says.
	toolChecks(ctx, deps.Runner, moduleDir, &out.Notes, add)
	add(unsafeCheck(moduleDir, files))
	add(portedCheck(moduleDir, files))

	// The static checks: they read the port's source and the recording, no build.
	sources, srcErr := deps.Original.SourceFiles(m, moduleDir)
	var original strings.Builder
	for _, p := range sources {
		if data, err := os.ReadFile(p); err == nil {
			original.Write(data)
			original.WriteByte('\n')
		}
	}
	repoRoot, _ := m.OriginalRoot(moduleDir)
	add(sizeCheck(files, m, sources, srcErr, repoRoot, &out.Notes))
	out.Notes = append(out.Notes, exportgaps.GateNote(repoRoot, m)...)
	if haveCases && casesErr == nil {
		add(literalsCheck(files, cases, original.String()))
	}
	add(runtimeCheck(moduleDir, m, files, cases))
	add(spawnsCheck(files, original.String()))
	known := base // what known differences and known failures are new since
	if opts.Base != "" {
		c, reviewed := trustCheck(moduleDir, false, opts, &out.Notes)
		add(c)
		if known == nil {
			known = reviewed
		}
	}
	add(testsCheck(files, base))
	raised, raiseErr := deps.Original.RaiseSites(m, moduleDir)
	for _, c := range notComparedChecks(moduleDir, m, raised, errorCasesCheck(raised, raiseErr, m.Language, cases)) {
		add(c)
	}
	if haveCases && casesErr == nil {
		add(boundariesCheck(moduleDir, m, repoRoot, cases))
	}
	add(panicsCheck(moduleDir, files, failingExports(m, raised, cases)))
	addIf(missingBaseline(moduleDir, moduleDir, m.ModuleName, base, opts, &out.Notes))
	if n := markerCounts(files); n.literals+n.infallible > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("escape hatches in the code: %d of `// %s`, %d of `// %s`", n.literals, RecordedLiteralMarker, n.infallible, InfallibleMarker))
	}

	acceptedKnown := 0
	var replayed *core.DiffReport // what the harness replayed, listed failures included
	if app := liftedInto(moduleDir); app != "" {
		// `app lift` folded the unit into the app and removed its bindings: what it does is the
		// app's replay to check. The checks that read the source and the recording still run.
		if casesErr != nil {
			add(Check{Name: "recording", Status: Fail, Detail: casesErr.Error(), Fix: fmt.Sprintf("%s record %s", core.Name, moduleDir)})
		} else {
			addIf(recordingCheck(moduleDir, m, deps.Original, base, opts, &out.Notes))
		}
		add(liftedCheck(moduleDir, app, out.Checks))
	} else {
		// The harness: build, then the recorded cases, then inputs the recording does not hold.
		h, harnessErr := deps.Harness()
		built := false
		switch {
		case harnessErr != nil && errors.Is(harnessErr, core.ErrNotImplemented):
			add(Check{Name: "build", Status: Fail, Detail: harnessMissing("the port was not built", harnessErr), Fix: harnessFix})
		case harnessErr != nil:
			add(Check{Name: "build", Status: Fail, Detail: harnessErr.Error()})
		default:
			if err := h.Build(ctx, moduleDir); err != nil {
				if errors.Is(err, core.ErrNotImplemented) {
					harnessErr = err
					add(Check{Name: "build", Status: Fail, Detail: harnessMissing("the port was not built", err), Fix: harnessFix})
				} else {
					add(Check{Name: "build", Status: Fail, Detail: lastLines(err.Error(), 15),
						Fix: fmt.Sprintf("fix the compile error above, then `%s build %s`", core.Name, moduleDir)})
				}
			} else {
				built = true
				add(pass("build", "built "+core.Name+" port module "+m.ModuleName))
			}
		}

		if casesErr != nil {
			add(Check{Name: "recording", Status: Fail, Detail: casesErr.Error(), Fix: fmt.Sprintf("%s record %s", core.Name, moduleDir)})
		} else {
			addIf(recordingCheck(moduleDir, m, deps.Original, base, opts, &out.Notes))
		}
		// What state exploration recorded for each class, or that it was recorded without it.
		out.Notes = append(out.Notes, explore.Notes(moduleDir, m)...)
		cov, covered := coverageCheck(ctx, h, harnessErr, moduleDir, m, sources, cases, casesErr, opts, &out.Notes)
		out.Coverage = covered
		add(cov)
		add(apiCheck(m, files))

		var rep *core.DiffReport
		switch {
		case !haveCases:
			add(Check{Name: "behavior", Status: Fail, Detail: fmt.Sprintf("no recorded cases: run `%s record` first", core.Name),
				Fix: fmt.Sprintf("%s record %s", core.Name, moduleDir)})
		case casesErr != nil:
			add(fail("behavior", "the recording could not be read, so no case was replayed"))
		case !built && harnessErr != nil && errors.Is(harnessErr, core.ErrNotImplemented):
			add(Check{Name: "behavior", Status: Fail, Detail: harnessMissing("the recorded cases were not replayed against the port", harnessErr), Fix: harnessFix})
			if opts.HeldOutCases != 0 {
				c, _ := heldOutCheck(ctx, h, harnessErr, moduleDir, m, cases, opts, &out.Notes)
				add(c)
			}
		case !built:
			add(fail("behavior", "not run: the port did not build"))
		default:
			var derr error
			rep, derr = h.Diff(ctx, moduleDir, core.DiffOptions{NodeArgs: opts.NodeArgs})
			judged := rep
			if derr == nil {
				replayed = rep
			}
			var knownCheck *Check
			if derr == nil {
				judged, out.KnownFailures, knownCheck = applyKnownFailures(moduleDir, rep, known, opts, &out.Notes)
			}
			b := behaviorCheck(moduleDir, judged, derr)
			question := originalQuestion{h: h, moduleDir: moduleDir, m: m, opts: opts, out: out}
			if derr == nil && !b.Passed() {
				b = question.behavior(ctx, b)
			}
			if kf := out.KnownFailures; kf != nil && derr == nil {
				if b.Passed() {
					b.Detail = fmt.Sprintf("%s; %d more fail as listed in %s (known failures, not matches)", b.Detail, kf.KnownFailing, knownfail.File)
				} else {
					b.Detail += fmt.Sprintf("\n(%d more fail as listed in %s)", kf.KnownFailing, knownfail.File)
				}
			}
			add(b)
			addIf(batchCheck(ctx, moduleDir, m, cases, opts))
			if b.Passed() {
				add(canaryCheck(ctx, h, moduleDir, m, rep.Mismatches, opts))
			}
			if derr == nil {
				out.cases(rep)
				out.Notes = append(out.Notes, almostOnlyErrors(moduleDir, m)...)
				if rep.Legacy > 0 {
					out.Notes = append(out.Notes, fmt.Sprintf("legacy recording: %d of %d cases hold no post-call state and are compared by return value only; record again to compare both", rep.Legacy, rep.Total))
				}
				if c := acceptedDiffsCheck(moduleDir, rep.Known, rep.Total, known, opts); c != nil {
					acceptedKnown = max(derefInt(opts.AcceptKnownDiffs), derefInt(baseAccepted(known)))
					if opts.AcceptKnownDiffs != nil && c.Passed() {
						out.Notes = append(out.Notes, fmt.Sprintf("%d known differences accepted with --accept-known-diffs", *opts.AcceptKnownDiffs))
					}
					add(*c)
				}
				stale := rep.StaleKnown
				if b.Passed() {
					var c Check
					var used []string
					if out.KnownFailures != nil && out.KnownFailures.KnownFailing > 0 {
						c = heldOutKnownFailuresCheck(out.KnownFailures, opts)
					} else {
						c, used = heldOutCheck(ctx, h, nil, moduleDir, m, cases, opts, &out.Notes)
					}
					add(question.heldOut(ctx, c))
					stale = withoutLabels(stale, used)
				}
				addIf(staleKnownCheck(stale))
				addIf(knownCheck)
			}
		}
	}
	for i := range out.Checks {
		if out.Checks[i].Status == Fail && out.Checks[i].Fix == "" {
			out.Checks[i].Fix = fixFor(out.Checks[i].Name, moduleDir)
		}
	}

	out.Comparison = readComparison(moduleDir, m, cases)
	out.Passed = true
	out.Failed = []string{}
	for _, c := range out.Checks {
		if !c.Passed() {
			out.Passed = false
			out.Failed = append(out.Failed, c.Name)
		}
	}
	// Every check passed, yet a listed case still fails: that is progress, not done. Passed stays
	// false so every reader of the verdict (enable, app lift, map, the audit log) refuses it.
	clean := out.Passed
	out.Result = "failed"
	switch kf := out.KnownFailures; {
	case clean && kf != nil && kf.KnownFailing > 0:
		out.Passed = false
		out.Result = "passed with " + count(kf.KnownFailing, "known failure")
		out.Comparison.KnownFailures = kf.KnownFailing
		out.Notes = append(out.Notes, fmt.Sprintf("%s counted with --accept-known-failures %d: they still fail, so this is not a clean pass", count(kf.KnownFailing, "known failure"), *opts.AcceptKnownFailures))
	case clean:
		out.Result = "passed"
	}
	for i := range out.Notes {
		out.Notes[i] = rel(out.Notes[i])
	}
	if !opts.NoAudit {
		if replayed != nil {
			if err := recordProgress(moduleDir, replayed, out.KnownFailures, out); err != nil {
				out.Notes = append(out.Notes, "warning: "+knownfail.History+" was not written: "+err.Error())
			}
		}
		if clean {
			var ids []string
			if out.KnownFailures != nil {
				ids = out.KnownFailures.ids
			}
			if err := saveBaseline(moduleDir, files, cases, acceptedKnown, opts.AcceptDropped, ids); err != nil {
				out.Notes = append(out.Notes, "warning: the baseline was not saved: "+err.Error())
			}
		}
		out.TestsBaseline = readBaseline(moduleDir) != nil
		out.stamp(moduleDir, m)
		if err := writeJSON(filepath.Join(moduleDir, lastGateFile), out); err != nil {
			out.Notes = append(out.Notes, "warning: "+lastGateFile+" was not written: "+err.Error())
		}
		if err := record(moduleDir, opts, out); err != nil {
			out.Notes = append(out.Notes, "warning: the audit log was not written: "+err.Error())
		}
	}
	return out, nil
}

// withoutLabels is labels without the ones in drop: a known difference that explains an input the
// recording does not hold is not stale.
func withoutLabels(labels, drop []string) []string {
	var out []string
	for _, l := range labels {
		if !contains(drop, l) {
			out = append(out, l)
		}
	}
	return out
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func baseAccepted(b *Baseline) *int {
	if b == nil {
		return nil
	}
	return b.KnownDiffsAccepted
}

func (o *Outcome) cases(rep *core.DiffReport) {
	o.Behavior = &audit.Count{Matched: rep.Matched + rep.Known, Total: rep.Total}
}

// passedBefore: the audit log has a passing gate of this module.
func passedBefore(moduleDir, module string) bool {
	log, err := audit.Read(moduleDir)
	if err != nil {
		return false
	}
	for _, e := range log.Entries {
		if e.Change == "gate" && e.Module == module && e.Gate != nil && e.Gate.Passed {
			return true
		}
	}
	return false
}

type markers struct{ literals, infallible int }

// markerCounts: how many lines carry a `// recorded-literal:` and a `// INFALLIBLE:` comment in
// the port, for the verdict: each is a place the guard was told to look away.
func markerCounts(files []*goFile) (n markers) {
	for _, f := range production(files) {
		if f.AST == nil {
			continue
		}
		lit, _ := f.markerLines(RecordedLiteralMarker)
		inf, _ := f.markerLines(InfallibleMarker)
		n.literals += len(lit)
		n.infallible += len(inf)
	}
	return n
}

// saveBaseline saves the counts the next gate compares with. Only a passing gate calls it.
func saveBaseline(moduleDir string, files []*goFile, cases []core.Case, accepted int, acceptedDropped *uint64, knownFailures []string) error {
	tests, asserts, ignored := countTests(files)
	b := Baseline{Tests: tests, Asserts: asserts, Ignored: ignored, KnownFailures: append([]string{}, knownFailures...)}
	entries, err := knownDiffs(moduleDir)
	if err != nil {
		return err
	}
	k := len(entries)
	b.KnownDiffs = &k
	b.KnownDiffEntries = knownDiffFingerprints(entries)
	n := len(cases)
	b.RecordedCases = &n
	if accepted > 0 {
		b.KnownDiffsAccepted = &accepted
	}
	if acceptedDropped != nil && *acceptedDropped > 0 {
		b.DroppedAccepted = acceptedDropped
	}
	return writeJSON(filepath.Join(moduleDir, baselineFile), b)
}

// readComparison is what the recorded cases were compared under, for the first lines of the
// verdict.
func readComparison(moduleDir string, m *core.Manifest, cases []core.Case) Comparison {
	c := Comparison{FloatTolerance: tolPtr(m.FloatTolerance), IgnoreKeyOrder: m.IgnoreKeyOrder, Messages: m.Messages}
	if entries, err := knownDiffs(moduleDir); err == nil {
		c.KnownDiffs = len(entries)
	}
	// C, Swift and Rust errors have no class: they match on their text, so none goes unchecked
	// (rust-anything's `by_class`, with Rust where it has Go).
	byClass := m.Language != core.LangC && m.Language != core.LangSwift && m.Language != core.LangRust
	if !m.Messages && byClass {
		n := 0
		// A class scenario counts once when any step threw (rust-anything's `recorded_errors`).
		for _, cs := range cases {
			threw := cs.Error != nil
			for _, step := range cs.Results {
				if _, ok := step.Get("error"); ok {
					threw = true
				}
			}
			if threw {
				n++
			}
		}
		c.UncheckedMessages = n
	}
	if saved, ok := readRaw(filepath.Join(moduleDir, core.RecordedFromFile)); ok {
		if d, ok := uintField(saved, "dropped"); ok {
			c.Dropped = int(d)
		}
	}
	return c
}

// record appends the gate's verdict to the repository's audit log.
func record(moduleDir string, opts Options, o *Outcome) error {
	repo, entry, ok := audit.ModuleEntry(moduleDir)
	if !ok {
		return errors.New("the folder is not a port module")
	}
	return recordEntry(repo, entry, opts, o)
}

// recordEntry fills entry, which says whose verdict it is, from o and appends it.
func recordEntry(repo string, entry audit.Entry, opts Options, o *Outcome) error {
	notes := append([]string(nil), o.Notes...)
	if !o.Comparison.IsExact() {
		notes = append(notes, o.Comparison.Line())
	}
	passed := 0
	for _, c := range o.Checks {
		if c.Passed() {
			passed++
		}
	}
	entry.Command, entry.Change = "gate", "gate"
	entry.Notes = notes
	entry.Cases = o.Behavior
	entry.Gate = &audit.GateResult{Passed: o.Passed, ChecksPassed: passed, Checks: len(o.Checks), Failed: o.Failed}
	if o.KnownFailures != nil && o.Result != "failed" {
		entry.Gate.KnownFailures = o.KnownFailures.KnownFailing
	}
	return audit.Record(repo, opts.Version, entry)
}

// fixFor is the advice for a failed check that has none yet.
func fixFor(name, moduleDir string) string {
	switch name {
	case "gofmt":
		return "gofmt -w " + moduleDir
	case "go vet":
		return "go vet ./... in " + moduleDir + ", then fix each finding"
	case "go test":
		return "go test ./... in " + moduleDir
	case "recording":
		return fmt.Sprintf("%s record %s", core.Name, moduleDir)
	case "behavior":
		return fmt.Sprintf("%s diff %s to see each mismatch; fix the port, or list an intended difference in %s", core.Name, moduleDir, core.KnownDiffsFile)
	case "build":
		return fmt.Sprintf("fix the compile error above, then `%s build %s`", core.Name, moduleDir)
	case "api":
		return "export the missing functions from " + core.PortFile + ", then build again"
	}
	return ""
}

// relativizer writes paths relative to the repository in what the report says, so a verdict reads
// the same on every machine and the audit log never holds an absolute path.
func relativizer(moduleDir string, m *core.Manifest) func(string) string {
	var prefixes []string
	add := func(p string) {
		p += string(os.PathSeparator)
		if p != string(os.PathSeparator) && !contains(prefixes, p) {
			prefixes = append(prefixes, p)
		}
	}
	if root, err := m.OriginalRoot(moduleDir); err == nil {
		add(root)
		if real, err := filepath.EvalSymlinks(root); err == nil {
			add(real)
		}
	}
	// The longest first: /private/var/x/ must go before /var/x/.
	sort.Slice(prefixes, func(i, j int) bool { return len(prefixes[i]) > len(prefixes[j]) })
	return func(s string) string {
		for _, p := range prefixes {
			s = stripPathPrefix(s, p)
		}
		return s
	}
}

// stripPathPrefix removes prefix (a folder with its closing separator) from every path in s that
// starts with it. A match inside a longer path is not a path that starts with it: on macOS
// `/var/folders/x/` is also the tail of `/private/var/folders/x/`, and cutting it there would
// leave `/privatego/mod`.
func stripPathPrefix(s, prefix string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, prefix)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		if i > 0 && isPathByte(s[i-1]) {
			b.WriteString(prefix) // the tail of a longer path: keep it
		}
		s = s[i+len(prefix):]
	}
}

func isPathByte(c byte) bool {
	return c == '/' || c == '.' || c == '_' || c == '-' || c == '~' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
