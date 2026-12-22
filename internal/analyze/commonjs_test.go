package analyze_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/risks"
)

// The tests of rust-anything's tests/analyze.rs on `require` paths and on a `return` at the top
// level of a file.

func holding(t *testing.T, r *analyze.Report, file string) *analyze.UnitReport {
	t.Helper()
	for i := range r.Units {
		if slices.Contains(r.Units[i].Files, file) {
			return &r.Units[i]
		}
	}
	t.Fatalf("no unit holds %s", file)
	return nil
}

func TestARequireOfAPathJoinedToDirnameIsAnInternalDependency(t *testing.T) {
	r := run(t, scratch(t, map[string]string{
		"package.json": `{"name":"u","version":"1.0.0","bin":{"u":"cli/install.js"}}`,
		"cli/install.js": "#!/usr/bin/env node\nconst fs = require(\"fs\");\nconst path = require(\"path\");\n\nconst args = process.argv.slice(2);\n" +
			"const root = path.join(__dirname, \"..\");\nconst skill = path.join(root, \"skills\", \"u\");\n\nif (args[0] === \"detect\") {\n" +
			"  process.exitCode = require(path.join(skill, \"scripts\", \"detect.js\")).main(args.slice(1));\n  return;\n}\nfs.writeFileSync(path.join(skill, \"out.txt\"), \"x\");\n",
		"skills/u/scripts/detect.js": "exports.main = (args) => args.length;\n",
	}))
	cli, detect := holding(t, r, "cli/install.js"), holding(t, r, "skills/u/scripts/detect.js")
	if cli.Status == analyze.Blocked || !slices.Contains(cli.InternalDeps, detect.ID) {
		t.Errorf("%+v", cli)
	}
	if _, dynamic := riskSamples(cli, risks.DynamicCode); dynamic {
		t.Errorf("dynamic code: %+v", cli.Risks)
	}
}

func TestRequiresFixedAtLoadTimeAreFollowedAndRuntimeOnesStayBlocked(t *testing.T) {
	const path = "const path = require(\"path\");\n"
	followed := map[string]string{
		"resolve/a.js":  path + "exports.g = () => require(path.resolve(__dirname, \"..\", \"lib\", \"target.js\")).f();\n",
		"concat/a.js":   "exports.g = () => require(\"../\" + \"lib/target\").f();\n",
		"template/a.js": "const name = \"target\";\nexports.g = () => require(`../lib/${name}.js`).f();\n",
		"plus/a.js":     "exports.g = () => require(__dirname + \"/../lib/target.js\").f();\n",
	}
	blocked := map[string]string{
		"param/a.js":    path + "exports.g = (name) => require(path.join(__dirname, name)).f();\n",
		"argv/a.js":     path + "exports.g = () => require(path.join(__dirname, process.argv[2])).f();\n",
		"mutable/a.js":  path + "let dir = __dirname;\nexports.set = (d) => { dir = d; };\nexports.g = () => require(path.join(dir, \"x.js\")).f();\n",
		"shadowed/a.js": path + "const lib = path.join(__dirname, \"..\", \"lib\");\nexports.g = (lib) => require(path.join(lib, \"target.js\")).f();\n",
		"evil/a.js":     "exports.g = (s) => eval(s);\n",
		"ctor/a.js":     "exports.g = (s) => new Function(s)();\n",
	}
	files := map[string]string{
		"package.json":    `{"name":"k","version":"1.0.0"}`,
		"lib/target.js":   "exports.f = () => 1;\n",
		"unfollowed/a.js": path + "const base = path.dirname(require.resolve(\"some-pkg/package.json\"));\nexports.g = () => require(path.join(base, \"lib\", \"x.js\")).f();\n",
	}
	for _, set := range []map[string]string{followed, blocked} {
		for name, text := range set {
			files[name] = text
		}
	}
	r := run(t, scratch(t, files))
	target := holding(t, r, "lib/target.js").ID
	for file := range followed {
		u := holding(t, r, file)
		if _, dynamic := riskSamples(u, risks.DynamicCode); dynamic || u.Status == analyze.Blocked || !slices.Contains(u.InternalDeps, target) {
			t.Errorf("%s: %+v", file, u)
		}
	}
	for file := range blocked {
		u := holding(t, r, file)
		if _, dynamic := riskSamples(u, risks.DynamicCode); !dynamic || u.Status != analyze.Blocked {
			t.Errorf("%s: %+v", file, u)
		}
	}
	u := holding(t, r, "unfollowed/a.js")
	notes := strings.Join(u.Notes, "\n")
	if _, dynamic := riskSamples(u, risks.DynamicCode); dynamic || u.Status != analyze.Caution ||
		!strings.Contains(notes, "in a way analyze does not follow (`unfollowed/a.js:3`): check which file it loads by hand.") || strings.Contains(notes, "Leaf:") {
		t.Errorf("%+v", u)
	}
}

