package ts

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

const (
	risksRegex   = risks.RegexSyntax
	risksOffsets = risks.StringOffsets
	risksAsync   = risks.Async
)

// tree writes files into a fresh temp folder and returns its path.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func paths(ws *lang.Workspace) []string {
	out := []string{}
	for _, f := range ws.Files {
		out = append(out, f.Path)
	}
	return out
}

// ---- script_of (ts/mod.rs) ----

func TestKeepsOnlyScriptsWithLineNumbers(t *testing.T) {
	sfc := "<template>\n<div/>\n</template>\n<script setup lang=\"ts\">\nimport x from './x'\n</script>\n"
	script := strings.Split(ScriptOf("App.vue", sfc), "\n")
	if script[4] != "import x from './x'" {
		t.Errorf("%q", script)
	}
}

func TestASecondBlockStaysOnItsOwnLines(t *testing.T) {
	sfc := "<script context=\"module\">\nexport const a = 1\n</script>\n<script>\nlet b = 2\n</script>\n"
	script := strings.Split(ScriptOf("App.svelte", sfc), "\n")
	if script[1] != "export const a = 1" || script[4] != "let b = 2" {
		t.Errorf("%q", script)
	}
}

func TestTwoBlocksOnOneLineDoNotGlueTheirBodies(t *testing.T) {
	script := ScriptOf("App.svelte", "<script>a</script><script>b</script>")
	if strings.Contains(script, "ab") || strings.Count(script, "\n") != 0 {
		t.Errorf("%q", script)
	}
}

// ---- deps.rs ----

func TestSplitsPackageNames(t *testing.T) {
	for in, want := range map[string]string{
		"yaml": "yaml", "svelte/compiler": "svelte", "@x18n/core": "@x18n/core",
		"@x18n/builtins/presets": "@x18n/builtins",
	} {
		if got := PackageName(in); got != want {
			t.Errorf("PackageName(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---- discover.rs ----

func TestClassifiesFiles(t *testing.T) {
	type c struct {
		path string
		kind lang.FileKind
		ok   bool
	}
	for _, tc := range []c{
		{"src/a.ts", lang.Source, true}, {"src/a.test.ts", lang.Test, true}, {"test/_utils.ts", lang.Test, true},
		{"src/App.vue", lang.UI, true}, {"src/types.d.ts", 0, false}, {"vite.config.ts", 0, false},
		{"README.md", 0, false},
	} {
		kind, ok := classify(tc.path)
		if ok != tc.ok || (ok && kind != tc.kind) {
			t.Errorf("classify(%q) = %v %v", tc.path, kind, ok)
		}
	}
}

func TestReadsPackageJSONWithUTF8BOM(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json": "\ufeff{\"name\":\"demo\",\"version\":\"1.0.0\"}\n",
		"src/index.ts": "export const f = (a: number) => a + 1;\n",
	})
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].Name != "demo" {
		t.Errorf("%+v", ws.Packages)
	}
}

func TestATemplatePackageJSONDoesNotStopTheWalk(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json":               `{"name":"a"}`,
		"src/index.ts":               "export const f = (a: number) => a + 1\n",
		"templates/app/package.json": "{\n  \"name\": \"<%= name %>\",\n  \"private\": <%= isPrivate %>\n}\n",
	})
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(ws); !reflect.DeepEqual(got, []string{"src/index.ts"}) {
		t.Errorf("%v", got)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].Name != "a" {
		t.Errorf("%+v", ws.Packages)
	}
}

func TestAnUnreadableFolderDoesNotStopTheWalk(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json": `{"name":"b"}`,
		"src/index.ts": "export const f = (a: number) => a + 1\n",
		"secret/x.ts":  "export const g = 1\n",
	})
	secret := filepath.Join(root, "secret")
	if err := os.Chmod(secret, 0); err != nil {
		t.Skip(err)
	}
	defer os.Chmod(secret, 0o755)
	if _, err := os.ReadDir(secret); err == nil {
		t.Skip("running with rights that read an unreadable folder")
	}
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(ws); !reflect.DeepEqual(got, []string{"src/index.ts"}) {
		t.Errorf("%v", got)
	}
}

