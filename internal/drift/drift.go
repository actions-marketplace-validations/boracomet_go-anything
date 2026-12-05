// Package drift is `app drift` (rust-anything's `drift.rs`): whether the recording still
// describes the original, and the port still matches it. It replays the original and the build
// against `go/app-cases`, and lists the documented examples no case records.
package drift

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

// ReportFile is written next to the cases; replay-report.md is left as it was.
const ReportFile = "drift-report.md"

// laravelGoNews is doctor.LaravelGoNews; tests replace it so that no drift test asks the network.
var laravelGoNews = doctor.LaravelGoNews

// AppDir is where the front door keeps the Go app (rust-anything's `rust/app`): when it has a
// go.mod and no build is given, drift builds it with `go build` and checks that.
var AppDir = core.GoDir + "/app"

// Options are `app drift`'s flags.
type Options struct {
	Repo string
	// Build is the command line of the build to check; "" for none given.
	Build string
	// Command is the build as words (`app drift -- <command>`), used when Build is "".
	Command     []string
	TimeoutSecs *uint64
}

// Drifted is one case that answers differently now.
type Drifted struct {
	Case    string   `json:"case"`
	Args    []string `json:"args"`
	Fields  []string `json:"fields"`
	Verdict string   `json:"verdict"`
}

// Outcome is what `app drift` found.
type Outcome struct {
	// Build is the build checked, nil for none.
	Build []string `json:"build"`
	Cases int      `json:"cases"`
	// Changed are the cases the original no longer matches: it changed upstream.
	Changed []Drifted `json:"changed"`
	// Failing are the cases the build no longer matches.
	Failing []Drifted `json:"failing"`
	// New are the examples in the original's docs that no case records.
	New []string `json:"new"`
	// LaravelGo says a newer go.laravel.com is released than go/app pins: news, never drift
	// (empty without a Laravel Go front door, with the latest pinned, or offline).
	LaravelGo string `json:"laravel_go,omitempty"`
	Drifted   bool   `json:"drifted"`
	Report    string `json:"report"`
}

// The verdicts, as rust-anything words them.
const (
	OriginalChanged = "original changed"
	BothDiffer      = "original and port both differ"
	PortStillOld    = "original changed, port still old"
	PortRegression  = "port regression"
)

func fields(f app.Failure) []string {
	out := []string{}
	for _, p := range f.Problems {
		out = append(out, p.Field)
	}
	return out
}

func failed(out *app.ReplayOutcome) map[string]bool {
	m := map[string]bool{}
	if out != nil {
		for _, f := range out.Failures {
			m[f.Case] = true
		}
	}
	return m
}

