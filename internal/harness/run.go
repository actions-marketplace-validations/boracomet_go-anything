package harness

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/pin"
	"github.com/boracomet/go-anything/internal/process"
	"github.com/boracomet/go-anything/internal/recording"
)

// WorkDir holds the drivers and their inputs, inside the port module.
const WorkDir = ".go-anything"

// EnvCaseTimeout is how many seconds one case may run before it is stopped: 10 by default.
const EnvCaseTimeout = "GO_ANYTHING_CASE_TIMEOUT"

func caseTimeout() time.Duration {
	if s, err := strconv.ParseFloat(os.Getenv(EnvCaseTimeout), 64); err == nil && s > 0 {
		return time.Duration(s * float64(time.Second))
	}
	return 10 * time.Second
}

// EnvCaseMaxBytes is the most bytes the original's answer to one input may take: 64 MiB by default.
// A width or a precision of 2147483647 makes a two-billion-character result, and a recording of it
// checks nothing a short one does not (rust-anything's RUST_ANYTHING_CASE_MAX_BYTES).
const EnvCaseMaxBytes = "GO_ANYTHING_CASE_MAX_BYTES"

func caseMaxBytes() int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(EnvCaseMaxBytes))); err == nil && n > 0 {
		return n
	}
	return 64 << 20
}

// tooLarge is why an input whose answer is over the limit has no recorded line.
const tooLarge = "its recorded line is over the size limit for one case (" + EnvCaseMaxBytes + ", 64 MiB by default)"

// startupGrace is how long a driver may take to start and import the code before its first case.
const startupGrace = 60 * time.Second

// side is which side of the port module a run calls.
type side string

const (
	original side = "original"
	port     side = "port"
)

// outcome is what one input did on one side: its result line, or why there is none.
type outcome struct {
	Result jsonv.Value // {"ok"|"error"|"missing", "args_after", "kwargs_after", "stdout", "now"}
	Left   string      // "timed out", or why the run ended before it; Result is unset
}

