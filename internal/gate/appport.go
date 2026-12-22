package gate

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/mod/modfile"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// The gate of a port written by hand (rust-anything's `app_checks`): a Go module at go/ that
// replaces the whole app, with no go-anything.json because `bridge` did not make it. What the
// original did is in go/app-cases, so the gate is the checks of the Go code that need no
// manifest, `app replay` of every recorded case against the port's build, and
// `obligations --check` when the repository keeps obligations.

const buildForAppPorts = "--build is for a port written by hand, whose recorded app cases gate replays: this module is checked through its bindings"

// appPort is the repository and the module when dir is a port written by hand: its module at go/,
// or the repository above it.
func appPort(dir string) (repo, module string) {
	if _, err := os.Lstat(filepath.Join(dir, core.ManifestFile)); err == nil {
		return "", ""
	}
	if module = app.PortModule(dir); module != "" {
		return dir, module
	}
	if module = app.PortModule(filepath.Dir(dir)); module == dir {
		return filepath.Dir(dir), module
	}
	return "", ""
}

// refuseDir is the refusal for a folder that is not a port, when it can say more than "run bridge":
// recorded app cases and no module at go/ yet. nil otherwise.
func refuseDir(dir string) error {
	if _, err := os.Lstat(filepath.Join(dir, core.ManifestFile)); err == nil {
		return nil
	}
	repo := dir
	if filepath.Base(dir) == core.GoDir && isDir(filepath.Join(dir, path.Base(app.CasesDir))) {
		repo = filepath.Dir(dir)
	}
	cases, module := filepath.Join(repo, filepath.FromSlash(app.CasesDir)), filepath.Join(repo, core.GoDir)
	if app.Dir(repo) != cases || !isDir(cases) {
		return nil
	}
	for _, other := range []string{"go.mod", "app/" + core.ManifestFile} {
		if _, err := os.Lstat(filepath.Join(module, filepath.FromSlash(other))); err == nil {
			return nil
		}
	}
	return fmt.Errorf("no %s in %s and no module at %s: the recorded app cases in %s are checked with `%s app replay %s --build <command>`, and gate checks a port written by hand once its module is at %s",
		core.ManifestFile, dir, filepath.Join(module, "go.mod"), cases, core.Name, app.ShellQuote(repo), module)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// notOfTheModule says whether a folder (a path from the module, with /) is not the hand-written
// port's own: the recorded cases, whose files may be Go source, vendored dependencies, and a module
// below it, which has a go.mod and a gate of its own.
func notOfTheModule(moduleDir string) func(rel string) bool {
	nested := map[string]bool{}
	cases := path.Base(app.CasesDir)
	return func(rel string) bool {
		top, _, _ := strings.Cut(rel, "/")
		return top == cases || top == "vendor" || inNestedModule(moduleDir, rel, nested)
	}
}

// handWritten are the files that are the port's own.
func handWritten(moduleDir string, files []*goFile) []*goFile {
	other := notOfTheModule(moduleDir)
	var out []*goFile
	for _, f := range files {
		if !other(path.Dir(f.Rel)) {
			out = append(out, f)
		}
	}
	return out
}

// runAppPort gates the port at module, which replaces the app of repo.
func runAppPort(ctx context.Context, repo, module string, opts Options, deps Deps) (*Outcome, error) {
	if len(opts.NodeArgs) > 0 {
		return nil, fmt.Errorf("--node-arg is for a module made by `%s bridge`, whose original gate runs in node: %s is a port written by hand, and `app replay` runs its build", core.Name, module)
	}
	name := core.GoDir
	if data, err := os.ReadFile(filepath.Join(module, "go.mod")); err == nil && modfile.ModulePath(data) != "" {
		name = modfile.ModulePath(data)
	}
	out := &Outcome{Schema: Schema, Version: opts.Version, Module: name, Notes: []string{}, Failed: []string{}}
	rel := stripRoot(repo)
	add := func(c Check) {
		if c.Status == Fail && c.Fix == "" {
			c.Fix = fixFor(c.Name, module)
		}
		c.Detail, c.Fix = rel(c.Detail), rel(c.Fix)
		out.Checks = append(out.Checks, c)
		if opts.OnCheck != nil {
			opts.OnCheck(c)
		}
	}
	base := readBaseline(module)
	files := handWritten(module, loadGoFiles(module, nil))
	if problems := parseProblems(files); len(problems) > 0 {
		add(Check{Name: "parse", Status: Fail, Detail: "files of the port that cannot be read as Go:\n" + strings.Join(problems, "\n"),
			Fix: "fix the syntax errors, then gate again"})
	}
	toolChecksOf(ctx, deps.Runner, module, handWrittenScope(ctx, deps.Runner, module, name, files), &out.Notes, add)
	add(modVerifyCheck(ctx, deps.Runner, module))
	add(unsafeCheckOf(module, files, notOfTheModule(module)))
	add(handStubsCheck(files))
	if opts.Base != "" {
		c, _ := trustCheck(module, true, opts, &out.Notes)
		add(c)
	}
	add(testsCheck(files, base))
	if c := missingBaseline(module, repo, name, base, opts, &out.Notes); c != nil {
		add(*c)
	}
	if config, err := app.LoadConfig(repo); err == nil && config != nil {
		out.Comparison.FloatTolerance = config.FloatTolerance
		if note := looserReplay(config); note != "" {
			out.Notes = append(out.Notes, note)
		}
	}
	replay, cases := appReplayCheck(ctx, repo, module, opts.Build, files)
	add(replay)
	out.Behavior = cases
	if c := obligationsCheck(repo); c != nil {
		add(*c)
	}

	out.Passed, out.Result = true, "passed"
	for _, c := range out.Checks {
		if !c.Passed() {
			out.Passed, out.Result = false, "failed"
			out.Failed = append(out.Failed, c.Name)
		}
	}
	for i := range out.Notes {
		out.Notes[i] = rel(out.Notes[i])
	}
	if opts.NoAudit {
		return out, nil
	}
	app.KeepStateOutOfGit(module)
	if out.Passed {
		if err := saveBaseline(module, files, nil, 0, nil, nil); err != nil {
			out.Notes = append(out.Notes, "warning: the baseline was not saved: "+err.Error())
		}
	}
	out.TestsBaseline = readBaseline(module) != nil
	if err := writeJSON(filepath.Join(module, lastGateFile), out); err != nil {
		out.Notes = append(out.Notes, "warning: "+lastGateFile+" was not written: "+err.Error())
	}
	entry := audit.Entry{Module: name, ModuleDir: core.GoDir}
	if err := recordEntry(repo, entry, opts, out); err != nil {
		out.Notes = append(out.Notes, "warning: the audit log was not written: "+err.Error())
	}
	return out, nil
}

// handWrittenScope is what gofmt and the go command are pointed at. `gofmt -l .` would take in the
// recorded cases and the modules below, so it gets the port's files by name. `./...` stops at a
// module below by itself, and takes in the recorded cases only when they hold Go source: then the
// packages are named too.
func handWrittenScope(ctx context.Context, r Runner, module, name string, files []*goFile) toolScope {
	scope := toolScope{packages: []string{"./..."}}
	for _, f := range files {
		scope.files = append(scope.files, filepath.FromSlash(f.Rel))
	}
	cases := path.Base(app.CasesDir)
	if !holdsGo(filepath.Join(module, cases)) {
		return scope
	}
	out, err := r.Run(ctx, module, nil, "go", "list", "-e", "./...")
	if err != nil {
		return scope // go vet says what is wrong with the module
	}
	var own []string
	for _, line := range strings.Fields(string(out)) {
		if (line == name || strings.HasPrefix(line, name+"/")) && !strings.HasPrefix(line+"/", name+"/"+cases+"/") {
			own = append(own, line)
		}
	}
	if len(own) > 0 {
		scope.packages = own
	}
	return scope
}

// holdsGo: some file below dir is Go source.
func holdsGo(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// modVerifyCheck: the modules in the cache are the ones go.sum names. An edited copy builds and
// tests like the real one. A vendored port builds from vendor/, so there a cache that cannot be
// read (offline, a dependency never downloaded) is only said.
func modVerifyCheck(ctx context.Context, r Runner, module string) Check {
	out, err := r.Run(ctx, module, nil, "go", "mod", "verify")
	if err != nil {
		if isDir(filepath.Join(module, "vendor")) && !strings.Contains(string(out), "modified") && !strings.Contains(string(out), "mismatch") {
			return warn("go mod verify", "warning: could not be checked; the port builds from vendor/\n"+vetDetail(string(out), err))
		}
		return Check{Name: "go mod verify", Status: Fail, Detail: vetDetail(string(out), err),
			Fix: "go clean -modcache, then go mod verify in " + module + ": a module there is not what go.sum says"}
	}
	return pass("go mod verify", "the dependencies are what go.sum says")
}

// handStubsCheck is `ported` for a port written by hand: no stub in any of its files.
func handStubsCheck(files []*goFile) Check {
	own := production(files)
	if len(own) == 0 {
		return Check{Name: "ported", Status: Fail, Detail: "the module has no Go code of its own, so there is no port to check",
			Fix: "write the port in " + core.GoDir + "/, then gate again"}
	}
	places := stubs(own)
	if len(places) == 0 {
		return pass("ported", "nothing in the module is `panic(\""+core.StubMarker+"\")` or a function that only panics")
	}
	return Check{Name: "ported", Status: Fail,
		Detail: count(len(places), "place") + " " + plural(len(places), "is still a stub", "are still stubs") + " (`panic(\"" + core.StubMarker + ": ...\")`, or a function that only panics): " + strings.Join(places, ", "),
		Fix:    "port what is still stubbed, then gate again"}
}

// looserReplay is what `app replay` compares less than byte for byte, as `app record` saved it.
func looserReplay(c *app.Config) string {
	var parts []string
	names := append([]string(nil), c.Normalize...)
	names = append(names, sortedNames(c.Normalizers)...)
	if len(names) > 0 {
		parts = append(parts, "normalizers "+strings.Join(names, ", "))
	}
	if len(c.Unordered) > 0 {
		parts = append(parts, "lines in any order in "+count(len(c.Unordered), "case"))
	}
	if c.StderrStatusOnly() {
		parts = append(parts, "standard error of a failed run by presence only")
	}
	if c.ErrorBodiesStatusOnly() {
		parts = append(parts, "the body of an error answer by presence only")
	}
	if len(parts) == 0 {
		return ""
	}
	return "app replay compares with " + strings.Join(parts, "; ")
}

// appReplayCheck replays every recorded case against the port's build: --build, else the build of
// the last full `app replay --build` that passed. It answers with the cases that matched.
func appReplayCheck(ctx context.Context, repo, module, build string, files []*goFile) (Check, *audit.Count) {
	const name = "app replay"
	// The report names paths from the repository, so its commands are to be run there.
	const q = "."
	cases := app.Dir(repo)
	opts := app.ReplayOptions{Repo: repo, Build: build, Context: ctx}
	from := ""
	if build == "" {
		saved := app.ReadPassingBuild(module)
		if saved == nil {
			return Check{Name: name, Status: Fail,
				Detail: fmt.Sprintf("no build to replay the recorded cases in %s against: no --build, and no full `app replay --build` that passed was saved in %s", cases, filepath.Join(module, filepath.FromSlash(app.PassingBuild))),
				Fix:    fmt.Sprintf("%s gate %s --build \"<command that runs the port's build>\"", core.Name, q)}, nil
		}
		build = saved.Build
		opts.Build, opts.Port, opts.TimeoutSecs = saved.Build, saved.Port, saved.TimeoutSecs
		from = fmt.Sprintf(" (saved from the full replay of %s that passed %d of %d)", saved.At, saved.Passed, saved.Total)
	}
	again := fmt.Sprintf("%s app replay %s --build %s", core.Name, q, app.ShellQuote(build))
	out, err := app.Replay(opts)
	if err != nil {
		return Check{Name: name, Status: Fail, Detail: fmt.Sprintf("could not replay against `%s`: %v", build, err), Fix: again}, nil
	}
	if out.Passed+len(out.Failures) == 0 {
		return Check{Name: name, Status: Fail, Detail: fmt.Sprintf("no recorded case in %s to replay", cases),
			Fix: fmt.Sprintf("%s app record %s -- <command>", core.Name, q)}, nil
	}
	if out.Skipped > 0 {
		from += fmt.Sprintf("; %s not run (marked to skip)", count(out.Skipped, "case"))
	}
	if f := out.Fallback; f != nil {
		from += fmt.Sprintf("; %d of %d answered by the original", f.Cases, f.Total)
	}
	matched := &audit.Count{Matched: out.Passed, Total: out.Total}
	if len(out.Failures) == 0 {
		app.SavePassingBuild(opts, out)
		c := pass(name, fmt.Sprintf("%d of %d recorded cases match `%s`%s", out.Passed, out.Total, build, from))
		if older := olderThanSource(repo, build, files); older != "" {
			c.Status = Warn
			c.Detail += "\nwarning: " + older
		}
		return c, matched
	}
	detail := fmt.Sprintf("%d of %d recorded cases differ from `%s`%s", len(out.Failures), out.Total, build, from)
	const listed = 10
	for _, f := range out.Failures[:min(len(out.Failures), listed)] {
		var fields []string
		for _, p := range f.Problems {
			fields = append(fields, p.Field)
		}
		detail += "\n" + f.Case + ": " + strings.Join(fields, ", ")
	}
	if more := len(out.Failures) - listed; more > 0 {
		detail += fmt.Sprintf("\n... and %d more", more)
	}
	return Check{Name: name, Status: Fail, Detail: detail + "\nreport: " + out.Report,
		Fix: again + " shows each difference: fix the port"}, matched
}

// olderThanSource: the build is a file of the repository written before the port's newest source,
// so the replay may have run an earlier version. gate is given a command and does not build it.
func olderThanSource(repo, build string, files []*goFile) string {
	words, err := app.ShellSplit(build)
	if err != nil || len(words) == 0 {
		return ""
	}
	binary := words[0]
	if !filepath.IsAbs(binary) {
		binary = filepath.Join(repo, filepath.FromSlash(binary))
	}
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	var newest time.Time
	which := ""
	for _, f := range production(files) {
		if st, err := os.Stat(f.Path); err == nil && st.ModTime().After(newest) {
			newest, which = st.ModTime(), f.Path
		}
	}
	if which == "" || !newest.After(info.ModTime()) {
		return ""
	}
	return fmt.Sprintf("%s was written before %s changed: build it again, then gate, or the replay is of an earlier version", binary, which)
}

// obligationsCheck is `obligations --check`, when the repository keeps obligations: what is open
// fails the gate as it fails that check.
func obligationsCheck(repo string) *Check {
	const name = "obligations"
	kept := false
	for _, file := range []string{obligations.LedgerFile, standing.DecisionsFile, standing.FallbacksFile, evidence.BindingsFile, obligations.SourceFile} {
		if _, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(file))); err == nil {
			kept = true
		}
	}
	if !kept {
		return nil
	}
	const list = "`" + core.Name + " obligations . --check`"
	found, err := standing.Check(repo)
	if err != nil {
		return &Check{Name: name, Status: Fail, Detail: "could not be checked: " + err.Error(), Fix: list + " says what stopped it"}
	}
	if !found.Blocks() {
		c := pass(name, fmt.Sprintf("nothing open (%s waived, %s attested)", count(len(found.Waived), "item"), count(len(found.Attested), "family")))
		return &c
	}
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{
		{len(found.Blocking.Uncovered), "with no recorded case"},
		{len(found.Blocking.Families), "families nobody attested"},
		{len(found.Blocking.Wildcards), "expected files with a `...` line or unread"},
		{len(found.Blocking.Fallbacks), "fallbacks nothing explains"},
	} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.what))
		}
	}
	return &Check{Name: name, Status: Fail,
		Detail: fmt.Sprintf("%d open, as `obligations --check` counts them: %s", found.BlockingCount(), strings.Join(parts, ", ")),
		Fix:    list + " lists each one and what closes it"}
}

// stripRoot takes the repository's absolute path out of what the report says, as relativizer does
// for a module with a manifest.
func stripRoot(repo string) func(string) string {
	prefixes := []string{repo + string(os.PathSeparator)}
	if real, err := filepath.EvalSymlinks(repo); err == nil && real != repo {
		prefixes = append(prefixes, real+string(os.PathSeparator))
	}
	sort.Slice(prefixes, func(i, j int) bool { return len(prefixes[i]) > len(prefixes[j]) })
	return func(s string) string {
		for _, p := range prefixes {
			s = stripPathPrefix(s, p)
		}
		return s
	}
}
