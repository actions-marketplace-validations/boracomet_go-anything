package lift

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
	// The lift replays servers through internal/apphttp, which registers itself.
	_ "github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/frontdoor"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// ObligationsUnchecked starts the blocker that says the obligations could not be read.
const ObligationsUnchecked = "the obligations could not be checked: "

// Options are `app lift`'s.
type Options struct {
	Repo string
	// Version is go-anything's, for gate and the audit log.
	Version string
}

// Outcome is what `app lift` did, or why it did not.
type Outcome struct {
	Lifted bool `json:"lifted"`
	// Blockers say why the lift did not happen.
	Blockers  []string `json:"blockers"`
	Checklist []Item   `json:"checklist"`
	Units     []string `json:"units"`
	// Removed are the files the lift removed, relative to the repository.
	Removed []string           `json:"removed"`
	Binary  string             `json:"binary,omitempty"`
	Replay  *app.ReplayOutcome `json:"replay"`
	// Stage is the copy the lift was checked in, kept when a check failed.
	Stage string `json:"stage,omitempty"`
}

func refused(blockers []string, checklist []Item, stage string) *Outcome {
	return &Outcome{Blockers: blockers, Checklist: checklist, Units: []string{}, Removed: []string{}, Stage: stage}
}

// IsObligationBlocker says a blocker line comes from the obligation registry.
func IsObligationBlocker(line string) bool {
	return strings.HasPrefix(line, ObligationsUnchecked) || strings.Contains(line, standing.ListsThemAll)
}

// obligationBlockers is what the obligation ledger adds to what blocks the lift; a read error is
// one blocker, never "nothing blocks".
func obligationBlockers(repo, shown string) []string {
	s, err := standing.Check(repo)
	if err != nil {
		return []string{ObligationsUnchecked + err.Error()}
	}
	return standing.LiftBlockers(s, shown)
}

// Lift is `app lift`: once replay passes with nothing falling back, every unit passes gate and
// the obligations are settled, it makes go/app a pure Go app. The lift is checked on a copy
// first (the units without their bindings, the app without its fallback, the lifted binary
// replayed with the original hidden) and copied back only when every check passes.
func Lift(opts Options) (*Outcome, error) {
	abs, err := filepath.Abs(opts.Repo)
	if err != nil {
		return nil, err
	}
	repo, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("no folder %s", opts.Repo)
	}
	unlock, err := frontdoor.Lock(repo)
	if err != nil {
		return nil, err
	}
	defer unlock()
	out, err := lift(repo, opts)
	if err != nil || !out.Lifted {
		return out, err
	}
	entry := audit.Entry{Command: "app lift", Change: "lift", Units: out.Units}
	if out.Replay != nil {
		entry.Cases = &audit.Count{Matched: out.Replay.Passed, Total: out.Replay.Total}
	}
	if err := audit.Record(repo, opts.Version, entry); err != nil {
		// The commit stays pending: the next lift finishes it and logs it.
		fmt.Fprintf(os.Stderr, "warning: the audit log was not written: %v; %s stays until a lift is logged\n", err, CommitFile)
		return out, nil
	}
	finishCommit(repo)
	return out, nil
}

