package gate_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
)

// Ports of rust-anything's tests/unobserved_effects.rs. `record` compares return values, the
// arguments after the call and what was printed, so an export that changes its argument in place
// or prints is bridged; one that writes somewhere the recording cannot see, or returns nothing
// and does nothing visible, stays in the original with the reason, and its pure neighbour is
// bridged. Python and TS/JS are the source languages there are; the reference's tests for the
// other languages belong to M5.

// pxBridgeOne bridges a one-file unit with the real language plugin and returns the names of the
// bridged functions and "name: reason" of each export kept in the original.
func pxBridgeOne(t *testing.T, lang core.Lang, file, source string) (exports, kept []string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, file), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	// `--force` does not bring such an export back: it only bridges a unit the plan refuses.
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: file, Lang: lang, Out: filepath.Join(root, "port"), Name: "sample-go", Force: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range out.Manifest.Exports {
		exports = append(exports, e.Name)
	}
	for _, k := range out.Manifest.Kept {
		kept = append(kept, k.Name+": "+k.Reason)
	}
	return exports, kept
}

// pxAssertSplit: exactly `pure` is bridged, and each export in kept stays for a reason that
// holds `why`.
func pxAssertSplit(t *testing.T, lang core.Lang, file, source, pure string, kept [][2]string) {
	t.Helper()
	exports, reasons := pxBridgeOne(t, lang, file, source)
	if !slices.Equal(exports, []string{pure}) {
		t.Errorf("%s: bridged %v, kept %v", file, exports, reasons)
	}
	pxWantKept(t, file, reasons, kept)
}

func pxWantKept(t *testing.T, file string, reasons []string, kept [][2]string) {
	t.Helper()
	for _, k := range kept {
		name, why := k[0], k[1]
		if !slices.ContainsFunc(reasons, func(r string) bool { return strings.HasPrefix(r, name+": ") && strings.Contains(r, why) }) {
			t.Errorf("%s: `%s` should be kept for `%s`; kept %v", file, name, why, reasons)
		}
	}
}

func pxWantBridged(t *testing.T, file string, exports, reasons []string, names ...string) {
	t.Helper()
	for _, n := range names {
		if !slices.Contains(exports, n) {
			t.Errorf("%s: %s should be bridged: %v / kept %v", file, n, exports, reasons)
		}
	}
}

func TestParityEffectsTypeScriptBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee(t *testing.T) {
	// `record` keeps the arguments after the call and what a call printed to standard output, so
	// these are bridged. Standard error, and a function that returns nothing and does nothing
	// visible, are not seen.
	file := "m.ts"
	exports, kept := pxBridgeOne(t, core.LangTS, file,
		"export function sortInPlace(xs: number[]): void { xs.sort((a, b) => a - b) }\n"+
			"export function fill(o: { n: number }) { o.n = 99 }\n"+
			"export function shout(s: string): string { console.log(s); return s.toUpperCase() }\n"+
			"export function grow(xs: number[]): number { xs.push(1); return xs.length }\n"+
			"export function warn(s: string): string { console.error(s); return s }\n"+
			"export function quiet(s: string): void { void s }\n"+
			"export function total(xs: number[]): number { let t = 0; for (const x of xs) t += x; return t }\n")
	pxWantBridged(t, file, exports, kept, "sortInPlace", "fill", "shout", "grow", "total")
	pxWantKept(t, file, kept, [][2]string{{"warn", "prints"}, {"quiet", "returns nothing"}})
}

func TestParityEffectsTypeScriptKeepsAClassWithARestParameter(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangTS, "c.ts",
		"export class Joiner {\n  constructor(private sep: string, ...parts: string[]) {}\n  add(x: string, ...more: string[]): string { return x }\n}\n"+
			"export function one(n: number): number { return n + 1 }\n")
	if !slices.Equal(exports, []string{"one"}) {
		t.Errorf("bridged %v", exports)
	}
	if !slices.ContainsFunc(kept, func(k string) bool { return strings.Contains(k, "rest parameter") }) {
		t.Errorf("no reason names the rest parameter: %v", kept)
	}
}

func TestParityEffectsPythonBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee(t *testing.T) {
	file := "m.py"
	exports, kept := pxBridgeOne(t, core.LangPython, file,
		"import sys\n\n"+
			"def sort_in_place(xs: list[int]) -> None:\n    xs.sort()\n\n"+
			"def untyped_void(xs):\n    xs.append(1)\n\n"+
			"def shout(s: str) -> str:\n    print(s)\n    return s.upper()\n\n"+
			"def grow(xs: list[int]) -> int:\n    xs[0] = 1\n    return len(xs)\n\n"+
			"def warn(s: str) -> str:\n    print(s, file=sys.stderr)\n    return s\n\n"+
			"def total(xs: list[int]) -> int:\n    return sum(xs)\n")
	pxWantBridged(t, file, exports, kept, "sort_in_place", "untyped_void", "shout", "grow", "total")
	pxWantKept(t, file, kept, [][2]string{{"warn", "prints"}})
}

func TestParityEffectsAMethodThatChangesAnArgumentOrPrintsStaysWithItsClass(t *testing.T) {
	// The recording follows the arguments of functions, not of methods.
	exports, kept := pxBridgeOne(t, core.LangTS, "k.ts",
		"export class Sorter { run(a: number[]): number { a.sort(); return a[0] } }\n"+
			"export function one(n: number): number { return n + 1 }\n")
	if !slices.Equal(exports, []string{"one"}) {
		t.Errorf("bridged %v", exports)
	}
	if !slices.ContainsFunc(kept, func(k string) bool { return strings.Contains(k, "mutates") }) {
		t.Errorf("no reason says the method mutates its argument: %v", kept)
	}
}