func TestBuildOutputNamesAreSkippedOnlyBesideAPackageJSON(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json":                `{"name":"cli"}`,
		"src/commands/build/index.ts": "export const b = 1\n",
		"src/commands/serve/index.ts": "export const s = 1\n",
		"src/out/index.ts":            "export const o = 1\n",
		"build/index.js":              "exports.b = 1\n",
		"dist/index.js":               "exports.d = 1\n",
		"packages/x/package.json":     `{"name":"x"}`,
		"packages/x/dist/index.js":    "exports.d = 1\n",
		"packages/x/lib/index.ts":     "export const x = 1\n",
		"src/node_modules/y/index.js": "exports.y = 1\n",
	})
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"packages/x/lib/index.ts", "src/commands/build/index.ts", "src/commands/serve/index.ts", "src/out/index.ts"}
	if got := paths(ws); !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestGitignoreHidesFilesFromTheWalk(t *testing.T) {
	root := tree(t, map[string]string{
		".gitignore":     "generated/\n*.gen.ts\n",
		"src/a.ts":       "export const a = 1\n",
		"src/b.gen.ts":   "export const b = 1\n",
		"generated/c.ts": "export const c = 1\n",
		".hidden/d.ts":   "export const d = 1\n",
	})
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(ws); !reflect.DeepEqual(got, []string{"src/a.ts"}) {
		t.Errorf("%v", got)
	}
}

func TestDetectScores(t *testing.T) {
	p := &Plugin{}
	if got := p.Detect(tree(t, map[string]string{"package.json": "{}"})); got != 500_000 {
		t.Errorf("package.json: %d", got)
	}
	if got := p.Detect(tree(t, map[string]string{"a.ts": "", "b.mjs": "", "node_modules/x/y.js": "", "c.py": ""})); got != 2 {
		t.Errorf("two sources: %d", got)
	}
	if got := p.Detect(tree(t, map[string]string{"c.py": ""})); got != 0 {
		t.Errorf("no sources: %d", got)
	}
}

// ---- tsconfig.rs ----

func TestMatchesLikeTypeScript(t *testing.T) {
	aliases := PathAliases{Entries: []PathEntry{
		{"~/*", []string{"src/*"}},
		{"@lib/*", []string{"packages/lib/src/*", "vendor/lib/*"}},
		{"@lib/special", []string{"src/special.ts"}},
	}}
	for spec, want := range map[string][]string{
		"~/util/strings": {"src/util/strings"},
		"@lib/a":         {"packages/lib/src/a", "vendor/lib/a"},
		"@lib/special":   {"src/special.ts"},
		"lodash":         nil,
	} {
		if got := aliases.Candidates(spec); !reflect.DeepEqual(got, want) {
			t.Errorf("Candidates(%q) = %v, want %v", spec, got, want)
		}
	}
}

func TestTSConfigAliasesAreFollowedThroughExtendsWithCommentsAndTrailingCommas(t *testing.T) {
	p := &Plugin{}
	ws, err := p.Discover(fixture("aliases"))
	if err != nil {
		t.Fatal(err)
	}
	ix := lang.NewIndex(ws)
	for spec, want := range map[string]string{"~/util/strings": "src/util/strings.ts", "@lib/join": "src/lib/join.ts"} {
		r := p.Resolve("src/greet.ts", spec, ix)
		if r.Kind != lang.ToFile || ws.Files[r.File].Path != want {
			t.Errorf("%s -> %+v", spec, r)
		}
	}
}

func TestAnExactTSConfigAliasBeatsAMatchingWildcard(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json":  `{"type":"module"}`,
		"tsconfig.json": `{"compilerOptions":{"paths":{"@demo*":["./src/wild*"],"@demo":["./src/exact.ts"]}}}`,
		"src/wild.ts":   "export const value = 'wild';",
		"src/exact.ts":  "export const value = 'exact';",
		"src/main.ts":   "import { value } from '@demo'; export function selected(): string { return value; }",
	})
	p := &Plugin{}
	ws, _ := p.Discover(root)
	r := p.Resolve("src/main.ts", "@demo", lang.NewIndex(ws))
	if r.Kind != lang.ToFile || ws.Files[r.File].Path != "src/exact.ts" {
		t.Errorf("%+v", r)
	}
}

// ---- analyze.rs: resolve helpers ----

func TestResolvesSiblingFileBeforeDirectoryIndex(t *testing.T) {
	index := map[string]int{"choice.js": 0, "choice/index.ts": 1}
	if i, ok := resolveBase("choice", index); !ok || i != 0 {
		t.Errorf("%d %v", i, ok)
	}
	delete(index, "choice.js")
	if i, ok := resolveBase("choice", index); !ok || i != 1 {
		t.Errorf("%d %v", i, ok)
	}
}

func TestNormalizesPaths(t *testing.T) {
	if got, ok := lang.Normalize("a/./b/../c"); !ok || got != "a/c" {
		t.Errorf("%q %v", got, ok)
	}
	if _, ok := lang.Normalize("../x"); ok {
		t.Error("`../x` leaves the root")
	}
}

func TestAJSImportResolvesToItsTSSource(t *testing.T) {
	index := map[string]int{"src/util.ts": 0, "src/Comp.tsx": 1, "src/m.mts": 2}
	for from, want := range map[string]int{"src/util.js": 0, "src/Comp.jsx": 1, "src/m.mjs": 2} {
		if i, ok := resolveBase(from, index); !ok || i != want {
			t.Errorf("%s -> %d %v", from, i, ok)
		}
	}
}

