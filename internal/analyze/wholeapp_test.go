package analyze_test

// The Go counterparts of rust-anything's whole-app tests (`tests/analyze.rs` and the tests of
// `src/whole_app.rs`) for Python and TS/JS, run on real folders.

import (
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
)

func whole(t *testing.T, root string) (*analyze.Report, *analyze.WholeApp) {
	t.Helper()
	r, err := analyze.Run(root, analyze.Options{WholeApp: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.WholeApp == nil {
		t.Fatal("no whole-app plan")
	}
	return r, r.WholeApp
}

func dep(a *analyze.WholeApp, name string) *analyze.Dependency {
	for i := range a.Dependencies {
		if a.Dependencies[i].Name == name {
			return &a.Dependencies[i]
		}
	}
	return nil
}

func topics(a *analyze.WholeApp) []string {
	var out []string
	for _, d := range a.Decisions {
		out = append(out, d.Topic)
	}
	return out
}

func hasTopic(a *analyze.WholeApp, topic string) bool {
	for _, x := range topics(a) {
		if x == topic {
			return true
		}
	}
	return false
}

func TestWholeAppFindsTheShapeAndEntryPoints(t *testing.T) {
	for _, c := range []struct{ dir, shape, path string }{
		{"cli/ts", "cli", "tcli.js"},
		{"cli/python", "cli", "tcli.py"},
		{"http/ts", "server", "server.js"},
		{"http/python", "server", "server.py"},
		{"mini", "library", "a"},
		{"python", "library", "textkit"},
		{"app-ts", "cli", "bin/ledger.js"},
		{"app-py", "cli", "shop"},
	} {
		_, w := whole(t, fixture(c.dir))
		if w.Shape != c.shape {
			t.Errorf("%s: shape %s, entry points %+v", c.dir, w.Shape, w.EntryPoints)
		}
		found := false
		for _, e := range w.EntryPoints {
			found = found || strings.HasSuffix(e.Path, c.path) || (e.Name != nil && *e.Name == c.path)
		}
		if !found {
			t.Errorf("%s: no entry point %s in %+v", c.dir, c.path, w.EntryPoints)
		}
		if w.Decisions[0].Topic != "shape" {
			t.Errorf("%s: first decision %s", c.dir, w.Decisions[0].Topic)
		}
	}
	// cli/ts and the plain apps import only libraries the table knows.
	for _, dir := range []string{"cli/ts", "cli/python", "http/ts", "http/python", "mini", "python"} {
		_, w := whole(t, fixture(dir))
		for _, d := range w.Dependencies {
			if d.Fit == "unknown" && d.Name != "svelte" {
				t.Errorf("%s: %s is unknown", dir, d.Name)
			}
		}
	}
}

func TestWholeAppListsDeclaredDependenciesKeepsAndDecisions(t *testing.T) {
	_, py := whole(t, fixture("python"))
	req := dep(py, "requests")
	if req == nil || !req.Declared || req.Fit != "good" || req.Go == nil || *req.Go != "net/http" {
		t.Errorf("requests: %+v", req)
	}

	_, mini := whole(t, fixture("mini"))
	for _, want := range []string{"keep packages/a/src/view/", "blocked packages/a/src/svelte.ts", "dependency svelte"} {
		if !hasTopic(mini, want) {
			t.Errorf("no decision %q in %v", want, topics(mini))
		}
	}
	for _, d := range mini.Decisions {
		if d.Recommendation == "" {
			t.Errorf("%s has no recommended answer", d.ID)
		}
	}
	var ids []string
	for _, d := range mini.Decisions[:3] {
		ids = append(ids, d.ID)
	}
	if !reflect.DeepEqual(ids, []string{"D1", "D2", "D3"}) {
		t.Errorf("ids %v", ids)
	}
	// A dependency with no Go fit says what to do instead: write it or keep the unit.
	for _, d := range mini.Decisions {
		if d.Topic == "dependency svelte" && (!strings.Contains(d.Question, "No known Go package") || !strings.Contains(d.Question, "keep the unit in the original")) {
			t.Errorf("svelte decision: %+v", d)
		}
	}
}

func TestWholeAppFixtureAppsListEveryDependencyWithItsGoFit(t *testing.T) {
	_, ts := whole(t, fixture("app-ts"))
	got := map[string]string{}
	for _, d := range ts.Dependencies {
		got[d.Name] = d.Fit
	}
	for name, fit := range map[string]string{"svelte": "none", "@scope/mystery": "unknown", "lodash": "partial", "zod": "partial"} {
		if got[name] != fit {
			t.Errorf("%s: fit %q, want %q (%v)", name, got[name], fit, got)
		}
	}
	if _, ok := got["vitest"]; ok {
		t.Error("a test tool that is only imported by a test file is not a dependency of the app")
	}
	// Worst first: no fit, then unknown, then partial.
	var fits []string
	for _, d := range ts.Dependencies {
		fits = append(fits, d.Fit)
	}
	if fits[0] != "none" || fits[1] != "unknown" {
		t.Errorf("order %v", fits)
	}
	if hasTopic(ts, "dependency vitest") {
		t.Error("tooling asks no decision")
	}

	_, py := whole(t, fixture("app-py"))
	yaml := dep(py, "pyyaml")
	if yaml == nil || !reflect.DeepEqual(yaml.Names, []string{"pyyaml", "yaml"}) || !yaml.Declared || yaml.UsedBy != 1 {
		t.Errorf("pyyaml: %+v", yaml)
	}
	if n := len(py.Dependencies); n != 4 {
		t.Errorf("%d dependencies: %+v", n, py.Dependencies)
	}
	if rich := dep(py, "rich"); rich == nil || rich.UsedBy != 0 || !rich.Declared {
		t.Errorf("rich: %+v", rich)
	}
	if u := dep(py, "left-pad-but-new"); u == nil || u.Declared || u.Fit != "unknown" || len(u.Names) != 1 {
		t.Errorf("left-pad-but-new: %+v", u)
	}
}

func TestWholeAppPortsUnitsThatImportEachOtherAsOnePiece(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json": `{"name":"tangled"}`,
		"src/ping.ts":  "import { pong } from './pong'\nexport function ping(n: number): number { return n > 0 ? pong(n - 1) : 0 }\n",
		"src/pong.ts":  "import { ping } from './ping'\nexport function pong(n: number): number { return n > 0 ? ping(n - 1) : 1 }\n",
		"src/leaf.ts":  "export function leaf(s: string): string { return s.trim() }\n",
	})
	_, w := whole(t, root)
	var tangled [][]string
	for _, p := range w.Pieces {
		if p.Tangled {
			tangled = append(tangled, p.Units)
		}
	}
	if !reflect.DeepEqual(tangled, [][]string{{"src/ping.ts", "src/pong.ts"}}) || len(w.Pieces) != 2 || !hasTopic(w, "tangled units") {
		t.Errorf("pieces %+v", w.Pieces)
	}
}

