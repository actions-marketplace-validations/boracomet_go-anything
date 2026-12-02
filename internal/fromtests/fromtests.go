// Package fromtests is `record --from-tests -- <test command>` (rust-anything's `from_tests.rs`):
// it runs the original's own test suite and keeps every call it makes to the unit's exported
// functions as recorded inputs, so the cases cover what the project's authors thought worth
// testing, not only generated values.
//
// TS/JS: test runners (Jest, Vitest, ts-jest, node --test) load sources through their own module
// systems, so no Node hook sees the calls. The unit's files get a block appended for the run
// instead, wrapping each exported function declaration, and are restored from a backup
// afterwards (also at the start of the next run, if a run was killed and the file was not edited
// since). Python: an import hook on PYTHONPATH wraps the functions when their module loads; no
// file changes.
//
// A call whose arguments `dec` could not give back is left out: in TS/JS one holding a function,
// a symbol, a cycle, a RegExp, an Error, or an object that is not plain data; in Python one the
// driver's codec cannot write as JSON. The calls kept are inputs: `record` runs them on the
// original like any `--inputs` line, so each case is compared whole (result, arguments after the
// call, stdout) by `diff`.
package fromtests

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/process"
)

const (
	// TestInputs is the capture of the last `record --from-tests`, in the port module, in the
	// `--inputs` format.
	TestInputs = "test-inputs.jsonl"
	// EnvMaxBytes caps the raw capture file a test run writes, in bytes: 1 GiB by default.
	EnvMaxBytes = "GO_ANYTHING_CAPTURE_MAX_BYTES"
	// NotSandboxed is why `record --sandbox` refuses `--from-tests`.
	NotSandboxed = "`--sandbox` does not combine with `--from-tests`: the project's own test suite would run outside the sandbox (and TS/JS capture edits the unit's files for the run). Use one or the other"

	envCapture = "GO_ANYTHING_CAPTURE"
	envFuncs   = "GO_ANYTHING_CAPTURE_FUNCS"

	// perFunction is how many captured calls are kept per function: enough to cover a test
	// suite, small enough to record.
	perFunction     = 1000
	defaultMaxBytes = 1 << 30
	maxSeenPerFn    = 100_000
	maxSeenBytes    = 64 << 20
)

// runsDir is where a capture keeps its files, inside the port module's work folder.
func runsDir(moduleDir string) string {
	return filepath.Join(moduleDir, harness.WorkDir, "from-tests")
}

var nextRun atomic.Uint64

func runID() string { return fmt.Sprintf("%d-%d", os.Getpid(), nextRun.Add(1)) }

// ParseMaxBytes is the byte cap a GO_ANYTHING_CAPTURE_MAX_BYTES value gives: the default when it
// is empty, zero or not a number.
func ParseMaxBytes(raw string) uint64 {
	n, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil || n == 0 {
		return defaultMaxBytes
	}
	return n
}

// FormatBytes writes a byte count in the largest unit it is a whole number of.
func FormatBytes(n uint64) string {
	const kib, mib, gib = 1 << 10, 1 << 20, 1 << 30
	switch {
	case n >= gib && n%gib == 0:
		return fmt.Sprintf("%d GiB", n/gib)
	case n >= mib && n%mib == 0:
		return fmt.Sprintf("%d MiB", n/mib)
	case n >= kib && n%kib == 0:
		return fmt.Sprintf("%d KiB", n/kib)
	}
	return fmt.Sprintf("%d B", n)
}

// Capture is what one test run gave.
type Capture struct {
	// Inputs is the file of captured calls, one {"fn", "args"} per line (with "kwargs" for
	// Python arguments passed by keyword), in the `--inputs` format.
	Inputs string
	// PerFunction is how many distinct calls were kept for each function.
	PerFunction map[string]int
	// Skipped are the exports the capture cannot see (not a function declaration), with why.
	Skipped []string
	// TestsPassed is whether the test command exited 0.
	TestsPassed bool
	// StoppedAtBytes is set when the raw capture hit its byte cap before the tests finished.
	StoppedAtBytes uint64
}

