package profile

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The tests of rust-anything's src/profile.rs and tests/profile.rs that had no Go port yet. The
// table is in docs/parity/plan-profile.md.

// pickable is what `go` (internal/loop, `crosses` and `eligible`) asks of a hot row before it
// picks it: exported by a portable unit, able to cross the bridge, with arguments to record, and
// not mostly waiting.
func pickable(h *Hot) bool {
	return h.Unit != nil && h.Portable && h.JSOnly == nil && h.Exported && len(h.Params) > 0 && !h.MostlyWaits()
}

// profile.rs `go_looks_past_the_rows_the_report_shows`: 25 rows that wait fill what the report
// shows; `parse` is the 26th, left out of the JSON and the Markdown and still there for `go`.
func TestParityGoLooksPastTheRowsTheReportShows(t *testing.T) {
	root := tmp(t)
	write(t, root, "package.json", `{"name":"demo","type":"module"}`)
	write(t, root, "lib.js", "export function parse(text) {\n  return text.split(\",\").length;\n}\n")
	fns := map[key]*acc{}
	for i := 0; i < 25; i++ {
		spawn := 0.0
		if i == 0 {
			spawn = 40
		}
		fns[k("lib.js", "wait"+string(rune('a'+i)), 100+i)] = &acc{totalMs: 40, waitsMs: 40, spawnMs: spawn}
	}
	fns[k("lib.js", "parse", 1)] = &acc{selfMs: 30, totalMs: 30}
	r := buildReport(root, core.LangTS, []string{"node"}, fns, 0, 100)
	if got := strings.Count(string(mustJSON(t, r)), `"advice"`); got != 25 {
		t.Errorf("the JSON holds %d hot rows, want 25", got)
	}
	if strings.Contains(r.Markdown(), "`parse`") {
		t.Error("parse is past the rows the report shows")
	}
	var first *Hot
	for i := range r.Hot {
		if pickable(&r.Hot[i]) {
			first = &r.Hot[i]
			break
		}
	}
	if first == nil || first.Name != "parse" {
		t.Fatalf("`go` should pick parse, got %+v", first)
	}
}

// profile.rs `the_node_is_asked_where_the_workload_runs_and_without_node_options`.
func TestParityTheNodeIsAskedWhereTheWorkloadRunsAndWithoutNodeOptions(t *testing.T) {
	t.Setenv("NODE_OPTIONS", "--require ./preload.js")
	probe := cpuProfProbe(context.Background(), "./bin/node", "/repo")
	if probe.Path != "./bin/node" || probe.Args[0] != "./bin/node" {
		t.Errorf("program %q %q", probe.Path, probe.Args)
	}
	if probe.Dir != "/repo" {
		t.Errorf("dir %q", probe.Dir)
	}
	if probe.Env == nil || slices.ContainsFunc(probe.Env, func(kv string) bool { return strings.HasPrefix(kv, "NODE_OPTIONS=") }) {
		t.Errorf("NODE_OPTIONS must be left out: %v", probe.Env)
	}
}

// profile.rs `each_call_profiles_in_a_folder_of_its_own`.
func TestParityEachCallProfilesInAFolderOfItsOwn(t *testing.T) {
	a, doneA, err := workDir()
	if err != nil {
		t.Fatal(err)
	}
	b, doneB, err := workDir()
	if err != nil {
		t.Fatal(err)
	}
	defer doneB()
	if a == b {
		t.Fatalf("both calls got %s", a)
	}
	for _, d := range []string{a, b} {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			t.Fatalf("%s: %v", d, err)
		}
	}
	doneA()
	if _, err := os.Stat(a); !os.IsNotExist(err) {
		t.Errorf("the folder outlived the call: %v", err)
	}
}

// tests/profile.rs `profile_python_workload_finds_hot_function`.
func TestParityProfilePythonWorkloadFindsHotFunction(t *testing.T) {
	need(t, "python3")
	root := tmp(t)
	write(t, root, "lib.py", `def lev(a: str, b: str) -> int:
    dp = list(range(len(b) + 1))
    for i, ca in enumerate(a, 1):
        prev = dp[0]
        dp[0] = i
        for j, cb in enumerate(b, 1):
            cur = dp[j]
            dp[j] = prev if ca == cb else 1 + min(prev, dp[j], dp[j - 1])
            prev = cur
    return dp[-1]
`)
	write(t, root, "app.py", `from lib import lev

total = 0
for _ in range(3000):
    total += lev("kitten", "sitting")
assert total == 9000
`)
	r, err := Profile(context.Background(), root, []string{"python3", "app.py"}, core.LangPython)
	if err != nil {
		t.Fatal(err)
	}
	if r.Language != core.LangPython {
		t.Fatal(r.Language)
	}
	var lev *Hot
	for i := range r.Hot {
		if r.Hot[i].Name == "lev" && strings.HasSuffix(r.Hot[i].File, "lib.py") {
			lev = &r.Hot[i]
		}
	}
	if lev == nil {
		t.Fatalf("expected `lev` in `lib.py`, got %+v", r.Hot)
	}
	if lev.Calls == nil || *lev.Calls < 3000 {
		t.Errorf("expected >= 3000 calls, got %v", lev.Calls)
	}
	if md := r.Markdown(); !strings.Contains(md, core.Name+" bridge") {
		t.Errorf("expected the bridge command in the Markdown:\n%s", md)
	}
}

// tests/profile.rs `profile_node_workload_finds_hot_function`. The reference needs node 24 (it
// only passes `--cpu-prof` in NODE_OPTIONS); go-anything passes it as arguments to an older node.
func TestParityProfileNodeWorkloadFindsHotFunction(t *testing.T) {
	need(t, "node")
	root := tmp(t)
	write(t, root, "package.json", `{"name":"profile-node-test","type":"module"}`)
	write(t, root, "$lib.js", `export function lev(a, b) {
  const dp = Array.from({ length: b.length + 1 }, (_, i) => i);
  for (let i = 1; i <= a.length; i++) {
    let prev = dp[0];
    dp[0] = i;
    for (let j = 1; j <= b.length; j++) {
      const cur = dp[j];
      dp[j] = a[i - 1] === b[j - 1] ? prev : 1 + Math.min(prev, dp[j], dp[j - 1]);
      prev = cur;
    }
  }
  return dp[b.length];
}
`)
	write(t, root, "app.js", "import { lev } from \"./$lib.js\";\n\nlet total = 0;\nfor (let i = 0; i < 80000; i++) {\n  total += lev(\"kitten\", \"sitting\");\n}\nif (total !== 240000) throw new Error(`unexpected ${total}`);\n")
	r, err := Profile(context.Background(), root, []string{"node", "app.js"}, core.LangTS)
	if err != nil {
		t.Fatal(err)
	}
	if r.Language != core.LangTS {
		t.Fatal(r.Language)
	}
	var lev *Hot
	for i := range r.Hot {
		if r.Hot[i].Name == "lev" && strings.HasSuffix(r.Hot[i].File, "$lib.js") {
			lev = &r.Hot[i]
		}
	}
	if lev == nil {
		t.Fatalf("expected `lev` in `$lib.js`, got %+v", r.Hot)
	}
	if lev.TotalMs <= 0 {
		t.Errorf("total_ms %v", lev.TotalMs)
	}
	if md := r.Markdown(); !strings.Contains(md, core.Name+" bridge") || !strings.Contains(md, " '$lib.js'`") {
		t.Errorf("the bridge command quotes the unit:\n%s", md)
	}
}