// Drift replays the original and the build, lists the unrecorded examples, and writes
// drift-report.md.
func Drift(opts Options) (*Outcome, error) {
	if err := app.CheckTimeout(opts.TimeoutSecs); err != nil {
		return nil, err
	}
	repo, err := filepath.Abs(opts.Repo)
	if err == nil {
		repo, err = filepath.EvalSymlinks(repo)
	}
	if err != nil {
		return nil, fmt.Errorf("no folder %s", opts.Repo)
	}
	dir := app.Dir(repo)
	config, err := app.LoadConfig(repo)
	if err != nil {
		return nil, err
	}
	if config == nil {
		return nil, fmt.Errorf("no %s in %s: run `%s app record` first", app.ConfigFile, dir, core.Name)
	}
	build := opts.Build
	command := opts.Command
	if build == "" && len(command) == 0 {
		appDir := filepath.Join(repo, filepath.FromSlash(AppDir))
		if isFile(filepath.Join(appDir, "go.mod")) {
			exe, cleanup, err := goBuild(appDir)
			if err != nil {
				return nil, err
			}
			defer cleanup()
			command = []string{exe}
		}
	}
	original, err := app.ReplayUnwritten(app.ReplayOptions{Repo: repo, TimeoutSecs: opts.TimeoutSecs})
	if err != nil {
		return nil, err
	}
	var port *app.ReplayOutcome
	if build != "" || len(command) > 0 {
		if port, err = app.ReplayUnwritten(app.ReplayOptions{Repo: repo, Build: build, Command: command, TimeoutSecs: opts.TimeoutSecs}); err != nil {
			return nil, err
		}
	}
	var newExamples []string
	if config.IsServer() {
		newExamples, err = apphttp.UnrecordedExamples(repo)
	} else {
		newExamples, err = app.UnrecordedExamples(repo, config)
	}
	if err != nil {
		return nil, err
	}

	originalFailed, portFailed := failed(original), failed(port)
	out := &Outcome{Cases: original.Total, Changed: []Drifted{}, Failing: []Drifted{}, New: newExamples, Report: filepath.Join(dir, ReportFile)}
	for _, f := range original.Failures {
		verdict := OriginalChanged
		switch {
		case port == nil:
		case portFailed[f.Case]:
			verdict = BothDiffer
		default:
			verdict = PortStillOld
		}
		out.Changed = append(out.Changed, Drifted{Case: f.Case, Args: f.Args, Fields: fields(f), Verdict: verdict})
	}
	if port != nil {
		out.Build = port.Build
		for _, f := range port.Failures {
			verdict := PortRegression
			if originalFailed[f.Case] {
				verdict = BothDiffer
			}
			out.Failing = append(out.Failing, Drifted{Case: f.Case, Args: f.Args, Fields: fields(f), Verdict: verdict})
		}
	}
	out.LaravelGo = laravelGoNews(repo, nil)
	out.Drifted = len(out.Changed) > 0 || len(out.Failing) > 0 || len(out.New) > 0
	if err := os.WriteFile(out.Report, []byte(app.StablePaths(Report(out, original, port))), 0o644); err != nil {
		return nil, fmt.Errorf("writing %s: %w", out.Report, err)
	}
	return out, nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// goBuild builds the Go app in dir into a scratch folder (rust-anything's `cargo_build` of
// `rust/app`).
func goBuild(dir string) (string, func(), error) {
	tmp, err := app.TempDir("drift")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	exe := filepath.Join(tmp, "app")
	cmd := exec.Command("go", "build", "-o", exe, ".")
	cmd.Dir = dir
	if text, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("go build in %s failed: %v\n%s", dir, err, text)
	}
	return exe, cleanup, nil
}

func fence(s string) string { return strings.ReplaceAll(s, "```", "`\u200b``") }

func diffs(b *strings.Builder, drifted []Drifted, replay *app.ReplayOutcome) {
	for _, d := range drifted {
		fmt.Fprintf(b, "\n### %s (%s)\n\nArguments: `%s`\n", d.Case, d.Verdict, app.ShellLine(d.Args))
		for _, f := range replay.Failures {
			if f.Case != d.Case {
				continue
			}
			for _, p := range f.Problems {
				if p.At != nil {
					fmt.Fprintf(b, "\n%s\n", fence(p.At.Describe()))
				}
				fmt.Fprintf(b, "\n%s:\n\n```diff\n%s```\n", p.Field, fence(p.Detail))
			}
			break
		}
	}
}

// Report is drift-report.md, before its temporary paths are made stable.
func Report(out *Outcome, original, port *app.ReplayOutcome) string {
	var b strings.Builder
	b.WriteString("# App drift\n\n")
	fmt.Fprintf(&b, "Original: %d/%d cases match\n\n", original.Passed, original.Total)
	if port != nil {
		fmt.Fprintf(&b, "Build: `%s`: %d/%d cases match\n\n", app.ShellLine(port.Build), port.Passed, port.Total)
	} else {
		fmt.Fprintf(&b, "Build: none (pass --build, or create %s with `app front-door`)\n\n", AppDir)
	}
	if out.LaravelGo != "" {
		fmt.Fprintf(&b, "Laravel Go: %s\n\n", out.LaravelGo)
	}
	if !out.Drifted {
		b.WriteString("No drift: the recording still describes the original, and every documented example is recorded.\n")
		return b.String()
	}
	if len(out.Changed) > 0 {
		fmt.Fprintf(&b, "## Changed upstream\n\nThe original no longer gives what was recorded. If the change is intended, record again (`%s app record`) and port it.\n", core.Name)
		diffs(&b, out.Changed, original)
	}
	if port != nil && len(out.Failing) > 0 {
		b.WriteString("\n## Port failures\n\nThe build no longer matches the recording.\n")
		diffs(&b, out.Failing, port)
	}
	if len(out.New) > 0 {
		fmt.Fprintf(&b, "\n## New examples\n\nDocumented but not recorded; `%s app record` adds them.\n\n", core.Name)
		for _, n := range out.New {
			fmt.Fprintf(&b, "- `%s`\n", n)
		}
	}
	return b.String()
}