// Calls is how many calls were kept in all.
func (c *Capture) Calls() int {
	n := 0
	for _, k := range c.PerFunction {
		n += k
	}
	return n
}

// CappedNotice says the capture stopped at its byte cap, or "".
func (c *Capture) CappedNotice() string {
	if c.StoppedAtBytes == 0 {
		return ""
	}
	return fmt.Sprintf("capture stopped at %s: later calls were not sampled", FormatBytes(c.StoppedAtBytes))
}

// Remove deletes the capture's inputs file.
func (c *Capture) Remove() { os.Remove(c.Inputs) }

type rawStats struct {
	lines int
	bytes int64
}

// Run runs the test command in the original's folder and returns the calls it made to the
// unit's functions. The byte cap of the raw capture comes from GO_ANYTHING_CAPTURE_MAX_BYTES.
func Run(moduleDir string, command []string) (*Capture, error) {
	c, _, err := run(moduleDir, command, ParseMaxBytes(os.Getenv(EnvMaxBytes)))
	return c, err
}

func run(moduleDir string, command []string, maxBytes uint64) (*Capture, rawStats, error) {
	maxBytes = max(maxBytes, 1)
	var stats rawStats
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, stats, err
	}
	if len(command) == 0 {
		return nil, stats, errors.New("--from-tests needs the test command after `--`, e.g. `-- npx jest` or `-- pytest`")
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, stats, err
	}
	dir, err := filepath.Abs(runsDir(moduleDir))
	if err != nil {
		return nil, stats, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, stats, err
	}
	id := runID()
	raw := filepath.Join(dir, "test-calls."+id+".raw.jsonl")
	os.Remove(raw)
	defer os.Remove(raw)

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = root
	// What the tests print goes to standard error: standard output is record's own report.
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	env := append(os.Environ(), envCapture+"="+raw, EnvMaxBytes+"="+strconv.FormatUint(maxBytes, 10), "CI=1",
		// An enabled unit's files rebind its functions to the port: the tests must call the original.
		block.KillSwitch(m.ModuleName)+"=original")
	var skipped []string
	shown := strings.Join(command, " ")
	var state *os.ProcessState
	switch m.Language {
	case core.LangTS:
		r, err := instrumentJS(root, m.Exports, &skipped)
		if err != nil {
			return nil, stats, err
		}
		cmd.Env = env
		state, err = process.Status(cmd, process.Tests)
		if rerr := r.Close(); rerr != nil {
			fmt.Fprintln(os.Stderr, rerr)
		}
		if err != nil {
			return nil, stats, fmt.Errorf("running `%s`: %w", shown, err)
		}
	case core.LangPython:
		hook := filepath.Join(dir, "hook-"+id)
		if err := os.MkdirAll(hook, 0o755); err != nil {
			return nil, stats, err
		}
		defer os.RemoveAll(hook)
		text, err := pythonHook()
		if err != nil {
			return nil, stats, err
		}
		if err := os.WriteFile(filepath.Join(hook, "sitecustomize.py"), []byte(text), 0o644); err != nil {
			return nil, stats, err
		}
		want := map[string][]string{}
		for _, e := range m.Exports {
			path, err := filepath.Abs(filepath.Join(root, e.File))
			if err != nil {
				return nil, stats, err
			}
			if real, err := filepath.EvalSymlinks(path); err == nil {
				path = real
			}
			want[path] = append(want[path], e.Name)
		}
		funcs, err := json.Marshal(want)
		if err != nil {
			return nil, stats, err
		}
		pythonPath := hook
		if old := os.Getenv("PYTHONPATH"); old != "" {
			pythonPath += string(os.PathListSeparator) + old
		}
		cmd.Env = append(env, "PYTHONPATH="+pythonPath, envFuncs+"="+string(funcs), "PYTHONDONTWRITEBYTECODE=1")
		state, err = process.Status(cmd, process.Tests)
		if err != nil {
			return nil, stats, fmt.Errorf("running `%s`: %w", shown, err)
		}
	default:
		return nil, stats, fmt.Errorf("--from-tests captures TS/JS and Python test suites; this unit is %s", m.Language.DisplayName())
	}

	exported := map[string]bool{}
	for _, e := range m.Exports {
		exported[e.Name] = true
	}
	seen := map[uint64]bool{}
	reservoirs := map[string]*reservoir{}
	capped := false
	if f, err := os.Open(raw); err == nil {
		rd := bufio.NewReader(f)
		for {
			line, err := rd.ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				// A half-read file is not a sample: what was read so far is kept.
				break
			}
			if text := strings.TrimRight(line, "\r\n"); text != "" && utf8.ValidString(text) {
				if v, perr := jsonv.Parse([]byte(text)); perr == nil {
					if c, ok := v.Get("__ga_capped"); ok && c.Kind() == jsonv.Bool && c.Bool() {
						capped = true
					} else {
						stats.lines++
						fn, _ := v.Get("fn")
						args, hasArgs := v.Get("args")
						if fn.Kind() == jsonv.String && exported[fn.Str()] && hasArgs && args.Kind() == jsonv.Array && !seen[seenKey(text)] {
							seen[seenKey(text)] = true
							r := reservoirs[fn.Str()]
							if r == nil {
								r = newReservoir(fn.Str())
								reservoirs[fn.Str()] = r
							}
							r.offer(text)
						}
					}
				}
			}
			if err != nil {
				break
			}
		}
		f.Close()
	}
	if info, err := os.Stat(raw); err == nil {
		stats.bytes = info.Size()
		if uint64(info.Size()) >= maxBytes {
			capped = true
		}
	}
	// Sorted by function name, so the file does not depend on the order the capture wrote them.
	names := make([]string, 0, len(reservoirs))
	for n := range reservoirs {
		names = append(names, n)
	}
	sort.Strings(names)
	var out strings.Builder
	per := map[string]int{}
	for _, n := range names {
		per[n] = len(reservoirs[n].slots)
		for _, l := range reservoirs[n].slots {
			out.WriteString(l)
			out.WriteByte('\n')
		}
	}
	inputs := filepath.Join(dir, "test-inputs."+id+".jsonl")
	if err := os.WriteFile(inputs, []byte(out.String()), 0o644); err != nil {
		return nil, stats, fmt.Errorf("writing %s: %w", inputs, err)
	}
	c := &Capture{Inputs: inputs, PerFunction: per, Skipped: skipped, TestsPassed: state != nil && state.Success()}
	if capped {
		c.StoppedAtBytes = maxBytes
	}
	return c, stats, nil
}