// runSide runs every input on one side through its driver and returns one outcome per input.
// A case that runs past the time limit, or on which the process dies (an exit in the original,
// a fatal error in the port), is left out with the reason, and a new driver goes on with the
// next case.
func runSide(ctx context.Context, moduleDir string, m *core.Manifest, s side, inputs []recording.Input, nodeArgs []string) ([]outcome, error) {
	if err := refuseNodeOnly(ctx, m, nodeArgs); err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	work := filepath.Join(moduleDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	drv, driver, err := writeDriver(m, moduleDir)
	if err != nil {
		return nil, err
	}
	modules := map[string]string{}
	var sources []string
	classModules := map[string]string{}
	for _, e := range m.Exports {
		modules[e.Name] = filepath.Join(root, e.File)
		sources = append(sources, filepath.Join(root, e.File))
	}
	for _, c := range m.Classes {
		classModules[c.Name] = filepath.Join(root, c.File)
		sources = append(sources, filepath.Join(root, c.File))
	}
	if mod := moduleOf(ctx); mod != "" && s == original {
		// Every function and class is imported from the one module the caller named.
		for n := range modules {
			modules[n] = mod
		}
		for n := range classModules {
			classModules[n] = mod
		}
		sources = []string{mod}
	}
	pinned, err := pin.Load(moduleDir)
	if err != nil {
		return nil, err
	}
	var box *process.Sandbox
	if s == original && sandboxed(ctx) {
		// The original's repository read-only, the network shut, under the CPU limit; it may
		// write to a scratch folder of this run (its TMPDIR on Linux) and to the work folder.
		scratch, err := os.MkdirTemp("", "go-anything-sandbox-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(scratch)
		box = &process.Sandbox{ReadOnly: root, Scratch: scratch, Writable: []string{work}}
	}
	out := make([]outcome, len(inputs))
	if s == port {
		// A function port.go does not define is left to the original by its wrapper (`refresh`
		// binds what the port has): its calls are the port's missing function, not answers of
		// the port, and fall back.
		if lacking := portLacks(moduleDir, m); len(lacking) > 0 {
			var asked []recording.Input
			var at []int
			for i, in := range inputs {
				if in.Class == "" && lacking[in.Fn] {
					out[i] = outcome{Result: jsonv.ObjectValue(jsonv.Member{Key: "missing", Value: jsonv.BoolValue(true)})}
					continue
				}
				asked = append(asked, in)
				at = append(at, i)
			}
			if len(asked) < len(inputs) {
				got, err := runSide(ctx, moduleDir, m, s, asked, nodeArgs)
				if err != nil {
					return nil, err
				}
				for k, o := range got {
					out[at[k]] = o
				}
				return out, nil
			}
		}
	}
	// replay are the inputs earlier drivers ran, in order: a driver started after one stopped
	// runs them again first, its answers to them unused, so the code's state is what one process
	// running every input in order gives it (rust-anything's `record_cases`).
	var replay []recording.Input
	for start := 0; start < len(inputs); {
		given := append(append([]recording.Input(nil), replay...), inputs[start:]...)
		skip := len(replay)
		cases := make([]map[string]any, 0, len(given))
		for _, in := range given {
			cases = append(cases, driverCase(in, modules, classModules))
		}
		payload, err := json.Marshal(map[string]any{"sources": sources, "cases": cases})
		if err != nil {
			return nil, err
		}
		inputsFile, err := writeInputs(work, string(s), payload)
		if err != nil {
			return nil, err
		}
		r := Run{Mode: string(s), Script: driver, Inputs: inputsFile, ModuleDir: moduleDir, Manifest: m,
			RuntimeArgs: nodeArgs, Before: runExtras(ctx).before, StripOnly: runExtras(ctx).stripOnly}
		name, args := drv.Command(r)
		if dev := deviceOf(ctx); dev != nil {
			ad, ok := drv.(androidDriver)
			if !ok {
				return nil, CheckAndroid(m)
			}
			env := deviceEnv(append(pin.Environ(nil, pinned), sideEnv(ctx, m, s, root)...))
			if name, args, err = ad.AndroidCommand(r, dev, env); err != nil {
				return nil, err
			}
		}
		run := driverRun{name: name, args: args, dir: root, env: sideEnv(ctx, m, s, root), pinned: pinned, sandbox: box}
		if s == original {
			run.maxBytes = caseMaxBytes()
		}
		next, err := runDriver(ctx, run, len(cases), func(i int, o outcome) {
			if i >= skip {
				out[start+i-skip] = o
			}
		})
		os.Remove(inputsFile)
		if err != nil {
			return nil, err
		}
		if next <= skip {
			// It stopped on an input it had answered before: the code does not do the same on
			// the same inputs. Go on from here without running them again.
			replay = nil
			continue
		}
		for k := start; k < start+next-skip; k++ {
			if out[k].Left == "" {
				replay = append(replay, inputs[k])
			}
		}
		start += next - skip
	}
	return out, nil
}

// portLacks are the unit's functions port/ defines no func for (none when port/ cannot be read:
// the build then says why).
func portLacks(moduleDir string, m *core.Manifest) map[string]bool {
	defined := map[string]bool{}
	dir := filepath.Join(moduleDir, filepath.Dir(core.PortFile))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil
		}
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				defined[fd.Name.Name] = true
			}
		}
	}
	lacking := map[string]bool{}
	for _, e := range m.Exports {
		if !defined[codegen.ExportGoName(m, e.Name)] {
			lacking[e.Name] = true
		}
	}
	return lacking
}

