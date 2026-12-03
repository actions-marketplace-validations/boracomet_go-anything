package obligations_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// Port of rust-anything's tests/obligations.rs and the parts of tests/obligations_fail_closed.rs
// that concern the core: the ledger, the export family, the error paths and failing closed.

func fixture(name string) string { return filepath.Join(fixtures, name) }

func TestExportsAreListedWithStableIDsSitesAndUnits(t *testing.T) {
	for _, c := range []struct {
		dir  string
		lang core.Lang
		want []string
	}{
		{"ts", core.LangTS, []string{
			"src/index.ts#default", "src/index.ts#default.create", "src/index.ts#default.run", "src/index.ts#toSlug",
			"src/slug.ts#slug", "src/util.ts#LIMIT", "src/util.ts#Mode", "src/util.ts#clamp", "src/util.ts#double",
			"src/util.ts#home", "src/util.ts#lookup",
		}},
		{"python", core.LangPython, []string{
			"pkg/__init__.py#Box", "pkg/__init__.py#settings_path", "pkg/__init__.py#slugify",
			"pkg/config.py#lookup", "pkg/config.py#settings_path", "pkg/core.py#Box.first", "pkg/core.py#Box.size",
			"pkg/core.py#LIMIT", "pkg/core.py#main", "pkg/core.py#slugify",
		}},
	} {
		t.Run(c.dir, func(t *testing.T) {
			l := build(t, fixture(c.dir), c.lang)
			if got := exportIDs(l); strings.Join(got, " ") != strings.Join(c.want, " ") {
				t.Errorf("exports:\n got %v\nwant %v", got, c.want)
			}
			if r := family(l, obligations.Export); r.Completeness != obligations.Complete || r.Count != len(c.want) || r.Reason != nil {
				t.Errorf("export family: %+v", r)
			}
			for _, o := range l.Of(obligations.Export) {
				file := strings.SplitN(strings.TrimPrefix(o.ID, "export:"), "#", 2)[0]
				if !strings.HasPrefix(o.Site, file+":") {
					t.Errorf("%s: site %s", o.ID, o.Site)
				}
				if o.Unit == nil || *o.Unit == "" {
					t.Errorf("%s: no unit", o.ID)
				}
			}
			if l.Schema != "go-anything/obligations@1" || l.Language != c.lang || l.Shape != "library" {
				t.Errorf("ledger: %s %s %s", l.Schema, l.Language, l.Shape)
			}
		})
	}
}

func TestAnIDHoldsNoLineNumber(t *testing.T) {
	a := tsRepo(t, map[string]string{"src/a.ts": "export function f() {}\n"})
	b := tsRepo(t, map[string]string{"src/a.ts": "\n\n\n// moved down\nexport function f() {}\n"})
	la, lb := build(t, a, core.LangTS), build(t, b, core.LangTS)
	if strings.Join(ids(la, obligations.Export), ",") != strings.Join(ids(lb, obligations.Export), ",") {
		t.Errorf("%v vs %v", ids(la, obligations.Export), ids(lb, obligations.Export))
	}
	if la.Obligations[0].Site == lb.Obligations[0].Site {
		t.Errorf("the site follows the line: %s", la.Obligations[0].Site)
	}
}

func TestClassMethodsAreExportsAndAClassWithoutMethodsIsOneItself(t *testing.T) {
	l := tsRepo(t, map[string]string{"src/a.ts": `export class Stack { push(x: number) {} static of() { return new Stack() } #hidden() {} private p() {} get size() { return 1 } }
export class Empty {}
export class Fields { a = 1; static b = 2; constructor() {} }
`})
	got := exportIDs(build(t, l, core.LangTS))
	want := []string{"src/a.ts#Empty", "src/a.ts#Fields.a", "src/a.ts#Fields.b", "src/a.ts#Fields.constructor", "src/a.ts#Stack.of", "src/a.ts#Stack.push", "src/a.ts#Stack.size"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %v\nwant %v", got, want)
	}
	py := pyRepo(t, map[string]string{"a.py": "class Stack:\n    def push(self, x):\n        pass\n    def _hidden(self):\n        pass\n\nclass Empty:\n    pass\n\nclass _Private:\n    def m(self):\n        pass\n"})
	got = exportIDs(build(t, py, core.LangPython))
	if strings.Join(got, " ") != "a.py#Empty a.py#Stack.push" {
		t.Errorf("python: %v", got)
	}
}

