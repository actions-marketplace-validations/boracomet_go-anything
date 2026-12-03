package harness_test

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

func benchRow(name string, speedup float64, failing bool) core.BenchRow {
	return core.BenchRow{Fn: name, Cases: 10, OriginalNs: speedup * 100, GoNs: 100, Speedup: speedup, Failing: failing}
}

// rust-anything's `speed_phrase_formats_faster_and_slower`.
func TestSpeedPhraseFormatsFasterAndSlower(t *testing.T) {
	for speedup, want := range map[float64]string{
		31.42: "31.4x faster", 1.2: "1.2x faster", 1.04: "1.04x faster", 0.97: "1.03x slower",
		0.96: "1.04x slower", 0.9: "1.1x slower", 0.5: "2.0x slower", 0.15: "6.7x slower", 0.12: "8.3x slower",
	} {
		if got := harness.SpeedPhrase(speedup); got != want {
			t.Errorf("SpeedPhrase(%v) = %q, want %q", speedup, got, want)
		}
	}
}

// rust-anything's `functions_that_do_not_match_are_left_out_of_the_verdict` and
// `advice_follows_the_numbers`.
func TestTheVerdictLeavesOutFunctionsThatDoNotMatch(t *testing.T) {
	v := harness.VerdictOf([]core.BenchRow{benchRow("rangeOf", 0.0012, true), benchRow("words", 0.0058, true), benchRow("count", 0.11, false)}, core.LangTS)
	if strings.Join(v.LeftOut, ",") != "rangeOf,words" || math.Abs(v.Speedup-0.11) > 1e-9 || strings.Join(v.Slower, ",") != "count" {
		t.Fatalf("%+v", v)
	}
	none := harness.VerdictOf([]core.BenchRow{benchRow("words", 0.0058, true)}, core.LangTS)
	if !strings.HasPrefix(none.Advice, "Nothing to compare: no function matches") || none.Speedup != 1 {
		t.Fatalf("%+v", none)
	}
	advice := func(rows ...core.BenchRow) string { return harness.VerdictOf(rows, core.LangPython).Advice }
	if a := advice(benchRow("a", 3, false), benchRow("b", 2, false)); !strings.HasPrefix(a, "Ship it: every") {
		t.Error(a)
	}
	if a := advice(benchRow("a", 3, false), benchRow("b", 1, false)); !strings.HasPrefix(a, "Ship it: no function") {
		t.Error(a)
	}
	if a := advice(benchRow("a", 4, false), benchRow("b", 0.5, false)); !strings.Contains(a, "Keep the slower one") || !strings.HasSuffix(a, "b.") {
		t.Error(a)
	}
	if a := advice(benchRow("a", 10, false), benchRow("b", 0.5, false), benchRow("c", 0.5, false)); !strings.Contains(a, "Keep the slower ones") || !strings.HasSuffix(a, "c.") {
		t.Error(a)
	}
	// Slower as its callers call it: the crossing costs more than the work.
	if a := advice(benchRow("a", 0.3, false)); !strings.HasPrefix(a, "Do not ship this unit for speed: calling across costs more than the work this function does.") {
		t.Error(a)
	}
	if a := advice(benchRow("a", 0.3, false), benchRow("b", 0.95, false)); !strings.Contains(a, "these functions together with their callers") {
		t.Error(a)
	}
}

