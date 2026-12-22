// Package report writes a unit's result for a pull request or a README: `report/REPORT.md`,
// `report/card.svg` and `report/report.json` in the port module (rust-anything's `card::report`;
// its `report.rs` is the Markdown of `analyze`, which lives in `internal/analyze`). The drawing
// is `internal/card`; this package measures.
//
// Every number comes from a run made for the report: `diff` for the recorded cases that match,
// the recorded cases of functions the port does not provide for the fallback rate, the audit
// log for whether the unit is switched on, and the machine with its cores. The speedup comes from
// `bench`, which writes `.go-anything/bench.json` (BenchFile); a report with no bench result, or
// one older than the port's code, says "not measured" and claims no speed.
package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/card"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// BenchFile is where `bench` keeps its result, relative to the port module: a JSON array of
// card.BenchRow.
const BenchFile = ".go-anything/bench.json"

// Options are `report`'s flags.
type Options struct {
	ModuleDir string
	// Out is the output folder; `<module>/report` when empty.
	Out string
	// MinMs, when above 0, times the port first (`bench` with this many milliseconds per
	// function and side, its result saved as `bench` saves it) instead of reading the saved one.
	MinMs int
	// NodeArgs are extra arguments for node (`--node-arg`), for a TS/JS original: the diff the
	// report runs, and the bench when MinMs asks for one.
	NodeArgs []string
}

// Run builds the port, replays the recording, reads the bench result and writes the report.
func Run(ctx context.Context, opts Options) (*card.Card, error) {
	moduleDir, err := filepath.Abs(opts.ModuleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, fmt.Errorf("%w (run `%s bridge` first)", err, core.Name)
	}
	h, err := core.TheHarness()
	if err != nil {
		return nil, err
	}
	if err := h.Build(ctx, moduleDir); err != nil {
		return nil, err
	}
	if opts.MinMs > 0 {
		if _, err := harness.Bench(ctx, moduleDir, core.BenchOptions{MinMs: opts.MinMs, NodeArgs: opts.NodeArgs}); err != nil {
			return nil, err
		}
	}
	diff, err := harness.Diff(ctx, moduleDir, core.DiffOptions{NodeArgs: opts.NodeArgs})
	if err != nil {
		return nil, err
	}
	// A card says what the recorded cases showed, so the recording has to be the one `record`
	// wrote from this original: a card for a stale or edited recording would be a green number
	// for a port nobody checked against it.
	if len(diff.Problems) > 0 {
		return nil, fmt.Errorf("no report for a recording that cannot be trusted:\n- %s", strings.Join(diff.Problems, "\n- "))
	}
	known, err := recording.KnownDiffs(moduleDir)
	if err != nil {
		return nil, err
	}
	notes := append([]string{}, diff.Notes...)
	if diff.Accepted > 0 {
		notes = append(notes, fmt.Sprintf("%d of %d cases are accepted as known differences (%s), not matches", diff.Accepted, diff.Total, core.KnownDiffsFile))
	}
	notes = append(notes, explore.Notes(moduleDir, m)...)
	bench, benchNote := ReadBench(moduleDir)
	if benchNote != "" {
		notes = append(notes, benchNote)
	}
	perFn := casesPerFunction(moduleDir)
	fallback := 0
	for _, fn := range diff.Missing {
		fallback += perFn[fn]
	}
	enabled, err := switchedOn(moduleDir, m)
	if err != nil {
		return nil, err
	}
	out := opts.Out
	if out == "" {
		out = filepath.Join(moduleDir, "report")
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	c := &card.Card{
		Schema: card.Schema, At: audit.UTC(time.Now()), Port: portVersion(moduleDir),
		Module: m.ModuleName, Unit: m.Unit, Language: m.Language.DisplayName(), LangID: string(m.Language),
		Cases: diff.Total, Matched: diff.Passed, Accepted: diff.Accepted,
		Comparison: comparison(moduleDir, m, len(known)), Notes: notes,
		Measured: bench != nil, Speedup: card.Geomean(bench), Bench: bench,
		FallbackCases: fallback, Enabled: enabled, EndState: m.EndState,
		Machine:      Machine(),
		MarkdownPath: filepath.Join(out, "REPORT.md"), SVGPath: filepath.Join(out, "card.svg"),
	}
	if c.Bench == nil {
		c.Bench = []card.BenchRow{}
	}
	for _, e := range m.Exports {
		c.Funcs = append(c.Funcs, e.Name)
	}
	for i, g := range diff.Groups {
		if i == 5 {
			break
		}
		c.Differences = append(c.Differences, g)
	}
	for _, e := range known {
		c.Intended = append(c.Intended, intended(e))
	}
	for _, k := range m.Kept {
		c.Kept = append(c.Kept, card.Kept{Name: k.Name, File: k.File, Line: k.Line, Reason: k.Reason})
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, err
	}
	// The diff this report ran is the module's last diff, which `map` shows.
	last, _ := json.MarshalIndent(map[string]any{"passed": diff.Passed, "total": diff.Total, "at": c.At, "port": c.Port}, "", "  ")
	if err := os.MkdirAll(filepath.Join(moduleDir, ".go-anything"), 0o755); err == nil {
		_ = os.WriteFile(filepath.Join(moduleDir, ".go-anything", "last-diff.json"), append(last, '\n'), 0o644)
	}
	for path, content := range map[string]string{
		c.SVGPath:                         c.SVG(),
		c.MarkdownPath:                    c.Markdown(),
		filepath.Join(out, "report.json"): string(data) + "\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func intended(e jsonv.Value) card.Intended {
	str := func(key string) string {
		v, _ := e.Get(key)
		return v.Str()
	}
	args := ""
	if when := str("when"); when != "" {
		args = "every input, when " + when
	} else if a, ok := e.Get("args"); ok {
		args = a.String()
	}
	return card.Intended{Function: str("fn"), Args: args, Reason: str("reason")}
}

// comparison is `comparison: exact`, or what loosened the comparison: the settings `record`
// saved, the known differences, the inputs left out of the recording.
func comparison(moduleDir string, m *core.Manifest, known int) string {
	var parts []string
	if m.FloatTolerance != 0 {
		parts = append(parts, fmt.Sprintf("float tolerance %v", m.FloatTolerance))
	}
	if m.IgnoreKeyOrder {
		parts = append(parts, "key order ignored")
	}
	if known > 0 {
		parts = append(parts, fmt.Sprintf("%s in %s", card.Count(known, "known difference"), core.KnownDiffsFile))
	}
	if rf, err := recording.ReadRecordedFrom(moduleDir); err == nil && rf.Dropped > 0 {
		parts = append(parts, fmt.Sprintf("%s left out of the recording", card.Count(rf.Dropped, "input")))
	}
	if len(parts) == 0 {
		return "comparison: exact"
	}
	return "comparison loosened: " + strings.Join(parts, ", ")
}

// casesPerFunction counts the lines of cases.jsonl per function and class.
func casesPerFunction(moduleDir string) map[string]int {
	out := map[string]int{}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return out
	}
	for _, c := range cases {
		out[c.Name()]++
	}
	return out
}

// ReadBench reads `bench`'s result. nil rows mean "not measured": there is no result, it cannot be
// read, or it is older than the port's code (the note says which), so its numbers are not the
// port's. A result with rows is the one this report shows.
func ReadBench(moduleDir string) ([]card.BenchRow, string) {
	path := filepath.Join(moduleDir, filepath.FromSlash(BenchFile))
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ""
	}
	if err != nil {
		return nil, fmt.Sprintf("%s could not be read (%v): not measured", BenchFile, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Sprintf("%s could not be read (%v): not measured", BenchFile, err)
	}
	var rows []card.BenchRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Sprintf("%s is not a list of timings (%v): not measured; run `%s bench`", BenchFile, err, core.Name)
	}
	if len(rows) == 0 {
		return nil, ""
	}
	if newest := newestPortFile(moduleDir); info.ModTime().Before(newest) {
		return nil, fmt.Sprintf("%s is older than the port's code, so its timings are not the port's: run `%s bench` again, not measured", BenchFile, core.Name)
	}
	return rows, ""
}