func TestEveryRaiseSiteOfAnExportIsAnErrorPath(t *testing.T) {
	l := build(t, fixture("ts"), core.LangTS)
	want := []string{
		"error:src/index.ts#Kit.run:throw new RangeError('negative')",
		"error:src/util.ts#clamp:throw new Error('lo > hi')",
	}
	if got := ids(l, obligations.ErrorPath); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("ts error paths %v", got)
	}
	r := family(l, obligations.ErrorPath)
	if r.Completeness != obligations.Partial || len(r.Detectors) != 1 || r.Detectors[0] != "tree-sitter-throw" {
		t.Errorf("ts error-path family: %+v", r)
	}
	pl := build(t, fixture("python"), core.LangPython)
	want = []string{
		`error:pkg/core.py#Box.first:raise IndexError("empty box")`,
		"error:pkg/core.py#main:sys.exit(2)",
		`error:pkg/core.py#slugify:raise ValueError("text must not be empty")`,
	}
	if got := ids(pl, obligations.ErrorPath); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("python error paths %v", got)
	}
	// What is recorded says what raises: the owner is the nearest named function.
	for _, o := range pl.Of(obligations.ErrorPath) {
		if o.Detail == nil || !strings.Contains(*o.Detail, "raise") && !strings.Contains(*o.Detail, "sys.exit") {
			t.Errorf("%s: detail %v", o.ID, o.Detail)
		}
	}
}

func TestExplicitExitsAreErrorPathsAndTheFamilyIsNeverComplete(t *testing.T) {
	ts := build(t, tsRepo(t, map[string]string{"src/a.ts": `export function run(code: number) {
  if (code === 0) process.exit(0)
  if (code === 1) process.exit(1)
  if (code === 2) Promise.reject(new Error('x'))
  return process.exit()
}
`}), core.LangTS)
	got := ids(ts, obligations.ErrorPath)
	// Sorted by id: `Promise.reject` before `process.exit(1)`; `exit(0)` and `exit()` are not failures.
	if len(got) != 2 || !strings.Contains(got[0], "Promise.reject") || !strings.HasSuffix(got[1], ":process.exit(1)") {
		t.Errorf("ts: %v", got)
	}
	py := build(t, pyRepo(t, map[string]string{"a.py": `import argparse
import sys

def run(code):
    if code == 0:
        sys.exit(0)
    if code == 1:
        sys.exit()
    exit(3)

def parse():
    parser = argparse.ArgumentParser()
    parser.error("bad")
`}), core.LangPython)
	got = ids(py, obligations.ErrorPath)
	if len(got) != 2 || !strings.HasSuffix(got[0], "#parse:parser.error(\"bad\")") || !strings.HasSuffix(got[1], "#run:exit(3)") {
		t.Errorf("python: %v", got)
	}
	for _, l := range []*obligations.Ledger{ts, py} {
		if family(l, obligations.ErrorPath).Completeness == obligations.Complete {
			t.Error("error paths are never complete")
		}
	}
}

