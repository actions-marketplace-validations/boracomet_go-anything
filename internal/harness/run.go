package harness

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

//go:embed driver.py
var driverPy []byte

//go:embed driver.mjs
var driverMjs []byte

// pythonDriver and nodeDriver are the drivers as they are written for a run: with the pinned
// clock (internal/pin) where the driver marks its place. It does nothing unless the run is
// pinned.
func pythonDriver() []byte {
	return bytes.Replace(driverPy, []byte("# "+pin.DriverMarker+"\n"), []byte(pin.Python), 1)
}

func nodeDriver() []byte {
	return bytes.Replace(driverMjs, []byte("// "+pin.DriverMarker+"\n"), []byte(pin.JS), 1)
}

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

func python() string {
	if _, err := exec.LookPath("python3"); err == nil {
		return "python3"
	}
	return "python"
}

// runSide runs every input on one side through its driver and returns one outcome per input.
// A case that runs past the time limit, or on which the process dies (an exit in the original,
// a fatal error in the port), is left out with the reason, and a new driver goes on with the
// next case.
func runSide(ctx context.Context, moduleDir string, m *core.Manifest, s side, inputs []recording.Input, nodeArgs []string) ([]outcome, error) {
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	work := filepath.Join(moduleDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	var driver string
	switch m.Language {
	case core.LangPython:
		driver = filepath.Join(work, "driver.py")
		err = writeAtomic(driver, pythonDriver())
	case core.LangTS:
		driver = filepath.Join(work, "driver.mjs")
		err = writeAtomic(driver, nodeDriver())
	default:
		return nil, fmt.Errorf("source language %s: this milestone records Python and TS/JS", m.Language.DisplayName())
	}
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
	for start := 0; start < len(inputs); {
		cases := make([]map[string]any, 0, len(inputs)-start)
		for _, in := range inputs[start:] {
			cases = append(cases, driverCase(in, modules, classModules))
		}
		payload, err := json.Marshal(map[string]any{"sources": sources, "cases": cases})
		if err != nil {
			return nil, err
		}
		inputsFile := filepath.Join(work, fmt.Sprintf("inputs-%s-%d.json", s, os.Getpid()))
		if err := os.WriteFile(inputsFile, payload, 0o644); err != nil {
			return nil, err
		}
		var args []string
		var name string
		switch m.Language {
		case core.LangPython:
			name = python()
			args = []string{driver, inputsFile, string(s)}
			if wrapper := runExtras(ctx).pythonWrapper; wrapper != "" {
				args = append([]string{wrapper}, args...)
			}
			if s == port {
				args = append(args, filepath.Join(moduleDir, "python"), codegen.LibName(m))
			}
		case core.LangTS:
			name = "node"
			args = append(append([]string(nil), nodeArgs...), driver, inputsFile, string(s))
			if s == port {
				args = append(args, filepath.Join(moduleDir, "index.cjs"))
			}
		}
		run := driverRun{name: name, args: args, dir: root, env: sideEnv(m, s), pinned: pinned, sandbox: box}
		next, err := runDriver(ctx, run, len(cases), func(i int, o outcome) { out[start+i] = o })
		os.Remove(inputsFile)
		if err != nil {
			return nil, err
		}
		start += next
	}
	return out, nil
}

// driverCase is one input as the drivers read it: {"fn", "module", "args", "kwargs"}, or a
// class scenario {"class", "module", "ctor", "calls"}.
func driverCase(in recording.Input, modules, classModules map[string]string) map[string]any {
	if in.Class != "" {
		return map[string]any{"class": in.Class, "module": classModules[in.Class],
			"ctor": json.RawMessage(jsonv.ArrayValue(in.Ctor...).String()), "calls": json.RawMessage(jsonv.ArrayValue(in.Calls...).String())}
	}
	c := map[string]any{"fn": in.Fn, "module": modules[in.Fn], "args": json.RawMessage(jsonv.ArrayValue(in.Args...).String())}
	if in.Kwargs != nil {
		c["kwargs"] = json.RawMessage(in.Kwargs.String())
	}
	return c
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
func sideEnv(m *core.Manifest, s side) []string {
	if s != original {
		return nil
	}
	return []string{block.KillSwitch(m.ModuleName) + "=original"}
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
}

// command is the driver's command line, in its sandbox when it has one.
func (d driverRun) command(ctx context.Context) (*exec.Cmd, error) {
	cmd := exec.Command(d.name, d.args...)
	cmd.Dir = d.dir
	env := append(pin.Environ(os.Environ(), d.pinned), "PYTHONHASHSEED=0", "PYTHONDONTWRITEBYTECODE=1", "PYTHONUTF8=1", "NODE_NO_WARNINGS=1")
	env = append(env, d.env...)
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
		return 0, fmt.Errorf("starting %s: %w", name, err)
	}
	w.Close()
	lines := make(chan []byte)
	go func() {
		sc := bufio.NewScanner(r)
		sc.Buffer(nil, 1<<30)
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(lines)
		r.Close()
	}()
	limit := caseTimeout()
	// Starting the runtime and importing the code is not a case: it gets its own, longer limit.
	timer := time.NewTimer(limit + startupGrace)
	defer timer.Stop()
	current, settled := -1, 0
	for {
		select {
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
			idx, _ := v.Get("i")
			n, _ := idx.Int()
			put(int(n), outcome{Result: v})
			settled = int(n) + 1
		case <-timer.C:
			cancel()
			cmd.Wait()
			if current < 0 {
				return 0, fmt.Errorf("%s did not start within %s", name, limit+startupGrace)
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

// checkBuilt refuses to diff a port module whose library was never built.
func checkBuilt(moduleDir string, m *core.Manifest) error {
	if _, err := os.Stat(build.Library(moduleDir, m)); err != nil {
		return fmt.Errorf("no built library in %s (run `%s build %s` first)", filepath.Join(moduleDir, build.Dir), core.Name, moduleDir)
	}
	return nil
}
