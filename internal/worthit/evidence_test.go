package worthit

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/agentruns"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/profile"
	"github.com/boracomet/go-anything/internal/report"
)

// ports is a repository whose go/ holds one finished port per list of rows.
func ports(t *testing.T, lang core.Lang, modules map[string][]core.BenchRow) string {
	t.Helper()
	root := t.TempDir()
	for name, rows := range modules {
		dir := filepath.Join(root, "go", name)
		for _, sub := range []string{"port", ".go-anything"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		manifest, _ := json.Marshal(core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: name, Language: lang, Kind: "cshared", ModuleName: name})
		bench, _ := json.Marshal(rows)
		for _, f := range []struct {
			name string
			data []byte
		}{{core.ManifestFile, manifest}, {core.PortFile, []byte("package port\n")}, {report.BenchFile, bench}} {
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.name)), f.data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := core.ReadManifest(dir); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func rows(speedups ...float64) []core.BenchRow {
	var out []core.BenchRow
	for _, s := range speedups {
		out = append(out, core.BenchRow{Fn: "f", Cases: 9, OriginalNs: s * 100, GoNs: 100, Speedup: s})
	}
	return out
}

func at(t *testing.T, root string, p *profile.Report) *Report {
	t.Helper()
	return assess(root, ".", p, ready("a.py"), DefaultTarget)
}

// Every embedded figure has to stand in the file it names, in the words it quotes, and none may be
// another project's.
func TestEveryFigureOnRecordStandsInTheFileItNames(t *testing.T) {
	var all []Figure
	if err := json.Unmarshal(portsJSON, &all); err != nil || len(all) == 0 {
		t.Fatal(err)
	}
	for _, f := range all {
		data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(f.Source)))
		if err != nil {
			t.Error(err)
			continue
		}
		if f.Quote == "" || !strings.Contains(string(data), f.Quote) {
			t.Errorf("%s no longer says %q: update ports.json", f.Source, f.Quote)
		}
		if f.Speedup <= 0 || f.What == "" || f.Counts == (f.Why != "") {
			t.Errorf("%+v", f)
		}
	}
}

func TestFourFunctionsAreNotEnoughAndFiveAre(t *testing.T) {
	p := run(1000, 60, hot("parse", "a.py", 50, true))
	r := at(t, ports(t, core.LangPython, map[string][]core.BenchRow{"a-go": rows(1, 2), "b-go": rows(3, 4)}), p)
	if e := r.Realistic; e.Status != notEnough || e.Functions != 4 || e.OwnPorts != 2 || e.Best != nil || e.PerFunction != nil || !strings.Contains(e.Why, "ported from Python with a figure of their own on record: 4;") {
		t.Errorf("%+v", e)
	}
	if page := r.Markdown(); !strings.Contains(page, "Realistic speed-up: not enough evidence. Functions ported from Python") || !strings.Contains(page, "On record but not counted (one figure for 4 functions") {
		t.Error(page)
	}
	r = at(t, ports(t, core.LangPython, map[string][]core.BenchRow{"a-go": rows(0.5, 2), "b-go": rows(3, 4, 5)}), p)
	e := r.Realistic
	if e.Status != "range" || e.Functions != 5 || e.OwnFunctions != 5 || e.OwnPorts != 2 || *e.PerFunction != (Range{0.5, 3, 5}) {
		t.Fatalf("%+v %+v", e, e.PerFunction)
	}
	// Half of the run, half as fast, is 1/(0.5+0.5/0.5): the port makes it slower.
	for _, c := range []struct {
		got  profile.Float
		want float64
	}{{e.Best.Low, 1 / 1.5}, {e.Best.Mid, 1 / (0.5 + 0.5/3)}, {e.Best.High, 1 / 0.6}, {e.OwnCode.High, 1 / (0.4 + 0.6/5)}} {
		if math.Abs(float64(c.got)-c.want) > 1e-9 {
			t.Errorf("%v, not %v", c.got, c.want)
		}
	}
	if e.Best.High > r.Best.Ceiling {
		t.Error("a realistic speed-up above the ceiling")
	}
	page := r.Markdown()
	for _, want := range []string{"with parse ported: 0.67x to 1.67x, median 1.50x\n", "5 recorded functions ported from Python, 0.50x to 5.00x each, 5 of them in 2 ports of this repository", "`bench` does not note how busy"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in\n%s", want, page)
		}
	}
}

