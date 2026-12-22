// Package profile runs a real workload under the language's own profiler and says what to port:
// the counterpart of rust-anything's `profile.rs`.
//
// Porting a leaf function rarely pays: each call into Go costs more than the leaf's work. What
// pays is moving a hot loop with its callers, keeping the data on the Go side, and using all
// cores. This step finds those: hot functions in the repository, by inclusive time, with the
// callers that spend it, call counts where the profiler has them, and a recommendation each.
//
// TS/JS runs under node's CPU profiler, Python under cProfile. The reference also profiles Go,
// Java and Ruby originals; those source languages are a later milestone and answer with the
// profiler to use instead.
package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/walk"
)

// Schema is the report's `schema` field.
const Schema = "go-anything/profile@1"

// Shown is how many hot functions the report and `--json` hold. `go` picks from all of them, so
// Report.Hot keeps every function with at least 1% of the run and only the output is cut.
const Shown = 25

const (
	// ShortRunMs is the run length below which the report says its shares are noisy.
	ShortRunMs = 300.0
	// MinRunMs is the run length below which a run says too little about where the time goes to
	// advise a port.
	MinRunMs = 100.0
	// MinSharePct is the share of the run under which a function is not "hot".
	MinSharePct = 5.0
)

// ChildAdvice is what to do instead of porting when the time goes to child processes.
const ChildAdvice = "Porting code will not speed this up: keep one long-lived process " +
	"open, batch the commands, or call the API directly."

// timeout bounds a workload: the reference gives a test run half an hour.
const timeout = 30 * time.Minute

// Float is a float64 that JSON prints the way serde does (whole numbers keep a `.0`) and never
// as negative zero, NaN or infinity.
type Float float64