// writeInputs writes a driver's inputs to a file of its own in the work folder: two runs at once
// (a `gate` and a `diff`, or the two sides of a replay) never share one.
func writeInputs(work, side string, payload []byte) (string, error) {
	f, err := os.CreateTemp(work, "inputs-"+side+"-*.json")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(payload); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// writeDriver writes the language's driver into the port module's work folder: its Driver and
// the script's path.
func writeDriver(m *core.Manifest, moduleDir string) (Driver, string, error) {
	if m.Language == core.LangRuby {
		if err := rubyVersionErr(); err != nil {
			return nil, "", err
		}
	}
	drv, err := Drivers.For(m.Language, m, moduleDir)
	if err != nil {
		return nil, "", err
	}
	work := filepath.Join(moduleDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, "", err
	}
	file, source := drv.Script()
	path := filepath.Join(work, file)
	if err := writeAtomic(path, source); err != nil {
		return nil, "", err
	}
	return drv, path, nil
}

// driverCase is one input as the drivers read it: {"fn", "module", "args", "kwargs"}, or a
// class scenario {"class", "module", "ctor", "calls"}.
func driverCase(in recording.Input, modules, classModules map[string]string) map[string]any {
	if in.Class != "" {
		c := map[string]any{"class": in.Class, "module": classModules[in.Class],
			"ctor": json.RawMessage(jsonv.ArrayValue(in.Ctor...).String()), "calls": json.RawMessage(jsonv.ArrayValue(in.Calls...).String())}
		if in.Snapshot != nil {
			// State exploration: the instance's fields before this call come back as "state".
			c["snapshot"] = *in.Snapshot
			if len(in.Ignore) > 0 {
				c["ignore"] = in.Ignore
			}
		}
		return c
	}
	c := map[string]any{"fn": in.Fn, "module": modules[in.Fn], "args": json.RawMessage(jsonv.ArrayValue(in.Args...).String())}
	if in.Kwargs != nil {
		c["kwargs"] = json.RawMessage(in.Kwargs.String())
	}
	return c
}

type resolveKey struct{}

// ResolveFrom is ctx with the npm packages a TS/JS original imports resolved from dir's
// node_modules when the original's tree has none installed (`--resolve-from`, rust-anything's
// RUST_ANYTHING_RESOLVE_FROM): driver.mjs's resolve hook retries a bare import that is not found
// from dir. The folder must exist; its error names it.
func ResolveFrom(ctx context.Context, dir string) (context.Context, error) {
	abs, err := filepath.Abs(dir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return ctx, fmt.Errorf("resolving %s: %w", dir, err)
	}
	return context.WithValue(ctx, resolveKey{}, abs), nil
}

// refuseNodeOnly is the refusal of `--node-arg` and `--resolve-from` for a module whose original
// does not run under node, before anything runs: the flag would change nothing, and the person who
// gave it would think it had (as `--module` is refused already).
func refuseNodeOnly(ctx context.Context, m *core.Manifest, nodeArgs []string) error {
	if m.Language == core.LangTS {
		return nil
	}
	if len(nodeArgs) > 0 {
		return fmt.Errorf("--node-arg is for TS/JS modules, and this one is %s", m.Language.DisplayName())
	}
	if _, ok := ctx.Value(resolveKey{}).(string); ok {
		return fmt.Errorf("--resolve-from is for TS/JS modules, and this one is %s", m.Language.DisplayName())
	}
	return nil
}

type moduleKey struct{}

// WithModule is ctx with the original imported from this JS module (`record --module`: the
// built output of a TS project) instead of the source files, for the original's side of every
// run. The file must exist; its error names it.
func WithModule(ctx context.Context, module string) (context.Context, error) {
	abs, err := filepath.Abs(module)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return ctx, fmt.Errorf("resolving %s: %w", module, err)
	}
	return context.WithValue(ctx, moduleKey{}, abs), nil
}

func moduleOf(ctx context.Context) string {
	m, _ := ctx.Value(moduleKey{}).(string)
	return m
}

type sandboxKey struct{}

// Sandboxed is ctx with the original's side of every run under it in the sandbox (`record
// --sandbox`, `fuzz --sandbox`): no network, its repository read-only, the CPU limit of
// GO_ANYTHING_SANDBOX_CPU and, on Linux, the memory limit of GO_ANYTHING_SANDBOX_MEMORY_MB. It
// fails when the sandbox tool is missing, rather than letting the original run unsandboxed. The
// port's side is never sandboxed.
func Sandboxed(ctx context.Context) (context.Context, error) {
	if _, err := process.SandboxTool(); err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, sandboxKey{}, true), nil
}

func sandboxed(ctx context.Context) bool {
	on, _ := ctx.Value(sandboxKey{}).(bool)
	return on
}

// sideEnv is what the original's side runs with: while the unit is enabled (`go-anything enable`)
// its files rebind the ported functions to the Go port, and a measurement of the original must
// reach the original, so the unit's switch is set to `original`. Only here: `record`, `diff`,
// `gate`'s held-out inputs and everything else that runs the original go through runSide.
func sideEnv(ctx context.Context, m *core.Manifest, s side, root string) []string {
	if s != original {
		return nil
	}
	env := []string{block.KillSwitch(m.ModuleName) + "=original"}
	if m.Language == core.LangTS {
		env = append(env, tsResolveEnv(m, root)...)
		if dir, ok := ctx.Value(resolveKey{}).(string); ok {
			env = append(env, "GO_ANYTHING_RESOLVE_FROM="+dir)
		}
	}
	return env
}