// seenKey is a stable hash of one captured line, to recognize a repeat without keeping the line.
func seenKey(line string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(line))
	return h.Sum64()
}

// WithOwnInputs is the inputs file `record` takes: the captured calls, after the `--inputs` file
// own when there is one. A combined file is made in the work folder; Remove it after recording.
func WithOwnInputs(moduleDir, own, captured string) (string, error) {
	if own == "" {
		return captured, nil
	}
	text, err := os.ReadFile(own)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", own, err)
	}
	if len(text) > 0 && text[len(text)-1] != '\n' {
		text = append(text, '\n')
	}
	more, err := os.ReadFile(captured)
	if err != nil {
		return "", err
	}
	dir := runsDir(moduleDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	combined := filepath.Join(dir, "record-inputs."+runID()+".jsonl")
	if err := os.WriteFile(combined, append(text, more...), 0o644); err != nil {
		return "", err
	}
	return combined, nil
}

// Publish copies the captured inputs to the port module's test-inputs.jsonl, whole or not at all.
func Publish(moduleDir, captured string) error {
	data, err := os.ReadFile(captured)
	if err != nil {
		return fmt.Errorf("reading %s: %w", captured, err)
	}
	dest := filepath.Join(moduleDir, TestInputs)
	tmp := filepath.Join(moduleDir, "."+TestInputs+"."+runID()+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("replacing %s: %w", dest, err)
	}
	return nil
}