// MarshalJSON implements json.Marshaler.
func (f Float) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if v != v || v > 1e300 || v < -1e300 || v == 0 {
		v = 0
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

// Caller is a function that calls a hot one.
type Caller struct {
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
	// Ms is the time of the callee spent under this caller.
	Ms Float `json:"ms"`
	// Calls from this caller, when the profiler counts calls.
	Calls *uint64 `json:"calls,omitempty"`
}

// Hot is a function with at least 1% of the run.
type Hot struct {
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
	// Unit is the analyzed unit holding the function (null outside every unit), and Exported
	// says whether the unit exports it.
	Unit      *string  `json:"unit"`
	Exported  bool     `json:"exported"`
	SelfMs    Float    `json:"self_ms"`
	TotalMs   Float    `json:"total_ms"`
	TotalPct  Float    `json:"total_pct"`
	Calls     *uint64  `json:"calls,omitempty"`
	NsPerCall *Float   `json:"ns_per_call,omitempty"`
	Callers   []Caller `json:"callers"`
	Advice    string   `json:"advice"`
	// Portable says the unit may move to Go (not marked keep or blocked).
	Portable bool `json:"portable"`
	// JSOnly is why `bridge` keeps this exported function in the source language (a callback, a
	// RegExp, a generator...), judged by the same rules `bridge` applies. `go` never picks it.
	// The field keeps the reference's name; the manifest calls the same thing `kept`.
	JSOnly *string `json:"js_only,omitempty"`
	// Params are the parameters of the exported function.
	Params []string `json:"params"`
	// Batch is `function:param` for `bridge --batch` when the advice is to batch it.
	Batch *string `json:"batch,omitempty"`
	// ChildPct is the share of this function's time spent waiting (on child processes it
	// started, itself or through the functions it calls; in Python also sleeps, sockets, locks
	// and queues). `go` passes over a function that mostly waits.
	ChildPct *Float `json:"child_pct,omitempty"`
}

// MostlyWaits reports whether most of the time goes to waiting: the same work in Go still waits.
func (h *Hot) MostlyWaits() bool { return h.ChildPct != nil && float64(*h.ChildPct) >= 50 }

// ChildProcess is time a function in user code (the repository or the workload script) spent
// waiting on child processes it started (`execSync`, `subprocess.run`, `os.system`...), itself
// or through a library.
type ChildProcess struct {
	// Command is the program, when the call passes it as a literal (`sleep` for
	// `execSync("sleep 0.2")`).
	Command *string `json:"command,omitempty"`
	File    string  `json:"file"`
	// Line is the call's line when the function makes one such call, else the function's line.
	Line int `json:"line"`
	// Function makes the call.
	Function string `json:"function"`
	Ms       Float  `json:"ms"`
	// Share is the percent of the whole run.
	Share Float `json:"share"`
}

// Compiled is a function the repository already compiles to machine code (numba, Cython, JAX).
type Compiled struct {
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
	By   string `json:"by"`
}

// Report is what `profile` found.
type Report struct {
	Pprof    *PprofInfo `json:"pprof,omitempty"`
	Schema   string     `json:"schema"`
	Language core.Lang  `json:"language"`
	Command  []string   `json:"command"`
	TotalMs  Float      `json:"total_ms"`
	// RepoPct is the share of the run spent in the repository's own code (the rest: runtime,
	// libraries).
	RepoPct Float `json:"repo_pct"`
	// Hot holds every function with at least 1% of the run, hottest first; the first Shown are
	// serialized and printed.
	Hot []Hot `json:"hot"`
	// Compiled are the functions the repository already compiles to machine code.
	Compiled []Compiled `json:"compiled,omitempty"`
	// ChildPct is the percent of the run spent waiting on child processes; 0 below 1%.
	ChildPct Float `json:"child_pct,omitzero"`
	// ChildProcesses is where the run waits on child processes, longest first (each at least 1%
	// of the run).
	ChildProcesses []ChildProcess `json:"child_processes,omitempty"`
	// SourceMaps are the compiled JavaScript scripts the run executed that name a source map: the
	// sources their functions are reported at, or why they stay at the compiled file.
	SourceMaps []ScriptMap `json:"source_maps,omitempty"`

	analysis *analyze.Report
}

// Analysis is the plan the hot functions were judged with, nil when there is none.
func (r *Report) Analysis() *analyze.Report { return r.analysis }

// Ceiling is how much faster the whole run would get if a part of it took no time at all: Amdahl's
// law for a part of totalPct percent, childPct percent of which waits and stays. Nil when the part
// is nothing. At most 100: shares are not exact enough to say more.
func Ceiling(totalPct float64, childPct *float64) *float64 {
	p := totalPct / 100
	if childPct != nil {
		p *= 1 - *childPct/100
	}
	if !(p > 0) {
		return nil
	}
	c := math.Round(100/(1-min(p, 0.99))) / 100
	return &c
}

// ScriptMap is a script the run executed that names a source map (`//# sourceMappingURL=`).
type ScriptMap struct {
	// Script is the script V8 ran, from the repository root.
	Script string `json:"script"`
	// Sources are the sources its functions are reported at, from the repository root.
	Sources []string `json:"sources,omitempty"`
	// Unmapped is why its functions stay at the script: the map could not be read, or names no
	// source on disk.
	Unmapped string `json:"unmapped,omitempty"`
	// ChangedSinceBuild are the sources whose text differs from the text the map holds for them:
	// the script was built from an older version, and the lines shown are that version's.
	ChangedSinceBuild []string `json:"changed_since_build,omitempty"`
}

// encode is json.Marshal without HTML escaping (`<module>` stays readable).
func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// MarshalJSON serializes the first Shown hot functions.
func (r Report) MarshalJSON() ([]byte, error) {
	type plain Report
	p := plain(r)
	if len(p.Hot) > Shown {
		p.Hot = p.Hot[:Shown]
	}
	if p.Hot == nil {
		p.Hot = []Hot{}
	}
	if p.Command == nil {
		p.Command = []string{}
	}
	return encode(p)
}

// JSON renders the report as `--json` prints it: indented by two spaces, with a trailing newline.
func (r *Report) JSON() ([]byte, error) {
	compact, err := r.MarshalJSON()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, compact, "", "  "); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// Notes say how far to trust the shares: how long the run was, what the profiler adds to it, and
// the time that is spent waiting.
func (r *Report) Notes() []string {
	var notes []string
	if r.Pprof != nil {
		notes = append(notes, r.Pprof.Warnings...)
	} else if float64(r.TotalMs) < ShortRunMs {
		notes = append(notes, fmt.Sprintf(
			"The run took %.0f ms, start-up included: shares of a run this short move by tens of points "+
				"between runs. Loop the workload or give it a bigger input before acting on a share.",
			float64(r.TotalMs)))
	}
	if r.Pprof == nil {
		if p, ok := Profilers.Lookup(r.Language); ok && p.Note() != "" {
			notes = append(notes, p.Note())
		}
	}
	var mapped []string
	for _, m := range r.SourceMaps {
		if len(m.Sources) > 0 {
			mapped = append(mapped, fmt.Sprintf("`%s` -> `%s`", m.Script, strings.Join(m.Sources, "`, `")))
		}
	}
	if len(mapped) > 0 {
		more := ""
		if len(mapped) > 3 {
			more = fmt.Sprintf("; %d more", len(mapped)-3)
			mapped = mapped[:3]
		}
		notes = append(notes, fmt.Sprintf("The run executed compiled JavaScript; its functions are shown at the source its "+
			"source map names (%s%s).", strings.Join(mapped, "; "), more))
	}
	for _, m := range r.SourceMaps {
		if m.Unmapped != "" {
			notes = append(notes, fmt.Sprintf("`%s` names a source map that was not used (%s): its functions are shown in "+
				"the compiled file, outside the analyzed units.", m.Script, m.Unmapped))
		}
		if len(m.ChangedSinceBuild) > 0 {
			notes = append(notes, fmt.Sprintf("`%s` changed since `%s` was built from it: the lines shown are those of the "+
				"version that ran. Rebuild and profile again before porting by them.", strings.Join(m.ChangedSinceBuild, "`, `"), m.Script))
		}
	}
	var waiting []string
	for i := range r.Hot {
		if r.Hot[i].MostlyWaits() {
			waiting = append(waiting, "`"+r.Hot[i].Name+"`")
		}
	}
	if len(waiting) > 0 {
		if len(waiting) > 3 {
			waiting = waiting[:3]
		}
		notes = append(notes, fmt.Sprintf(
			"Most of the time of %s goes to waiting (child processes, sleeps, blocked reads, locks, queues): "+
				"porting does not shorten a wait.", strings.Join(waiting, ", ")))
	}
	return notes
}

// ChildSummary is "38% of the run waits on child processes (`sleep` from `lib.js:6`)." With
// several, "(mostly `sleep` from ...)". Empty when under 1% of the run waits.
func (r *Report) ChildSummary() string {
	if float64(r.ChildPct) < 1 {
		return ""
	}
	if len(r.ChildProcesses) == 0 {
		return fmt.Sprintf("%.0f%% of the run waits on child processes.", float64(r.ChildPct))
	}
	top := r.ChildProcesses[0]
	var from string
	if top.Command != nil {
		from = fmt.Sprintf("`%s` from `%s:%d`", *top.Command, top.File, top.Line)
	} else {
		from = fmt.Sprintf("from `%s` at `%s:%d`", top.Function, top.File, top.Line)
	}
	mostly := ""
	if len(r.ChildProcesses) > 1 {
		mostly = "mostly "
	}
	return fmt.Sprintf("%.0f%% of the run waits on child processes (%s%s).", float64(r.ChildPct), mostly, from)
}

// Profile runs the workload under the language's profiler and reports what to port. lang is the
// source language, detected from the repository when empty.
func Profile(ctx context.Context, root string, command []string, lang core.Lang) (*Report, error) {
	return ProfileFor(ctx, "profile", root, command, lang)
}

// ProfileFor is Profile for a command that profiles first (`go`): caller names it in messages.
func ProfileFor(ctx context.Context, caller, root string, command []string, lang core.Lang) (*Report, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("give the workload to run after `--`, e.g. `%s %s . -- node bench.mjs`", core.Name, caller)
	}
	abs, err := resolveWorkloadRoot(root, caller)
	if err != nil {
		return nil, err
	}
	if lang == "" {
		lang = detect(abs)
	}
	if err := unsupported(caller, lang); err != nil {
		return nil, err
	}
	work, done, err := workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	p, _ := Profilers.Lookup(lang)
	var maps []ScriptMap
	var functions map[key]*acc
	var unowned, total float64
	if mp, ok := p.(interface {
		RunMapped(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, []ScriptMap, error)
	}); ok {
		functions, unowned, total, maps, err = mp.RunMapped(ctx, abs, command, work)
	} else {
		functions, unowned, total, err = p.Run(ctx, abs, command, work)
	}
	if err != nil {
		return nil, err
	}
	r := buildReport(abs, lang, command, functions, unowned, total)
	r.SourceMaps = maps
	return r, nil
}