func TestElectronAppsGetAMainProcessDecision(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json": `{"name":"charts","main":"src/main.ts","devDependencies":{"electron":"^30.0.0"}}`,
		"src/main.ts":  "export function sma(xs: number[], n: number): number[] { return xs.slice(n - 1).map((_, i) => xs.slice(i, i + n).reduce((a, b) => a + b, 0) / n) }\n",
	})
	_, w := whole(t, root)
	for _, d := range w.Decisions {
		if d.Topic == "desktop shell" {
			if !strings.Contains(d.Recommendation, "Wails") {
				t.Errorf("%+v", d)
			}
			return
		}
	}
	t.Errorf("no desktop shell decision: %v", topics(w))
}

func TestAManifestWithAByteOrderMarkStillNamesItsEntryPoints(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json": string(rune(0xFEFF)) + "{\"name\":\"demo\",\"bin\":{\"demo\":\"./cli.js\"}}",
		"cli.js":       "exports.f = (s) => s\n",
	})
	_, w := whole(t, root)
	if len(w.EntryPoints) == 0 || w.EntryPoints[0].Path != "cli.js" || w.EntryPoints[0].Name == nil || *w.EntryPoints[0].Name != "demo" {
		t.Errorf("%+v", w.EntryPoints)
	}
}

func TestManifestsNameEntryPoints(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json":   `{"name":"@me/tool","bin":{"tool":"./bin/tool.js"}}`,
		"pyproject.toml": "[project.scripts]\nmytool = \"mytool.cli:main\"\n",
		"bin/tool.js":    "exports.f = (s) => s\n",
	})
	_, w := whole(t, root)
	var got [][2]string
	for _, e := range w.EntryPoints {
		if e.Name != nil {
			got = append(got, [2]string{*e.Name, e.Path})
		}
	}
	want := [][2]string{{"tool", "bin/tool.js"}, {"mytool", "mytool.cli:main"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// A single `bin` string is named after the package.
	root = scratch(t, map[string]string{"package.json": `{"name":"@me/tool","bin":"./cli.js"}`, "cli.js": "exports.f = 1\n"})
	if _, w := whole(t, root); w.EntryPoints[0].Path != "cli.js" || *w.EntryPoints[0].Name != "tool" {
		t.Errorf("%+v", w.EntryPoints)
	}
}

func TestManifestsDeclareDependencies(t *testing.T) {
	_, ts := whole(t, scratch(t, map[string]string{
		"package.json": `{"dependencies":{"express":"^4"},"devDependencies":{"vitest":"1"}}`,
		"index.js":     "exports.f = 1\n",
	}))
	if dep(ts, "express") == nil || !dep(ts, "express").Declared || dep(ts, "vitest") != nil {
		t.Errorf("%+v", ts.Dependencies)
	}
	_, py := whole(t, scratch(t, map[string]string{
		"pyproject.toml":   "[project]\nname = \"x\"\ndependencies = [\"Requests>=2\", \"PyYAML\"]\n",
		"requirements.txt": "# pinned\nclick==8.1\n-r other.txt\n",
		"x/__init__.py":    "def f():\n    return 1\n",
	}))
	var names []string
	for _, d := range py.Dependencies {
		if d.Declared {
			names = append(names, d.Names...)
		}
	}
	for _, want := range []string{"click", "pyyaml", "requests"} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("%s not declared in %v", want, names)
		}
	}
}