func TestParityEffectsAFunctionThatReturnsNothingIsKeptEvenWhenItDoesNothingVisible(t *testing.T) {
	cases := []struct {
		lang               core.Lang
		file, source, void string
		pure               string
	}{
		{core.LangTS, "v.ts", "export function noop(n: number): void {}\nexport function one(n: number): number { return n }\n", "noop", "one"},
		{core.LangPython, "v.py", "def noop(n: int) -> None:\n    pass\n\ndef one(n: int) -> int:\n    return n\n", "noop", "one"},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			pxAssertSplit(t, c.lang, c.file, c.source, c.pure, [][2]string{{c.void, "returns nothing"}})
		})
	}
}

// Functions that take a callback or a class instance cross as JSON: the port cannot call the
// callback, a recording holds only throws or a flattened object, and the diff is vacuous.

func TestParityEffectsTypeScriptKeepsFunctionValuedAndInstanceValuedParameters(t *testing.T) {
	pxAssertSplit(t, core.LangTS, "t.ts",
		"export class Config { private v = 3; get(): number { return this.v } }\n"+
			"export interface Svc { run(x: number): number }\n"+
			"export interface Plain { n: number; tags: string[] }\n"+
			"export function fromCfg(c: Config, n: number): number { return c.get() + n }\n"+
			"export function useSvc(s: Svc): number { return s.run(1) }\n"+
			"export function log(l: Logger): number { return 1 }\n"+
			"export function make(): Config { return new Config() }\n"+
			"export function size(p: Plain, mode: 'A' | 'B', when: Date): number { return p.n }\n",
		"size",
		[][2]string{{"fromCfg", "`Config`"}, {"useSvc", "function members"}, {"log", "`Logger`"}, {"make", "`Config`"}})
}

func TestParityEffectsUntypedJavaScriptKeepsAParameterItCalls(t *testing.T) {
	pxAssertSplit(t, core.LangTS, "u.js",
		"export function use(plugin) { return plugin(1) }\n"+
			"export function each(items, fn) { const out = []; for (const i of items) out.push(fn(i)); return out }\n"+
			"export function pass(items, fn) { return items.map(fn) }\n"+
			"export function double(n) { return n * 2 }\n",
		"double",
		[][2]string{{"use", "calls its parameter `plugin`"}, {"each", "calls its parameter `fn`"}})
}

func TestParityEffectsPythonKeepsAStringParameterANumberWouldNotCover(t *testing.T) {
	source := "def parse(s):\n    return int(s) + 1\n"
	exports, _ := pxBridgeOne(t, core.LangPython, "p.py", source)
	if !slices.Equal(exports, []string{"parse"}) {
		t.Errorf("bridged %v", exports)
	}
	// The parameter stays untyped, so records hold strings as well as numbers.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "p.py"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	plugin, err := core.PluginFor(core.LangPython)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := plugin.Exports(root, "p.py")
	if err != nil {
		t.Fatal(err)
	}
	if len(ux.Exports) != 1 || len(ux.Exports[0].Params) != 1 || ux.Exports[0].Params[0].TSType != "unknown" {
		t.Errorf("the parameter of parse is not `unknown`: %+v", ux.Exports)
	}
}

func TestParityEffectsExportsThatReadTheEnvironmentOrSharedStateAreKept(t *testing.T) {
	pxAssertSplit(t, core.LangPython, "e.py",
		"import os\n\nCOUNT = 0\n\n"+
			"def home() -> str:\n    return os.environ.get('HOME', '')\n\n"+
			"def counter() -> int:\n    global COUNT\n    COUNT += 1\n    return COUNT\n\n"+
			"def twice(n: int) -> int:\n    return n * 2\n",
		"twice",
		[][2]string{{"home", "reads the environment"}, {"counter", "state"}})
}

func TestParityEffectsTypeScriptTellsPropertyKeysAndQuotedMethodsFromTypes(t *testing.T) {
	file := "t.ts"
	exports, reasons := pxBridgeOne(t, core.LangTS, file,
		"export interface Quoted { \"a-b\": number }\n"+
			"export interface QuotedSvc { \"run\"(x: number): number }\n"+
			"export function wrap(x: string): { Name: string } { return { Name: x } }\n"+
			"export function opt(x: string): { Label?: string } { return { Label: x } }\n"+
			"export function useQuoted(q: Quoted): number { return q[\"a-b\"] }\n"+
			"export function useSvc(s: QuotedSvc): number { return s.run(1) }\n"+
			"export function holds(x: string): { value: Logger } { return { value: x as never } }\n"+
			"export function both(x: string): { Name: Name } { return { Name: x as never } }\n")
	for _, pure := range []string{"wrap", "opt", "useQuoted"} {
		if !slices.Contains(exports, pure) {
			t.Errorf("%s should be bridged: %v / kept %v", pure, exports, reasons)
		}
	}
	for _, k := range [][2]string{{"useSvc", "function members"}, {"holds", "`Logger`"}, {"both", "`Name`"}} {
		if !slices.ContainsFunc(reasons, func(r string) bool { return strings.HasPrefix(r, k[0]+": ") && strings.Contains(r, k[1]) }) {
			t.Errorf("`%s` should be kept for `%s`; bridged %v, kept %v", k[0], k[1], exports, reasons)
		}
	}
}
