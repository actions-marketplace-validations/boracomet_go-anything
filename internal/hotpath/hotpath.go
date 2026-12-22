// Package hotpath times the functions inside a finished port (`profile --hotpath`): the recorded
// cases run through a private copy of the module, without the bridge, under Go's CPU and memory
// profilers. rust-anything instruments every function (src/profile_hotpath.rs); Go's profiler
// samples the stack instead, so the port runs as it is, and there are shares and no call counts.
package hotpath

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/process"
	"github.com/boracomet/go-anything/internal/profile"
	"github.com/boracomet/go-anything/internal/stage"
	"github.com/boracomet/go-anything/internal/state"
)

//go:embed replay.go.txt
var replay string

const (
	// rate is how many times a second the CPU profiler looks.
	rate = 500
	// defaultSeconds is how long the cases are repeated under it: whole rounds, so every case weighs the
	// same.
	defaultSeconds = 3.0
	// limit ends a round that takes longer than this.
	limit = 60.0
	// timeout ends a replay that hangs.
	timeout = 5 * time.Minute
	// shown is how many functions the page lists.
	shown = 25
)

// seconds is defaultSeconds; a test takes less.
var seconds = defaultSeconds

// Function is one function of the port. A closure counts as the function that holds it.
type Function struct {
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	// Samples is how often the profiler found the port here, or in library and runtime code it
	// called, and OwnPct their share of the port's time. TotalPct also counts the functions of
	// the port it calls.
	Samples  int           `json:"samples"`
	OwnPct   profile.Float `json:"own_pct"`
	TotalPct profile.Float `json:"total_pct"`
	// AllocBytes is what it allocates itself in one round of the cases, library calls included.
	AllocBytes int64 `json:"alloc_bytes"`
}

// Left is what the profile does not cover, and why.
type Left struct {
	Name string `json:"name"`
	// Cases is how many recorded cases it is about, 0 when it is the whole function or class.
	Cases int    `json:"cases,omitempty"`
	Why   string `json:"why"`
}

// Report is what `profile --hotpath` found.
type Report struct {
	Schema string `json:"schema"`
	At     string `json:"at"`
	Module string `json:"module"`
	// Replayed is how many recorded cases ran, Rounds how often, Seconds for how long.
	Replayed int           `json:"replayed"`
	Rounds   int           `json:"rounds"`
	Seconds  profile.Float `json:"seconds"`
	// Partial: not even one round finished, so cases late in the recording are missing.
	Partial bool `json:"partial,omitempty"`
	// Samples is all of the profiler's samples; PortPct of them were in the port or in what it
	// called, WirePct in handing over arguments and results, RuntimePct in the Go runtime
	// (garbage collection).
	Samples    int           `json:"samples"`
	PortPct    profile.Float `json:"port_pct"`
	WirePct    profile.Float `json:"wire_pct"`
	RuntimePct profile.Float `json:"runtime_pct"`
	Functions  []Function    `json:"functions"`
	NotCovered []Left        `json:"not_covered"`
	// NotMeasured says what the numbers leave out.
	NotMeasured []string `json:"not_measured"`
}

// notMeasured is true of every report.
var notMeasured = []string{
	"What the app sees: the bridge is not crossed, and the original's side does nothing here. `bench` times both sides with the crossing.",
	"How often the app calls each function: every recorded case runs equally often, edge cases included.",
	"How often a function ran, and functions that never came up in a sample: the profiler looks 500 times a second and does not count calls.",
}

type hotCase struct {
	Requests []jsonv.Value `json:"requests"`
	Wants    []string      `json:"wants"`
	Object   bool          `json:"object"`
	Class    string        `json:"class,omitempty"`
}

type result struct {
	Left    []string `json:"left"`
	Rounds  int      `json:"rounds"`
	Partial bool     `json:"partial"`
	Seconds float64  `json:"seconds"`
}