// wholePython analyzes a folder as Python whatever it holds: a folder of requirements files only
// has no source file to detect the language from.
func wholePython(t *testing.T, root string) *analyze.WholeApp {
	t.Helper()
	r, err := analyze.Run(root, analyze.Options{Lang: core.LangPython, WholeApp: true})
	if err != nil {
		t.Fatal(err)
	}
	return r.WholeApp
}

func TestARequirementsFileNamesPackagesNotURLs(t *testing.T) {
	w := wholePython(t, fixture("python-reqs"))
	for _, name := range []string{"requests", "flask", "myapp", "six"} {
		if dep(w, name) == nil || !dep(w, name).Declared {
			t.Errorf("%s is not declared: %+v", name, w.Dependencies)
		}
	}
	for _, bogus := range []string{"git", ".", "foo"} {
		if dep(w, bogus) != nil {
			t.Errorf("%s is not a package a registry serves", bogus)
		}
	}
}

func TestARequirementsIncludeIsFollowedOnce(t *testing.T) {
	w := wholePython(t, fixture("python-includes"))
	for _, name := range []string{"flask", "six", "pytest", "ruff"} {
		if dep(w, name) == nil {
			t.Errorf("%s: %+v", name, w.Dependencies)
		}
	}
}

func TestAPythonLibraryImportedAsYamlAndDeclaredAsPyYAMLIsOneDependency(t *testing.T) {
	_, w := whole(t, scratch(t, map[string]string{
		"pyproject.toml": "[project]\nname = \"conf\"\ndependencies = [\"PyYAML>=6\", \"orjson\"]\n",
		"conf/load.py":   "import yaml\nimport left_pad_but_new\n\ndef load(text: str) -> dict:\n    return yaml.safe_load(text)\n",
	}))
	var yaml []analyze.Dependency
	for _, d := range w.Dependencies {
		for _, n := range d.Names {
			if n == "yaml" || n == "pyyaml" {
				yaml = append(yaml, d)
				break
			}
		}
	}
	if len(yaml) != 1 || !reflect.DeepEqual(yaml[0].Names, []string{"pyyaml", "yaml"}) || yaml[0].Name != "pyyaml" || !yaml[0].Declared || yaml[0].UsedBy != 1 {
		t.Fatalf("%+v", w.Dependencies)
	}
	unknown := dep(w, "left-pad-but-new")
	if unknown == nil || len(unknown.Names) != 1 || unknown.Declared {
		t.Errorf("%+v", unknown)
	}
	if o := dep(w, "orjson"); o == nil || o.UsedBy != 0 || !o.Declared {
		t.Errorf("%+v", o)
	}
}

func TestPythonScriptsImportingModulesFromTheirOwnFoldersAreNoDependencies(t *testing.T) {
	onPath := "import sys\nfrom pathlib import Path\n\nsys.path.insert(0, str(Path(__file__).resolve().parent))\n"
	_, w := whole(t, scratch(t, map[string]string{
		"hooks/_kit.py":       "def now() -> str:\n    return \"now\"\n",
		"hooks/stop_guard.py": onPath + "import _kit\nimport gates\n\nif __name__ == \"__main__\":\n    print(_kit.now(), gates.status())\n",
		"bin/gates.py":        "def status() -> str:\n    return \"ok\"\n",
	}))
	if len(w.Dependencies) != 0 {
		t.Errorf("the app's own modules are not libraries: %+v", w.Dependencies)
	}
}