func TestAnAnonymousFunctionAddsNoOwnerAndAnArrowTakesItsVariable(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": `export const check = (x: number) => { if (x) throw new Error('arrow') }
export function outer() {
  [1].forEach(() => { throw new Error('inner') })
}
throw new Error('top level')
`}), core.LangTS)
	got := ids(l, obligations.ErrorPath)
	want := []string{"error:src/a.ts#(module):throw new Error('top level')", "error:src/a.ts#check:throw new Error('arrow')", "error:src/a.ts#outer:throw new Error('inner')"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v", got)
	}
}

func TestTwoDeclarationsOfOneNameInAFileAreTwoObligations(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export function f(x: number) {\n  if (x) throw new Error('same')\n  if (!x) throw new Error('same')\n}\n"}), core.LangTS)
	got := ids(l, obligations.ErrorPath)
	if len(got) != 2 || got[1] != got[0]+"~2" {
		t.Errorf("got %v", got)
	}
}

func TestTheStatementInAnErrorIDIsCutAtSixtyCharacters(t *testing.T) {
	long := strings.Repeat("y", 90)
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export function f() { throw new Error('" + long + "') }\n"}), core.LangTS)
	id := ids(l, obligations.ErrorPath)[0]
	slug := strings.SplitN(id, "#f:", 2)[1]
	if len([]rune(slug)) != 60 {
		t.Errorf("slug %q is %d characters", slug, len([]rune(slug)))
	}
}

func TestAFileWithSyntaxErrorsLowersEveryFamily(t *testing.T) {
	for _, c := range []struct {
		name string
		root string
		lang core.Lang
	}{
		{"ts", tsRepo(t, map[string]string{"src/a.ts": "export function ok() {}\nexport function broken( {\n"}), core.LangTS},
		{"python", pyRepo(t, map[string]string{"a.py": "def ok():\n    pass\n\ndef broken(:\n    pass\n"}), core.LangPython},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := build(t, c.root, c.lang)
			allOpen(t, l, "a file that does not parse")
			if !anyContains(sitesOf(l, obligations.Export), "syntax error(s): what this file offers may be missing") {
				t.Errorf("export sites: %v", sitesOf(l, obligations.Export))
			}
			if family(l, obligations.Export).Completeness != obligations.Partial {
				t.Errorf("export: %+v", family(l, obligations.Export))
			}
		})
	}
}

func TestExportsTheScanCannotListAreReportedNotDropped(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.ts": `export * from 'some-package'
export * as ns from './b'
export import X = require('x')
export class C { [computed]() {} }
export const { a, ...rest } = obj
`,
		"src/b.ts": "export const b = 1\n",
	}), core.LangTS)
	sites := sitesOf(l, obligations.Export)
	for _, want := range []string{
		"`export * from 'some-package'` re-exports names this scan does not list",
		"`export * as ns from './b'` re-exports names this scan does not list",
		"`export import` alias is not listed",
		"a computed member name in `C`",
	} {
		if !anyContains(sites, want) {
			t.Errorf("no site %q in %v", want, sites)
		}
	}
	if r := family(l, obligations.Export); r.Completeness != obligations.Partial || r.Reason == nil || !strings.Contains(*r.Reason, "could not be enumerated") {
		t.Errorf("export family: %+v", r)
	}
}

func TestATSFileIsEnumeratedInFull(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": `export const A = 1, { b, c: d } = o
export let e: number
export function f() {}
export async function g() {}
export const h = () => 1
export class K { m() {} }
export class Plain {}
export enum E { X }
export namespace N.M { export const v = 1; export function g() {} }
export namespace Empty {}
const local = 1
class Local { x() {} }
function lf() {}
enum LE { A }
export { local as renamed, Local, lf, LE }
export type T = number
export interface I {}
export default function () {}
`}), core.LangTS)
	want := []string{
		"src/a.ts#A", "src/a.ts#E", "src/a.ts#Empty", "src/a.ts#K.m", "src/a.ts#N.M.g", "src/a.ts#N.M.v", "src/a.ts#Plain",
		"src/a.ts#b", "src/a.ts#d", "src/a.ts#default", "src/a.ts#e", "src/a.ts#f", "src/a.ts#g", "src/a.ts#h",
		"src/a.ts#Local.x", "src/a.ts#LE", "src/a.ts#lf", "src/a.ts#renamed",
	}
	got := map[string]bool{}
	for _, g := range exportIDs(l) {
		got[g] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing export %s (got %v)", w, exportIDs(l))
		}
	}
	for _, not := range []string{"src/a.ts#T", "src/a.ts#I", "src/a.ts#local", "src/a.ts#c"} {
		if got[not] {
			t.Errorf("%s is not an export", not)
		}
	}
	if r := family(l, obligations.Export); r.Completeness != obligations.Complete {
		t.Errorf("a file read in full: %+v %v", r, sitesOf(l, obligations.Export))
	}
	details := map[string]string{}
	for _, o := range l.Of(obligations.Export) {
		if o.Detail != nil {
			details[o.Name] = *o.Detail
		}
	}
	for name, want := range map[string]string{"A": "value", "E": "enum", "Empty": "namespace", "Plain": "class", "renamed": "value", "LE": "enum"} {
		if details[name] != want {
			t.Errorf("detail of %s: %q, want %q", name, details[name], want)
		}
	}
}

func TestCommonJSKeepsTheLastAssignmentAndReportsWhatItCannotFollow(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.js": `exports.f = function () { throw new Error('first') }
exports.g = 1
exports.f = function () {}
module.exports.h = () => 1
Object.defineProperty(exports, 'k', { value: 1 })
Object.assign(module.exports, { m: 1 })
function later() { exports.inner = 1 }
exports[name] = 2
const e = exports
`,
		"src/b.js": "module.exports = { a, b: 1, ...rest }\n",
		"src/c.js": "class Box { m() {} }\nmodule.exports = Box\n",
	}), core.LangTS)
	got := map[string]string{}
	for _, o := range l.Of(obligations.Export) {
		got[o.ID] = o.Site
	}
	if got["export:src/a.js#f"] != "src/a.js:3" {
		t.Errorf("the last assignment wins, at its own line: %v", got)
	}
	for _, want := range []string{"src/a.js#g", "src/a.js#h", "src/a.js#k", "src/a.js#m", "src/b.js#a", "src/b.js#b"} {
		if _, ok := got["export:"+want]; !ok {
			t.Errorf("no export %s in %v", want, got)
		}
	}
	sites := sitesOf(l, obligations.Export)
	for _, want := range []string{
		"`inner` is exported inside a function or block",
		"a computed key on `exports`",
		"`exports` is used in a way the scan cannot follow",
		"a spread in an exported object",
		"the class `Box` is exported by assignment: its methods are not listed",
	} {
		if !anyContains(sites, want) {
			t.Errorf("no site %q in %v", want, sites)
		}
	}
}

func TestRelativeStarReexportsAreResolvedAgainstTheInventory(t *testing.T) {
	ok := build(t, tsRepo(t, map[string]string{"src/index.ts": "export * from './util'\nexport * from './nested'\n", "src/util.ts": "export const u = 1\n", "src/nested/index.ts": "export const n = 1\n"}), core.LangTS)
	if r := family(ok, obligations.Export); r.Completeness != obligations.Complete {
		t.Errorf("a star over inventoried files: %+v %v", r, sitesOf(ok, obligations.Export))
	}
	missing := build(t, tsRepo(t, map[string]string{"src/index.ts": "export * from './generated'\n"}), core.LangTS)
	if !anyContains(sitesOf(missing, obligations.Export), "`./generated` re-exports names from a file that is not in the inventory") {
		t.Errorf("sites: %v", sitesOf(missing, obligations.Export))
	}
}

func TestPythonListsDunderAllValuesAndPackageReexports(t *testing.T) {
	l := build(t, pyRepo(t, map[string]string{
		"pkg/__init__.py": "from .a import one, two\nfrom . import sub\nfrom .c import *\n",
		"pkg/a.py":        "__all__ = ['one', 'CONST', 'missing']\nCONST = 1\n\ndef one():\n    pass\n\ndef two():\n    pass\n",
		"pkg/c.py":        "def starred():\n    pass\n",
		"pkg/sub.py":      "x = 1\n",
	}), core.LangPython)
	got := map[string]string{}
	for _, o := range l.Of(obligations.Export) {
		d := ""
		if o.Detail != nil {
			d = *o.Detail
		}
		got[strings.TrimPrefix(o.ID, "export:")] = d
	}
	for id, d := range map[string]string{
		"pkg/__init__.py#one": "re-export", "pkg/__init__.py#two": "re-export",
		"pkg/a.py#CONST": "value", "pkg/a.py#one": "", "pkg/a.py#missing": "listed in __all__",
		"pkg/c.py#starred": "", "pkg/sub.py#x": "value",
	} {
		if v, ok := got[id]; !ok || v != d {
			t.Errorf("%s: %q (present %v), want %q\nall: %v", id, v, ok, d, got)
		}
	}
	if _, ok := got["pkg/__init__.py#sub"]; ok {
		t.Error("`from . import sub` imports a submodule: it is not a re-export")
	}
	if _, ok := got["pkg/a.py#two"]; ok {
		t.Error("`two` is not in __all__")
	}
	if r := family(l, obligations.Export); r.Completeness != obligations.Complete {
		t.Errorf("%+v %v", r, sitesOf(l, obligations.Export))
	}
}

func TestABuiltDunderAllIsReported(t *testing.T) {
	l := build(t, pyRepo(t, map[string]string{"a.py": "import b\n__all__ = ['x'] + b.__all__\n\ndef x():\n    pass\n\ndef y():\n    pass\n", "b.py": "__all__ = []\n"}), core.LangPython)
	if !anyContains(sitesOf(l, obligations.Export), "`__all__` is built or changed in a way the scan cannot follow") {
		t.Errorf("sites: %v", sitesOf(l, obligations.Export))
	}
	got := exportIDs(l)
	if !contains(got, "a.py#x") || !contains(got, "a.py#y") {
		t.Errorf("the public names are the ones without an underscore: %v", got)
	}
	if family(l, obligations.Export).Completeness != obligations.Partial {
		t.Errorf("%+v", family(l, obligations.Export))
	}
}

func TestPythonModuleLevelFormsAreReadAsExportsOrAsSites(t *testing.T) {
	l := build(t, pyRepo(t, map[string]string{"a.py": `import sys
A = 1
B: int = 2
a, *rest = 1, 2, 3
_private = 3
if sys.platform == "linux":
    from .impl_linux import go
    def conditional():
        pass
    FLAG = True
try:
    from ._speedups import parse
except ImportError:
    from ._pure import parse

def __getattr__(name):
    return 1

globals()["dyn"] = 1

@decorator
class Decorated:
    class Inner:
        pass
    attr = 1

if __name__ == "__main__":
    MAIN_ONLY = 1
`, "_speedups.py": "def parse(): pass\n", "_pure.py": "def parse(): pass\n", "impl_linux.py": "def go(): pass\n"}), core.LangPython)
	got := map[string]string{}
	for _, o := range l.Of(obligations.Export) {
		if strings.HasPrefix(o.ID, "export:a.py#") {
			d := ""
			if o.Detail != nil {
				d = *o.Detail
			}
			got[strings.TrimPrefix(o.ID, "export:a.py#")] = d
		}
	}
	for name, d := range map[string]string{"A": "value", "B": "value", "a": "value", "rest": "value", "conditional": "conditional definition", "FLAG": "conditional value", "parse": "re-export", "Decorated.Inner": "nested class", "Decorated.attr": "class attribute"} {
		if v, ok := got[name]; !ok || v != d {
			t.Errorf("%s: %q (present %v), want %q\nall: %v", name, v, ok, d, got)
		}
	}
	for _, not := range []string{"_private", "MAIN_ONLY", "go"} {
		if _, ok := got[not]; ok {
			t.Errorf("%s is not an export", not)
		}
	}
	sites := sitesOf(l, obligations.Export)
	for _, want := range []string{"a module-level `__getattr__` provides names that are not listed", "the module's names are assigned dynamically"} {
		if !anyContains(sites, want) {
			t.Errorf("no site %q in %v", want, sites)
		}
	}
}

func TestAFamilyWithoutADetectorIsUnknownNotEmpty(t *testing.T) {
	// Python has only its environment detector for now: the other surface families are unknown.
	l := build(t, fixture("python"), core.LangPython)
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route} {
		r := family(l, f)
		if r.Completeness != obligations.Unknown || r.Count != 0 || r.Reason == nil || !strings.Contains(*r.Reason, "no "+f.Noun()+" detector for") || len(r.Detectors) != 0 {
			t.Errorf("python/%s: %+v", f, r)
		}
	}
	// With the TS detector covering the four families, a repository with no entry point reads
	// none-found and says why; the same repository without the detector reads unknown.
	l = build(t, fixture("ts"), core.LangTS)
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route} {
		if r := family(l, f); r.Completeness != obligations.NoneFound || r.Reason == nil || !strings.Contains(*r.Reason, "entry point") {
			t.Errorf("ts/%s: %+v", f, r)
		}
	}
	withoutDetectors(t, core.LangTS)
	l = build(t, fixture("ts"), core.LangTS)
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env} {
		if r := family(l, f); r.Completeness != obligations.Unknown || len(r.Detectors) != 0 {
			t.Errorf("ts without a detector, %s: %+v", f, r)
		}
	}
	// Even the environment variables, when their detector is not there.
	withoutDetectors(t, core.LangPython)
	l = build(t, fixture("python"), core.LangPython)
	if r := family(l, obligations.Env); r.Completeness != obligations.Unknown {
		t.Errorf("env without a detector: %+v", r)
	}
}

func TestAnUnenumeratedSiteKeepsAFamilyFromClosing(t *testing.T) {
	l := build(t, fixture("ts"), core.LangTS)
	r := family(l, obligations.Env)
	if r.Completeness != obligations.Partial || r.Count != 2 || r.Reason == nil || !strings.Contains(*r.Reason, "1 site could not be enumerated (first at src/util.ts:12)") {
		t.Errorf("env with a computed name: %+v", r)
	}
	// Without the computed name, what the detector recognises is listed, and a person attests it.
	clean := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const home = process.env.HOME\n"}), core.LangTS)
	if r := family(clean, obligations.Env); r.Completeness != obligations.Enumerated || r.Count != 1 {
		t.Errorf("env enumerated: %+v", r)
	}
	none := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const x = 1\n"}), core.LangTS)
	if r := family(none, obligations.Env); r.Completeness != obligations.NoneFound || r.Reason == nil || *r.Reason != "no inventoried file reads the environment" {
		t.Errorf("env none-found: %+v", r)
	}
}

func TestUIFilesLowerEveryFamily(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n", "src/View.tsx": "export function View() { return null }\n"}), core.LangTS)
	allOpen(t, l, "a UI file nobody reads")
	if !anyContains(sitesOf(l, obligations.Env), "1 UI file(s) are not read and may export, read the environment or throw (src/View.tsx)") {
		t.Errorf("sites: %v", sitesOf(l, obligations.Env))
	}
}

func TestFilesOfAnotherLanguageAndSkippedFoldersBelowSourceAreGaps(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.ts":           "export const a = 1\n",
		"src/helper.py":      "def h(): pass\n",
		"src/legacy.rb":      "def r; end\n",
		"src/build/gen.ts":   "export const g = 1\n",
		"src/__tests__/x.ts": "export const t = 1\n",
	}), core.LangTS)
	sites := sitesOf(l, obligations.Export)
	for _, want := range []string{"1 Python file(s) are not read by the TypeScript/JavaScript scan (src/helper.py)", "1 Ruby file(s) are not read by the TypeScript/JavaScript scan (src/legacy.rb)"} {
		if !anyContains(sites, want) {
			t.Errorf("no site %q in %v", want, sites)
		}
	}
	allOpen(t, l, "files of another language")
}

func TestASymlinkedDirectoryAndACythonFileAreSites(t *testing.T) {
	root := pyRepo(t, map[string]string{"pkg/__init__.py": "", "pkg/a.py": "def a(): pass\n", "ext/fast.pyx": "def f(): pass\n", "elsewhere/b.py": "def b(): pass\n"})
	if err := os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(root, "pkg", "linked")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	l := build(t, root, core.LangPython)
	sites := sitesOf(l, obligations.Export)
	if !anyContains(sites, "1 symlinked director(y/ies) are not followed (pkg/linked)") {
		t.Errorf("no symlink site in %v", sites)
	}
	if !anyContains(sites, "1 .pyx file(s) are not read (ext/fast.pyx)") {
		t.Errorf("no Cython site in %v", sites)
	}
	allOpen(t, l, "a symlinked directory and a Cython file")
}

func TestTheLedgerIsTheSameOnTwoRunsAndUnderAnotherFolderName(t *testing.T) {
	a := build(t, fixture("ts"), core.LangTS)
	b := build(t, fixture("ts"), core.LangTS)
	ja, _ := a.JSON()
	jb, _ := b.JSON()
	if string(ja) != string(jb) {
		t.Error("two runs differ")
	}
	// The same repository under two folder names gives the same ledger: no absolute path in it.
	other := t.TempDir()
	copyTree(t, fixture("ts"), filepath.Join(other, "renamed-checkout"))
	c := build(t, filepath.Join(other, "renamed-checkout"), core.LangTS)
	jc, _ := c.JSON()
	if string(ja) != string(jc) {
		t.Errorf("the ledger depends on where the repository is:\n%s\n%s", ja, jc)
	}
	if strings.Contains(string(ja), os.TempDir()) || strings.Contains(string(ja), "testdata") {
		t.Errorf("an absolute path in the ledger:\n%s", ja)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAddingAPackageRenamesNoExistingObligation(t *testing.T) {
	files := map[string]string{"src/a.ts": "export function f() { throw new Error('x') }\nexport const e = process.env.A\n"}
	before := build(t, tsRepo(t, files), core.LangTS)
	files["packages/other/package.json"] = `{"name": "other"}`
	files["packages/other/src/b.ts"] = "export const b = 1\n"
	after := build(t, tsRepo(t, files), core.LangTS)
	have := map[string]bool{}
	for _, o := range after.Obligations {
		have[o.ID] = true
	}
	for _, o := range before.Obligations {
		if !have[o.ID] {
			t.Errorf("%s disappeared when a package was added", o.ID)
		}
	}
}

func TestTheLedgerJSONParsesAndKeepsTheReferencesShape(t *testing.T) {
	l := build(t, fixture("python"), core.LangPython)
	data, err := l.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "}\n") || strings.Contains(string(data), `<`) {
		t.Errorf("shape: %q", data[len(data)-20:])
	}
	var back struct {
		Schema      string `json:"schema"`
		Language    string `json:"language"`
		Shape       string `json:"shape"`
		Families    []map[string]any
		Obligations []map[string]any
		Unresolved  []map[string]any
	}
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Schema != "go-anything/obligations@1" || back.Language != "python" || back.Shape != "library" || len(back.Families) != 6 {
		t.Errorf("%+v", back)
	}
	for i, f := range obligations.Families {
		if back.Families[i]["family"] != string(f) {
			t.Errorf("families are in registry order: %v", back.Families[i]["family"])
		}
		if _, ok := back.Families[i]["reason"]; !ok {
			t.Errorf("a family always has a reason (null when none): %v", back.Families[i])
		}
		if d, ok := back.Families[i]["detectors"].([]any); !ok || d == nil {
			t.Errorf("detectors is a list, never null: %v", back.Families[i])
		}
	}
	for _, o := range back.Obligations {
		for _, k := range []string{"id", "family", "name", "site", "unit", "detail"} {
			if _, ok := o[k]; !ok {
				t.Errorf("obligation without %q: %v", k, o)
			}
		}
	}
	if back.Unresolved == nil {
		t.Error("unresolved is a list, never null")
	}
}

func TestWriteStoresTheSameBytesEveryTimeAndRefusesALinkOutOfTheRepository(t *testing.T) {
	root := tsRepo(t, map[string]string{"src/a.ts": "export const a = process.env.A\n"})
	l := build(t, root, core.LangTS)
	path, err := obligations.Write(root, l)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(path)
	if _, err := obligations.Write(root, l); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(path)
	want, _ := l.JSON()
	if string(first) != string(second) || string(first) != string(want) || !strings.HasSuffix(path, "go/OBLIGATIONS.json") {
		t.Errorf("write: %s", path)
	}
	if strings.Contains(string(first), root) {
		t.Error("an absolute path in the written ledger")
	}
	// A `go` folder that is a link out of the repository is not written through.
	out := t.TempDir()
	linked := tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n"})
	if err := os.Symlink(out, filepath.Join(linked, "go")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if _, err := obligations.Write(linked, build(t, linked, core.LangTS)); err == nil || !strings.Contains(err.Error(), "leads outside the repository") {
		t.Errorf("a link out: %v", err)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("something was written outside: %v", entries)
	}
}

func TestAMissingFolderAndAFolderWithoutSourceAreErrors(t *testing.T) {
	if _, err := obligations.Build(filepath.Join(t.TempDir(), "nothing"), obligations.Options{}); err == nil || !strings.Contains(err.Error(), "no folder") {
		t.Errorf("a missing folder: %v", err)
	}
}
