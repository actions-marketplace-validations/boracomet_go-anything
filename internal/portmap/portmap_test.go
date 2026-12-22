package portmap_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/measuretest"
	"github.com/boracomet/go-anything/internal/portmap"
)

func demo(t *testing.T, name string) (repo, mod string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join("..", "..", "demo", name)); err != nil {
		t.Fatal(err)
	}
	repo = measuretest.CopyDemo(t, name)
	return repo, filepath.Join(repo, "go", "textkit-go")
}

func mustMap(t *testing.T, repo string, extra ...string) *portmap.PortMap {
	t.Helper()
	m, err := portmap.Map(repo, extra)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// `map` lists the two demo ports: the unit, the port module, what is in Go, the cases.
func TestMapListsTheTwoDemoPorts(t *testing.T) {
	for _, d := range []struct{ name, unit, lang string }{
		{"py-textkit", "textkit.py", "python"},
		{"ts-textkit", "textkit.ts", "ts"},
	} {
		repo, mod := demo(t, d.name)
		m := mustMap(t, repo)
		if len(m.Ports) != 1 {
			t.Fatalf("%s: %+v", d.name, m.Ports)
		}
		p := m.Ports[0]
		cases, _ := core.ReadCases(mod)
		if p.Unit != d.unit || p.Module != "go/textkit-go" || p.Language != d.lang || p.Kind != "cshared" || p.Cases != len(cases) || !p.Recorded {
			t.Errorf("%s: %+v", d.name, p)
		}
		if len(p.InGo) == 0 || p.ChangedUpstream != "" || len(p.RecordingProblems) != 0 || p.LastChange != nil {
			t.Errorf("%s: %+v", d.name, p)
		}
		if m.AnalyzeError != "" {
			t.Errorf("%s: analyze: %s", d.name, m.AnalyzeError)
		}
		for _, u := range m.NotPorted {
			if u.Unit == d.unit {
				t.Errorf("%s: the ported unit is listed as not ported", d.name)
			}
		}
		md := m.Markdown(".", false)
		for _, want := range []string{"# Port map: " + d.name, "of 5 units have a Go port; no original changed since it was recorded.", "## Ports", "| `" + d.unit + "` | `go/textkit-go` | ", "| unchanged |", "## Not ported yet", "go-anything map --write"} {
			if want == "of 5 units have a Go port; no original changed since it was recorded." {
				want = "have a Go port; no original changed since it was recorded."
			}
			if !strings.Contains(md, want) {
				t.Errorf("%s: %q missing:\n%s", d.name, want, md)
			}
		}
		if strings.Contains(md, "Commit this file") {
			t.Errorf("%s: the stdout map carries the commit hint", d.name)
		}
	}
}

// The original changed since it was recorded: the map says so, and names the command.
func TestMapMarksUpstreamChanges(t *testing.T) {
	repo, _ := demo(t, "py-textkit")
	src := filepath.Join(repo, "textkit.py")
	if err := os.WriteFile(src, []byte(read(t, src)+"\n\ndef added():\n    return 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := mustMap(t, repo)
	if m.Changed() != 1 || m.Untrusted() != 0 {
		t.Fatalf("changed %d, untrusted %d", m.Changed(), m.Untrusted())
	}
	md := m.Markdown(".", false)
	for _, want := range []string{"**1 changed upstream** since it was recorded: re-record it", "**changed**: `go-anything record go/textkit-go`"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q missing:\n%s", want, md)
		}
	}
}

func TestAPortNothingWasRecordedForIsNotRecorded(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	for _, f := range []string{core.CasesFile, core.RecordedFromFile} {
		if err := os.Remove(filepath.Join(mod, f)); err != nil {
			t.Fatal(err)
		}
	}
	m := mustMap(t, repo)
	if len(m.Ports) != 1 || m.Ports[0].Recorded || m.Ports[0].Cases != 0 || m.Untrusted() != 0 {
		t.Fatalf("%+v", m.Ports)
	}
	data, _ := json.Marshal(m)
	if !strings.Contains(string(data), `"recorded":false`) {
		t.Errorf("%s", data)
	}
	md := m.Markdown(".", false)
	if !strings.Contains(md, "| not recorded |") || strings.Contains(md, "| unchanged |") || strings.Contains(md, "no original changed since it was recorded") || !strings.Contains(md, "none recorded yet.") {
		t.Errorf("%s", md)
	}
}

// Deleting recorded-from.json used to read as "recorded before fingerprints": `map --check` said
// nothing changed, while the stale and edited-recording checks were off.
func TestAMissingFingerprintFileIsARecordingThatCannotBeTrusted(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	if err := os.Remove(filepath.Join(mod, core.RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	m := mustMap(t, repo)
	if m.Changed() != 0 || m.Untrusted() != 1 {
		t.Fatalf("changed %d, untrusted %d: %+v", m.Changed(), m.Untrusted(), m.Ports)
	}
	md := m.Markdown(".", false)
	for _, want := range []string{"1 recording cannot be trusted", "**cannot be trusted**: `go-anything record go/textkit-go`"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q missing:\n%s", want, md)
		}
	}
}

func TestEditedOrRemovedCasesAreARecordingThatCannotBeTrusted(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	path := filepath.Join(mod, core.CasesFile)
	data := read(t, path)
	// Appended cases are fine.
	if err := os.WriteFile(path, []byte(data+`{"fn":"wrap","args":["a",1],"ok":["a"],"post":true}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m := mustMap(t, repo); m.Untrusted() != 0 {
		t.Errorf("an appended case: %+v", m.Ports[0].RecordingProblems)
	}
	// Removed ones are not.
	lines := strings.Split(data, "\n")
	if err := os.WriteFile(path, []byte(strings.Join(lines[5:], "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	m := mustMap(t, repo)
	if m.Untrusted() != 1 || !strings.Contains(m.Ports[0].RecordingProblems[0], "edited or removed") {
		t.Errorf("%+v", m.Ports[0].RecordingProblems)
	}
}

// One unit bridged twice counts as one unit.
func TestOneUnitWithTwoModulesCountsAsOneUnit(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	second := filepath.Join(repo, "go", "textkit-copy-go")
	if err := os.CopyFS(second, os.DirFS(mod)); err != nil {
		t.Fatal(err)
	}
	m := mustMap(t, repo)
	if len(m.Ports) != 2 || m.PortedUnits() != 1 {
		t.Fatalf("%d ports, %d units", len(m.Ports), m.PortedUnits())
	}
	if md := m.Markdown(".", false); !strings.Contains(md, "1 of 3 units have a Go port") {
		t.Errorf("%s", md)
	}
}

// A manifest that does not parse used to be skipped in silence: the map then said the unit had no
// port, which is wrong: the folder is right there.
func TestMapNamesAModuleFolderWhoseManifestDoesNotParse(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	path := filepath.Join(mod, core.ManifestFile)
	var manifest map[string]any
	if err := json.Unmarshal([]byte(read(t, path)), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["exports"] = "not a list"
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	// Another folder under go/ is no port module of this tool, and stays out of the list.
	other := filepath.Join(repo, "go", "app")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, core.ManifestFile), []byte(`{"schema": "go-anything/front-door@1", "name": "mini"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := mustMap(t, repo)
	md := m.Markdown(".", false)
	if !strings.Contains(md, "could not be read") || !strings.Contains(md, "go/textkit-go") || strings.Contains(md, "go/app") {
		t.Errorf("%s", md)
	}
	// The unit is still counted, so the summary does not claim the repository has none.
	if !strings.Contains(md, "0 of 3 units") {
		t.Errorf("%s", md)
	}
	for _, u := range m.NotPorted {
		if u.Unit == "textkit.py" {
			t.Error("the folder still covers its unit")
		}
	}
}

// `root` names a directory that does not exist: that says nothing about which repository the
// folder belongs to, so the failure is reported instead of being taken for a foreign port.
func TestABrokenManifestWithAnUnresolvedRootIsReportedAndAForeignOneIsSkipped(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	path := filepath.Join(mod, core.ManifestFile)
	if err := os.WriteFile(path, []byte(`{"schema": "go-anything/bridge@1", "root": "../../missing-dir", "exports": 3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if md := mustMap(t, repo).Markdown(".", false); !strings.Contains(md, "could not be read") || !strings.Contains(md, "go/textkit-go") {
		t.Errorf("%s", md)
	}
	// A manifest of another repository (its root resolves elsewhere) is skipped without a word.
	elsewhere := t.TempDir()
	rel, err := filepath.Rel(mod, elsewhere)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema": "go-anything/bridge@1", "root": "`+filepath.ToSlash(rel)+`", "exports": 3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if md := mustMap(t, repo).Markdown(".", false); strings.Contains(md, "could not be read") || strings.Contains(md, "go/textkit-go") {
		t.Errorf("%s", md)
	}
}

func TestMapRefusesAFileInsteadOfPrintingAnEmptyMap(t *testing.T) {
	file := filepath.Join(t.TempDir(), "x.toml")
	if err := os.WriteFile(file, []byte("[package]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	shown, _ := filepath.EvalSymlinks(file)
	if _, err := portmap.Map(file, nil); err == nil || !strings.Contains(err.Error(), "is a file") || !strings.Contains(err.Error(), shown) {
		t.Errorf("%v", err)
	}
	if _, err := portmap.Map(t.TempDir(), []string{file}); err == nil || !strings.Contains(err.Error(), "`--modules` takes folders") {
		t.Errorf("%v", err)
	}
	if _, err := portmap.Map(filepath.Join(t.TempDir(), "nope"), nil); err == nil {
		t.Error("a folder that does not exist was mapped")
	}
}

// Modules kept outside the repository are found with `--modules`.
func TestModulesKeptOutsideTheRepositoryAreFoundWithModules(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	outside := filepath.Join(t.TempDir(), "elsewhere-go")
	if err := os.CopyFS(outside, os.DirFS(mod)); err != nil {
		t.Fatal(err)
	}
	// Its root is relative to its folder, so point it back at the repository.
	var manifest map[string]any
	_ = json.Unmarshal([]byte(read(t, filepath.Join(outside, core.ManifestFile))), &manifest)
	rel, err := filepath.Rel(outside, repo)
	if err != nil {
		t.Fatal(err)
	}
	manifest["root"] = filepath.ToSlash(rel)
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(outside, core.ManifestFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := len(mustMap(t, repo).Ports); got != 1 {
		t.Errorf("%d ports without --modules", got)
	}
	if got := len(mustMap(t, repo, filepath.Dir(outside)).Ports); got != 2 {
		t.Errorf("%d ports with --modules", got)
	}
}

// The last switch of a port comes from go/audit.jsonl; a gate is not a switch. The last diff
// comes from the last gate when no diff was saved.
func TestMapShowsTheLastSwitchTheLastDiffAndTheLastGate(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	_, base, _ := audit.ModuleEntry(mod)
	base.Command, base.Change, base.Functions = "enable", "on", []string{"wrap", "title_case"}
	base.Files = []string{"textkit.py"}
	base.Cases = &audit.Count{Matched: 10, Total: 10}
	base.Time = "2026-11-28T10:15:03Z"
	if err := audit.Record(repo, "test", base); err != nil {
		t.Fatal(err)
	}
	gate := base
	gate.Command, gate.Change, gate.Time = "gate", "gate", "2026-11-29T10:00:00Z"
	if err := audit.Record(repo, "test", gate); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mod, ".go-anything"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, ".go-anything", "last-gate.json"), []byte(`{"passed": false, "failed": ["behavior"], "behavior": {"matched": 2400, "total": 2416}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p := mustMap(t, repo).Ports[0]
	if p.LastChange == nil || p.LastChange.Change != "on" {
		t.Fatalf("the last switch: %+v", p.LastChange)
	}
	if p.LastDiff == nil || p.LastDiff.Matched != 2400 || p.LastDiff.Total != 2416 || p.LastGate == nil || p.LastGate.Passed || p.LastGate.Failed[0] != "behavior" {
		t.Errorf("diff %+v gate %+v", p.LastDiff, p.LastGate)
	}
	md := mustMap(t, repo).Markdown(".", false)
	if !strings.Contains(md, "| 2400/2416 |") || !strings.Contains(md, "switched on") {
		t.Errorf("%s", md)
	}
	// A saved diff beats the gate's behavior check.
	if err := os.WriteFile(filepath.Join(mod, ".go-anything", "last-diff.json"), []byte(`{"passed": 5, "total": 6}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := mustMap(t, repo).Ports[0]; p.LastDiff.Matched != 5 || p.LastDiff.Total != 6 {
		t.Errorf("%+v", p.LastDiff)
	}
}

func TestAUnitThatStaysInTheOriginalIsNotWorkToDo(t *testing.T) {
	m := &portmap.PortMap{Root: "/x/app", Ports: []portmap.Port{}, NotPorted: []portmap.Unported{
		{Unit: "src/util.py", LOC: 19, Readiness: 90, Exports: 2, Status: "ready"},
		{Unit: "src/ui.py", LOC: 40, Status: "keep", Reasons: []string{"UI code."}},
		{Unit: "src/net.py", LOC: 10, Status: "blocked", Reasons: []string{"needs sockets"}},
	}}
	md := m.Markdown("/x/app", true)
	for _, want := range []string{"2 of these units have no port on purpose (1 blocked, 1 kept in the original), so 1 unit is left to port:", "- `src/ui.py`: keep, UI code", "- `src/net.py`: blocked, needs sockets", "Regenerate with `go-anything map /x/app --write`. Commit this file:"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q missing:\n%s", want, md)
		}
	}
	empty := (&portmap.PortMap{Root: "/x/empty", Ports: []portmap.Port{}}).Markdown(".", false)
	for _, want := range []string{"0 of 0 units have a Go port.", "None yet: `go-anything bridge` starts one.", "No unit to port was found."} {
		if !strings.Contains(empty, want) {
			t.Errorf("%q missing:\n%s", want, empty)
		}
	}
}

// `projects` counts ports without the plan `map` makes, and says which units they cover.
func TestPortedCountsLikeTheMap(t *testing.T) {
	repo, mod := demo(t, "py-textkit")
	units := []analyze.UnitReport{{ID: "textkit.py", Files: []string{"textkit.py"}}, {ID: "other.py", Files: []string{"other.py"}}}
	n, covered := portmap.Ported(repo, units)
	if n != mustMap(t, repo).PortedUnits() || n == 0 {
		t.Errorf("%d ported, the map says %d", n, mustMap(t, repo).PortedUnits())
	}
	if !covered["textkit.py"] || covered["other.py"] {
		t.Errorf("%v", covered)
	}
	if n, _ := portmap.Ported(mod, units); n != 0 {
		t.Errorf("a port module counts %d ports of itself", n)
	}
}