// rust-anything's `bench_summary_omits_overall_when_nothing_is_compared`, in Go's words.
func TestBenchSummaryOmitsOverallWhenNothingIsCompared(t *testing.T) {
	lines := func(rows ...core.BenchRow) string {
		return strings.Join(harness.BenchSummary(rows, harness.VerdictOf(rows, core.LangTS)), "\n")
	}
	for _, c := range []struct {
		rows []core.BenchRow
		want string
	}{
		{[]core.BenchRow{benchRow("rangeOf", 0.01, true), benchRow("words", 0.02, true), benchRow("count", 0.03, true)},
			"\nLeft out of the overall: rangeOf, words, count (their recorded cases do not all match, so their time is the cost of failing, not of the work; run `diff`).\nNothing to compare: no function matches all its recorded cases yet. Run `diff`."},
		{nil, "\nNothing to compare: record cases that do not throw first."},
		{[]core.BenchRow{benchRow("double", 2, false)},
			"\nTimed as callers call it, crossing included. Overall 2.0x faster (geometric mean); 1 of 1 function at least 1.1x faster.\nShip it: every function is faster in Go, call included."},
		{[]core.BenchRow{benchRow("double", 4, false), benchRow("triple", 0.5, false), benchRow("broken", 0.01, true)},
			"\nTimed as callers call it, crossing included. Overall 1.4x faster (geometric mean); 1 of 2 functions at least 1.1x faster.\nLeft out of the overall: broken (their recorded cases do not all match, so their time is the cost of failing, not of the work; run `diff`).\nShip the faster functions. Keep the slower one in the original (`bridge --keep`) or move its callers to Go too: triple."},
	} {
		if got := lines(c.rows...); got != c.want {
			t.Errorf("got\n%s\nwant\n%s", got, c.want)
		}
	}
}

const benchTS = `export function double(n: number): number { return n * 2 }
export function triple(n: number): number { return n * 3 }
export async function delayed(n: number): Promise<number> {
  await new Promise(r => setTimeout(r, 15))
  throw new Error('intentional')
}
`

const benchPort = `package port

import (
	"errors"
	"time"
)

func Double(n float64) (float64, error) { return n * 2, nil }

func Triple(n float64) (float64, error) { return n * 4, nil }

func Delayed(n float64) (float64, error) {
	time.Sleep(15 * time.Millisecond)
	return 0, errors.New("Error: intentional")
}
`

// rust-anything's `benchmark_marks_functions_whose_cases_do_not_match` and
// `benchmark_awaits_async_typescript_calls_and_counts_rejections`, on a real Go port: a wrong
// function is timed but marked failing and left out of the verdict, and an async function is
// awaited, its rejections counted as calls.
func TestBenchTimesBothSidesAndMarksFunctionsThatDoNotMatch(t *testing.T) {
	need(t, "node", "go")
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name": "calc", "type": "module"}`), 0o644)
	if err := os.WriteFile(filepath.Join(repo, "calc.ts"), []byte(benchTS), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "calc.ts"})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	inputs := filepath.Join(repo, "in.jsonl")
	os.WriteFile(inputs, []byte("{\"fn\":\"delayed\",\"args\":[1]}\n"), 0o644)
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 3, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 1}); err == nil || !strings.Contains(err.Error(), "build") {
		t.Fatalf("bench before build: %v", err)
	}
	writePort(t, dir, benchPort)
	mustBuild(t, dir)
	if _, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 0}); err == nil || !strings.Contains(err.Error(), "--min-ms") {
		t.Fatalf("--min-ms 0: %v", err)
	}
	// A run that fails leaves no timings of an earlier run behind.
	stale := filepath.Join(dir, harness.BenchFile)
	os.WriteFile(stale, []byte(`[{"fn":"old"}]`), 0o644)
	os.Rename(filepath.Join(dir, core.CasesFile), filepath.Join(dir, "cases.bak"))
	os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(`{"fn":"double","args":[1],"ok":2}`+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "index.cjs"), []byte("throw new Error('broken wrapper')\n"), 0o644)
	if _, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 1}); err == nil {
		t.Fatal("bench with a broken wrapper passed")
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("a failed bench left %s: %v", harness.BenchFile, err)
	}
	os.Rename(filepath.Join(dir, "cases.bak"), filepath.Join(dir, core.CasesFile))
	if _, err := bridge.Refresh(dir); err != nil {
		t.Fatal(err)
	}
	// Refresh writes the generated files again: the library is built from them.
	mustBuild(t, dir)
	b, err := core.TheBencher()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := b.Bench(context.Background(), dir, core.BenchOptions{MinMs: 1})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]core.BenchRow{}
	for _, r := range rows {
		got[r.Fn] = r
		if r.Cases == 0 || r.OriginalNs <= 0 || r.GoNs <= 0 || math.Abs(r.Speedup-r.OriginalNs/r.GoNs) > 1e-9 {
			t.Errorf("%+v", r)
		}
	}
	if len(rows) != 3 || got["double"].Failing || !got["triple"].Failing || got["delayed"].Failing {
		t.Fatalf("%+v", rows)
	}
	if got["delayed"].OriginalNs < 5e6 || got["delayed"].GoNs < 5e6 {
		t.Fatalf("the async function was not awaited: %+v", got["delayed"])
	}
	v := harness.VerdictOf(rows, core.LangTS)
	if strings.Join(v.LeftOut, ",") != "triple" {
		t.Fatalf("%+v", v)
	}
	// The rows are left in .go-anything/bench.json for `report`, the same as returned.
	data, err := os.ReadFile(filepath.Join(dir, harness.BenchFile))
	if err != nil {
		t.Fatal(err)
	}
	var savedRows []core.BenchRow
	if err := json.Unmarshal(data, &savedRows); err != nil || len(savedRows) != len(rows) || savedRows[1] != rows[1] {
		t.Fatalf("%v %s", err, data)
	}
	// The JSON has rust-anything's fields, go_ns where it has rust_ns; failing only when set.
	var raw []map[string]any
	json.Unmarshal(data, &raw)
	for _, r := range raw {
		for _, k := range []string{"fn", "cases", "original_ns", "go_ns", "speedup"} {
			if _, ok := r[k]; !ok {
				t.Errorf("%v lacks %q", r, k)
			}
		}
		if _, ok := r["failing"]; ok != (r["fn"] == "triple") {
			t.Errorf("failing in %v", r)
		}
	}
}