// workDir is a scratch folder of this call's own, so calls at the same time never share one, and
// the function that removes it once the call is done.
func workDir() (string, func(), error) {
	work, err := os.MkdirTemp("", "go-anything-profile-")
	if err != nil {
		return "", nil, err
	}
	return work, func() { os.RemoveAll(work) }, nil
}

// resolveWorkloadRoot is the repository folder as an absolute path, or the words a missing
// folder and a file get: a file would be the workload's working directory and fail as if the
// program were missing.
func resolveWorkloadRoot(root, caller string) (string, error) {
	abs, err := walk.ResolveRoot(root)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s is a file; `%s` takes the folder of the repository", root, caller)
	}
	return abs, nil
}

// detect picks the language of a repository, defaultLanguage when no plugin finds anything (as
// `analyze`).
func detect(root string) core.Lang {
	if a, ok := analyze.Detect(root); ok {
		return a.Lang()
	}
	return defaultLanguage
}

// unsupported is the answer for a language `profile` does not run: the profiler to use instead.
func unsupported(caller string, lang core.Lang) error {
	if Profilers.Has(lang) {
		return nil
	}
	why := fmt.Sprintf("`%s` does not run %s workloads", caller, lang.DisplayName())
	if advice, ok := otherProfilers[lang]; ok {
		why = fmt.Sprintf(advice, caller)
	}
	return &core.MissingStep{Lang: lang, Step: core.StepProfile, Why: why}
}

