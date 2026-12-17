package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/pin"
)

// Bench implements core.Bencher.
func (Harness) Bench(ctx context.Context, moduleDir string, opts core.BenchOptions) ([]core.BenchRow, error) {
	return Bench(ctx, moduleDir, opts)
}

// Bench times the recorded cases on the original and on the Go port, bridge included, as the
// original's callers call it (rust-anything's `bench`): per function, whole passes over its
// recorded arguments until MinMs has passed on each side; per class, whole scenarios
// (construct, then every call). Errors count as calls. A function whose recorded cases do not
// all match is marked Failing: its time is the cost of failing, not of the work.
func Bench(ctx context.Context, moduleDir string, opts core.BenchOptions) ([]core.BenchRow, error) {
	if opts.MinMs < 1 {
		return nil, errors.New("`--min-ms` must be at least 1")
	}
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("%s in %s holds no case: run `%s record` first", core.CasesFile, moduleDir, core.Name)
	}
	if err := checkBuilt(moduleDir, m); err != nil {
		return nil, err
	}
	// A run that ends early must not leave the previous timings to be read as its own.
	saved := filepath.Join(moduleDir, BenchFile)
	if err := os.Remove(saved); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	rows, err := timeCases(ctx, moduleDir, m, cases, opts, "bench")
	if err != nil {
		return nil, err
	}
	// A bench is not a change to the port: the diff it runs only says which rows to trust.
	d, err := Diff(ctx, moduleDir, core.DiffOptions{NodeArgs: opts.NodeArgs})
	if err != nil {
		return nil, err
	}
	markFailing(rows, d)
	if rows == nil {
		rows = []core.BenchRow{}
	}
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(saved, append(data, '\n')); err != nil {
		return nil, err
	}
	return rows, nil
}

// markFailing marks the rows of the functions and classes whose recorded cases do not all match
// in d, or that the port lacks (a class's row is "class Name").
func markFailing(rows []core.BenchRow, d *Outcome) {
	failing := map[string]bool{}
	for _, n := range d.Missing {
		failing[n] = true
	}
	for _, s := range d.Mismatches {
		failing[s.Fn] = true
	}
	for i := range rows {
		rows[i].Failing = failing[strings.TrimPrefix(rows[i].Fn, "class ")]
	}
}

// BenchFile is where `bench` leaves its rows, relative to the port module, for `report`: a JSON
// array of core.BenchRow (`fn`, `cases`, `original_ns`, `go_ns`, `speedup`, `failing` when
// set), the same rows `bench --json` prints. rust-anything keeps its timings in
// `.rust-anything/bench.json`.
const BenchFile = WorkDir + "/bench.json"

// timeCases runs the driver in its bench mode: one process with the original and the port
// loaded, one row per function and class.
func timeCases(ctx context.Context, moduleDir string, m *core.Manifest, cases []core.Case, opts core.BenchOptions, mode string) ([]core.BenchRow, error) {
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	work := filepath.Join(moduleDir, WorkDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	modules, classModules := map[string]string{}, map[string]string{}
	var sources []string
	async := []string{}
	for _, e := range m.Exports {
		modules[e.Name] = filepath.Join(root, e.File)
		sources = append(sources, filepath.Join(root, e.File))
		if e.IsAsync {
			async = append(async, e.Name)
		}
	}
	for _, c := range m.Classes {
		classModules[c.Name] = filepath.Join(root, c.File)
		sources = append(sources, filepath.Join(root, c.File))
	}
	var list []map[string]any
	for _, c := range cases {
		list = append(list, driverCase(inputOf(c), modules, classModules))
	}
	payload, err := json.Marshal(map[string]any{"sources": sources, "cases": list, "async": async})
	if err != nil {
		return nil, err
	}
	line, err := runTimingDriver(ctx, moduleDir, m, root, mode, payload, opts)
	if err != nil {
		return nil, err
	}
	var out struct {
		Rows []core.BenchRow `json:"rows"`
	}
	if err := json.Unmarshal(line, &out); err != nil {
		return nil, fmt.Errorf("the bench driver wrote no timings: %v", err)
	}
	return out.Rows, nil
}

// runTimingDriver runs the language's driver in a timing mode (`bench`, `baseline`, `sweep`) on
// the payload and returns the one line of timings it writes to file descriptor 3.
func runTimingDriver(ctx context.Context, moduleDir string, m *core.Manifest, root, mode string, payload []byte, opts core.BenchOptions) ([]byte, error) {
	work := filepath.Join(moduleDir, WorkDir)
	inputsFile, err := writeInputs(work, mode, payload)
	if err != nil {
		return nil, err
	}
	defer os.Remove(inputsFile)
	minMs := strconv.Itoa(opts.MinMs)
	drv, driver, err := writeDriver(m, moduleDir)
	if err != nil {
		return nil, err
	}
	name, args := drv.Command(Run{Mode: mode, Script: driver, Inputs: inputsFile, ModuleDir: moduleDir, Manifest: m,
		RuntimeArgs: opts.NodeArgs, MinMs: minMs})
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = root
	cmd.ExtraFiles = []*os.File{w}
	pinned, err := pin.Load(moduleDir)
	if err != nil {
		return nil, err
	}
	cmd.Env = append(pin.Environ(os.Environ(), pinned), runtimeEnv()...)
	// One process loads both sides. The original's files may hold an `enable` block that rebinds
	// their functions to the port: the unit's switch keeps the original's side the original. The
	// port's side is loaded through its wrapper, which the switch does not touch.
	cmd.Env = append(cmd.Env, sideEnv(ctx, m, original, root)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return nil, fmt.Errorf("starting %s: %w", name, err)
	}
	w.Close()
	var line []byte
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<30)
	for sc.Scan() {
		line = append(line[:0], sc.Bytes()...)
	}
	r.Close()
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("%s %s failed: %v\n%s", name, driverName(args), err, lastLines(stderr.String(), 25))
	}
	if len(line) == 0 {
		return nil, fmt.Errorf("the %s driver wrote no timings\n%s", mode, lastLines(stderr.String(), 25))
	}
	return line, nil
}

