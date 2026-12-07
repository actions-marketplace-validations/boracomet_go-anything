package harness_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/recording"
)

// The state exploration tests take rust-anything's LRU example (`tests/explore.rs`): a 27-line LRU
// cache class in TypeScript and in Python, and a port whose `get` forgets to mark the key as
// recently used. It answers every `get` right and then evicts the wrong key: recorded with random
// call sequences only (`--explore-states 0`) it passes `diff`; recorded with exploration, where
// every transition is followed by the calls that tell the state it reaches from the others, it
// fails, and the faithful port passes.

// staleGet is the edit that makes the port's `get` keep the old order.
const staleGet = "\tl.remove(key)\n\tl.keys = append(l.keys, key)\n\treturn &value, nil"

func exploreModule(t *testing.T, lang string) string {
	t.Helper()
	repo := copyFixture(t, filepath.Join("explore", lang))
	unit := "src/lru.ts"
	if lang == "python" {
		unit = "src/lru.py"
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: unit})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Manifest.Classes) != 1 || out.Manifest.Classes[0].Name != "Lru" {
		t.Fatalf("%+v", out.Manifest.Classes)
	}
	return out.ModuleDir
}

func recordExploring(t *testing.T, dir string, b explore.Bounds) *harness.RecordOutcome {
	t.Helper()
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5, Explore: &b})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func lruPort(t *testing.T, lang string, stale bool) string {
	t.Helper()
	port := readFixture("explore." + lang + ".port.go.tmpl")
	if stale {
		if !strings.Contains(port, staleGet) {
			t.Fatal("the port has no get to make stale")
		}
		port = strings.Replace(port, staleGet, "\treturn &value, nil", 1)
	}
	return port
}

func TestExploreFindsTheLruPortThatKeepsTheWrongState(t *testing.T) {
	for _, lang := range []string{"ts", "python"} {
		t.Run(lang, func(t *testing.T) {
			tool := "node"
			if lang == "python" {
				tool = "python3"
			}
			need(t, tool, "go")
			dir := exploreModule(t, lang)

			// Random call sequences only: the stale port passes.
			rec := recordExploring(t, dir, explore.Bounds{States: 0, Depth: 8})
			if len(rec.Explored) != 0 || rec.Cases != 20 {
				t.Fatalf("recorded without exploration: %d cases, explored %+v", rec.Cases, rec.Explored)
			}
			if notes := explore.Notes(dir, mustManifest(t, dir)); len(notes) != 1 || !strings.Contains(notes[0], "Lru was recorded without it") {
				t.Fatalf("notes %q", notes)
			}
			writePort(t, dir, lruPort(t, lang, true))
			mustBuild(t, dir)
			expectAllMatch(t, diff(t, dir))

			// Explored: 37 states, 370 transitions, every one checked; the stale port fails, only
			// on Lru scenarios, and the faithful one passes.
			rec = recordExploring(t, dir, explore.DefaultBounds())
			if len(rec.Explored) != 1 {
				t.Fatalf("explored %+v", rec.Explored)
			}
			s := rec.Explored[0]
			if s.Class != "Lru" || s.States != 37 || s.Transitions != 370 || s.Checked != 370 || s.Deepest != 2 || s.Calls != 10 ||
				s.Missing != 0 || len(s.StoppedBy) != 0 || s.Scenarios != 1143 || rec.Cases != 1163 {
				t.Fatalf("%d cases, %+v", rec.Cases, s)
			}
			line := explore.SummaryLine(s)
			if line != "Lru: 37 states, 370 transitions, reached by up to 2 calls; 1143 scenarios take every transition and check the state each one reaches" {
				t.Fatalf("%s", line)
			}
			if got := explore.Recorded(dir); len(got) != 1 || got[0].States != 37 {
				t.Fatalf("recorded-from.json keeps %+v", got)
			}
			if notes := explore.Notes(dir, mustManifest(t, dir)); len(notes) != 1 || notes[0] != "state exploration: "+line {
				t.Fatalf("notes %q", notes)
			}
			d := diff(t, dir)
			expectRefusedClass(t, d, "Lru")
			if d.Failed < 10 {
				t.Fatalf("only %d explored scenarios refused the stale port", d.Failed)
			}
			writePort(t, dir, lruPort(t, lang, false))
			mustBuild(t, dir)
			expectAllMatch(t, diff(t, dir))
		})
	}
}