// --node-arg reaches node on every side that runs the original: record, Replay (gate's
// held-out inputs) and bench. The original here only works when node preloads a module.
func TestNodeArgsReachTheOriginal(t *testing.T) {
	need(t, "node", "go")
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name": "scale", "type": "module"}`), 0o644)
	os.WriteFile(filepath.Join(repo, "preload.mjs"), []byte("globalThis.FACTOR = 3\n"), 0o644)
	src := "export function scale(n: number): number {\n  const factor = (globalThis as any).FACTOR\n  if (typeof factor !== 'number') throw new Error('no FACTOR: start node with --import=./preload.mjs')\n  return n * factor\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "scale.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "scale.ts"})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	nodeArgs := []string{"--import=" + filepath.Join(repo, "preload.mjs")}
	without, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 20})
	if err != nil || without.Errors != without.Cases {
		t.Fatalf("without the preload: %v %+v", err, without)
	}
	with, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 20, NodeArgs: nodeArgs})
	if err != nil || with.Errors != 0 {
		t.Fatalf("with the preload: %v %+v", err, with)
	}
	writePort(t, dir, "package port\n\nfunc Scale(n float64) (float64, error) { return n * 3, nil }\n")
	mustBuild(t, dir)
	d, err := harness.Diff(context.Background(), dir, core.DiffOptions{NodeArgs: nodeArgs})
	if err != nil {
		t.Fatal(err)
	}
	expectAllMatch(t, d)
	cases, _ := core.ReadCases(dir)
	h, _ := core.TheHarness()
	r, err := h.Replay(context.Background(), dir, cases[:5], core.DiffOptions{NodeArgs: nodeArgs})
	if err != nil || !r.OK() || r.Total != 5 {
		t.Fatalf("%v %+v", err, r)
	}
	r, err = h.Replay(context.Background(), dir, cases[:5], core.DiffOptions{})
	if err != nil || r.OK() {
		t.Fatalf("Replay without the preload matched: %v %+v", err, r)
	}
	rows, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 1, NodeArgs: nodeArgs})
	if err != nil || len(rows) != 1 || rows[0].Failing {
		t.Fatalf("%v %+v", err, rows)
	}
}
