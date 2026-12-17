package analyze_test

// Report-level tests: the Go counterparts of rust-anything's tests/analyze.rs (the parts that
// concern TypeScript/JavaScript and Python), run on the fixtures in testdata/fixtures/analyze
// and on scratch folders.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/risks"

	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
)

func fixture(name string) string {
	return filepath.Join("..", "..", "testdata", "fixtures", "analyze", name)
}

func mini(t *testing.T) *analyze.Report {
	t.Helper()
	r, err := analyze.Run(fixture("mini"), analyze.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func unit(t *testing.T, r *analyze.Report, id string) *analyze.UnitReport {
	t.Helper()
	for i := range r.Units {
		if r.Units[i].ID == id {
			return &r.Units[i]
		}
	}
	t.Fatalf("no unit %s", id)
	return nil
}

// scratch writes files into a fresh folder and returns it.
func scratch(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func run(t *testing.T, root string) *analyze.Report {
	t.Helper()
	r, err := analyze.Run(root, analyze.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func riskSamples(u *analyze.UnitReport, risk risks.Risk) ([]string, bool) {
	for _, r := range u.Risks {
		if r.Risk == risk {
			return r.Samples, true
		}
	}
	return nil, false
}

func TestDetectsManifestlessTypeScriptModulesAndDefaultsToTypeScriptWhenEmpty(t *testing.T) {
	root := t.TempDir()
	if _, ok := analyze.Detect(root); ok {
		t.Error("an empty folder detected a language")
	}
	if err := os.Mkdir(filepath.Join(root, "generated.java"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"main.mts": "export function main() {}", "util.cts": "export function util() {}"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := run(t, root).Summary.SourceFiles; got != 2 {
		t.Errorf("source files = %d, want 2", got)
	}
}

func TestGroupsFilesIntoUnitsAndSkipsFixtures(t *testing.T) {
	r := mini(t)
	var ids []string
	for _, u := range r.Units {
		ids = append(ids, u.ID)
	}
	want := []string{
		"packages/a/src/fs.ts", "packages/a/src/parse/", "packages/a/src/svelte.ts",
		"packages/a/src/util.ts", "packages/a/src/view/", "packages/b/src/index.ts",
	}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("units %v\nwant  %v", ids, want)
	}
	if n := len(unit(t, r, "packages/a/src/parse/").Files); n != 2 {
		t.Errorf("parse/ has %d files", n)
	}
	if r.Summary.TestFiles != 1 {
		t.Errorf("test files = %d", r.Summary.TestFiles)
	}
}

func TestResolvesImportsIntoWavesAndCreditsTests(t *testing.T) {
	r := mini(t)
	util := unit(t, r, "packages/a/src/util.ts")
	if util.Wave != 0 || util.DirectTests != 1 || util.FanIn != 2 {
		t.Errorf("util: wave %d, direct tests %d, fan-in %d", util.Wave, util.DirectTests, util.FanIn)
	}
	fs := unit(t, r, "packages/a/src/fs.ts")
	if fs.Wave != 1 || !reflect.DeepEqual(fs.InternalDeps, []string{"packages/a/src/util.ts"}) {
		t.Errorf("fs: wave %d, deps %v", fs.Wave, fs.InternalDeps)
	}
	if got := unit(t, r, "packages/b/src/index.ts").WorkspaceDeps; !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("b workspace deps %v", got)
	}
}

func TestFindsRisksWithLocations(t *testing.T) {
	util := unit(t, mini(t), "packages/a/src/util.ts")
	samples, ok := riskSamples(util, risks.RegexSyntax)
	if !ok || !reflect.DeepEqual(samples, []string{"packages/a/src/util.ts:1"}) {
		t.Errorf("regex samples %v", samples)
	}
	if _, ok := riskSamples(util, risks.StringOffsets); !ok {
		t.Error("no string offsets in util.ts")
	}
}

func TestRiskSamplesAreDistinctLines(t *testing.T) {
	root := scratch(t, map[string]string{"src/f.ts": "export function f(s: string): string {\n" +
		"  return s.slice(1) + s.slice(2) + s.substring(3)\n" +
		"}\n" +
		"export function g(s: string): number {\n" +
		"  return s.indexOf(\"x\")\n" +
		"}\n"})
	r := run(t, root)
	var f *analyze.UnitReport
	for i := range r.Units {
		if strings.HasSuffix(r.Units[i].ID, "f.ts") {
			f = &r.Units[i]
		}
	}
	if f == nil {
		t.Fatal("no unit for f.ts")
	}
	var offsets *analyze.RiskReport
	for i := range f.Risks {
		if f.Risks[i].Risk == risks.StringOffsets {
			offsets = &f.Risks[i]
		}
	}
	if offsets == nil {
		t.Fatal("no string offsets")
	}
	// Three hits on line 2 must not use up every sample slot and hide line 5.
	if offsets.Count != 4 || !reflect.DeepEqual(offsets.Samples, []string{"src/f.ts:2", "src/f.ts:5"}) {
		t.Errorf("count %d, samples %v", offsets.Count, offsets.Samples)
	}
}

func TestRuntimeAPIsAPortMustReproduceAreRisks(t *testing.T) {
	root := scratch(t, map[string]string{
		"src/apis.ts": "export const words = (s: string) => [...new Intl.Segmenter('und', { granularity: 'word' }).segment(s)]\n" +
			"export const when = (s: string) => Date.parse(s)\n" +
			"export const host = (u: string) => new URL(u).host\n",
		// Look-alikes that need no runtime semantics: a path, an epoch number, the clock.
		"src/plain.ts": "import * as path from 'node:path'\n" +
			"export const clean = (p: string) => path.normalize(p)\n" +
			"export const epoch = () => new Date(0)\n",
	})
	r := run(t, root)
	apis := unit(t, r, "src/apis.ts")
	for risk, line := range map[risks.Risk]string{risks.Intl: "src/apis.ts:1", risks.DateParsing: "src/apis.ts:2", risks.WebApis: "src/apis.ts:3"} {
		if got, ok := riskSamples(apis, risk); !ok || !reflect.DeepEqual(got, []string{line}) {
			t.Errorf("%s: samples %v", risk.Name(), got)
		}
		if _, ok := riskSamples(unit(t, r, "src/plain.ts"), risk); ok {
			t.Errorf("plain.ts: %s must not be a risk", risk.Name())
		}
	}
}

// #1050: generated strings almost never get past `JSON.parse(atob(raw))`, so `analyze` names
// the parameter, the call and where it is.
func TestAParameterDecodedInsideIsListedPerFunction(t *testing.T) {
	root := scratch(t, map[string]string{
		"src/payload.ts": "export function payloadDate(raw: string): string | null {\n  " +
			"try {\n    " +
			"const at = JSON.parse(Buffer.from(raw, \"base64url\").toString(\"utf8\")).at;\n    " +
			"const ms = Date.parse(at);\n    " +
			"return Number.isFinite(ms) ? new Date(ms).toISOString() : null;\n  " +
			"} catch { return null; }\n}\n",
		"src/build.ts": "export function build(at: string): string {\n  return JSON.stringify({ at })\n}\n",
		"src/query.ts": "export function query(raw: string) { return new URLSearchParams(raw).get('a') }\n",
	})
	r := run(t, root)
	decoded := func(id string) []string {
		var out []string
		for _, n := range unit(t, r, id).Notes {
			if strings.Contains(n, "is decoded inside") {
				out = append(out, n)
			}
		}
		return out
	}
	const advice = "generated strings may miss cases that depend on the decoded content. Record real payloads with `--inputs`."
	if got, want := decoded("src/query.ts"), []string{"query: `raw` is decoded inside (new URLSearchParams(raw), src/query.ts:1): " + advice}; !reflect.DeepEqual(got, want) {
		t.Errorf("query:\n%q\nwant\n%q", got, want)
	}
	if got, want := decoded("src/payload.ts"), []string{"payloadDate: `raw` is decoded inside (JSON.parse(Buffer.from(raw, \"base64url\").toString(\"utf8\")), src/payload.ts:3): " + advice}; !reflect.DeepEqual(got, want) {
		t.Errorf("payload:\n%q\nwant\n%q", got, want)
	}
	if got := decoded("src/build.ts"); len(got) != 0 {
		t.Errorf("build.ts decodes nothing: %q", got)
	}
}

func TestAUnitThatStaysInTheOriginalStillCountsItsExports(t *testing.T) {
	r := mini(t)
	svelte := unit(t, r, "packages/a/src/svelte.ts")
	// `compileComponent` is exported, and blocked or kept is a decision about the unit, not a
	// reason to say it exports nothing.
	if svelte.Status != analyze.Blocked || svelte.Exports < 1 {
		t.Errorf("status %s, exports %d", svelte.Status, svelte.Exports)
	}
	for _, id := range r.StartHere {
		if strings.HasSuffix(id, "svelte.ts") {
			t.Error("a blocked unit is in start here")
		}
	}
	data, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Units []struct {
			ID      string `json:"id"`
			Exports int    `json:"exports"`
		} `json:"units"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, u := range doc.Units {
		if u.ID == "packages/a/src/svelte.ts" && u.Exports < 1 {
			t.Errorf("json exports %d", u.Exports)
		}
	}
}

func TestTheExportsOfAComponentAreCountedFromItsScript(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json": `{"name":"ui"}`,
		"src/Card.vue": "<template>\n  <div class=\"card\" :id=\"id\">{{ title }}</div>\n</template>\n\n" +
			"<script lang=\"ts\">\nexport function label(a: number): string {\n  return String(a)\n}\n</script>\n",
	})
	r := run(t, root)
	total := 0
	for _, u := range r.Units {
		total += u.Exports
	}
	if total != 1 {
		t.Errorf("exports = %d, want 1", total)
	}
}

func TestPicksStatusAndBridge(t *testing.T) {
	r := mini(t)
	fs := unit(t, r, "packages/a/src/fs.ts")
	if fs.Status != analyze.Ready || fs.Bridge != analyze.BridgeCShared {
		t.Errorf("fs: %s %s", fs.Status, fs.Bridge)
	}
	view := unit(t, r, "packages/a/src/view/")
	if view.Status != analyze.Keep || view.Bridge != analyze.BridgeKeep {
		t.Errorf("view: %s %s", view.Status, view.Bridge)
	}
	if unit(t, r, "packages/a/src/svelte.ts").Status != analyze.Blocked {
		t.Error("svelte.ts is not blocked")
	}
	// `b` uses no Node API, so its code can run anywhere.
	if got := unit(t, r, "packages/b/src/index.ts").Bridge; got != analyze.BridgeWasm {
		t.Errorf("b bridge %s", got)
	}
	var order []string
	for _, p := range r.Packages {
		order = append(order, p.Name+":"+string(rune('0'+p.Order)))
	}
	if !reflect.DeepEqual(order, []string{"a:1", "b:2"}) {
		t.Errorf("package order %v", order)
	}
	if len(r.StartHere) == 0 {
		t.Error("start here is empty")
	}
	for _, id := range r.StartHere {
		if strings.HasSuffix(id, "svelte.ts") || strings.HasSuffix(id, "view/") {
			t.Errorf("%s is in start here", id)
		}
	}
}

func TestPythonPackagesMatchDependenciesByNormalizedName(t *testing.T) {
	root := scratch(t, map[string]string{
		"app/pyproject.toml":    "[project]\nname = \"app\"\ndependencies = [\"core_lib>=1\"]\n",
		"app/app/__init__.py":   "def f():\n    return 1\n",
		"core/pyproject.toml":   "[project]\nname = \"Core_Lib\"\n",
		"core/core/__init__.py": "def f():\n    return 1\n",
	})
	r := run(t, root)
	type pkg struct {
		Name  string
		Deps  []string
		Order int
	}
	var got []pkg
	for _, p := range r.Packages {
		deps := p.WorkspaceDeps
		if len(deps) == 0 {
			deps = nil
		}
		got = append(got, pkg{p.Name, deps, p.Order})
	}
	want := []pkg{{"core-lib", nil, 1}, {"app", []string{"core-lib"}, 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestNumpyArrayParametersAreFlagged(t *testing.T) {
	root := scratch(t, map[string]string{
		"pyproject.toml":     "[project]\nname = \"arrkit\"\ndependencies = [\"numpy\"]\n",
		"arrkit/__init__.py": "import numpy as np\n\ndef scale(a: np.ndarray, k: float) -> np.ndarray:\n    return a * k\n",
	})
	data, err := run(t, root).JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "array-parameters") {
		t.Errorf("array-parameters not in %s", data)
	}
}

func TestALanguageTheFolderLacksIsAnErrorNotAnEmptyPlan(t *testing.T) {
	_, err := analyze.Run(fixture("mini"), analyze.Options{Lang: core.LangPython})
	if err == nil || !strings.Contains(err.Error(), "no Python source files") || !strings.Contains(err.Error(), "TypeScript/JavaScript") {
		t.Errorf("got %v", err)
	}
	if _, err := analyze.Run(fixture("mini"), analyze.Options{Lang: core.LangTS}); err != nil {
		t.Error(err)
	}
	// A folder that is empty in its own detected language still gets its (empty) plan.
	if got := run(t, t.TempDir()).Summary.SourceFiles; got != 0 {
		t.Errorf("source files = %d", got)
	}
	// UI files are the language too: a repository whose TypeScript is only a React frontend.
	root := scratch(t, map[string]string{"web/App.tsx": "export function App() { return <div />; }\n"})
	frontend, err := analyze.Run(root, analyze.Options{Lang: core.LangTS})
	if err != nil || frontend.Summary.UIFiles != 1 {
		t.Errorf("frontend: %v %v", frontend, err)
	}
	// Python files hidden by ignore rules: the error keeps analyze's reason for the empty plan.
	for path, text := range map[string]string{".ignore": "py/\n", "py/tool.py": "def tool():\n    return 1\n"} {
		p := filepath.Join(root, filepath.FromSlash(path))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err = analyze.Run(root, analyze.Options{Lang: core.LangPython})
	if err == nil || !strings.Contains(err.Error(), "no Python source files") ||
		!strings.Contains(err.Error(), "1 Python file under") || !strings.Contains(err.Error(), "is excluded by ignore rules") {
		t.Errorf("hidden: %v", err)
	}
}

func TestAnalyzeOnAnEmptyFolderWarnsAndOmitsLanguageAndOrderByPackage(t *testing.T) {
	empty := t.TempDir()
	r := run(t, empty)
	if r.Summary.SourceFiles != 0 || len(r.Units) != 0 {
		t.Errorf("summary %+v", r.Summary)
	}
	found := false
	for _, w := range r.Warnings {
		found = found || strings.Contains(w, "no source files of a supported language")
	}
	if !found {
		t.Errorf("warnings %v", r.Warnings)
	}
	md := r.Markdown("empty")
	if !strings.HasPrefix(md, "# Go migration plan: empty\n") || strings.Contains(md, "# Go migration plan: empty (") {
		t.Errorf("title: %s", md)
	}
	if !strings.Contains(md, "no source files of a supported language (TS/JS, Python)") {
		t.Errorf("languages: %s", md)
	}
	if strings.Contains(md, "Order by package") {
		t.Errorf("an empty plan orders no packages: %s", md)
	}
}

func TestJSONOutputIsVersioned(t *testing.T) {
	data, err := mini(t).JSON()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Schema string `json:"schema"`
		Units  []struct {
			Status string `json:"status"`
			Bridge string `json:"bridge"`
		} `json:"units"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Schema != "go-anything/analyze@1" || doc.Units[0].Status != "ready" || doc.Units[0].Bridge != "cshared" {
		t.Errorf("%+v", doc)
	}
	if !strings.HasSuffix(string(data), "}\n") || !strings.Contains(string(data), "\n  \"summary\": {") {
		t.Errorf("not indented by two spaces with a trailing newline:\n%.200s", data)
	}
}

func TestIgnoreRulesAboveTheRepositoryAreSkippedAndHidingEverythingWarns(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "home", "proj")
	write := func(path, text string) {
		p := filepath.Join(repo, filepath.FromSlash(path))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(tmp, "home"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "home", ".gitignore"), []byte("*\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write("package.json", `{"name":"x"}`)
	write("src/a.ts", "export function f(t: string): string { return t; }\n")

	r := run(t, repo)
	if r.Summary.SourceFiles != 1 || len(r.Warnings) != 0 {
		t.Errorf("%d files, warnings %v", r.Summary.SourceFiles, r.Warnings)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := run(t, repo).Summary.SourceFiles; got != 1 {
		t.Errorf("with .git: %d", got)
	}
	write(".gitignore", "*\n")
	r = run(t, repo)
	if r.Summary.SourceFiles != 0 || len(r.Warnings) != 1 ||
		!strings.Contains(r.Warnings[0], "1 TypeScript/JavaScript file under") || !strings.Contains(r.Warnings[0], "is excluded by ignore rules") {
		t.Errorf("%d files, warnings %v", r.Summary.SourceFiles, r.Warnings)
	}
	write("src/b.ts", "export function g(t: string): string { return t; }\n")
	r = run(t, repo)
	if len(r.Warnings) == 0 || !strings.Contains(r.Warnings[0], "2 TypeScript/JavaScript files under") || !strings.Contains(r.Warnings[0], "are excluded by ignore rules") {
		t.Errorf("warnings %v", r.Warnings)
	}

	compiled := filepath.Join(tmp, "compiled")
	if err := os.MkdirAll(compiled, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(compiled, "app.pyc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, compiled); len(r.Warnings) == 0 || !strings.Contains(r.Warnings[0], "only 1 compiled or packaged file.") {
		t.Errorf("warnings %v", r.Warnings)
	}
	if err := os.WriteFile(filepath.Join(compiled, "lib.pyc"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, compiled); len(r.Warnings) == 0 || !strings.Contains(r.Warnings[0], "only 2 compiled or packaged files.") {
		t.Errorf("warnings %v", r.Warnings)
	}
}

func TestACompiledFileIsRefusedAndAFolderThatDoesNotExistIsNamed(t *testing.T) {
	dir := t.TempDir()
	apk := filepath.Join(dir, "app.apk")
	if err := os.WriteFile(apk, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := analyze.Run(apk, analyze.Options{}); err == nil || !strings.Contains(err.Error(), "is a compiled .apk file") {
		t.Errorf("got %v", err)
	}
	src := filepath.Join(dir, "a.py")
	if err := os.WriteFile(src, []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := analyze.Run(src, analyze.Options{}); err == nil || !strings.Contains(err.Error(), "takes the folder") {
		t.Errorf("got %v", err)
	}
	missing := "/no/such/go-anything-analyze-folder"
	for _, l := range []core.Lang{core.LangTS, core.LangPython, ""} {
		_, err := analyze.Run(missing, analyze.Options{Lang: l})
		if err == nil || err.Error() != "no folder "+missing {
			t.Errorf("%q: got %v", l, err)
		}
	}
}

func TestAUnitImportingAnotherWorkspacePackageIsNotALeaf(t *testing.T) {
	r, err := analyze.Run(fixture("monorepo"), analyze.Options{})
	if err != nil {
		t.Fatal(err)
	}
	b := unit(t, r, "packages/b/src/titles.ts")
	if !reflect.DeepEqual(b.WorkspaceDeps, []string{"@m/a"}) {
		t.Errorf("workspace deps %v", b.WorkspaceDeps)
	}
	named := false
	for _, n := range b.Notes {
		if strings.HasPrefix(n, "Leaf:") {
			t.Errorf("a workspace import is an import: %v", b.Notes)
		}
		named = named || strings.Contains(n, "@m/a")
	}
	if !named {
		t.Errorf("the note should name the package: %v", b.Notes)
	}
}

func TestBridgeableExportsAreCountedAsBridgeJudgesThem(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json":  `{"name":"t","version":"1.0.0","type":"module"}`,
		"src/plug.js":   "export function use(plugin) { return plugin(1); }\n",
		"src/plug.d.ts": "export declare function use(plugin: (x: number) => number): number;\n",
		"src/sum.js":    "export function sum(a, b) { return a + b; }\n",
		"src/sum.d.ts":  "export declare function sum(a: number, b: number): number;\n",
		"src/bus.ts":    "export class Bus {\n  on(h: (x: number) => void): void { h(1); }\n}\n",
		"src/pat.ts":    "type Pat = RegExp;\nexport function test(p: Pat, s: string): boolean { return p.test(s); }\n",
	})
	r := run(t, root)
	for id, why := range map[string]string{
		"src/bus.ts":  "`bridge` keeps a class with a callback method in the original",
		"src/pat.ts":  "`bridge` resolves `Pat` to RegExp and keeps `test` in the original",
		"src/plug.js": "`bridge` reads plug.d.ts and keeps `use` in the original",
	} {
		u := unit(t, r, id)
		if u.Exports != 1 || u.Bridgeable != 0 || u.Status != analyze.Caution {
			t.Errorf("%s (%s): exports %d, bridgeable %d, status %s", id, why, u.Exports, u.Bridgeable, u.Status)
		}
	}
	if !reflect.DeepEqual(r.StartHere, []string{"src/sum.js"}) {
		t.Errorf("start here %v", r.StartHere)
	}
	if sum := unit(t, r, "src/sum.js"); sum.Exports != 1 || sum.Bridgeable != 1 {
		t.Errorf("sum: exports %d, bridgeable %d", sum.Exports, sum.Bridgeable)
	}
}

func TestPythonScriptsImportingModulesFromTheirOwnFoldersHaveNoDependencies(t *testing.T) {
	onPath := "import sys\nfrom pathlib import Path\n\nsys.path.insert(0, str(Path(__file__).resolve().parent))\n"
	root := scratch(t, map[string]string{
		"hooks/_kit.py": "def now() -> str:\n    return \"now\"\n",
		"hooks/stop_guard.py": onPath + "sys.path.insert(0, str(Path(__file__).resolve().parent.parent / \"bin\"))\n" +
			"import _kit\nimport gates\n\nif __name__ == \"__main__\":\n    print(_kit.now(), gates.status())\n",
		"bin/gates.py": "def status() -> str:\n    return \"ok\"\n",
		"bin/probe.py": onPath + "import gates\n\nif __name__ == \"__main__\":\n    print(gates.status())\n",
	})
	r := run(t, root)
	hooks := unit(t, r, "hooks/")
	if len(hooks.ExternalDeps) != 0 || !reflect.DeepEqual(hooks.InternalDeps, []string{"bin/"}) {
		t.Errorf("hooks: external %v, internal %v", hooks.ExternalDeps, hooks.InternalDeps)
	}
	if len(r.Dependencies) != 0 {
		t.Errorf("the app's own modules are not libraries: %+v", r.Dependencies)
	}
}

func TestThePortFolderIsNotPartOfTheOriginal(t *testing.T) {
	// Everything a port writes lives in `go/`: its scripts are not the app's units.
	root := scratch(t, map[string]string{
		"pkg/__init__.py":               "def double(x):\n    return x * 2\n",
		"go/app-cases/go-anything.json": "{}\n",
		"go/tools/compare.py":           "import pkg_go\n\n\nif __name__ == '__main__':\n    print(pkg_go.double(2))\n",
	})
	r := run(t, root)
	var ids []string
	for _, u := range r.Units {
		ids = append(ids, u.ID)
	}
	if !reflect.DeepEqual(ids, []string{"pkg/"}) {
		t.Errorf("units %v", ids)
	}
	// A project's own `go/` folder, without go-anything's state in it, is still read.
	if err := os.Remove(filepath.Join(root, "go", "app-cases", "go-anything.json")); err != nil {
		t.Fatal(err)
	}
	r = run(t, root)
	found := false
	for _, u := range r.Units {
		found = found || strings.HasPrefix(u.ID, "go/")
	}
	if !found {
		t.Errorf("the project's own go/ folder was skipped: %+v", r.StartHere)
	}
}

func TestUnitNotesUseSingularForOneParseErrorUnknownDepOrUnresolvedImport(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json":  `{"name":"t"}`,
		"src/err1.ts":   "export const x = (\n",
		"src/errs/a.ts": "export const a = (\n",
		"src/errs/b.ts": "export const b = (\n",
		"src/one.ts":    "import 'mystery-pkg-1'\nimport 'virtual:mod-1'\nexport const x = 1\n",
		"src/two.ts":    "import 'mystery-pkg-1'\nimport 'mystery-pkg-2'\nimport 'virtual:mod-1'\nimport 'virtual:mod-2'\nexport const y = 2\n",
	})
	r := run(t, root)
	for _, c := range [][2]string{
		{"src/err1.ts", "1 parse error: results for this unit are partial."},
		{"src/errs/", "2 parse errors: results for this unit are partial."},
		{"src/one.ts", "1 npm dependency not in the module table: check it by hand."},
		{"src/one.ts", "1 import uses aliases or virtual modules and was not followed."},
		{"src/two.ts", "2 npm dependencies not in the module table: check them by hand."},
		{"src/two.ts", "2 imports use aliases or virtual modules and were not followed."},
	} {
		notes := unit(t, r, c[0]).Notes
		ok := false
		for _, n := range notes {
			ok = ok || n == c[1]
		}
		if !ok {
			t.Errorf("%s: %q not in %q", c[0], c[1], notes)
		}
	}
}

func TestOnlyTheVerdictNotesAreReasons(t *testing.T) {
	r := mini(t)
	svelte := unit(t, r, "packages/a/src/svelte.ts")
	if svelte.Status != analyze.Blocked || len(svelte.Notes) <= len(svelte.Reasons) ||
		!reflect.DeepEqual(svelte.Reasons, []string{"`svelte` has no Go equivalent."}) {
		t.Errorf("notes %q, reasons %q", svelte.Notes, svelte.Reasons)
	}
	for _, u := range r.Units {
		if u.Status == analyze.Ready && len(u.Reasons) != 0 {
			t.Errorf("%s is ready and has reasons %q", u.ID, u.Reasons)
		}
	}
}

// `fs.ts` is in wave 1 because it imports `util.ts`; the details used to say nothing, so the
// wave order looked arbitrary.
func TestAUnitThatImportsASiblingSaysWhich(t *testing.T) {
	r := mini(t)
	var fs *analyze.UnitReport
	for i := range r.Units {
		if strings.HasSuffix(r.Units[i].ID, "fs.ts") {
			fs = &r.Units[i]
		}
	}
	if fs == nil || !reflect.DeepEqual(fs.InternalDeps, []string{"packages/a/src/util.ts"}) {
		t.Fatalf("fs: %+v", fs)
	}
	has := func(u *analyze.UnitReport, note string) bool {
		for _, n := range u.Notes {
			if n == note {
				return true
			}
		}
		return false
	}
	if !has(fs, "Imports `packages/a/src/util.ts`: port it first, or port them together.") {
		t.Errorf("notes %q", fs.Notes)
	}
	// A unit with no sibling import keeps the leaf wording.
	if leaf := unit(t, r, "packages/a/src/parse/"); !has(leaf, "Leaf: imports no other unit.") {
		t.Errorf("notes %q", leaf.Notes)
	}
}

// The Python risk guide describes slicing and exceptions without talking about JavaScript.
func TestPythonRiskGuideDescribesSlicingAndExceptions(t *testing.T) {
	root := scratch(t, map[string]string{
		"text.py": "def head(s: str, n: int) -> str:\n    try:\n        return s[:n]\n    except ValueError:\n        raise\n",
	})
	r, err := analyze.Run(root, analyze.Options{Lang: core.LangPython})
	if err != nil {
		t.Fatal(err)
	}
	_, guide, ok := strings.Cut(r.Markdown("Python text"), "## Risk guide\n")
	if !ok {
		t.Fatal("no risk guide")
	}
	if !strings.Contains(guide, "- **String offsets and slicing**") || !strings.Contains(guide, "- **Exceptions**") || strings.Contains(guide, "JS") {
		t.Errorf("guide:\n%s", guide)
	}
}

// Both plugins are registered, and Exports returns a typed signature for every export of the
// fixtures' units (the manifest `bridge` writes is built from it).
func TestPluginsReturnSignaturesForEveryExport(t *testing.T) {
	for _, c := range []struct {
		lang    core.Lang
		fixture string
		unit    string
		first   string
		params  []string
	}{
		{core.LangPython, "python", "src/textkit/", "slugify", []string{"string", "string", "int | undefined"}},
		{core.LangTS, "mini", "packages/a/src/util.ts", "", nil},
	} {
		p, err := core.PluginFor(c.lang)
		if err != nil {
			t.Fatal(err)
		}
		ue, err := p.Exports(fixture(c.fixture), c.unit)
		if err != nil {
			t.Fatalf("%s: %v", c.lang, err)
		}
		if len(ue.Exports) == 0 || len(ue.Files) == 0 {
			t.Fatalf("%s: no exports in %+v", c.lang, ue)
		}
		for _, e := range ue.Exports {
			if e.Returns == "" || e.File == "" || e.Line == 0 {
				t.Errorf("%s: incomplete export %+v", c.lang, e)
			}
			for _, prm := range e.Params {
				if prm.TSType == "" {
					t.Errorf("%s: %s(%s) has no type", c.lang, e.Name, prm.Name)
				}
			}
		}
		if c.first != "" {
			e := ue.Exports[0]
			var got []string
			for _, prm := range e.Params {
				got = append(got, prm.TSType)
			}
			if e.Name != c.first || !reflect.DeepEqual(got, c.params) {
				t.Errorf("%s: first export %s(%v)", c.lang, e.Name, got)
			}
		}
	}
}

func unitIDs(r *analyze.Report) []string {
	var ids []string
	for _, u := range r.Units {
		ids = append(ids, u.ID)
	}
	return ids
}

// --package plans one package of a monorepo, by name or by folder, and the plan says what it
// left out; no flag plans everything and carries no scope.
func TestScopePackagePlansOnePackageAndSaysWhatItLeftOut(t *testing.T) {
	all, err := analyze.Run(fixture("monorepo"), analyze.Options{})
	if err != nil || all.Scope != nil || len(all.Units) != 2 {
		t.Fatalf("%v: scope %v, %d units", err, all.Scope, len(all.Units))
	}
	for _, name := range []string{"@m/a", "packages/a", "packages/a/"} {
		r, err := analyze.Run(fixture("monorepo"), analyze.Options{Scope: analyze.Scope{Packages: []string{name}}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := unitIDs(r); !reflect.DeepEqual(got, []string{"packages/a/src/index.ts"}) || r.Summary.Packages != 1 {
			t.Errorf("%s: units %v, %d packages", name, got, r.Summary.Packages)
		}
		s := r.Scope
		if s == nil || s.PlannedFiles != 1 || len(s.LeftOut) != 1 || s.LeftOut[0].Reason != analyze.LeftOutOtherPackage ||
			s.LeftOut[0].Files != 1 || s.LeftOut[0].Samples[0] != "packages/b/src/titles.ts" {
			t.Errorf("%s: scope %+v", name, s)
		}
		if md := r.Markdown("m"); !strings.Contains(md, "## Scope") || !strings.Contains(md, "packages/b/src/titles.ts") {
			t.Errorf("the plan does not say what it left out:\n%s", md)
		}
	}
	if _, err := analyze.Run(fixture("monorepo"), analyze.Options{Scope: analyze.Scope{Packages: []string{"nope"}}}); err == nil ||
		!strings.Contains(err.Error(), "@m/a") {
		t.Errorf("an unknown package must list the known ones: %v", err)
	}
}

func TestScopeIncludeAndExcludeAreGitignoreStylePatterns(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json":       `{"name": "app"}`,
		"src/a.ts":           "export function a(n: number): number { return n + 1 }\n",
		"src/util/b.ts":      "export function b(n: number): number { return n + 2 }\n",
		"examples/demo/c.ts": "export function c(n: number): number { return n + 3 }\n",
		"src/legacy.test.ts": "import { a } from './a'\n",
		"src/generated/d.ts": "export function d(n: number): number { return n + 4 }\n",
		"src/generated/e.ts": "export function e(n: number): number { return n + 5 }\n",
	})
	files := func(r *analyze.Report) []string {
		var out []string
		for _, u := range r.Units {
			out = append(out, u.Files...)
		}
		return out
	}
	r, err := analyze.Run(root, analyze.Options{Scope: analyze.Scope{Exclude: []string{"examples/", "generated/"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := files(r); !reflect.DeepEqual(got, []string{"src/a.ts", "src/util/b.ts"}) {
		t.Errorf("exclude: %v", got)
	}
	if s := r.Scope; s == nil || len(s.LeftOut) != 1 || s.LeftOut[0].Reason != analyze.LeftOutExcluded || s.LeftOut[0].Files != 2 {
		t.Errorf("exclude scope %+v", r.Scope)
	}
	r, err = analyze.Run(root, analyze.Options{Scope: analyze.Scope{Include: []string{"src/util/**"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := files(r); !reflect.DeepEqual(got, []string{"src/util/b.ts"}) || r.Scope.LeftOut[0].Reason != analyze.LeftOutNotIncluded {
		t.Errorf("include: %v %+v", got, r.Scope)
	}
	// `**` plans everything, and an exclude still applies to it.
	r, err = analyze.Run(root, analyze.Options{Scope: analyze.Scope{Include: []string{"**"}, Exclude: []string{"*.test.ts"}}})
	if err != nil || len(r.Scope.LeftOut) != 1 || r.Scope.LeftOut[0].Files != 1 {
		t.Errorf("%v: %+v", err, r.Scope)
	}
	// A scope that leaves nothing, a negation and an empty pattern are errors, not empty plans.
	for _, s := range []analyze.Scope{{Include: []string{"nothing/here/**"}}, {Exclude: []string{"!src/a.ts"}}, {Include: []string{" "}}} {
		if _, err := analyze.Run(root, analyze.Options{Scope: s}); err == nil {
			t.Errorf("%+v planned", s)
		}
	}
}