func lift(repo string, opts Options) (*Outcome, error) {
	// A commit that stopped part way is finished first.
	if j, err := loadCommit(repo); err != nil {
		return nil, err
	} else if j != nil {
		binary, state, err := commit(repo, j)
		if err != nil {
			return nil, err
		}
		out := &Outcome{Lifted: true, Blockers: []string{}, Units: []string{}, Removed: relativeTo(repo, j.Removed), Binary: binary, Replay: j.Replay,
			Checklist: []Item{item("commit", Pass, "finished a lift that stopped while it copied the checked modules into go/")}}
		for _, u := range state.Units {
			out.Units = append(out.Units, u.Module)
		}
		return out, nil
	}
	if err := RefuseLeftover(repo); err != nil {
		return nil, err
	}
	state, err := frontdoor.LoadState(repo)
	if err != nil {
		return nil, err
	}
	appDir := frontdoor.AppDirOf(repo)
	if state.Lifted {
		return nil, fmt.Errorf("%s is already lifted", appDir)
	}
	if state.IsLibrary() {
		// A library front door has no recorded cases; its units are wired through their bindings,
		// which is not built yet, so the only lift there is to refuse is the one with no unit.
		if len(state.Units) > 0 {
			return nil, errors.New("lifting a library is not built yet")
		}
		return refused([]string{"no unit is wired yet: run `" + core.Name + " app wire` first"}, []Item{}, ""), nil
	}
	config, err := app.LoadConfig(repo)
	if err != nil {
		return nil, err
	}
	if config == nil {
		return nil, errors.New("no recorded cases: run `app record` first")
	}
	goDir := filepath.Join(repo, core.GoDir)

	var blockers []string
	if state.IsFramework() {
		// A Laravel Go or Spring front door has no units: its routes are ported in go/app itself,
		// and its replay below says whether any request still falls back.
		blockers = append(blockers, frontdoor.FrameworkLiftBlockers(appDir, state, codeOnly)...)
	} else if len(state.Units) == 0 {
		blockers = append(blockers, "no unit is wired yet: run `"+core.Name+" app wire` first")
	}
	type unitDir struct {
		unit frontdoor.WiredUnit
		dir  string
	}
	var units []unitDir
	for _, u := range state.Units {
		dir, err := filepath.EvalSymlinks(filepath.Join(appDir, filepath.FromSlash(u.Path)))
		if err != nil {
			return nil, fmt.Errorf("port module %s not found", u.Path)
		}
		if rel, err := filepath.Rel(goDir, dir); err != nil || strings.HasPrefix(rel, "..") {
			blockers = append(blockers, fmt.Sprintf("%s: lift works on port modules under go/, and this one is at %s", u.Module, dir))
		}
		glue := frontdoor.GlueFile(appDir, u.Name)
		text, _ := os.ReadFile(glue)
		switch {
		case frontdoor.IsStub(string(text)):
			blockers = append(blockers, fmt.Sprintf("%s: the glue in %s is still the generated stub", u.Name, glue))
		case strings.Contains(codeOnly(string(text)), "original."):
			blockers = append(blockers, fmt.Sprintf("%s: the glue in %s still hands cases to the original (`original.`): answer them in Go, then lift again", u.Name, glue))
		}
		units = append(units, unitDir{u, dir})
	}
	main, _ := os.ReadFile(filepath.Join(appDir, "main.go"))
	if !state.IsFramework() && !frontdoor.IsGeneratedMain(string(main), state) && strings.Contains(codeOnly(string(main)), "original.") {
		blockers = append(blockers, "main.go was changed and still calls the original: remove the `original` import, `original.ReportFallbacks()` and `original.Run` by hand, then lift again")
	}

	// The front door as it is: every case must pass and none may fall back.
	if exe, err := frontdoor.Build(repo, state); err != nil {
		blockers = append(blockers, "the front door does not build: "+err.Error())
	} else if before, err := app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(exe)}); err != nil {
		blockers = append(blockers, "the front door does not replay: "+err.Error())
	} else {
		if before.Passed != before.Total {
			blockers = append(blockers, fmt.Sprintf("%d of %d cases fail against the front door (see %s)", before.Total-before.Passed, before.Total, before.Report))
		}
		switch f := before.Fallback; {
		case f == nil:
			blockers = append(blockers, "the front door does not report its fallbacks (original/original.go changed?)")
		case f.Cases > 0:
			names := f.Names
			if len(names) > 10 {
				names = append(append([]string{}, names[:10]...), fmt.Sprintf("and %d more", len(f.Names)-10))
			}
			fix := "wire units for them"
			if state.IsFramework() {
				fix = "port their routes to go/app/routes (app replay lists them by route)"
			}
			blockers = append(blockers, fmt.Sprintf("%d of %d cases still fall back to the original (%s): %s", f.Cases, f.Total, strings.Join(names, ", "), fix))
		}
	}
	for _, u := range units {
		gopts := gate.DefaultOptions()
		if opts.Version != "" {
			gopts.Version = opts.Version
		}
		// A unit `bridge` made is gated; one written by hand (no manifest) gets what can be
		// checked without a recording: gofmt, vet, its tests and no stub left.
		var failed []string
		if _, err := os.Stat(filepath.Join(u.dir, core.ManifestFile)); err == nil {
			g, err := gate.Run(contextBackground(), u.dir, gopts, gate.DefaultDeps())
			if err != nil {
				return nil, err
			}
			failed = g.Failed
		} else {
			failed = gate.UnitChecksFailed(contextBackground(), u.dir)
		}
		if len(failed) > 0 {
			blockers = append(blockers, fmt.Sprintf("%s: gate fails (%s): run `%s gate %s`", u.unit.Module, strings.Join(failed, ", "), core.Name, u.dir))
		}
	}
	blockers = append(blockers, obligationBlockers(repo, opts.Repo)...)
	if len(blockers) > 0 {
		return refused(blockers, []Item{}, ""), nil
	}

	// The copy: go/app and the units, at the same places under a stage of their own.
	stage, err := os.MkdirTemp("", "go-anything-lift-")
	if err != nil {
		return nil, err
	}
	stageApp := frontdoor.AppDirOf(stage)
	if err := app.CopyTree(appDir, stageApp); err != nil {
		return nil, err
	}
	os.RemoveAll(filepath.Join(stageApp, "bin"))
	type staged struct{ dir, staged string }
	var stagedUnits []staged
	for _, u := range units {
		rel, _ := filepath.Rel(goDir, u.dir)
		to := filepath.Join(stage, core.GoDir, rel)
		if err := app.CopyTree(u.dir, to); err != nil {
			return nil, err
		}
		if err := StripUnit(to); err != nil {
			return nil, err
		}
		stagedUnits = append(stagedUnits, staged{u.dir, to})
	}
	// The modules the units and the app require from a folder under go/ go with them.
	roots := []string{appDir}
	for _, u := range units {
		roots = append(roots, u.dir)
	}
	var stagedDeps []staged
	for _, dep := range pathDependencies(roots, goDir) {
		rel, _ := filepath.Rel(goDir, dep)
		to := filepath.Join(stage, core.GoDir, rel)
		if err := app.CopyTree(dep, to); err != nil {
			return nil, err
		}
		if err := StripUnit(to); err != nil {
			return nil, err
		}
		stagedDeps = append(stagedDeps, staged{dep, to})
	}
	if err := frontdoor.LiftApp(stageApp, state); err != nil {
		return nil, err
	}

	var checklist []Item
	dirs := []string{stageApp}
	for _, s := range stagedUnits {
		dirs = append(dirs, s.staged)
	}
	checklist = append(checklist, NoOriginal(repo, config.Run, dirs)...)
	for _, s := range stagedUnits {
		checklist = append(checklist, goChecks(filepath.Base(s.dir), s.staged)...)
	}
	checklist = append(checklist, goChecks("go/app", stageApp)...)
	ci := "run `" + core.Name + " app replay <repo> --build <the binary>` in CI: it checks the recorded cases against the lifted app"
	checklist = append(checklist, item("replay in CI", Warn, ci))
	checklist = append(checklist, TargetItems(repo, stageApp)...)
	checklist = append(checklist, AssetItems(repo, dirs)...)

	var replay *app.ReplayOutcome
	exe, err := frontdoor.Build(stage, state)
	if err != nil {
		checklist = append(checklist, item("build", Fail, err.Error()))
	} else {
		// The lifted binary has no fallback hook, so nothing it reports can say it did not use
		// the original: replay it with the original's entry point moved away.
		hidden, err := Hide(repo, config.Run)
		if err != nil {
			return nil, err
		}
		names := hidden.Names()
		replay, err = app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(exe)})
		hidden.Restore()
		if err != nil {
			return nil, err
		}
		answered := 0
		if replay.Fallback != nil {
			answered = replay.Fallback.Cases
		}
		mark, where := Pass, "moved away for the run: "+strings.Join(names, ", ")
		if len(names) == 0 {
			mark, where = Warn, "nothing in the repository was named by the recorded command, so nothing could be hidden"
		}
		if replay.Passed != replay.Total || answered != 0 {
			mark = Fail
		}
		checklist = append(checklist, item("replay", mark, fmt.Sprintf("%d/%d cases pass against the lifted binary with the original hidden (%s); %d cases fell back to the original", replay.Passed, replay.Total, where, answered)))
	}
	var failed []string
	for _, i := range checklist {
		if i.Mark == Fail {
			failed = append(failed, i.Name+": "+i.Detail)
		}
	}
	if len(failed) > 0 {
		out := refused(failed, checklist, stage)
		out.Replay = replay
		return out, nil
	}

	// Every check passed: the checked copy replaces go/app and the units, through a journal.
	syncs := [][2]string{{stageApp, appDir}}
	for _, s := range append(stagedUnits, stagedDeps...) {
		syncs = append(syncs, [2]string{s.staged, s.dir})
	}
	j := &commitJournal{Stage: stage, Syncs: syncs, Removed: []string{}, Replay: replay}
	if err := j.save(repo); err != nil {
		return nil, err
	}
	binary, state, err := commit(repo, j)
	if err != nil {
		return nil, err
	}
	out := &Outcome{Lifted: true, Blockers: []string{}, Checklist: checklist, Units: []string{}, Removed: relativeTo(repo, j.Removed), Binary: binary, Replay: replay}
	for _, u := range state.Units {
		out.Units = append(out.Units, u.Module)
	}
	return out, nil
}

