package ts

import (
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// `analyze` and `map` count a file's lines the way `gate`'s size check does: a licence header or
// JSDoc does not make a unit bigger.
func TestCommentLinesAreNotLinesOfCode(t *testing.T) {
	source := "/**\n * Counts words.\n *\n * @param s the text\n */\n" +
		"// a note\n// another\n" +
		"export function f(s: string) {\n  return s.length\n}\n"
	if got := ScanFile("src/f.ts", source).LOC; got != 3 {
		t.Errorf("loc = %d, want 3", got)
	}
}

func lines(facts *lang.FileFacts, r risks.Risk) []int { return facts.Risks[r] }

func TestCollectsImportsPlatformsAndRisks(t *testing.T) {
	facts := ScanFile("a.ts",
		"import { readFile } from 'node:fs'\n"+
			"import type { X } from './types'\n"+
			"export * from './util.js'\n"+
			"const re = /(?<=a)b/g\n"+
			"const dyn = new RegExp(input)\n"+
			"export function f(s: string) { return s.slice(1) }\n"+
			"const m = new Map()\n")
	var specifiers []string
	for _, i := range facts.Imports {
		specifiers = append(specifiers, i.Specifier)
	}
	if want := []string{"node:fs", "./types", "./util.js"}; !reflect.DeepEqual(specifiers, want) {
		t.Fatalf("imports %v, want %v", specifiers, want)
	}
	if !facts.Imports[1].TypeOnly || facts.Imports[0].TypeOnly || facts.Imports[2].TypeOnly {
		t.Errorf("type_only wrong: %+v", facts.Imports)
	}
	if !reflect.DeepEqual(facts.Platforms, []lang.Platform{lang.Node}) {
		t.Errorf("platforms %v", facts.Platforms)
	}
	for r, want := range map[risks.Risk][]int{
		risks.RegexSyntax: {4}, risks.DynamicRegex: {5}, risks.StringOffsets: {6}, risks.OrderedCollections: {7},
	} {
		if got := lines(facts, r); !reflect.DeepEqual(got, want) {
			t.Errorf("%s at %v, want %v", r.Name(), got, want)
		}
	}
	if facts.ParseErrors != 0 {
		t.Errorf("parse errors %d", facts.ParseErrors)
	}
}

func TestFlagsRuntimeAPIsAPortMustReproduce(t *testing.T) {
	facts := ScanFile("t.ts",
		"const seg = new Intl.Segmenter('und', { granularity: 'word' })\n"+
			"export const same = (a: string, b: string) => a.localeCompare(b) === 0\n"+
			"export const nfc = (s: string) => s.normalize('NFC')\n"+
			"import * as path from 'node:path'\n"+
			"export const p = (s: string) => path.normalize(s)\n"+
			"export const ms = (s: string) => Date.parse(s)\n"+
			"export const d = (s: string) => new Date(s)\n"+
			"export const epoch = () => new Date(0)\n"+
			"export const before = () => new Date(-1)\n"+
			"export const host = (u: string) => new URL(u).host\n"+
			"export const b = (s: string) => atob(s)\n"+
			"export const t = (b: Uint8Array) => new TextDecoder().decode(b)\n"+
			"export const price = (n: number) => n.toLocaleString('de-DE')\n"+
			"export const day = (d: Date) => d.toLocaleDateString('en-US')\n"+
			"export const hour = (d: Date) => d.toLocaleTimeString()\n")
	for r, want := range map[risks.Risk][]int{
		risks.Intl: {1, 2, 3, 13, 14, 15}, risks.DateParsing: {6, 7}, risks.WebApis: {10, 11, 12},
	} {
		if got := lines(facts, r); !reflect.DeepEqual(got, want) {
			t.Errorf("%s at %v, want %v", r.Name(), got, want)
		}
	}
}

func TestFlagsRoundingAndASCIICaseFolds(t *testing.T) {
	facts := ScanFile("ms.ts",
		"const re = /^(\\d+) *(secs?|ms)$/i\n"+
			"export const r = (x: number) => Math.round(x)\n"+
			"export const f = (x: number) => x.toFixed(2)\n"+
			"export const i = (s: string) => Number.parseInt(s, 10)\n"+
			"export const p = (s: string) => Number.parseFloat(s)\n"+
			"export const inv = (x: number) => ~x\n"+
			"export function mask(x: number) { x &= 0xff; x >>>= 1; return x }\n")
	// `\d` is ASCII in JS and in Go's regexp: only the case fold (`/i` without `u`, with an `s`)
	// is a trap here.
	if got := lines(facts, risks.RegexSyntax); !reflect.DeepEqual(got, []int{1}) {
		t.Errorf("regex at %v", got)
	}
	if got := lines(facts, risks.NumberSemantics); !reflect.DeepEqual(got, []int{2, 3, 4, 5, 6, 7, 7}) {
		t.Errorf("number semantics at %v", got)
	}
}

// One tiny file per trap: silence is a decision, so each trap must raise its risk.
func TestTheCommonJSTrapsEachRaiseARisk(t *testing.T) {
	traps := []struct {
		code string
		risk risks.Risk
	}{
		// Go's `\d` and `\w` are ASCII, like JS's: only `\s` differs (the decision recorded in
		// docs/risks.md), so the reference's `\d` and `\b` traps are `\s` here.
		{"export const a = (s: string) => /^\\s+$/.test(s)", risks.RegexSyntax},
		{"export const a = (s: string) => s.split(/\\s+/)", risks.RegexSyntax},
		{"export const a = (s: string) => /(?<=x)y/.test(s)", risks.RegexSyntax},
		{"export const a = (xs: number[]) => xs.sort()", risks.OrderedCollections},
		{"export const a = (s: string) => s.split('')", risks.StringOffsets},
		{"export const a = (x: any, y: any) => x == y", risks.DynamicTyping},
		{"export const a = (d: Date) => d.getDay()", risks.DateParsing},
		{"export const a = (y: number) => new Date(y, 1, 2)", risks.DateParsing},
		{"export const a = (x: number) => Math.sin(x) + Math.pow(x, 0.3)", risks.NumberSemantics},
		{"export const a = (n: number) => n.toString(2)", risks.NumberSemantics},
		{"export const a = (n: number) => n.toPrecision(3)", risks.NumberSemantics},
		{"export const a = () => process.env.HOME", risks.SharedState},
		{"let counter = 0\nexport const a = () => ++counter", risks.SharedState},
		{"let total = 0\nexport function add(n: number) { total += n; return total }", risks.SharedState},
	}
	for _, tc := range traps {
		facts := ScanFile("t.ts", tc.code)
		if _, ok := facts.Risks[tc.risk]; !ok {
			t.Errorf("%s: %v", tc.code, facts.Risks)
		}
	}
	// Not traps: a comparator, strict equality, a constant; and the classes JS and Go agree on.
	for _, code := range []string{
		"export const a = (xs: number[]) => xs.sort((p, q) => p - q)",
		"export const a = (x: number, y: number) => x === y",
		"const k = 1\nexport const a = () => k",
		"export const a = (n: number) => n.toString()",
		"export const a = (s: string) => /^\\d+$/.test(s)",
		"export const a = (s: string) => s.replace(/\\bfoo\\b/g, '')",
	} {
		if facts := ScanFile("t.ts", code); len(facts.Risks) != 0 {
			t.Errorf("%s: %v", code, facts.Risks)
		}
	}
}

type decodedRow struct {
	fn, param, call string
	line            int
}

func decoded(source string) []decodedRow {
	var out []decodedRow
	for _, d := range ScanFile("t.ts", source).Decoded {
		out = append(out, decodedRow{d.Function, d.Param, d.Call, d.Line})
	}
	return out
}

// The #679 shape: a date inside JSON inside base64url.
func TestAParameterDecodedInsideIsNamedWithTheCall(t *testing.T) {
	source := "export function payloadDate(raw: string): string | null {\n  " +
		"try {\n    " +
		"const at = JSON.parse(Buffer.from(raw, \"base64url\").toString(\"utf8\")).at;\n    " +
		"const ms = Date.parse(at);\n    " +
		"return Number.isFinite(ms) ? new Date(ms).toISOString() : null;\n  " +
		"} catch { return null; }\n}\n"
	want := []decodedRow{{"payloadDate", "raw", "JSON.parse(Buffer.from(raw, \"base64url\").toString(\"utf8\"))", 3}}
	if got := decoded(source); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	want = []decodedRow{{"f", "raw", "JSON.parse(atob(raw))", 1}}
	if got := decoded("export const f = (raw: string) => JSON.parse(atob(raw))\n"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestEachDecoderCountsDirectlyAndThroughOneLocal(t *testing.T) {
	for _, code := range []string{
		"JSON.parse(s)", "atob(s)", "Buffer.from(s, 'base64')", "Buffer.from(s, 'hex')",
		"decodeURIComponent(s)", "new URLSearchParams(s)",
	} {
		direct := "export function f(s: string) { return " + code + " }"
		if got, want := decoded(direct), []decodedRow{{"f", "s", code, 1}}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v", direct, got)
		}
		local := "export function f(raw: string) {\n  const s = raw.trim()\n  return " + code + "\n}"
		if got, want := decoded(local), []decodedRow{{"f", "raw", code, 3}}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v", local, got)
		}
	}
	// Exported through a list, under another name.
	got := decoded("function g(q: string) { return new URLSearchParams(q).get('a') }\nexport { g as query }")
	if want := []decodedRow{{"query", "q", "new URLSearchParams(q)", 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestBuildingJSONOrDecodingSomethingElseIsNotADecodedParameter(t *testing.T) {
	for _, code := range []string{
		"export function f(o: object) { return JSON.stringify(o) }",
		"export const f = (s: string) => JSON.stringify({ s })",
		"export function f(s: string) { return Buffer.from(s, 'utf8') }",
		"export function f(s: string) { return Buffer.from(s) }",
		"export function f(s: string) { return JSON.parse('{}') }",
		"function f(s: string) { return JSON.parse(s) }",
		"export function f(raw: string) { const a = raw.trim(); const b = a + '}'; return JSON.parse(b) }",
	} {
		if got := decoded(code); len(got) != 0 {
			t.Errorf("%s: %v", code, got)
		}
	}
}

// A Node subpath is the same module, and every builtin counts, not the ones a fixture happened
// to import.
func TestASubpathNamesTheSameBuiltin(t *testing.T) {
	for _, spec := range []string{"stream/web", "util/types", "dns/promises", "fs/promises",
		"node:fs/promises", "tls", "http2", "querystring", "string_decoder", "wasi"} {
		if p, ok := PlatformOf(spec); !ok || p != lang.Node {
			t.Errorf("%s: %v %v", spec, p, ok)
		}
	}
	for _, spec := range []string{"react/jsx-runtime", "@scope/pkg/sub", "path-to-regexp", "left-pad", "svelte/store"} {
		if _, ok := PlatformOf(spec); ok {
			t.Errorf("%s should pin no platform", spec)
		}
	}
	if p, _ := PlatformOf("vscode"); p != lang.Editor {
		t.Error("vscode is the editor")
	}
}

func TestRequireAndDynamicImportAreImportsAndComputedOnesAreDynamicCode(t *testing.T) {
	facts := ScanFile("a.js", "const a = require('x')\nconst b = require(name)\nconst c = import('y')\nconst d = import(p)\n")
	var specs []string
	for _, i := range facts.Imports {
		if !i.Dynamic {
			t.Errorf("%s should be dynamic", i.Specifier)
		}
		specs = append(specs, i.Specifier)
	}
	if !reflect.DeepEqual(specs, []string{"x", "y"}) {
		t.Errorf("imports %v", specs)
	}
	if got := lines(facts, risks.DynamicCode); !reflect.DeepEqual(got, []int{2, 4}) {
		t.Errorf("dynamic code at %v", got)
	}
}

func TestAnIdentifierThatOnlyDeclaresIsNotAPlatformUse(t *testing.T) {
	// A local called `window` or a parameter `process` that nothing reads is not the global (like
	// oxc's IdentifierReference, a read of a shadowing local still is: there is no scope analysis).
	facts := ScanFile("a.ts", "export function f(window: number, process: string) { const document = 1; return 1 }\n")
	if len(facts.Platforms) != 0 {
		t.Errorf("platforms %v", facts.Platforms)
	}
	facts = ScanFile("a.ts", "export const f = () => document.title + Buffer.from('x').length\n")
	if !reflect.DeepEqual(facts.Platforms, []lang.Platform{lang.Node, lang.Browser}) {
		t.Errorf("platforms %v", facts.Platforms)
	}
}

func TestSyntaxErrorsAreCountedAndNotFatal(t *testing.T) {
	facts := ScanFile("a.ts", "export const x = (\n")
	if facts.ParseErrors != 1 {
		t.Errorf("parse errors %d", facts.ParseErrors)
	}
	if strings.Contains("", "x") {
		t.Fatal()
	}
}