// Run profiles the port in moduleDir, which is only read.
func Run(ctx context.Context, moduleDir string) (*Report, error) {
	dir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(core.PortFile))); err != nil {
		return nil, fmt.Errorf("no %s in %s (`profile --hotpath` takes a module made by `bridge`)", core.PortFile, moduleDir)
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, core.CasesFile)); err != nil {
		return nil, fmt.Errorf("no %s in %s (run `%s record %s` first)", core.CasesFile, moduleDir, core.Name, moduleDir)
	}
	recorded, err := core.ReadCases(dir)
	if err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(dir)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "go-anything-hotpath-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	copied := filepath.Join(work, "module")
	if err := os.Mkdir(copied, 0o700); err != nil {
		return nil, err
	}
	if err := stage.Copy(dir, copied, root); err != nil {
		return nil, fmt.Errorf("copying the module: %w", err)
	}
	program := filepath.Join(work, "hotpath.exe")
	if err := build(ctx, copied, m, program); err != nil {
		return nil, err
	}

	rep := &Report{Schema: state.Schema("profile-hotpath"), At: state.Now(), Module: m.ModuleName, Functions: []Function{}, NotCovered: []Left{}, NotMeasured: notMeasured}
	replays, names := requests(m, recorded)
	r := runner{program: program, dir: copied, work: work}
	cpu, stacks, err := r.run(ctx, "cpu", "samples", replays)
	if err != nil {
		return nil, err
	}
	kept, left := split(replays, names, cpu.Left)
	rep.NotCovered = append(left, untouched(m, names, cpu.Left)...)
	rep.Replayed, rep.Rounds, rep.Seconds, rep.Partial = len(kept), cpu.Rounds, profile.Float(math.Round(cpu.Seconds*100)/100), cpu.Partial
	var allocated []profile.Stack
	if len(kept) > 0 {
		if _, allocated, err = r.run(ctx, "memory", "alloc_space", kept); err != nil {
			return nil, err
		}
	}
	at, err := filepath.EvalSymlinks(copied)
	if err != nil {
		return nil, err
	}
	rep.count(codegen.LibName(m)+"/"+core.PortDir, []string{at, copied}, stacks, allocated)
	return rep, nil
}

// callObject makes an object and calls its methods, in a module with classes.
const callObject = `func hotCallObject(c *hotCase) {
	class := classes[c.Class]
	object, err := class.New(c.calls[0].args)
	if err != nil {
		return
	}
	for _, call := range c.calls[1:] {
		class.Methods[call.name](object, call.args)
	}
}`

// build compiles the module's copy as a program that replays the cases: every file that needs cgo
// (the C symbols the wrapper calls) goes, and the replay is its main.
func build(ctx context.Context, dir string, m *core.Manifest, program string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return err
	}
	for _, f := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(parsed.Imports, func(i *ast.ImportSpec) bool { return i.Path.Value == `"C"` }) {
			if err := os.Remove(f); err != nil {
				return err
			}
		}
	}
	serve, objects := "goany.Serve(request, funcs)", "func hotCallObject(*hotCase) {}"
	if len(m.Classes) > 0 {
		serve, objects = "goany.ServeAll(request, funcs, classes)", callObject
	}
	src := strings.NewReplacer("SERVE", serve, "OBJECTS", objects, "RATE", fmt.Sprint(rate)).Replace(replay)
	src = strings.Replace(src, "\t\"time\"\n", "\t\"time\"\n\n\t\""+codegen.LibName(m)+"/goany\"\n", 1)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", program, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return process.StartError(cmd, err)
		}
		return fmt.Errorf("the port does not build:\n%s", strings.TrimSpace(string(out)))
	}
	return nil
}