// portFiles are the files the port's own code is in: port/*.go.
func portFiles(moduleDir string) []string {
	files, _ := filepath.Glob(filepath.Join(moduleDir, core.PortDir, "*.go"))
	sort.Strings(files)
	return files
}

func newestPortFile(moduleDir string) time.Time {
	var newest time.Time
	for _, f := range portFiles(moduleDir) {
		if info, err := os.Stat(f); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest
}

// portVersion is a short hash of the port's code, so a saved report says which port it measured.
func portVersion(moduleDir string) string {
	h := fnv.New64a()
	for _, f := range portFiles(moduleDir) {
		data, _ := os.ReadFile(f)
		fmt.Fprintf(h, "%s\x00%s\x00", filepath.Base(f), data)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// switchedOn says whether the original calls the port now, from the last switch in
// `go/audit.jsonl`: `on` means switched on, anything else (a switch off, no switch) off. A unit
// `enable` cannot switch has no state (nil), and the log is not even read.
func switchedOn(moduleDir string, m *core.Manifest) (*bool, error) {
	return switchState(enable.Supported(m) == nil, func() (bool, error) {
		repo, base, ok := audit.ModuleEntry(moduleDir)
		if !ok {
			return false, fmt.Errorf("%s names no repository of the original", core.ManifestFile)
		}
		log, err := audit.Read(repo)
		if err != nil {
			return false, err
		}
		e := audit.LastSwitch(log.Entries, base.ModuleDir, base.Module)
		return e != nil && e.Change == "on", nil
	})
}

// switchState is nil for a unit `enable` cannot switch, and its state otherwise. A failed read is
// an error: nil would be worded "not switched by `enable`" on the card (rust-anything's
// `card::switch_state`).
func switchState(supported bool, read func() (bool, error)) (*bool, error) {
	if !supported {
		return nil, nil
	}
	on, err := read()
	if err != nil {
		return nil, fmt.Errorf("reading whether the unit is switched on: %w", err)
	}
	return &on, nil
}

// Machine is the CPU's name and its core count, as bench numbers must be published with.
func Machine() string {
	name := ""
	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output(); err == nil {
			name = strings.TrimSpace(string(out))
		}
	case "linux":
		if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if k, v, ok := strings.Cut(line, ":"); ok && strings.HasPrefix(k, "model name") {
					name = strings.TrimSpace(v)
					break
				}
			}
		}
	}
	if name == "" {
		name = runtime.GOARCH
	}
	osName := map[string]string{"darwin": "macOS", "linux": "Linux", "windows": "Windows"}[runtime.GOOS]
	if osName == "" {
		osName = runtime.GOOS
	}
	return fmt.Sprintf("%s, %d cores, %s", name, runtime.NumCPU(), osName)
}