const topLevelReturn = "const path = require(\"path\");\nif (process.argv[2] === \"x\") {\n  process.exitCode = 1;\n  return;\n}\nconsole.log(path.sep);\n"

func TestATopLevelReturnIsAParseErrorOnlyInAnESModule(t *testing.T) {
	const commonjs, module = `{"name":"c","bin":"cli.js"}`, `{"name":"c","type":"module","bin":"cli.js"}`
	for _, c := range []struct {
		name, pkg, file, source string
		want                    int
	}{
		{"js", commonjs, "cli.js", topLevelReturn, 0},
		{"cjs in a module package", module, "cli.cjs", topLevelReturn, 0},
		{"js in a module package", module, "cli.js", topLevelReturn, 1},
		{"mjs", commonjs, "cli.mjs", topLevelReturn, 1},
		{"js with an import", commonjs, "cli.js", "import path from \"path\";\n" + topLevelReturn, 1},
		{"js with an export", commonjs, "cli.js", topLevelReturn + "export const x = 1;\n", 1},
		{"ts", commonjs, "cli.ts", topLevelReturn, 1},
		{"in functions only", module, "cli.js", "export const f = () => { return 1 };\nexport class C { m() { return 1 } }\nexport function g() { return () => { return 1 } }\n", 0},
		{"another syntax error stays one", commonjs, "cli.js", topLevelReturn + "function (\n", 1},
	} {
		r := run(t, scratch(t, map[string]string{"package.json": c.pkg, c.file: c.source}))
		if r.Summary.ParseErrors != c.want {
			t.Errorf("%s: %d parse errors, want %d", c.name, r.Summary.ParseErrors, c.want)
		}
	}
}

// Node reads the nearest package.json, also above the folder analyzed, but not past node_modules.
// One that cannot be read or does not parse says nothing about the type.
func TestAPackageJSONAboveTheFolderDecidesTheModuleType(t *testing.T) {
	for pkg, want := range map[string]int{`{"type":"module"}`: 1, `{"type":"commonjs"}`: 0, "\ufeff{}": 0, `{"type":"module",}`: 1, "{\"name\":\"caf\xe9\"}": 1} {
		root := scratch(t, map[string]string{"package.json": pkg, "src/cli.js": topLevelReturn})
		if r := run(t, filepath.Join(root, "src")); r.Summary.ParseErrors != want {
			t.Errorf("%q: %d parse errors, want %d", pkg, r.Summary.ParseErrors, want)
		}
	}
	root := scratch(t, map[string]string{"package.json": `{"type":"module"}`, "node_modules/pkg/src/cli.js": topLevelReturn})
	if r := run(t, filepath.Join(root, "node_modules/pkg/src")); r.Summary.ParseErrors != 0 {
		t.Errorf("past node_modules: %d parse errors", r.Summary.ParseErrors)
	}
}
