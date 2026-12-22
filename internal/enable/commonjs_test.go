package enable_test

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
)

// cjsUnit bridges a CommonJS file a.js and puts a stand-in in place of the built module, in which
// every export answers "go:<name>".
func cjsUnit(t *testing.T, source string) (root, dir string, m *core.Manifest) {
	t.Helper()
	enabletest.Need(t, "node")
	root, dir, m = penUnit(t, map[string]string{"package.json": "{\"name\":\"t\",\"version\":\"1.0.0\"}\n", "a.js": source}, "a.js")
	penStandInNode(t, dir, m)
	var b strings.Builder
	for _, e := range m.Exports {
		b.WriteString("exports['" + e.Name + "'] = () => 'go:" + e.Name + "'\n")
	}
	penWrite(t, filepath.Join(dir, "index.cjs"), b.String())
	return root, dir, m
}

func cjsRun(t *testing.T, root, code string, env ...string) string {
	t.Helper()
	cmd := exec.Command("node", "-e", code)
	cmd.Dir = root
	cmd.Env = append(cmd.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// A function a CommonJS file declares and exports, under its own name, another one, or as the whole
// module, runs in Go for a caller that requires the file; disable gives the bytes back.
func TestACommonJSExportIsSwitchedByTheNameItHasInTheFile(t *testing.T) {
	const fn = "/** @param {string} s */\nfunction slug(s) { return 'js:' + s }\n"
	for _, c := range []struct{ name, source, call, on string }{
		{"module.exports = f", "'use strict'\n" + fn + "module.exports = slug\n", "require('./a.js')('x')", "go:default"},
		{"exports = module.exports = f", fn + "exports = module.exports = slug", "require('./a.js')('x')", "go:default"},
		{"exports.g = f", fn + "exports.g = slug\n", "require('./a.js').g('x')", "go:g"},
		{"module.exports.g = f", "#!/usr/bin/env node\r\n" + fn + "module.exports.g = slug\r\n", "require('./a.js').g('x')", "go:g"},
		{"module.exports = { g: f }", fn + "module.exports = { g: slug }\n", "require('./a.js').g('x')", "go:g"},
		{"an exported object", fn + "const api = { g: slug }\nmodule.exports = api\n", "require('./a.js').g('x')", "go:g"},
		{"a property of the module's function", fn + "function other(s) { return s }\nother.g = slug\nmodule.exports = other\n", "require('./a.js').g('x')", "go:g"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, dir, m := cjsUnit(t, c.source)
			file, code := filepath.Join(root, "a.js"), "console.log("+c.call+")"
			if got := cjsRun(t, root, code); got != "js:x" {
				t.Fatalf("before: %s", got)
			}
			on, err := enable.Enable(dir, enable.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if len(on.Functions) != len(m.Exports) || len(on.Skipped) != 0 {
				t.Fatalf("on %+v", on)
			}
			if got := cjsRun(t, root, code); got != c.on {
				t.Errorf("on: %s\n%s", got, penRead(t, file))
			}
			if got := cjsRun(t, root, code, "GO_ANYTHING_MODE=old"); got != "js:x" {
				t.Errorf("GO_ANYTHING_MODE=old: %s", got)
			}
			if off := penDisable(t, dir); !slices.Equal(off.Functions, on.Functions) {
				t.Errorf("off %v, on was %v", off.Functions, on.Functions)
			}
			if penRead(t, file) != c.source {
				t.Error("not byte for byte")
			}
		})
	}
}

// An export with no name in the file has nothing for the block to rebind: refused, with the form
// and the way out, and the file untouched.
func TestACommonJSExportWithNoNameInTheFileIsRefused(t *testing.T) {
	const doc = "/** @param {string} s */\n"
	for source, want := range map[string]string{
		doc + "exports.f = (s) => s\n":                               "straight to `exports.f`",
		doc + "module.exports.f = function (s) { return s }\n":       "straight to `exports.f`",
		doc + "module.exports = (s) => s\n":                          "write `module.exports = name`",
		"module.exports = {\n  " + doc + "  f(s) { return s },\n}\n": "straight to `exports.f`",
		doc + "const f = (s) => s\nmodule.exports = { f }\n":         "f: not a plain function declaration in a.js",
	} {
		root, dir, _ := cjsUnit(t, source)
		_, err := enable.Enable(dir, enable.Options{})
		if err == nil || !strings.Contains(err.Error(), "nothing to switch on") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", source, err)
		}
		if got := penRead(t, filepath.Join(root, "a.js")); got != source {
			t.Errorf("the refused file changed:\n%s", got)
		}
	}
}

// Two exports of one function change together: both run the port of the first, and one is not
// switched on alone, nor with the other kept in the original.
func TestTwoExportsOfOneFunctionAreSwitchedTogether(t *testing.T) {
	root, dir, _ := cjsUnit(t, "/** @param {string} s */\nfunction f(s) { return s }\nexports.a = f\nexports.b = f\n")
	_, err := enable.Enable(dir, enable.Options{Only: []string{"a"}})
	if err == nil || !strings.Contains(err.Error(), "`b`, which stays in the original, is the same function in a.js, so both would change; select both") {
		t.Fatalf("%v", err)
	}
	on, err := enable.Enable(dir, enable.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(on.Functions, []string{"a", "b"}) || len(on.Notes) != 1 || !strings.Contains(on.Notes[0], "both names run the port of `a`") {
		t.Fatalf("%+v", on)
	}
	if got := cjsRun(t, root, "const m = require('./a.js'); console.log(m.a('x'), m.b('x'))"); got != "go:a go:a" {
		t.Error(got)
	}
	penDisable(t, dir)

	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Exports = m.Exports[:1]
	m.Kept = []core.Kept{{Name: "b", File: "a.js", Line: 4, Reason: "kept on request"}}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := enable.Enable(dir, enable.Options{}); err == nil || !strings.Contains(err.Error(), "which stays in the original") || strings.Contains(err.Error(), "select both") {
		t.Errorf("%v", err)
	}
}

// `export default f` beside `export function f` always followed the switch: it still does, and the
// switch says so now.
func TestTheDefaultExportOfASwitchedFunctionFollowsIt(t *testing.T) {
	enabletest.Need(t, "node")
	const source = "export function f(s: string): string { return 'js:' + s }\nexport default f\n"
	root, dir, m := penUnit(t, map[string]string{"package.json": "{\"name\":\"t\",\"version\":\"1.0.0\"}\n", "a.mts": source}, "a.mts")
	penStandInNode(t, dir, m, "f")
	on, err := enable.Enable(dir, enable.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(on.Functions, []string{"f"}) || len(on.Notes) != 1 || !strings.Contains(on.Notes[0], "default export") {
		t.Errorf("%+v", on)
	}
	if got := cjsRun(t, root, "import('./a.mts').then(m => console.log(m.default('x'), m.f('x')))"); !strings.HasSuffix(got, "0 0") {
		t.Error(got)
	}
	penDisable(t, dir)
	if penRead(t, filepath.Join(root, "a.mts")) != source {
		t.Error("not byte for byte")
	}
}