// requests are the cases as the wrapper would send them over the JSON wire, and what each calls.
func requests(m *core.Manifest, recorded []core.Case) ([]hotCase, []string) {
	want := func(v jsonv.Value) string {
		if _, ok := v.Get("error"); ok {
			return "error"
		}
		return "ok"
	}
	call := func(params []core.Param, args []jsonv.Value, kwargs *jsonv.Value, members ...jsonv.Member) jsonv.Value {
		args, named := bind(params, args, kwargs)
		return jsonv.ObjectValue(append(members, jsonv.Member{Key: "args", Value: jsonv.ArrayValue(args...)}, jsonv.Member{Key: "kwargs", Value: jsonv.ObjectValue(named...)})...)
	}
	text := func(k, v string) jsonv.Member { return jsonv.Member{Key: k, Value: jsonv.StringValue(v)} }
	paramsOf := func(list []core.Export, name string) []core.Param {
		if i := slices.IndexFunc(list, func(e core.Export) bool { return e.Name == name }); i >= 0 {
			return list[i].Params
		}
		return nil
	}
	var out []hotCase
	var names []string
	for _, c := range recorded {
		names = append(names, c.Name())
		if !c.IsScenario() {
			w := "ok"
			if c.OK == nil {
				w = "error"
			}
			out = append(out, hotCase{Requests: []jsonv.Value{call(paramsOf(m.Exports, c.Fn), c.Args, c.Kwargs, text("fn", c.Fn))}, Wants: []string{w}})
			continue
		}
		var class core.Class
		if i := slices.IndexFunc(m.Classes, func(k core.Class) bool { return k.Name == c.Class }); i >= 0 {
			class = m.Classes[i]
		}
		h := hotCase{Object: true, Class: c.Class, Requests: []jsonv.Value{call(class.Constructor, c.Ctor, nil, text("new", c.Class))}, Wants: []string{"ok"}}
		if len(c.Results) > 0 {
			h.Wants[0] = want(c.Results[0])
		}
		// A constructor that threw is the whole scenario: no call follows it.
		for i, step := range c.Calls[:min(len(c.Calls), max(len(c.Results)-1, 0))] {
			name, _ := step.Get("method")
			args, _ := step.Get("args")
			var kwargs *jsonv.Value
			if v, ok := step.Get("kwargs"); ok {
				kwargs = &v
			}
			h.Requests = append(h.Requests, call(paramsOf(class.Methods, name.Str()), args.Items(), kwargs, text("class", c.Class), text("method", name.Str())))
			h.Wants = append(h.Wants, want(c.Results[i+1]))
		}
		out = append(out, h)
	}
	return out, names
}

// bind does to a recorded call what the wrapper does before it crosses: rest arguments become one
// list, and a parameter that was left out gets its default when that is a plain literal.
func bind(params []core.Param, args []jsonv.Value, kwargs *jsonv.Value) ([]jsonv.Value, []jsonv.Member) {
	named := []jsonv.Member{}
	if kwargs != nil {
		named = append(named, kwargs.Members()...)
	}
	args = slices.Clone(args)
	for i, p := range params {
		if p.Rest {
			from := min(i, len(args))
			return append(args[:from:from], jsonv.ArrayValue(args[from:]...)), named
		}
		undefined := false
		if i < len(args) {
			_, undefined = args[i].Get("$undefined")
			if !undefined {
				continue
			}
		}
		value, ok := literal(p.Default)
		if !ok || slices.ContainsFunc(named, func(m jsonv.Member) bool { return m.Key == p.Name }) {
			continue
		}
		if undefined {
			args[i] = value
		} else {
			named = append(named, jsonv.Member{Key: p.Name, Value: value})
		}
	}
	return args, named
}

// literal reads a default as the source spells it, when it is a number, a text without escapes,
// true, false or nothing.
func literal(text string) (jsonv.Value, bool) {
	text = strings.TrimSpace(text)
	switch text {
	case "":
		return jsonv.Value{}, false
	case "True", "true":
		return jsonv.BoolValue(true), true
	case "False", "false":
		return jsonv.BoolValue(false), true
	case "None", "null":
		return jsonv.NullValue(), true
	}
	if q := text[0]; q == '"' || q == '\'' {
		if inside := text[1:max(len(text)-1, 1)]; len(text) > 1 && text[len(text)-1] == q && !strings.ContainsAny(inside, "\\"+string(q)) {
			return jsonv.StringValue(inside), true
		}
		return jsonv.Value{}, false
	}
	v, err := jsonv.Parse([]byte(strings.ReplaceAll(text, "_", "")))
	return v, err == nil && v.Kind() == jsonv.Number
}

type runner struct{ program, dir, work string }