func TestUnusedDevToolsInRequirementsAskNoDecision(t *testing.T) {
	// jmespath.py's layout: `setup.py` declares nothing, `requirements.txt` is the dev environment.
	_, app := whole(t, scratch(t, map[string]string{
		"setup.py":         "from setuptools import setup\nsetup(name='pkg', packages=['pkg'])\n",
		"requirements.txt": "wheel==0.45.1\npytest==8.4.1\npytest-cov==3.0.0\nhypothesis==5.35.4\nsetuptools==71.1.0 ; python_version >= '3.12'\nrequests>=2\n",
		"pkg/__init__.py":  "import requests\n\n\ndef fetch(url):\n    return requests.get(url).text\n",
		"pkg/release.py":   "import setuptools\n\n\ndef version():\n    return setuptools.__version__\n",
	}))
	for _, tool := range []string{"wheel", "pytest", "pytest-cov", "hypothesis", "setuptools"} {
		d := dep(app, tool)
		if d == nil {
			t.Errorf("%s is still listed: %+v", tool, app.Dependencies)
			continue
		}
		if got, want := hasTopic(app, "dependency "+tool), tool == "setuptools"; got != want {
			t.Errorf("%s: decision asked = %v, want %v", tool, got, want)
		}
	}
}

func TestThePortFolderIsNotTheAppsEntryPointsOrDependencies(t *testing.T) {
	_, app := whole(t, scratch(t, map[string]string{
		"pkg/__init__.py":               "def double(x):\n    return x * 2\n",
		"go/app-cases/go-anything.json": "{}\n",
		"go/tools/compare.py":           "import pkg_go\n\n\nif __name__ == '__main__':\n    print(pkg_go.double(2))\n",
	}))
	for _, e := range app.EntryPoints {
		if strings.HasPrefix(e.Path, "go/") {
			t.Errorf("%+v", e)
		}
	}
	if dep(app, "pkg-go") != nil || dep(app, "pkg_go") != nil {
		t.Errorf("%+v", app.Dependencies)
	}
}

func TestWholeAppAsksTheDecisionsAGoPortHas(t *testing.T) {
	_, w := whole(t, fixture("app-py"))
	want := map[string]string{
		"concurrency": "goroutines and `context.Context`",
		"errors":      "errors.As",
		"ordered map": "random order",
	}
	for topic, text := range want {
		found := false
		for _, d := range w.Decisions {
			if d.Topic == topic {
				found = true
				if !strings.Contains(d.Question+d.Recommendation, text) {
					t.Errorf("%s: %+v", topic, d)
				}
			}
		}
		if !found {
			t.Errorf("no %q decision in %v", topic, topics(w))
		}
	}
	// A plain function library asks none of them.
	_, plain := whole(t, scratch(t, map[string]string{"package.json": `{"name":"p"}`, "src/a.ts": "export function f(a: number): number { return a + 1 }\n"}))
	for _, topic := range []string{"concurrency", "errors", "ordered map", "integers"} {
		if hasTopic(plain, topic) {
			t.Errorf("a pure function asks about %s", topic)
		}
	}
}

func TestWholeAppJSONAndMarkdown(t *testing.T) {
	r, _ := whole(t, fixture("app-ts"))
	data, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"whole_app": {`, `"shape": "cli"`, `"entry_points": [`, `"used_by": 1`, `"go": null`, `"pieces": [`, `"tangled": true`, `"id": "D1"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s not in the JSON", want)
		}
	}
	md := r.Markdown("app-ts")
	for _, want := range []string{"\n## Whole app\n", "Shape: **cli**.", "### Every dependency", "### Pieces, in port order", "tangled: one piece", "### Decisions for the user", "**D1** (shape)"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q not in the Markdown", want)
		}
	}
	// Without --whole-app neither has the section.
	plain, err := analyze.Run(fixture("app-ts"), analyze.Options{Lang: core.LangTS})
	if err != nil {
		t.Fatal(err)
	}
	if j, _ := plain.JSON(); strings.Contains(string(j), "whole_app") || strings.Contains(plain.Markdown("x"), "## Whole app") {
		t.Error("whole_app without --whole-app")
	}
}