// driverRun is one driver process to start: the program and its arguments, its folder, the
// environment it adds, the pinned clock of the module (nil: the real one) and the sandbox to run
// it in (nil: none).
type driverRun struct {
	name    string
	args    []string
	dir     string
	env     []string
	pinned  *pin.Pin
	sandbox *process.Sandbox
	// maxBytes is the longest answer taken, 0 for any: a longer one leaves its input out.
	maxBytes int
}

// command is the driver's command line, in its sandbox when it has one.
func (d driverRun) command(ctx context.Context) (*exec.Cmd, error) {
	cmd := exec.Command(d.name, d.args...)
	cmd.Dir = d.dir
	env := append(pin.Environ(os.Environ(), d.pinned), runtimeEnv()...)
	env = append(env, d.env...)
	if d.maxBytes > 0 {
		env = append(env, EnvCaseMaxBytes+"="+strconv.Itoa(d.maxBytes))
	}
	cmd.Env = append(env, runExtras(ctx).env...)
	if d.sandbox != nil {
		wrapped, err := d.sandbox.Wrap(cmd)
		if err != nil {
			return nil, err
		}
		cmd = wrapped
	}
	out := exec.CommandContext(ctx, cmd.Path, cmd.Args[1:]...)
	out.Dir, out.Env = cmd.Dir, cmd.Env
	// A descendant of a stopped driver may still hold its standard error: Wait does not wait
	// for it longer than this.
	out.WaitDelay = time.Second
	return out, nil
}

// runDriver runs one driver process and hands each outcome to put. It returns how many cases
// it settled (recorded, timed out, or lost to the process ending), at least one.
func runDriver(ctx context.Context, run driverRun, total int, put func(int, outcome)) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	name, args := run.name, run.args
	cmd, err := run.command(ctx)
	if err != nil {
		return 0, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	cmd.ExtraFiles = []*os.File{w}
	var stderr bytes.Buffer
	cmd.Stdout = nil // the null device: what the code prints outside a call is not part of any case
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return 0, process.StartError(cmd, err)
	}
	w.Close()
	lines := make(chan []byte)
	go func() {
		sc := bufio.NewScanner(r)
		sc.Buffer(nil, max(1<<30, run.maxBytes+1<<20))
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(lines)
		r.Close()
	}()
	// A driver stopped early (cancelled, past its limit) may leave a descendant holding the
	// pipe: closing the read end lets the reader go, and what it still reads is dropped.
	defer func() {
		r.Close()
		go func() {
			for range lines {
			}
		}()
	}()
	limit := caseTimeout()
	// Starting the runtime and importing the code is not a case: it gets its own, longer limit.
	timer := time.NewTimer(limit + startupGrace)
	defer timer.Stop()
	current, settled := -1, 0
	// leaveOut settles the running input without an answer and stops the driver: the next one runs
	// only the recorded inputs again, so the call left out changes nothing the later inputs see.
	leaveOut := func(why string) (int, error) {
		cancel()
		cmd.Wait()
		put(current, outcome{Left: why})
		return current + 1, nil
	}
	for {
		select {
		case <-ctx.Done():
			cmd.Wait()
			if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
				return 0, fmt.Errorf("%s %s was stopped: %w", name, driverName(args), err)
			}
			return 0, fmt.Errorf("%s %s was stopped: the call was cancelled", name, driverName(args))
		case line, ok := <-lines:
			if !ok {
				err := cmd.Wait()
				if settled >= total {
					return settled, nil
				}
				why := "the process ended before it answered (an exit or abort in the code it ran)"
				if err != nil {
					why += ": " + err.Error()
				}
				if tail := lastLines(stderr.String(), 12); tail != "" {
					// A driver that stops on purpose says why on a line of its own: `error: ...`.
					for _, l := range strings.Split(tail, "\n") {
						if reason, ok := strings.CutPrefix(strings.TrimSpace(l), "error: "); ok {
							why = reason
							break
						}
					}
					why += "\n" + tail
				}
				switch {
				case current < 0:
					return 0, fmt.Errorf("%s %s failed before the first case:\n%s", name, driverName(args), strings.TrimSpace(stderr.String()))
				case current < settled:
					// It ended between two cases: go on from the next one.
					return settled, nil
				}
				put(current, outcome{Left: why})
				return current + 1, nil
			}
			if run.maxBytes > 0 && len(line) > run.maxBytes && current >= settled {
				return leaveOut(tooLarge)
			}
			v, err := jsonv.Parse(line)
			if err != nil {
				cancel()
				return 0, fmt.Errorf("the driver wrote a line that is not JSON: %s", line)
			}
			if st, ok := v.Get("start"); ok {
				n, _ := st.Int()
				current = int(n)
				timer.Reset(limit)
				continue
			}
			if _, ok := v.Get("too_large"); ok {
				return leaveOut(tooLarge)
			}
			idx, _ := v.Get("i")
			n, _ := idx.Int()
			if u, ok := v.Get("unencodable"); ok {
				put(int(n), outcome{Left: "could not encode result: " + u.Str()})
			} else {
				put(int(n), outcome{Result: v})
			}
			settled = int(n) + 1
		case <-timer.C:
			cancel()
			cmd.Wait()
			if current < 0 {
				return 0, fmt.Errorf("%s did not start within %s", name, limit+startupGrace)
			}
			if current < settled {
				// The running case answered before the limit (the driver was slow to go on or to
				// exit): keep its answer and go on from the next one (harness_swift.rs after_kill).
				return settled, nil
			}
			put(current, outcome{Left: fmt.Sprintf("timed out: ran past the per-case limit of %s (%s)", limit, EnvCaseTimeout)})
			return current + 1, nil
		}
	}
}