// run replays the cases under one of the two profilers and reads the profile back.
func (r runner) run(parent context.Context, mode, sampleType string, cases []hotCase) (*result, []profile.Stack, error) {
	var in bytes.Buffer
	for _, c := range cases {
		line, err := json.Marshal(c)
		if err != nil {
			return nil, nil, err
		}
		in.Write(append(line, '\n'))
	}
	file := func(name string) string { return filepath.Join(r.work, mode+"-"+name) }
	if err := os.WriteFile(file("cases.jsonl"), in.Bytes(), 0o600); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.program, mode, file("cases.jsonl"), file("profile"), file("result.json"), fmt.Sprint(seconds), fmt.Sprint(limit))
	cmd.Dir = r.dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if parent.Err() != nil {
		return nil, nil, parent.Err()
	}
	if ctx.Err() != nil {
		return nil, nil, fmt.Errorf("replaying the recorded cases took longer than %s", timeout)
	}
	data, readErr := os.ReadFile(file("result.json"))
	if err != nil || readErr != nil {
		said := strings.TrimSpace(stderr.String())
		if len(said) > 2000 {
			said = said[:2000]
		}
		return nil, nil, fmt.Errorf("the port ended the process while the recorded cases were replayed: %v\n%s", cmp.Or(err, readErr), said)
	}
	res := &result{}
	if err := json.Unmarshal(data, res); err != nil {
		return nil, nil, err
	}
	f, err := os.Open(file("profile"))
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	stacks, err := profile.Stacks(f, sampleType)
	return res, stacks, err
}

// split separates the cases that ran as recorded from the ones left out.
func split(cases []hotCase, names, why []string) (kept []hotCase, left []Left) {
	left = []Left{}
	words := map[string]string{
		"panic":     "a panic: a stub that is not ported yet, or arguments the wrapper converts before they cross, which this replay does not",
		"different": "a value here and an error in the recording, or the reverse: the wrapper converts or refuses some arguments before they cross, which this replay does not (`diff` says whether the port is right)",
	}
	for i, c := range cases {
		if why[i] == "" {
			kept = append(kept, c)
			continue
		}
		at := slices.IndexFunc(left, func(l Left) bool { return l.Name == names[i] && l.Why == words[why[i]] })
		if at < 0 {
			at = len(left)
			left = append(left, Left{Name: names[i], Why: words[why[i]]})
		}
		left[at].Cases++
	}
	return kept, left
}

// untouched are the exports no case that ran calls.
func untouched(m *core.Manifest, names, why []string) []Left {
	ran := map[string]bool{}
	for i, n := range names {
		ran[n] = ran[n] || why[i] == ""
	}
	var out []Left
	add := func(name string) {
		if !ran[name] {
			out = append(out, Left{Name: name, Why: "no recorded case of it ran"})
		}
	}
	for _, e := range m.Exports {
		add(e.Name)
	}
	for _, c := range m.Classes {
		add(c.Name)
	}
	for _, b := range m.Batches {
		out = append(out, Left{Name: b.Function + " (batch)", Why: "the recording holds single calls"})
	}
	return out
}

// closure is what Go adds to a function's name for the closures and wrappers it makes in it.
var closure = regexp.MustCompile(`(\.func\d+|\.gowrap\d+|\.deferwrap\d+|\.\d+|-fm|-range\d+)+$`)

// portFunction is the name of a function of the port as its source has it, false when the frame is
// not in the port. pkg is the import path of port/.
func portFunction(pkg, function string) (string, bool) {
	rest, ok := strings.CutPrefix(function, pkg)
	if !ok || rest == "" || rest[0] != '.' && rest[0] != '/' {
		return "", false
	}
	return closure.ReplaceAllString(rest[1:], ""), true
}