func TestARangeBelowTheTargetSaysSo(t *testing.T) {
	r := at(t, ports(t, core.LangPython, map[string][]core.BenchRow{"a-go": rows(0.2, 0.3, 0.4, 0.5, 1.1)}), run(1000, 60, hot("parse", "a.py", 50, true)))
	if r.Verdict != WorthACloserLook || !strings.Contains(r.Markdown(), ", below the 1.30x target\n") {
		t.Error(r.Markdown())
	}
}

func TestTimingsThatAreNotThePortsAreLeftOut(t *testing.T) {
	failing := rows(9)
	failing[0].Failing = true
	root := ports(t, core.LangPython, map[string][]core.BenchRow{"fine-go": rows(2), "failing-go": failing, "stale-go": rows(9), "untimed-go": nil})
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(root, "go", "stale-go", core.PortFile), later, later); err != nil {
		t.Fatal(err)
	}
	p := run(1000, 60, hot("parse", "a.py", 50, true))
	e := at(t, root, p).Realistic
	if e.Functions != 1 || e.OwnPorts != 1 || len(e.LeftOut) != 3 {
		t.Fatalf("%+v", e)
	}
	left := strings.Join(e.LeftOut, "\n")
	for _, want := range []string{"failing-go: its recorded cases do not all match", "stale-go: .go-anything/bench.json is older", "untimed-go: not timed yet"} {
		if !strings.Contains(left, want) {
			t.Errorf("no %q in\n%s", want, left)
		}
	}
	// Ports of another language say nothing about this one.
	if e := at(t, ports(t, core.LangTS, map[string][]core.BenchRow{"a-go": rows(1, 2, 3, 4, 5)}), p).Realistic; e.Functions != 0 || e.Status != notEnough {
		t.Errorf("%+v", e)
	}
	// The shares of a run that was too short are not applied to anything.
	if e := at(t, ports(t, core.LangPython, map[string][]core.BenchRow{"a-go": rows(1, 2, 3, 4, 5)}), run(50, 60, hot("parse", "a.py", 50, true))).Realistic; e.Status != notEnough || !strings.Contains(e.Why, "too short") {
		t.Errorf("%+v", e)
	}
}

func TestTokensAreReportedFromFiveFinishedPortsOn(t *testing.T) {
	root := ports(t, core.LangPython, map[string][]core.BenchRow{"a-go": nil})
	record := func(e agentruns.Entry) {
		t.Helper()
		if err := agentruns.Record(filepath.Join(root, "go", "a-go"), "test", e); err != nil {
			t.Fatal(err)
		}
	}
	p := run(1000, 60, hot("parse", "a.py", 50, true))
	finished := agentruns.Entry{Finished: true}
	for i := range 4 {
		record(agentruns.Entry{Round: 1, Tokens: &agentruns.Tokens{Input: 1000 * int64(i+1), Output: 500, CacheWrite: 500, CacheRead: 2_000_000}})
		record(finished)
	}
	record(agentruns.Entry{Round: 1, Agent: "other"})
	record(finished)
	r := at(t, root, p)
	if r.Tokens.Status != notEnough || r.Tokens.Ports != 4 || r.Tokens.Unknown != 1 || r.Tokens.PerPort != nil {
		t.Errorf("%+v", r.Tokens)
	}
	if page := r.Markdown(); !strings.Contains(page, "Tokens per port: not enough evidence. Finished ports of this repository with their tokens on record: 4;") || !strings.Contains(page, "Left out: 1 finished port whose agent") {
		t.Error(page)
	}
	record(agentruns.Entry{Round: 1, Tokens: &agentruns.Tokens{Input: 5000}})
	record(agentruns.Entry{Round: 2, Tokens: &agentruns.Tokens{Input: 6000}})
	record(finished)
	r = at(t, root, p)
	if x := r.Tokens; x.Status != "range" || *x.PerPort != (Counts{2000, 4000, 11000}) || *x.Rounds != (Counts{1, 1, 2}) {
		t.Fatalf("%+v", x)
	}
	if page := r.Markdown(); !strings.Contains(page, "Tokens per port: 2k to 11k, median 4k, and 0 to 2.0M more read from the cache, in 1 to 2 agent turns.") {
		t.Error(page)
	}
}
