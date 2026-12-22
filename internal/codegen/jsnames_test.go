package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func cjsManifest(exports []core.Export, kept ...core.Kept) *core.Manifest {
	for i := range exports {
		exports[i].File, exports[i].Line, exports[i].Returns = "a.js", 1, "string"
		exports[i].Params = []core.Param{{Name: "s", TSType: "string"}}
	}
	return &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "a.js", Language: core.LangTS, Kind: core.BridgeCShared,
		ModuleName: "a-go", Exports: exports, Classes: []core.Class{}, Kept: kept, Batches: []core.Batch{}}
}

// loadCJS writes index.cjs where the manifest puts it, beside the original, and runs code there with
// the wrapper as `w`. No library is built: only what needs none can run.
func loadCJS(t *testing.T, m *core.Manifest, original, code string) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	data, err := IndexCJS(m)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "go", "a-go")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{filepath.Join(dir, "index.cjs"): string(data), filepath.Join(root, "a.js"): original} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("node", "-e", "const w = require('./go/a-go/index.cjs'); "+code)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// A name JavaScript reserves, or that the wrapper uses itself, is an export's name but not its
// function's: the wrapper would not load.
func TestAnExportMayHaveANameTheWrapperCannotDeclare(t *testing.T) {
	names := []string{"default", "delete", "enc", "path", "process", "plain", "goAnythingDefault"}
	var exports []core.Export
	for _, n := range names {
		exports = append(exports, core.Export{Name: n})
	}
	got := loadCJS(t, cjsManifest(exports), "", "console.log(typeof w, ...Object.keys(w), Object.values(w).every(f => typeof f === 'function'), w.plain.name)")
	if want := "object " + strings.Join(names, " ") + " true plain"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// What stays in the original is read from it: under any name, and as the whole module for the
// function `module.exports = f` made it.
func TestWhatStaysIsReadFromACommonJSOriginal(t *testing.T) {
	kept := func(name string) core.Kept { return core.Kept{Name: name, File: "a.js", Line: 1, Reason: "r"} }
	m := cjsManifest([]core.Export{{Name: "f"}}, kept("default"), kept("a-b"))
	for original, want := range map[string]string{
		"module.exports = (s) => 'whole' + s\nmodule.exports['a-b'] = (s) => 'ab' + s\n": "whole1 ab2",
		"exports.default = (s) => 'named' + s\nexports['a-b'] = (s) => 'ab' + s\n":       "named1 ab2",
	} {
		if got := loadCJS(t, m, original, "console.log(w.default(1), w['a-b'](2))"); got != want {
			t.Errorf("%s got %s, want %s", original, got, want)
		}
	}
}

// The wrapper of `module.exports = f` is a function with the other exports as properties. One that
// stays is loaded when it is first read: the original may be the file that is loading the wrapper.
func TestTheWrapperOfAWholeModuleIsItsFunction(t *testing.T) {
	m := cjsManifest([]core.Export{{Name: "default", WholeModule: true}, {Name: "sync"}}, core.Kept{Name: "size", File: "a.js", Line: 1, Reason: "r"})
	const original = "globalThis.loaded = true\nmodule.exports = () => 1\nmodule.exports.size = () => 7\n"
	got := loadCJS(t, m, original, "console.log(typeof w, typeof w.default, typeof w.sync, w.length, globalThis.loaded, w.size(), globalThis.loaded)")
	if want := "function function function 1 undefined 7 true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A wrapper that needs none of this is written as it always was, so no committed module changes.
func TestAPlainWrapperHasNoneOfTheCommonJSCode(t *testing.T) {
	data, err := IndexCJS(cjsManifest([]core.Export{{Name: "f"}}, core.Kept{Name: "g", File: "a.js", Line: 1, Reason: "r"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"goAnythingF", "const whole", "key === 'default'"} {
		if strings.Contains(string(data), s) {
			t.Errorf("index.cjs has %q", s)
		}
	}
	if !strings.Contains(string(data), "\nexports.f = f\n") || !strings.Contains(string(data), "return original0.g }") {
		t.Error("index.cjs changed its exports")
	}
}
