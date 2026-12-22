package exportgaps

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

// The tests of rust-anything's src/export_gaps.rs that read TypeScript and JavaScript.

func repo(t *testing.T, files map[string]string) string {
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
	return root
}

func ofUnit(t *testing.T, unit, source string, kept ...core.Kept) Account {
	t.Helper()
	return OfModule(repo(t, map[string]string{unit: source}), &core.Manifest{Unit: unit, Language: core.LangTS, Kept: kept})
}

func shown(a Account) string {
	var out []string
	for _, l := range a.LeftOut {
		name := l.Name
		if l.Constant {
			name += "=constant"
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

func TestEveryTypeScriptExportOutsideTheManifestIsNamed(t *testing.T) {
	a := ofUnit(t, "a.ts", `import { memo } from './memo'
const one = (n: number) => n
export const two = memo(one)
export const alias = one
export const api = { one }
export const all = [one]
export const RATE = 2, LIST = [1], TABLE = Object.freeze({ a: 1 })
export enum Mode { A }
export namespace ns { export function f() { return 1 } }
export { memo }
export { one }
export default one
export type T = string
`, core.Kept{Name: "one", File: "a.ts", Line: 2, Reason: "r"})
	got := strings.Fields(shown(a))
	want := []string{"two", "alias", "api", "all", "RATE=constant", "LIST=constant", "TABLE=constant", "Mode=constant", "ns", "memo", "default"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	for name, want := range map[string]struct {
		line int
		has  string
	}{
		"two": {3, "calling `memo`"}, "alias": {4, "the function `one`"}, "api": {5, "an object that can hold functions"}, "all": {6, "a list that can hold functions"},
		"ns": {9, "a namespace"}, "memo": {10, "`memo` of `./memo`, exported again: bridge that file"}, "default": {12, "`one`"},
	} {
		i := slices.IndexFunc(a.LeftOut, func(l LeftOut) bool { return l.Name == name })
		if i < 0 || a.LeftOut[i].Line != want.line || !strings.Contains(a.LeftOut[i].Reason, want.has) {
			t.Errorf("%s: %+v", name, a.LeftOut)
		}
	}
}

func TestWhatAnExportIsGivesItsReason(t *testing.T) {
	for source, want := range map[string]string{
		"exports.f = wrap(1)\n":                                       "made by calling `wrap` when the module loads, so it may be a function",
		"exports.f = lib.wrap(1)\n":                                   "made by calling `wrap` when the module loads, so it may be a function",
		"exports.f = make()()\n":                                      "made by a call when the module loads, so it may be a function",
		"exports.f = new Thing()\n":                                   "an object made by `new Thing`",
		"exports.f = new lib.Thing()\n":                               "an object made by `new`",
		"exports.f = a || b\n":                                        "set when the module loads",
		"exports.f = lib.f\n":                                         "set when the module loads",
		"exports.f = require('./b')\n":                                "whatever `./b` exports: bridge that file",
		"import * as b from './b'\nexport { b as f }\n":               "everything `./b` exports, as one object",
		"import f from './b'\nexport { f }\n":                         "`default` of `./b`, exported again: bridge that file",
		"export const [f] = make()\n":                                 "set when the module loads",
		"export const f = [() => 1]\n":                                "a list that can hold functions",
		"export const f = { ...other }\n":                             "an object that can hold functions",
		"export const f = Object.freeze({ g() { return 1 } })\n":      "an object that can hold functions",
		"export const f = { a: [1, 'b', null], c: -1, d: `x` }\n":     "a value, not a function",
		"export const f = new Map([[1, 2]])\n":                        "a value, not a function",
		"export const f = Symbol('f')\n":                              "a value, not a function",
		"const g = 1 + 2\nexport { g as f }\n":                        "a value, not a function",
		"export const f = class { m() { return 1 } }\n":               "a class",
		"let f\nf = 1\nexport { f }\n":                                "set when the module loads",
		"const x = { a: 1 }\nconst y = x as const\nexport { y as f }": "a value, not a function",
	} {
		file := "a.js"
		if strings.Contains(source, " as const") || strings.Contains(source, "import ") {
			file = "a.ts"
		}
		a := ofUnit(t, file, source)
		if len(a.LeftOut) != 1 || a.LeftOut[0].Name != "f" || a.LeftOut[0].Reason != want {
			t.Errorf("%s%+v\nwant %s", source, a, want)
		}
	}
	for source, want := range map[string]string{
		"export default class C {}\n":              "a class exported as the default",
		"export default function g() {}\n":         "a function",
		"export default () => 1\n":                 "a function",
		"function g() {}\nmodule.exports = [g]\n":  "a list that can hold functions",
		"class C {}\nmodule.exports = C\n":         "the class `C`, exported in a way `bridge` does not port",
		"const api = make()\nexport default api\n": "made by calling `make` when the module loads, so it may be a function",
	} {
		a := ofUnit(t, "a.js", source)
		if len(a.LeftOut) != 1 || a.LeftOut[0].Name != "default" || a.LeftOut[0].Reason != want {
			t.Errorf("%s%+v\nwant %s", source, a, want)
		}
	}
}

// A list of lists that are each named 24 times is read once per name, not 24^7 times.
func TestListsOfListsAreReadOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString("const a0 = 1\n")
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		b.WriteString("const a" + n + " = [" + strings.TrimSuffix(strings.Repeat("a"+string(n[0]-1)+", ", 24), ", ") + "]\n")
	}
	b.WriteString("export { a7 }\n")
	if a := ofUnit(t, "a.ts", b.String()); shown(a) != "a7=constant" {
		t.Errorf("%+v", a)
	}
}

func TestADotInAKeyAndANewNameForAPortedFunctionAreReported(t *testing.T) {
	if a := ofUnit(t, "a.js", "const f = make()\nexports['api.v2'] = wrap(f)\n"); shown(a) != "api.v2" {
		t.Errorf("%+v", a)
	}
	root := repo(t, map[string]string{
		"a.ts": "export function f() { return 1 }\n", "index.ts": "export { f } from './a'\nexport { f as alias } from './a'\n",
	})
	a := Of(root, core.LangTS, []Export{{"a.ts", "f"}}, []string{"a.ts", "index.ts"})
	if shown(a) != "alias" || !strings.Contains(a.LeftOut[0].Reason, "another name for `f`") || a.LeftOut[0].Line != 2 {
		t.Errorf("%+v", a)
	}
}

// What cannot be listed is said to be unknown, never left out in silence: an export in a loop, a
// star of a file outside the unit, a file that is gone.
func TestAPlaceNoReaderCanListIsUnknownAndNotEmpty(t *testing.T) {
	a := ofUnit(t, "a.js", "for (const k of ['a']) exports[k] = () => 1\n")
	if len(a.LeftOut) != 0 || len(a.Unlisted) == 0 || !strings.HasPrefix(a.Unlisted[0], "a.js:1: ") {
		t.Errorf("%+v", a)
	}
	root := repo(t, map[string]string{"a.ts": "\nexport * from './b'\n", "b.ts": "export function f() {}\n"})
	f := []Export{{"b.ts", "f"}}
	if a := Of(root, core.LangTS, f, []string{"a.ts", "b.ts"}); len(a.LeftOut)+len(a.Unlisted) != 0 {
		t.Errorf("%+v", a)
	}
	a = Of(root, core.LangTS, f, []string{"a.ts", "gone.ts"})
	if len(a.Unlisted) != 1 || !strings.HasPrefix(a.Unlisted[0], "a.ts:2: every export of `./b` is exported again") || !slices.Equal(a.Unread, []string{"gone.ts"}) ||
		!strings.HasSuffix(a.Notes()[0], "; gone.ts: the file could not be read.") {
		t.Errorf("%+v", a)
	}
}

// An export a later assignment took away is none, and neither is the name of an exported object.
func TestAReplacedExportIsNotReported(t *testing.T) {
	if a := ofUnit(t, "a.js", "exports.old = make()\nmodule.exports = { now: make() }\n"); shown(a) != "now" {
		t.Errorf("%+v", a)
	}
	if a := ofUnit(t, "a.js", "const api = { now: make() }\nmodule.exports = api\n"); shown(a) != "now" {
		t.Errorf("%+v", a)
	}
}

// A port bridged before its exports were all read passes gate as it did, with a note that names
// what it leaves out. A module that accounts for everything, or for all but constants, has none.
func TestGateSaysWhatAnOlderModuleLeavesOut(t *testing.T) {
	root := repo(t, map[string]string{"a.js": "exports.f = f\nfunction f(s) { return s }\nexports.g = (s) => s\nexports.N = 1\n"})
	m := &core.Manifest{Unit: "a.js", Language: core.LangTS, Exports: []core.Export{{Name: "f", File: "a.js", Line: 2}}}
	notes := GateNote(root, m)
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "exports: 1 ported, 0 kept in the original, 1 not accounted for: `g` (a.js:3, a function). The port does not have it") {
		t.Errorf("%v", notes)
	}
	m.Kept = []core.Kept{{Name: "g", File: "a.js", Line: 3, Reason: "r"}}
	if notes := GateNote(root, m); notes != nil {
		t.Errorf("%v", notes)
	}
	if err := os.Remove(filepath.Join(root, "a.js")); err != nil {
		t.Fatal(err)
	}
	if m.Kept = nil; GateNote(root, m) != nil {
		t.Errorf("the original is gone: %v", GateNote(root, m))
	}
	m.Language = core.LangPython
	if notes := GateNote(root, m); notes != nil {
		t.Errorf("%v", notes)
	}
}

// A file `enable` switched on is read as its author wrote it.
func TestTheSwitchBlockIsNoExport(t *testing.T) {
	const source = "exports.f = make()\n"
	on := "// " + block.Start + " a-go is on.\nexports.sneaky = make()\n// " + block.End + " a-go\n"
	if a := ofUnit(t, "a.js", source+on); shown(a) != "f" {
		t.Errorf("%+v", a)
	}
}
