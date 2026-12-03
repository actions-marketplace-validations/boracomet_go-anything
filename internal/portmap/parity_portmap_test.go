package portmap_test

// Parity with rust-anything's src/port_map.rs unit tests and tests/port_map.rs.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/portmap"
)

func ppmHas(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("%q missing:\n%s", w, text)
		}
	}
}

func ppmLacks(t *testing.T, text string, nots ...string) {
	t.Helper()
	for _, w := range nots {
		if strings.Contains(text, w) {
			t.Errorf("%q present:\n%s", w, text)
		}
	}
}

func ppmEmpty() *portmap.PortMap {
	return &portmap.PortMap{Root: "empty", Ports: []portmap.Port{}}
}

// The reference's `a_unit_that_stays_in_the_original_is_not_counted_as_work_to_do`.
func TestParityAUnitThatStaysInTheOriginalIsNotCountedAsWorkToDo(t *testing.T) {
	m := ppmEmpty()
	m.NotPorted = []portmap.Unported{
		{Unit: "src/util.ts", LOC: 19, Readiness: 94, Exports: 3, Status: "ready"},
		{Unit: "src/view/", LOC: 3, Readiness: 100, Status: "keep", Reasons: []string{"UI code: keep in the original language."}},
		{Unit: "src/svelte.ts", LOC: 4, Readiness: 92, Status: "blocked", Reasons: []string{"`svelte` has no Go equivalent."}},
	}
	text := m.Markdown(".", false)
	ppmHas(t, text,
		"| Unit | Status | Lines | Exports | Readiness |",
		"| `src/util.ts` | ready |", "| `src/view/` | keep |", "| `src/svelte.ts` | blocked |",
		"2 of these units have no port on purpose (1 blocked, 1 kept in the original), so 1 unit is left to port:",
		"- `src/svelte.ts`: blocked, `svelte` has no Go equivalent\n",
		"- `src/view/`: keep, UI code: keep in the original language\n")
}

// The reference's `dropped_cases_a_passing_gate_accepted_do_not_make_the_recording_a_problem`:
// inputs `record` dropped are a problem of the recording until a passing gate accepted them
// (`gate --accept-dropped`, kept in .go-anything/tests.json).
func TestParityDroppedCasesAPassingGateAcceptedDoNotMakeTheRecordingAProblem(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	path := filepath.Join(mod, core.RecordedFromFile)
	var rf map[string]any
	if err := json.Unmarshal([]byte(read(t, path)), &rf); err != nil {
		t.Fatal(err)
	}
	rf["generated"], rf["dropped"] = 3, 2
	data, _ := json.Marshal(rf)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	before := mustMap(t, repo).Ports[0].RecordingProblems
	if len(before) != 1 || !strings.Contains(before[0], "2 recorded inputs were dropped") {
		t.Errorf("before: %q", before)
	}
	baseline := filepath.Join(mod, portmap.StateDir, "tests.json")
	if err := os.MkdirAll(filepath.Dir(baseline), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		if err := os.WriteFile(baseline, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"tests":0,"asserts":0,"ignored":0,"dropped_accepted":2}` + "\n")
	if after := mustMap(t, repo).Ports[0].RecordingProblems; len(after) != 0 {
		t.Errorf("after the gate accepted 2: %q", after)
	}
	// Accepting fewer than were dropped still leaves a problem.
	write(`{"tests":0,"asserts":0,"ignored":0,"dropped_accepted":1}` + "\n")
	if fewer := mustMap(t, repo).Ports[0].RecordingProblems; len(fewer) != 1 {
		t.Errorf("after the gate accepted 1 of 2: %q", fewer)
	}
}

// The reference's `an_empty_map_says_no_unit_was_found`.
func TestParityAnEmptyMapSaysNoUnitWasFound(t *testing.T) {
	text := ppmEmpty().Markdown(".", false)
	ppmHas(t, text, "No unit to port was found.")
	ppmLacks(t, text, "Every unit `analyze` found has a port.")
}

// The reference's `footer_names_passed_root_and_omits_commit_claim_on_stdout`, and the Markdown
// half of tests/port_map.rs `map_footer_includes_passed_root_and_omits_commit_hint_on_stdout`
// (`map . --write` names no folder).
func TestParityFooterNamesPassedRootAndOmitsCommitClaimOnStdout(t *testing.T) {
	m := ppmEmpty()
	stdout := m.Markdown("testdata/fixtures/mini", false)
	ppmHas(t, stdout, "`go-anything map testdata/fixtures/mini --write`")
	ppmLacks(t, stdout, "Commit this file")
	ppmHas(t, m.Markdown("my repo", true), "Regenerate with `go-anything map 'my repo' --write`. Commit this file:")
	ppmHas(t, m.Markdown(".", true), "Regenerate with `go-anything map --write`. Commit this file:")
}

// The reference's `map_json_names_a_c_abi_port_the_way_bridge_and_the_manifest_do`: the kind in
// map's JSON is the manifest's own spelling (Go has one kind, `cshared`).
func TestParityMapJSONNamesTheKindTheWayTheManifestDoes(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, filepath.Join(mod, core.ManifestFile)), `"kind": "`+string(m.Kind)+`"`) &&
		!strings.Contains(read(t, filepath.Join(mod, core.ManifestFile)), `"kind":"`+string(m.Kind)+`"`) {
		t.Fatalf("the manifest does not spell kind %q", m.Kind)
	}
	data, err := json.Marshal(mustMap(t, repo))
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Ports []struct{ Kind string } }
	if err := json.Unmarshal(data, &out); err != nil || len(out.Ports) != 1 || out.Ports[0].Kind != string(m.Kind) {
		t.Errorf("%s", data)
	}
}

// The reference's `one_unit_bridged_twice_counts_as_one_unit`, on a repository of that one unit:
// the summary reads singular, and the table keeps a row per module.
func TestParityOneUnitBridgedTwiceCountsAsOneUnit(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	for _, f := range []string{"cli.py", "gen_inputs.py"} {
		if err := os.Remove(filepath.Join(repo, f)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(filepath.Join(repo, "go", "textkit-n"), os.DirFS(mod)); err != nil {
		t.Fatal(err)
	}
	m := mustMap(t, repo)
	if m.AnalyzeError != "" {
		t.Fatal(m.AnalyzeError)
	}
	ppmHas(t, m.Markdown(".", false), "1 of 1 unit has a Go port", "| `textkit.py` | `go/textkit-go` |", "| `textkit.py` | `go/textkit-n` |")
}