// Verdict is what `bench` concludes: the geometric-mean speedup of the rows that match, and
// what to do.
type Verdict struct {
	Speedup float64  `json:"speedup"`
	Faster  []string `json:"faster"`
	Slower  []string `json:"slower"`
	Advice  string   `json:"advice"`
	// LeftOut are the rows whose recorded cases do not all match: timed, not counted.
	LeftOut []string `json:"left_out,omitempty"`
}

// VerdictOf is rust-anything's `verdict`: faster means at least 1.1x, slower below 0.9x, and
// between is a tie (timing noise). Rows whose cases do not all match are left out.
func VerdictOf(rows []core.BenchRow, lang core.Lang) Verdict {
	var v Verdict
	var kept []core.BenchRow
	for _, r := range rows {
		if r.Failing {
			v.LeftOut = append(v.LeftOut, r.Fn)
			continue
		}
		kept = append(kept, r)
		switch {
		case r.Speedup >= 1.1:
			v.Faster = append(v.Faster, r.Fn)
		case r.Speedup < 0.9:
			v.Slower = append(v.Slower, r.Fn)
		}
	}
	v.Speedup = 1
	if len(kept) > 0 {
		sum := 0.0
		for _, r := range kept {
			sum += math.Log(math.Max(r.Speedup, 1e-9))
		}
		v.Speedup = math.Exp(sum / float64(len(kept)))
	}
	slower := strings.Join(v.Slower, ", ")
	switch {
	case len(kept) == 0 && len(v.LeftOut) > 0:
		v.Advice = "Nothing to compare: no function matches all its recorded cases yet. Run `diff`."
	case len(kept) == 0:
		v.Advice = "Nothing to compare: record cases that do not throw first."
	case len(v.Slower) == 0 && len(v.Faster) == len(kept):
		v.Advice = "Ship it: every function is faster in Go, call included."
	case len(v.Slower) == 0 && len(kept) == 1:
		v.Advice = "Ship it: the function is not slower in Go; it ties."
	case len(v.Slower) == 0:
		v.Advice = "Ship it: no function is slower in Go; some only tie."
	case lang == core.LangC && len(v.Slower) == 1:
		// C links the port directly: there is no crossing to blame.
		v.Advice = fmt.Sprintf("No call overhead in C: %s is slower as Go code. Profile and optimize it, or keep it in C.", slower)
	case lang == core.LangC:
		v.Advice = fmt.Sprintf("No call overhead in C: these are slower as Go code. Profile and optimize them, or keep them in C: %s.", slower)
	case v.Speedup >= 1.1 && len(v.Slower) == 1:
		v.Advice = fmt.Sprintf("Ship the faster functions. Keep the slower one in the original (`bridge --keep`) or move its callers to Go too: %s.", slower)
	case v.Speedup >= 1.1:
		v.Advice = fmt.Sprintf("Ship the faster functions. Keep the slower ones in the original (`bridge --keep`) or move their callers to Go too: %s.", slower)
	case len(kept) == 1:
		v.Advice = "Do not ship this unit for speed: calling across costs more than the work this function does. Port a bigger unit (this function together with its callers), so one call does more work."
	default:
		v.Advice = "Do not ship this unit for speed: calling across costs more than the work these functions do. Port a bigger unit (these functions together with their callers), so one call does more work."
	}
	return v
}

// SpeedPhrase is "Nx faster" at or above parity, "Nx slower" below it; within 5% of parity it
// gets a second decimal, so a port a few percent behind does not read as "1.0x slower".
func SpeedPhrase(speedup float64) string {
	if speedup >= 1 {
		if speedup < 1.05 {
			return fmt.Sprintf("%.2fx faster", speedup)
		}
		return fmt.Sprintf("%.1fx faster", speedup)
	}
	slower := 1 / math.Max(speedup, 1e-9)
	if slower < 1.05 {
		return fmt.Sprintf("%.2fx slower", slower)
	}
	return fmt.Sprintf("%.1fx slower", slower)
}

// BenchSummary is the lines `bench` prints below its table (rust-anything's
// `bench_summary_lines`).
func BenchSummary(rows []core.BenchRow, v Verdict) []string {
	lines := []string{""}
	if compared := len(rows) - len(v.LeftOut); compared > 0 {
		noun := "functions"
		if compared == 1 {
			noun = "function"
		}
		lines = append(lines, fmt.Sprintf("Timed as callers call it, crossing included. Overall %s (geometric mean); %d of %d %s at least 1.1x faster.",
			SpeedPhrase(v.Speedup), len(v.Faster), compared, noun))
	}
	if len(v.LeftOut) > 0 {
		lines = append(lines, fmt.Sprintf("Left out of the overall: %s (their recorded cases do not all match, so their time is the cost of failing, not of the work; run `diff`).",
			strings.Join(v.LeftOut, ", ")))
	}
	return append(lines, v.Advice)
}