// count turns the samples into shares. dirs are the names the module's copy has in the profile.
func (r *Report) count(pkg string, dirs []string, cpu, allocated []profile.Stack) {
	type seen struct {
		file          string
		line          int
		own, total    int64
		allocatedSelf int64
	}
	functions := map[string]*seen{}
	at := func(name string, f profile.Frame) *seen {
		s := functions[name]
		if s == nil {
			s = &seen{file: f.File, line: f.Start}
			functions[name] = s
		}
		if f.Start > 0 && f.File == s.file && (s.line == 0 || f.Start < s.line) {
			s.line = f.Start // the function, not a closure in it
		}
		return s
	}
	var port, wire, runtime int64
	for _, s := range cpu {
		in := map[string]bool{}
		served := false
		for _, f := range s.Frames {
			name, ok := portFunction(pkg, f.Function)
			if !ok {
				served = served || f.Function == "main.main"
				continue
			}
			fn := at(name, f)
			if len(in) == 0 {
				fn.own += s.Value // the innermost: library code below it runs for it
			}
			if !in[name] {
				in[name] = true
				fn.total += s.Value
			}
		}
		switch {
		case len(in) > 0:
			port += s.Value
		case served:
			wire += s.Value
		default:
			runtime += s.Value
		}
	}
	for _, s := range allocated {
		for _, f := range s.Frames {
			if name, ok := portFunction(pkg, f.Function); ok {
				at(name, f).allocatedSelf += s.Value
				break
			}
		}
	}
	share := func(n, of int64) profile.Float {
		if of == 0 {
			return 0
		}
		return profile.Float(math.Round(float64(n)/float64(of)*1000) / 10)
	}
	all := port + wire + runtime
	r.Samples, r.PortPct, r.WirePct, r.RuntimePct = int(all), share(port, all), share(wire, all), share(runtime, all)
	for name, s := range functions {
		file := s.file
		for _, d := range dirs {
			if rel, err := filepath.Rel(d, filepath.FromSlash(file)); err == nil && filepath.IsLocal(rel) {
				file = filepath.ToSlash(rel)
				break
			}
		}
		r.Functions = append(r.Functions, Function{Name: name, File: file, Line: s.line, Samples: int(s.own), OwnPct: share(s.own, port), TotalPct: share(s.total, port), AllocBytes: s.allocatedSelf})
	}
	slices.SortFunc(r.Functions, func(a, b Function) int {
		return cmp.Or(cmp.Compare(b.Samples, a.Samples), cmp.Compare(b.TotalPct, a.TotalPct), cmp.Compare(b.AllocBytes, a.AllocBytes), cmp.Compare(a.Name, b.Name))
	})
}

// Markdown is the report for a person.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Hot path of the port: `%s`\n\n", r.Module)
	cases := fmt.Sprintf("%d recorded cases", r.Replayed)
	if r.Replayed == 1 {
		cases = "1 recorded case"
	}
	fmt.Fprintf(&b, "%s replayed in Go, without the bridge, %d times over (%.1f s, %d samples).\n\n", cases, r.Rounds, float64(r.Seconds), r.Samples)
	if r.Partial {
		b.WriteString("One round did not finish in time: the cases at the end of the recording are missing.\n\n")
	}
	sampled := r.Functions
	if i := slices.IndexFunc(sampled, func(f Function) bool { return f.TotalPct == 0 && f.Samples == 0 }); i >= 0 {
		sampled = sampled[:i]
	}
	if len(sampled) == 0 {
		b.WriteString("No function of the port came up in a sample.\n")
	} else {
		b.WriteString("| Function | Own | Total | Allocated per round | At |\n| --- | ---: | ---: | ---: | --- |\n")
		for _, f := range sampled[:min(len(sampled), shown)] {
			fmt.Fprintf(&b, "| `%s` | %.1f%% | %.1f%% | %s | %s:%d |\n", f.Name, float64(f.OwnPct), float64(f.TotalPct), size(f.AllocBytes), f.File, f.Line)
		}
		if n := len(sampled) - shown; n > 0 {
			fmt.Fprintf(&b, "\n%d more with a smaller share are in `--json`.\n", n)
		}
		fmt.Fprintf(&b, "\nShares are of the port's own CPU time. Own holds the library and runtime code a function calls, total also the port's functions it calls.\n")
		if n := float64(r.PortPct) / 100 * float64(r.Samples); n >= 1 {
			fmt.Fprintf(&b, "They come from %.0f samples, so one can be off by about %.0f points.\n", n, math.Ceil(100/math.Sqrt(n)))
		}
	}
	if r.Samples > 0 {
		fmt.Fprintf(&b, "\nOf all the CPU time, %.0f%% was in the port, %.0f%% in handing over arguments and results, and %.0f%% in the Go runtime.\n", float64(r.PortPct), float64(r.WirePct), float64(r.RuntimePct))
	}
	if len(r.NotCovered) > 0 {
		b.WriteString("\n## Not covered\n\n")
		for _, l := range r.NotCovered {
			if l.Cases > 0 {
				fmt.Fprintf(&b, "- %d of the cases of `%s`: %s.\n", l.Cases, l.Name, l.Why)
			} else {
				fmt.Fprintf(&b, "- `%s`: %s.\n", l.Name, l.Why)
			}
		}
	}
	b.WriteString("\n## Not measured\n\n")
	for _, n := range r.NotMeasured {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	return b.String()
}

func size(n int64) string {
	switch {
	case n == 0:
		return "0"
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}