// unitBindings are what bridge generated for the original to load a port module: a lifted unit
// is a plain Go module, imported by go/app.
var unitBindings = []string{"main.go", "wire.go", "index.cjs", "index.d.ts", "package.json", "package-lock.json", "python", "node_modules", "build", "ruby", "java", "include", "shadow", "batch"}

// StripUnit removes a port module's bindings, and says nothing of what is left.
func StripUnit(dir string) error {
	for _, name := range unitBindings {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// goChecks are gofmt, go vet and go test on a staged module.
func goChecks(name, dir string) []Item {
	var items []Item
	run := func(check string, args ...string) {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off")
		out, err := cmd.CombinedOutput()
		text := strings.TrimSpace(string(out))
		switch {
		case err != nil:
			items = append(items, item(name+": "+check, Fail, tail(text, 10)))
		case check == "gofmt" && text != "":
			items = append(items, item(name+": "+check, Fail, "not formatted: "+text))
		default:
			items = append(items, item(name+": "+check, Pass, "passed"))
		}
	}
	run("gofmt", "gofmt", "-l", ".")
	run("go vet", "go", "vet", "./...")
	run("go test", "go", "test", "./...")
	return items
}

func tail(text string, n int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// sync makes to hold exactly what from holds, and says which files of to it removed.
func sync(from, to string) ([]string, error) {
	var removed []string
	err := filepath.WalkDir(to, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(to, path)
		if _, err := os.Lstat(filepath.Join(from, rel)); os.IsNotExist(err) {
			removed = append(removed, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, path := range removed {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	removeEmptyDirs(to)
	return removed, app.CopyTree(from, to)
}

func removeEmptyDirs(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && path != root {
			dirs = append(dirs, path)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
}

func contextBackground() context.Context { return context.Background() }
