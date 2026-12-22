package bridge

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func bridgeJS(t *testing.T, unit string, files map[string]string, keep ...string) (*Outcome, error) {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return Bridge(Options{Root: root, Unit: unit, Keep: keep, Lang: core.LangTS})
}

func keptLines(m *core.Manifest) []string {
	var out []string
	for _, k := range m.Kept {
		out = append(out, KeptLine(k))
	}
	return out
}

// The refusal of a unit with nothing to port names every export, its line and its reason. It ended
// empty for what the plugin does not read.
func TestTheRefusalNamesEveryExportThatStays(t *testing.T) {
	_, err := bridgeJS(t, "a.js", map[string]string{"a.js": "exports.api = { run: () => 1 }\nexports.cached = memo((s) => s)\nexports.LIMIT = 3\nexports.own = function () { return this.x }\n"})
	if err == nil {
		t.Fatal("bridged")
	}
	for _, want := range []string{
		"(3 kept in the original): every export must stay in the original: ",
		"api (an object that can hold functions) at a.js:1",
		"cached (made by calling `memo` when the module loads, so it may be a function) at a.js:2",
		"own (uses `this`, the object it is called on) at a.js:4",
		". Constants are not ported: `LIMIT`. Read them from the original",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in: %v", want, err)
		}
	}
	// With no export to name, it says so and does not announce a list.
	for source, want := range map[string]string{
		"const x = 1\n":                                 "it exports none",
		"module.exports = { A: 1, B: 'x' }\n":           "Constants are not ported: `A`, `B`",
		"for (const k of ['a']) exports[k] = () => 1\n": "Whether the original exports more is unknown: a.js:1: ",
	} {
		_, err := bridgeJS(t, "a.js", map[string]string{"a.js": source})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "every export must stay") {
			t.Errorf("%s%v", source, err)
		}
	}
	if err := nothingCrosses("m.py", nil, nil); strings.HasSuffix(strings.TrimSpace(err.Error()), ":") {
		t.Errorf("ends empty: %v", err)
	}
}

// Beside ported exports, the others get their entry in the manifest, and the wrapper serves them.
func TestWhatThePluginDoesNotReadIsKeptWithItsReason(t *testing.T) {
	files := map[string]string{"a.ts": "export const one = (n: number): number => n\nexport const api = { one }\nexport const RATE = 2\nexport default one\n"}
	out, err := bridgeJS(t, "a.ts", files, "api: called by a plugin")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"api (called by a plugin) at a.ts:2", "default (the function `one`, exported in a way `bridge` does not port) at a.ts:4"}; !slices.Equal(keptLines(out.Manifest), want) {
		t.Errorf("kept %q", keptLines(out.Manifest))
	}
	if !slices.Contains(out.Notes, "Constants are not ported: `RATE`. Read them from the original.") {
		t.Errorf("notes %q", out.Notes)
	}
	wrapper, err := os.ReadFile(filepath.Join(out.ModuleDir, "index.cjs"))
	if err != nil || !strings.Contains(string(wrapper), `"api", { enumerable: true, get: function () { return original0.api } }`) {
		t.Errorf("index.cjs does not serve api (%v)", err)
	}
	if _, err := bridgeJS(t, "a.ts", files, "RATE"); err == nil || !strings.Contains(err.Error(), "--keep `RATE` is not an export") {
		t.Errorf("--keep of a constant: %v", err)
	}
}

// A unit whose files have several default exports keeps them all, as the port names every export by
// itself; the other names of the unit are ported, and one that is taken is only told.
func TestSeveralDefaultExportsAllStay(t *testing.T) {
	files := map[string]string{
		"lib/a.js": "module.exports = function a(s) { return s }\n",
		"lib/b.js": "module.exports = function b(s) { return s }\nmodule.exports.c = (s) => s\n",
	}
	out, err := bridgeJS(t, "lib/", files)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Manifest.Exports) != 1 || out.Manifest.Exports[0].Name != "c" {
		t.Errorf("exports %+v", out.Manifest.Exports)
	}
	if want := []string{"default (" + multiDefault + ") at lib/a.js:1", "default (" + multiDefault + ") at lib/b.js:1"}; !slices.Equal(keptLines(out.Manifest), want) {
		t.Errorf("kept %q", keptLines(out.Manifest))
	}
	wrapper, err := os.ReadFile(filepath.Join(out.ModuleDir, "index.cjs"))
	if err != nil || strings.Contains(string(wrapper), `exports, "default"`) {
		t.Errorf("index.cjs defines one of two defaults (%v)", err)
	}

	files["lib/b.js"] = "exports.c = (s) => s\nexports.default = wrap(1)\n"
	if out, err = bridgeJS(t, "lib/", files); err != nil {
		t.Fatal(err)
	}
	if len(out.Manifest.Exports) != 2 || len(out.Manifest.Kept) != 0 || len(out.Notes) != 1 ||
		!strings.HasPrefix(out.Notes[0], "Not ported and not listed as kept: `default` (lib/b.js:2, made by calling `wrap`") {
		t.Errorf("%+v kept %+v notes %q", out.Manifest.Exports, out.Manifest.Kept, out.Notes)
	}
}

// A `return` at the top level ends a CommonJS file; it is a syntax error that stops an ES module.
func TestATopLevelReturnStopsOnlyAnESModule(t *testing.T) {
	const source = "exports.f = (s) => s\nif (exports.g) return\n"
	if _, err := bridgeJS(t, "a.js", map[string]string{"package.json": "{}", "a.js": source}); err != nil {
		t.Errorf("CommonJS: %v", err)
	}
	if _, err := bridgeJS(t, "a.js", map[string]string{"package.json": `{"type":"module"}`, "a.js": source}); err == nil || !strings.Contains(err.Error(), "1 parse error") {
		t.Errorf("an ES module: %v", err)
	}
}