// ---- the unit loop's counts (tests/analyze.rs) ----

func TestAUnitThatStaysInTheOriginalStillCountsItsExports(t *testing.T) {
	p := &Plugin{}
	if _, err := p.Discover(fixture("mini")); err != nil {
		t.Fatal(err)
	}
	exports, _, err := p.CountExports(fixture("mini"), "packages/a/src/svelte.ts")
	if err != nil || exports < 1 {
		t.Errorf("exports %d, err %v", exports, err)
	}
}

func TestTheExportsOfAComponentAreCountedFromItsScript(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json": `{"name":"ui"}`,
		"src/Card.vue": "<template>\n  <div class=\"card\" :id=\"id\">{{ title }}</div>\n</template>\n\n" +
			"<script lang=\"ts\">\nexport function label(a: number): string {\n  return String(a)\n}\n</script>\n",
	})
	p := &Plugin{}
	if _, err := p.Discover(root); err != nil {
		t.Fatal(err)
	}
	exports, bridgeable, err := p.CountExports(root, "src/Card.vue")
	if err != nil || exports != 1 || bridgeable != 1 {
		t.Errorf("exports %d bridgeable %d err %v", exports, bridgeable, err)
	}
	// `bridge` skips components: Exports reads none.
	ue, err := p.Exports(root, "src/Card.vue")
	if err != nil || len(ue.Exports) != 0 {
		t.Errorf("Exports of a component: %+v %v", ue, err)
	}
}

func TestBridgeableExportsAreCountedAsBridgeJudgesThem(t *testing.T) {
	root := tree(t, map[string]string{
		"package.json":  `{"name":"t","version":"1.0.0","type":"module"}`,
		"src/plug.js":   "export function use(plugin) { return plugin(1); }\n",
		"src/plug.d.ts": "export declare function use(plugin: (x: number) => number): number;\n",
		"src/sum.js":    "export function sum(a, b) { return a + b; }\n",
		"src/sum.d.ts":  "export declare function sum(a: number, b: number): number;\n",
		"src/bus.ts":    "export class Bus {\n  on(h: (x: number) => void): void { h(1); }\n}\n",
		"src/pat.ts":    "type Pat = RegExp;\nexport function test(p: Pat, s: string): boolean { return p.test(s); }\n",
	})
	p := &Plugin{}
	if _, err := p.Discover(root); err != nil {
		t.Fatal(err)
	}
	for unit, want := range map[string][2]int{
		"src/bus.ts": {1, 0}, "src/pat.ts": {1, 0}, "src/plug.js": {1, 0}, "src/sum.js": {1, 1},
	} {
		exports, bridgeable, err := p.CountExports(root, unit)
		if err != nil || [2]int{exports, bridgeable} != want {
			t.Errorf("%s: exports %d bridgeable %d (want %v) %v", unit, exports, bridgeable, want, err)
		}
	}
	// The kept reasons are the ones `bridge` writes.
	ue, _ := p.Exports(root, "src/pat.ts")
	if len(ue.Kept) != 1 || ue.Kept[0].Reason != "takes or returns a RegExp" {
		t.Errorf("pat.ts kept %+v", ue.Kept)
	}
	ue, _ = p.Exports(root, "src/bus.ts")
	if len(ue.Kept) != 1 || ue.Kept[0].Name != "Bus" || !strings.HasPrefix(ue.Kept[0].Reason, "class: `on`: takes or returns a function") {
		t.Errorf("bus.ts kept %+v", ue.Kept)
	}
	ue, _ = p.Exports(root, "src/plug.js")
	if len(ue.Kept) != 1 || ue.Kept[0].Reason != "takes or returns a function" {
		t.Errorf("plug.js kept %+v", ue.Kept)
	}
}

// ---- tests/untyped_js_types.rs ----

func TestJSDocTypesUntypedParameters(t *testing.T) {
	root := tree(t, map[string]string{
		"m.mjs": "/**\n * @param {string} source\n * @param {string} [delimiter]\n * @returns {string[]}\n */\n" +
			"export function parse(source, delimiter = \",\") {\n  return source.split(delimiter);\n}\n",
	})
	ue, err := (&Plugin{}).Exports(root, "m.mjs")
	if err != nil || len(ue.Exports) != 1 {
		t.Fatalf("%+v %v", ue, err)
	}
	e := ue.Exports[0]
	if e.Returns != "string[]" || e.Params[0].TSType != "string" || e.Params[1].TSType != "string" || !e.Params[1].Optional {
		t.Errorf("%+v", e)
	}
}