// Profiler runs a workload of a language under its profiler and reads the run back: the hot
// functions with their callers, and what in the code waits. A language registers one from an
// init function in its own file (node.go, python.go).
type Profiler interface {
	// Run runs command in root under the profiler, with work as a scratch folder: the time of
	// each function, the time no function of the repository owns, and the whole run's time.
	Run(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, error)
	// Note is a sentence on how the profiler skews the times, "" when it does not much.
	Note() string
	// SpawnCalls are the calls in a source file (path, text) that start a child process and wait
	// for it.
	SpawnCalls(path, source string) []spawnCall
	// Functions are the functions of a source file with their parameters, kept ones included.
	Functions(file string, data []byte) []lang.Fn
	// Compiled are the functions of the repository at root that a decorator or a tool already
	// compiles (numba, Cython), where a Go port gains little.
	Compiled(root string) []Compiled
}

// Profilers are the registered languages' Profiler parts.
var Profilers = core.NewRegistry[Profiler](core.StepProfile, nil)

// otherProfilers is rust-anything's advice for a language `profile` does not run: the profiler
// to use instead, with %s for the command (`profile` or `go`). A language that registers a
// Profiler is no longer answered from here.
var otherProfilers = map[core.Lang]string{
	core.LangJava:   "`%s` does not run Java workloads yet; use JFR (`jfr print --stack-depth 256`) and port the hot loops it shows",
	core.LangKotlin: "`%s` does not run Kotlin workloads yet; use JFR (`jfr print --stack-depth 256`) and port the hot loops it shows",
	core.LangRuby:   "`%s` does not run Ruby workloads yet; use `stackprof` or `ruby-prof` and port the hot loops it shows",
	core.LangRust:   "`%s` does not run Rust workloads yet; use `cargo flamegraph` (or `perf record -g`) and port the hot functions it shows",
	core.LangC:      "`%s` does not run C workloads yet; use Instruments' Time Profiler on macOS (or `perf record -g` on Linux) and port the hot loops it shows",
	core.LangPHP:    "`%s` does not run PHP workloads yet; use SPX or Xdebug's profiler and port the hot loops it shows",
	core.LangCSharp: "`%s` does not run C# workloads yet; use `dotnet-trace` or your IDE's profiler and port the hot loops it shows",
	core.LangPowerShell: "`%s` does not run PowerShell workloads yet. Time one `pwsh` start first " +
		"(`Measure-Command { pwsh -NoProfile -c 1 }`): when a tool starts a shell per " +
		"command, start-up is the slow part and no port fixes it; keep one shell open. For a " +
		"script whose own logic is slow, time its functions with `Measure-Command` and port " +
		"those",
	core.LangSwift: "`%s` does not run Swift workloads yet; use Instruments' Time Profiler (or `perf record -g` on Linux) and port the hot functions it shows",
}

// runWorkload runs the workload in dir with its stdout sent to this process's stderr (the report
// owns stdout) and returns how long it took.
func runWorkload(ctx context.Context, dir string, argv, env []string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	start := time.Now()
	err := cmd.Run()
	took := time.Since(start)
	if err != nil {
		var exit *exec.ExitError
		switch {
		case errors.As(err, &exit):
			return took, fmt.Errorf("the workload failed (%s)", exit.ProcessState)
		case ctx.Err() != nil:
			return took, fmt.Errorf("the workload was stopped: %w", ctx.Err())
		}
		return took, fmt.Errorf("running %s: %w", argv[0], err)
	}
	return took, nil
}

// output runs a quick helper and returns what it printed.
func output(cmd *exec.Cmd) (string, error) {
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

// envWithout is the environment with the named variables removed.
func envWithout(names ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		drop := false
		for _, n := range names {
			if strings.HasPrefix(kv, n+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}