// driverName is the driver script among a command's arguments.
func driverName(args []string) string {
	for _, a := range args {
		if strings.HasSuffix(a, "driver.py") || strings.HasSuffix(a, "driver.mjs") {
			return a
		}
	}
	return strings.Join(args, " ")
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.TrimSpace(strings.Join(ls, "\n"))
}

func writeAtomic(path string, data []byte) error {
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// checkFresh refuses to diff a port module whose built library is older than its sources: a
// forgotten `build` would otherwise test the previous port (rust-anything's `stale_build`).
func checkFresh(moduleDir string, m *core.Manifest) error {
	lib := build.Library(moduleDir, m)
	if SourcesNewerThan(moduleDir, lib) {
		return fmt.Errorf("%s is older than the port's sources, so diff would test the previous port; run `%s build %s` first", lib, core.Name, moduleDir)
	}
	return nil
}

// SourcesNewerThan is whether any file the port module's library is built from (go.mod, go.sum,
// and the .go, .c, .h and .s files of the module, outside build/ and the work folder), or from
// a module it replaces with a local folder, was changed after built was. False when built is
// not there.
func SourcesNewerThan(moduleDir, built string) bool {
	info, err := os.Stat(built)
	if err != nil {
		return false
	}
	at := info.ModTime()
	for _, f := range moduleSources(moduleDir, map[string]bool{}) {
		if s, err := os.Stat(f); err == nil && s.ModTime().After(at) {
			return true
		}
	}
	return false
}

var localReplace = regexp.MustCompile(`=>\s*(\.\.?/[^\s]+)`)

func moduleSources(dir string, seen map[string]bool) []string {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || seen[real] {
		return nil
	}
	seen[real] = true
	var out []string
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(name, ".") || name == build.Dir || name == "node_modules" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case name == "go.mod" || name == "go.sum":
		case strings.HasSuffix(name, "_test.go"):
			return nil
		case strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".c") || strings.HasSuffix(name, ".h") || strings.HasSuffix(name, ".s"):
		default:
			return nil
		}
		out = append(out, path)
		return nil
	})
	if mod, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
		for _, m := range localReplace.FindAllStringSubmatch(string(mod), -1) {
			dep := filepath.Join(dir, m[1])
			if _, err := os.Stat(filepath.Join(dep, "go.mod")); err == nil {
				out = append(out, moduleSources(dep, seen)...)
			}
		}
	}
	return out
}

// checkBuilt refuses to diff a port module whose library was never built.
func checkBuilt(moduleDir string, m *core.Manifest) error {
	if _, err := os.Stat(build.Library(moduleDir, m)); err != nil {
		return fmt.Errorf("no built library in %s (run `%s build %s` first)", filepath.Join(moduleDir, build.Dir), core.Name, moduleDir)
	}
	return nil
}
