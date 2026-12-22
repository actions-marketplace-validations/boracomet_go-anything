package ts

import (
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
)

func names(fns []lang.Fn) []string {
	out := []string{}
	for _, f := range fns {
		out = append(out, f.Name)
	}
	return out
}

func byName(t *testing.T, fns []lang.Fn, name string) lang.Fn {
	t.Helper()
	for _, f := range fns {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no function %s in %v", name, names(fns))
	return lang.Fn{}
}

func TestReadsFunctionAndArrowExports(t *testing.T) {
	found := ExportedFunctions("a.ts",
		"export function score(query: string, text: string): number { return 1 }\n"+
			"export const words = (text: string, ...extra: string[]): string[] => []\n"+
			"export async function load(path?: string, strict = false) {}\n"+
			"function hidden() {}\n"+
			"export const value = 1\n")
	if got := names(found); !reflect.DeepEqual(got, []string{"score", "words", "load"}) {
		t.Fatalf("names %v", got)
	}
	if found[0].Params[1].TSType != "string" || found[0].Returns != "number" {
		t.Errorf("score: %+v", found[0])
	}
	if found[1].Line != 2 || !found[1].Params[1].Rest {
		t.Errorf("words: %+v", found[1])
	}
	if !found[2].IsAsync || !found[2].Params[0].Optional {
		t.Errorf("load: %+v", found[2])
	}
	if p := found[2].Params[1]; p.TSType != "boolean" || !p.Optional {
		t.Errorf("strict: %+v", p)
	}
	// No annotation and no `return x`: it returns nothing, which `bridge` keeps in the original.
	if found[2].Returns != "void" {
		t.Errorf("load returns %q", found[2].Returns)
	}
}

func TestAFunctionThatChangesAnArgumentOrPrintsIsObservedAndOneThatDoesNothingIsNot(t *testing.T) {
	found := ExportedFunctions("e.ts",
		"export function fill(o: {n: number}) { o.n = 99 }\n"+
			"export function mutate(a: number[]): number { a.push(1); return a.length }\n"+
			"export function log(s: string): string { console.log(s); return s }\n"+
			"export const quiet = (s: string) => { void s }\n"+
			"export const arrow = (s: string) => s.length\n"+
			"export function pure(a: number[]): number[] { const b = [...a]; b.sort(); return b }\n")
	by := func(n string) lang.Fn { return byName(t, found, n) }
	if by("fill").Returns != "void" {
		t.Errorf("fill returns %q", by("fill").Returns)
	}
	// Seen by `record` (the arguments after the call, standard output): not a blocker.
	if by("mutate").Blocker != "" || !reflect.DeepEqual(by("mutate").Mutates, []string{"a"}) {
		t.Errorf("mutate: %+v", by("mutate"))
	}
	if by("log").Blocker != "" || !by("log").Prints {
		t.Errorf("log: %+v", by("log"))
	}
	if !reflect.DeepEqual(by("fill").Mutates, []string{"o"}) {
		t.Errorf("fill mutates %v", by("fill").Mutates)
	}
	if len(by("pure").Mutates) != 0 || by("pure").Blocker != "" {
		t.Errorf("pure: %+v", by("pure"))
	}
	if by("quiet").Returns != "void" || by("arrow").Returns != "unknown" {
		t.Errorf("quiet %q arrow %q", by("quiet").Returns, by("arrow").Returns)
	}
}

func TestAnArrowParameterDefaultDoesNotDecideTheBody(t *testing.T) {
	found := ExportedFunctions("d.ts",
		"export const expr = (s: string, g = () => {}) => s.length\n"+
			"export const block = (s: string, g = (x: number) => x) => { g(1) }\n")
	if byName(t, found, "expr").Returns != "unknown" || byName(t, found, "block").Returns != "void" {
		t.Errorf("%+v", found)
	}
}

func TestAClassWithARestParameterOrAMutatingMethodIsKept(t *testing.T) {
	classes := exportedClasses("c.ts",
		"export class Joiner { constructor(sep: string, ...parts: string[]) {} add(x: string, ...more: string[]): string { return x } }\n"+
			"export class Sorter { run(a: number[]): number { a.sort(); return a[0] } }\n"+
			"export class Ok { run(a: number[]): number { return a.length } }\n")
	by := func(n string) *tsClass {
		for i := range classes {
			if classes[i].Name == n {
				return &classes[i]
			}
		}
		t.Fatalf("no class %s", n)
		return nil
	}
	if b := by("Joiner").Blocker; b == nil || !strings.Contains(*b, "rest parameter") {
		t.Errorf("Joiner blocker %v", b)
	}
	if r := by("Sorter").reason(nil); !strings.Contains(r, "mutates") {
		t.Errorf("Sorter reason %q", r)
	}
	if r := by("Ok").reason(nil); r != "" {
		t.Errorf("Ok reason %q", r)
	}
}

func TestReadsJSDocTypesOfUntypedParameters(t *testing.T) {
	found := ExportedFunctions("m.js",
		"/**\n * @param {string} source\n * @param {?number} [limit]\n * @returns {string[]}\n */\n"+
			"export function parse(source, limit = 0) { return [] }\n"+
			"/** @param {...string} parts */\n"+
			"export const join = (...parts) => parts.join('')\n"+
			"/** @param {function(string): number} f */\n"+
			"export function apply(f, n = 1) {}\n")
	type pt struct {
		ty  string
		opt bool
	}
	types := func(i int) []pt {
		var out []pt
		for _, p := range found[i].Params {
			out = append(out, pt{p.TSType, p.Optional})
		}
		return out
	}
	if got, want := types(0), []pt{{"string", false}, {"(number) | null", true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("parse %v", got)
	}
	if found[0].Returns != "string[]" {
		t.Errorf("parse returns %q", found[0].Returns)
	}
	if got, want := types(1), []pt{{"(string)[]", true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("join %v", got)
	}
	if found[1].Returns != "unknown" {
		t.Errorf("join returns %q", found[1].Returns)
	}
	if got, want := types(2), []pt{{"unknown", false}, {"number", true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("apply %v", got)
	}
}

func TestReadsClasses(t *testing.T) {
	classes := exportedClasses("a.ts",
		"export class Counter {\n  private lines: string[] = []\n  #seen = 0\n  constructor(initial: string, private readonly sep = '\\n') {}\n"+
			"add(text: string): number { return 1 }\n  private hidden(): void {}\n  values(): string[] { return [] }\n}\n"+
			"export class Box extends Counter { get size(): number { return 1 } static of(): Box { return new Box('') } }\n"+
			"export class Point { x = 1\n  constructor(public y: number) {}\n  clone(): Point { return this } }\n")
	if len(classes) != 3 {
		t.Fatalf("%d classes", len(classes))
	}
	counter := classes[0]
	if counter.Blocker != nil || len(counter.Constructor) != 2 {
		t.Errorf("Counter: blocker %v, constructor %v", counter.Blocker, counter.Constructor)
	}
	var methods []string
	for _, m := range counter.Methods {
		methods = append(methods, m.Name)
	}
	if !reflect.DeepEqual(methods, []string{"add", "values"}) {
		t.Errorf("methods %v", methods)
	}
	blocked := ""
	if classes[1].Blocker != nil {
		blocked = *classes[1].Blocker
	}
	if !strings.Contains(blocked, "extends") || !strings.Contains(blocked, "accessor") || !strings.Contains(blocked, "static") {
		t.Errorf("Box blocker %q", blocked)
	}
	point := ""
	if classes[2].Blocker != nil {
		point = *classes[2].Blocker
	}
	for _, want := range []string{"public field `x`", "parameter properties", "returns an instance"} {
		if !strings.Contains(point, want) {
			t.Errorf("Point blocker %q lacks %q", point, want)
		}
	}
}

func TestNoticesInstanceof(t *testing.T) {
	found := ExportedFunctions("a.ts",
		"export function isErr(e: unknown): boolean { return e instanceof Error }\n"+
			"export const plain = (instanceofCount: number): number => instanceofCount\n")
	if !found[0].UsesInstanceof || found[1].UsesInstanceof {
		t.Errorf("%+v", found)
	}
}

func TestReadsLocalTypes(t *testing.T) {
	types := localTypes("a.ts", "export interface LineIndex { readonly line: (n: number) => string }\ntype Id = string\n")
	if len(types) != 2 || types[0].Name != "LineIndex" || types[1].Name != "Id" {
		t.Fatalf("types %+v", types)
	}
	if !strings.Contains(types[0].Text, "=>") || types[0].Alias {
		t.Errorf("interface %+v", types[0])
	}
	if types[1].Text != "string" || !types[1].Alias {
		t.Errorf("alias %+v", types[1])
	}
}

func TestReadsExportLists(t *testing.T) {
	found := ExportedFunctions("a.js",
		"function printDoc(doc, options) { return doc }\n"+
			"const width = (text) => text.length\n"+
			"function hidden() {}\n"+
			"const value = 1\n"+
			"export { printDoc, width as getWidth, value };\n")
	if got := names(found); !reflect.DeepEqual(got, []string{"printDoc", "getWidth"}) {
		t.Fatalf("names %v", got)
	}
	if len(found[0].Params) != 2 || found[1].Line != 2 {
		t.Errorf("%+v", found)
	}
}

func TestReadsCommonJSExports(t *testing.T) {
	found := ExportedFunctions("a.js",
		"\"use strict\";\n"+
			"async function lintText(args, text) { return text }\n"+
			"const width = (text) => text.length\n"+
			"function helper() {}\n"+
			"const value = 1\n"+
			"module.exports = { lintText, getWidth: width, value, other: () => 1 };\n"+
			"module.exports.helper = helper;\n")
	if got := names(found); !reflect.DeepEqual(got, []string{"lintText", "getWidth", "other", "helper"}) {
		t.Fatalf("names %v", got)
	}
	if !found[0].IsAsync || len(found[0].Params) != 2 {
		t.Errorf("lintText %+v", found[0])
	}
	if got := ExportedFunctions("b.js", "function f(a) {}\nexports.f = f;\n"); len(got) != 1 {
		t.Errorf("exports.f: %v", got)
	}
	if got := ExportedFunctions("c.js", "function f() {}\nfoo.exports = { f };\n"); len(got) != 0 {
		t.Errorf("foo.exports: %v", got)
	}
}

func TestOverloadSignaturesGiveWayToTheImplementation(t *testing.T) {
	src := "export function over(a: string): string;\nexport function over(a: number): number;\nexport function over(a: any): any { return a }\n"
	if got := ExportedFunctions("o.ts", src); len(got) != 1 || got[0].Line != 3 {
		t.Errorf("exports %+v", got)
	}
	if got := declaredFunctions("o.ts", src); len(got) != 2 {
		t.Errorf("declared %+v", got)
	}
}

func TestADefaultExportAndATypeExportAreNotNamedExports(t *testing.T) {
	src := "export default function dflt() { return 1 }\nexport type { T }\nfunction g() { return 1 }\nexport type { g }\n"
	if got := ExportedFunctions("d.ts", src); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestATypePredicateAndATypeParameterConstraintReadAsWritten(t *testing.T) {
	found := ExportedFunctions("p.ts",
		"export function isStr(x: unknown): x is string { return typeof x === 'string' }\n"+
			"export function up<T extends readonly string[], U = number>(this: void, x?: T, ...r: U[]): number { return 1 }\n")
	if found[0].Returns != "x is string" {
		t.Errorf("predicate %q", found[0].Returns)
	}
	if got := found[1].TypeParams; !reflect.DeepEqual(got, []string{"T extends readonly string[]", "U"}) {
		t.Errorf("type params %v", got)
	}
	if len(found[1].Params) != 2 || found[1].Params[0].Name != "x" || !found[1].Params[1].Rest {
		t.Errorf("params %+v", found[1].Params)
	}
}