func mustManifest(t *testing.T, dir string) *core.Manifest {
	t.Helper()
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fuzz explores each class again with values from the round's seed: on a recording made without
// exploration, a seed that draws a capacity of 2 finds the stale port, and the faithful port
// passes.
func TestFuzzExploresTheClassesAgainWithValuesFromTheSeed(t *testing.T) {
	need(t, "node", "go")
	dir := exploreModule(t, "ts")
	recordExploring(t, dir, explore.Bounds{States: 0, Depth: 8})
	writePort(t, dir, lruPort(t, "ts", true))
	mustBuild(t, dir)
	seed := uint64(0)
	for ; seed < 1000; seed++ {
		has := false
		for _, f := range explore.FreshValues(recording.SplitMix(seed) | 0x100).Floats {
			has = has || f == 2
		}
		if has {
			break
		}
	}
	bounds := explore.DefaultBounds()
	out, err := fuzz.Run(context.Background(), fuzz.Options{ModuleDir: dir, Cases: 5, Seed: &seed, Explore: &bounds})
	if err != nil {
		t.Fatal(err)
	}
	if out.Explored == 0 || out.Failed == 0 {
		t.Fatalf("seed %d: %d explored, %d of %d failed", seed, out.Explored, out.Failed, out.Cases)
	}
	if !strings.Contains(out.Text(), " of them explore each class's states with values from the seed") {
		t.Fatal(out.Text())
	}
	off := explore.Bounds{}
	out, err = fuzz.Run(context.Background(), fuzz.Options{ModuleDir: dir, Cases: 5, Seed: &seed, Explore: &off})
	if err != nil || out.Explored != 0 {
		t.Fatalf("--explore-states 0: %v %+v", err, out)
	}
	writePort(t, dir, lruPort(t, "ts", false))
	mustBuild(t, dir)
	out, err = fuzz.Run(context.Background(), fuzz.Options{ModuleDir: dir, Cases: 5, Seed: &seed, Explore: &bounds})
	if err != nil || out.Failed != 0 || out.Explored == 0 {
		t.Fatalf("the faithful port: %v %+v", err, out)
	}
}

// The explore command: bounds named in the summary, explore.json read and checked, --dot written
// to a new file only, and the recording left as it was.
func TestExploreCommandBoundsSettingsAndDot(t *testing.T) {
	need(t, "python3")
	dir := exploreModule(t, "python")
	ctx := context.Background()
	if _, err := os.Stat(filepath.Join(dir, core.CasesFile)); err == nil {
		t.Fatal("bridge recorded")
	}

	graphs, err := harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.Bounds{States: 5, Depth: 8}})
	if err != nil || len(graphs) != 1 {
		t.Fatalf("%v %v", err, graphs)
	}
	if s := graphs[0].Summary(); s.States != 5 || len(s.StoppedBy) != 1 || s.StoppedBy[0] != explore.BoundStates ||
		!strings.Contains(explore.SummaryLine(s), "stopped at 5 states (`--explore-states`): more states exist") {
		t.Fatalf("%+v", s)
	}
	graphs, err = harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.Bounds{States: 100, Depth: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if s := graphs[0].Summary(); s.Deepest != 1 || len(s.StoppedBy) != 1 || s.StoppedBy[0] != explore.BoundDepth ||
		!strings.Contains(explore.SummaryLine(s), "stopped at 1 calls (`--explore-depth`): deeper states were not looked for") {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, core.CasesFile)); err == nil {
		t.Fatal("explore recorded")
	}

	// explore.json: one constructor, two calls of get and one of set, `_capacity` ignored, its
	// own state bound.
	settings := `{"Lru": {"ctor": [[1]], "calls": {"get": [["a"]], "set": [["a", 1], ["b", 2]]}, "ignore": ["_capacity"], "states": 50, "depth": 3}}`
	if err := os.WriteFile(filepath.Join(dir, explore.SettingsFile), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	dot := filepath.Join(t.TempDir(), "states.dot")
	graphs, err = harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.DefaultBounds(), Dot: dot})
	if err != nil {
		t.Fatal(err)
	}
	g := graphs[0]
	if len(g.Domain.Ctors) != 1 || len(g.Domain.Calls) != 4 || g.Bounds != (explore.Bounds{States: 50, Depth: 3}) {
		t.Fatalf("%+v %+v", g.Domain, g.Bounds)
	}
	for _, s := range g.States {
		if s.Fields == nil || strings.Contains(s.Fields.String(), "_capacity") {
			t.Fatalf("state %d fields %v", s.ID, s.Fields)
		}
	}
	// new Lru(1), then {a:1}, {b:2} and {a:...}: get and size never add a state.
	if len(g.States) != 3 {
		t.Fatalf("%s", g.Report())
	}
	text, err := os.ReadFile(dot)
	if err != nil || !strings.HasPrefix(string(text), "digraph \"Lru\" {\n  S0 [label=\"S0\\nnew Lru(1)\\n{\\\"_items\\\":{}}\",style=filled];") {
		t.Fatalf("%v\n%s", err, text)
	}
	if !strings.Contains(string(text), `S0 -> S1 [label="set(\"a\", 1)"];`) {
		t.Fatalf("%s", text)
	}
	if _, err := harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.DefaultBounds(), Dot: dot}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("an existing --dot file: %v", err)
	}
	if _, err := harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.DefaultBounds(), Dot: filepath.Join(dir, "no", "such", "x.dot")}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("a missing folder: %v", err)
	}
	if _, err := harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.DefaultBounds(), Class: "Cache"}); err == nil || !strings.Contains(err.Error(), "`Cache` is not a class of src/lru.py (its classes: Lru)") {
		t.Fatalf("an unknown class: %v", err)
	}

	// A method the class does not have, or an unknown key, is refused.
	for _, bad := range []struct{ text, want string }{
		{`{"Lru": {"calls": {"put": [["a"]]}}}`, "`put` is not a method of Lru (its methods: get, set, size)"},
		{`{"Lru": {"max": 3}}`, `unknown field "max"`},
		{`{"Cache": {}}`, "`Cache` is not a class of this unit (its classes: Lru)"},
		{`{"Lru": {"states": 0}}`, `"states" for Lru is 0`},
	} {
		if err := os.WriteFile(filepath.Join(dir, explore.SettingsFile), []byte(bad.text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.DefaultBounds()}); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Fatalf("%s: %v", bad.text, err)
		}
	}

	// A state holding the value of a secret-looking variable stops explore before it shows it.
	if err := os.WriteFile(filepath.Join(dir, explore.SettingsFile), []byte(`{"Lru": {"ctor": [[2]], "calls": {"set": [["hunter2-very-secret-token", 1]]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = harness.Explore(ctx, dir, harness.ExploreOptions{Bounds: explore.DefaultBounds(), Environ: []string{"API_TOKEN=hunter2-very-secret-token"}})
	if err == nil || !strings.Contains(err.Error(), "API_TOKEN (in Lru)") {
		t.Fatalf("%v", err)
	}
	data, _ := json.Marshal(graphs)
	if !strings.Contains(string(data), `"stopped_by"`) && len(g.StoppedBy) > 0 {
		t.Fatal(string(data))
	}
}