func TestASiblingDeclarationFileTypesAJSModule(t *testing.T) {
	root := tree(t, map[string]string{
		"m.mjs": "/** @param {number} text */\n" +
			"export function count(text, needle) { return text.split(needle).length - 1; }\n" +
			"export const flag = (x) => !!x;\n",
		"m.d.mts": "export declare function count(text: string, needle?: string | null): number;\n" +
			"export declare function flag(x: boolean): boolean;\n",
	})
	ue, err := (&Plugin{}).Exports(root, "m.mjs")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]string{}
	for _, e := range ue.Exports {
		sig := ""
		for _, p := range e.Params {
			sig += p.Name + ":" + p.TSType + "|" + map[bool]string{true: "opt", false: "req"}[p.Optional] + " "
		}
		by[e.Name] = sig + "-> " + e.Returns
	}
	if by["count"] != "text:string|req needle:string | null|opt -> number" {
		t.Errorf("count: %q", by["count"])
	}
	if by["flag"] != "x:boolean|req -> boolean" {
		t.Errorf("flag: %q", by["flag"])
	}
}

// ---- the mini fixture and its neighbours (tests/analyze.rs, report.rs) ----

func readFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixture(""), filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestMiniUtilHasItsRiskLocations(t *testing.T) {
	facts := ScanFile("packages/a/src/util.ts", readFixture(t, "mini/packages/a/src/util.ts"))
	if got := facts.Risks[risksRegex]; !reflect.DeepEqual(got, []int{1}) {
		t.Errorf("regex at %v", got)
	}
	if len(facts.Risks[risksOffsets]) == 0 {
		t.Error("string offsets expected")
	}
	if facts.Loops != 2 || facts.ParseErrors != 0 {
		t.Errorf("loops %d, parse errors %d", facts.Loops, facts.ParseErrors)
	}
}

func TestMiniBImportsItsWorkspacePackageAndUsesNoNodeAPI(t *testing.T) {
	facts := ScanFile("packages/b/src/index.ts", readFixture(t, "mini/packages/b/src/index.ts"))
	if len(facts.Platforms) != 0 {
		t.Errorf("platforms %v", facts.Platforms)
	}
	p := &Plugin{}
	if p.NeedsHost(facts.Platforms) {
		t.Error("b is portable")
	}
	if k := p.UnitBridge(true); k != "wasm" {
		t.Errorf("portable bridge %q", k)
	}
	if k := p.UnitBridge(false); k != "cshared" {
		t.Errorf("host bridge %q", k)
	}
}

func TestMiniViewComponentIsUIAndFsNeedsNode(t *testing.T) {
	ws, _ := (&Plugin{}).Discover(fixture("mini"))
	for _, f := range ws.Files {
		if f.Path == "packages/a/src/view/App.vue" && f.Kind != lang.UI {
			t.Errorf("App.vue is %v", f.Kind)
		}
	}
	facts := ScanFile("packages/a/src/fs.ts", readFixture(t, "mini/packages/a/src/fs.ts"))
	if !(&Plugin{}).NeedsHost(facts.Platforms) {
		t.Errorf("fs.ts platforms %v", facts.Platforms)
	}
	app := ScanFile("packages/a/src/view/App.vue", readFixture(t, "mini/packages/a/src/view/App.vue"))
	if app.LOC == 0 {
		t.Error("the script of App.vue has lines")
	}
}

func TestBrokenSourceCountsOnlyTheBrokenFile(t *testing.T) {
	broken := ScanFile("src/broken.ts", readFixture(t, "broken-source/src/broken.ts"))
	ok := ScanFile("src/ok.ts", readFixture(t, "broken-source/src/ok.ts"))
	if broken.ParseErrors != 1 || ok.ParseErrors != 0 {
		t.Errorf("broken %d, ok %d", broken.ParseErrors, ok.ParseErrors)
	}
}

func TestClassesAndAsyncFixtures(t *testing.T) {
	p := &Plugin{}
	ue, err := p.Exports(fixture("classes"), "src/stats.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(ue.Classes)+len(ue.Kept) == 0 {
		t.Errorf("classes fixture exports nothing: %+v", ue)
	}
	facts := ScanFile("src/pipeline.ts", readFixture(t, "async/src/pipeline.ts"))
	if len(facts.Risks[risksAsync]) == 0 {
		t.Errorf("async fixture raises no async risk: %v", facts.Risks)
	}
}

func TestMonorepoWorkspaceImportIsFound(t *testing.T) {
	p := &Plugin{}
	ws, _ := p.Discover(fixture("monorepo"))
	r := p.Resolve("packages/b/src/titles.ts", "@m/a", lang.NewIndex(ws))
	if r.Kind != lang.ToWorkspacePackage || r.Name != "@m/a" {
		t.Errorf("%+v", r)
	}
}
