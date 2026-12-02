package ts

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
)

func TestKeepsUnbridgeableExportsInTheOriginal(t *testing.T) {
	source := "export interface LineIndex {\n  readonly lineCount: number\n  position(offset: number): number\n}\n" +
		"export interface Range { start: number, end: number }\n" +
		"export function keyMatcher(globs: readonly string[]): (key: string) => boolean { return () => true }\n" +
		"export function globToRegExp(glob: string): RegExp { return /x/ }\n" +
		"export function createLineIndex(text: string): LineIndex { return null! }\n" +
		"export function* walk(tree: object) {}\n" +
		"export function sortTree(tree: object, compare: (a: string, b: string) => number) {}\n" +
		"export function contains(range: Range, offset: number): boolean { return true }\n"
	env := newTypesByName(localTypes("a.ts", source))
	var kept []string
	for _, f := range ExportedFunctions("a.ts", source) {
		if lang.KeptReason(&f, env) != "" {
			kept = append(kept, f.Name)
		}
	}
	want := []string{"keyMatcher", "globToRegExp", "createLineIndex", "walk", "sortTree"}
	if !reflect.DeepEqual(kept, want) {
		t.Errorf("kept %v, want %v", kept, want)
	}
}

func TestKeptReasonsAreTheReferencesWords(t *testing.T) {
	source := "export function a(x: RegExp) {}\nexport function b(g: Generator<number>) {}\nexport function* c() { yield 1 }\n" +
		"export function d<T>(x: T): T { return x }\nexport function e(o: unknown): boolean { return o instanceof Error }\n" +
		"export function f(l: Logger): number { return 1 }\nexport function g(): void {}\n"
	env := newTypesByName(localTypes("a.ts", source))
	got := map[string]string{}
	for _, f := range ExportedFunctions("a.ts", source) {
		got[f.Name] = lang.KeptReason(&f, env)
	}
	for name, want := range map[string]string{
		"a": "takes or returns a RegExp",
		"b": "uses `Generator`, a lazy iterator",
		"c": "generator: returns a lazy iterator",
		"d": "generic over `T`: values of any shape, functions included",
		"e": "checks `instanceof`: class identity does not survive the bridge",
		"f": "uses `Logger`, a type the bridge cannot see through: a class or library type crosses as a plain JSON object",
		"g": "returns nothing: the recording only compares return values, so a port that does nothing would pass",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
}

// The scan `resolveAliases` used to run, kept so a test can prove the index answers the same.
func resolveAliasesByScan(ts string, types []LocalType) string {
	out := ts
	for pass := 0; pass < 4; pass++ {
		changed := false
		var next, word strings.Builder
		flush := func() {
			w := word.String()
			found := false
			for _, t := range types {
				if t.Alias && t.Name == w && w != "" {
					text := strings.TrimSpace(t.Text)
					if strings.Contains(text, "|") {
						next.WriteString("(" + text + ")")
					} else {
						next.WriteString(text)
					}
					changed, found = true, true
					break
				}
			}
			if !found {
				next.WriteString(w)
			}
			word.Reset()
		}
		for _, c := range out {
			if isIdentChar(c) {
				word.WriteRune(c)
			} else {
				flush()
				next.WriteRune(c)
			}
		}
		flush()
		out = next.String()
		if !changed {
			break
		}
	}
	return out
}

func TestTheIndexAnswersExactlyLikeTheScanItReplaces(t *testing.T) {
	types := localTypes("m.ts",
		"export type KeyString = string\n export type Leaf = string | null\n export type Wrapped = Leaf\n"+
			" export type Chain = Wrapped\n export type Dup = number\n export type Dup = string\n"+
			" export interface NotAlias { a: string }\n export type Gen<T> = T\n")
	index := newAliasIndex(types)
	for _, ts := range []string{"KeyString", "readonly KeyString[]", "Leaf", "(Leaf | KeyString)", "Chain",
		"Wrapped | Chain", "Dup", "NotAlias", "Gen<KeyString>", "unknown", "", "a.b.KeyString"} {
		if got, want := resolveAliasesWith(ts, index), resolveAliasesByScan(ts, types); got != want {
			t.Errorf("%q: %q, want %q", ts, got, want)
		}
	}
	// The index holds the aliases only, and a duplicated name once (the first one wins).
	if index.len() != 5 {
		t.Errorf("five alias names, `Dup` counted once: %d", index.len())
	}
	if newAliasIndex(nil).len() != 0 {
		t.Error("empty for none")
	}
	if got := resolveAliasesWith("Dup", index); got != "number" {
		t.Errorf("the first `Dup` wins: %q", got)
	}
	if got := resolveAliasesWith("NotAlias", index); got != "NotAlias" {
		t.Errorf("%q", got)
	}
}

func TestResolvesSimpleAliases(t *testing.T) {
	types := localTypes("m.ts", "export type KeyString = string\nexport type Leaf = string | null\nexport type Map2<T> = T\n")
	for in, want := range map[string]string{
		"readonly KeyString[]": "readonly string[]",
		"Leaf":                 "(string | null)",
		"Map2<KeyString>":      "Map2<string>",
	} {
		if got := resolveAliases(in, types); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestSubstitutesSimpleConstraints(t *testing.T) {
	fns := ExportedFunctions("a.ts",
		"export function up<T extends string>(s: T): Uppercase<T> { return s as any }\n"+
			"export function pick<T>(x: T): T { return x }\n"+
			"export function first<S extends readonly string[]>(xs: S, n?: number): string { return '' }\n")
	for i := range fns {
		substituteConstraints(&fns[i], nil)
	}
	if fns[0].Params[0].TSType != "(string)" || len(fns[0].TypeParams) != 0 {
		t.Errorf("up %+v", fns[0])
	}
	if !reflect.DeepEqual(fns[1].TypeParams, []string{"T"}) {
		t.Errorf("pick %+v", fns[1])
	}
	if fns[2].Params[0].TSType != "(readonly string[])" {
		t.Errorf("first %+v", fns[2])
	}
	if lang.KeptReason(&fns[0], nil) != "" || lang.KeptReason(&fns[1], nil) == "" {
		t.Error("`up` bridges, `pick` stays")
	}
}

func localType(name, text string) LocalType { return LocalType{Name: name, Text: text} }

func TestATypeThatReachesAFunctionMemberHasFunctions(t *testing.T) {
	types := []LocalType{
		localType("Plain", "interface Plain {\n  id: number\n}"),
		localType("WithMethod", "interface WithMethod {\n  run(x: number): void\n}"),
		localType("WithArrow", "interface WithArrow {\n  cb: (x: number) => void\n}"),
		// Mentions reach through other types, and a cycle ends.
		localType("Outer", "interface Outer {\n  inner: Middle\n}"),
		localType("Middle", "interface Middle {\n  back: Outer\n  leaf: WithMethod\n}"),
		localType("LoopA", "interface LoopA {\n  b: LoopB\n}"),
		localType("LoopB", "interface LoopB {\n  a: LoopA\n  self: LoopB\n}"),
		// The first type of a name is the one that counts.
		localType("Twice", "interface Twice {\n  id: number\n}"),
		localType("Twice", "interface Twice {\n  run(): void\n}"),
	}
	by := newTypesByName(types)
	for name, want := range map[string]bool{
		"Plain": false, "WithMethod": true, "WithArrow": true, "Outer": true, "Middle": true,
		"LoopA": false, "LoopB": false, "Twice": false, "string": false, "Unknown": false,
	} {
		if got := by.HasFunctions(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestHasFunctionsWalksEachTypeOnce(t *testing.T) {
	steps := func(count int) int {
		names := make([]string, count)
		for i := range names {
			names[i] = fmt.Sprintf("T%d", i)
		}
		types := make([]LocalType, count)
		for i, n := range names {
			var body []string
			for _, m := range names {
				body = append(body, fmt.Sprintf("  f%s: %s", m, m))
			}
			types[i] = localType(n, fmt.Sprintf("interface %s {\n%s\n}", n, strings.Join(body, "\n")))
		}
		by := newTypesByName(types)
		if by.HasFunctions("T0") {
			t.Fatal("no type has a function member")
		}
		return by.walkSteps
	}
	small, large := steps(250), steps(1000)
	if small < 250 || small > 3*250 {
		t.Errorf("250 types took %d steps", small)
	}
	if large > 3*1000 || large > 6*small {
		t.Errorf("1,000 types took %d steps against %d for 250: that is not linear", large, small)
	}
}

func TestOpaqueNamesAClassOrLibraryTypeButNotDataTypes(t *testing.T) {
	types := localTypes("a.ts", "export interface Range { start: number }\nexport interface Holder { log: Logger }\nexport interface Box<T> { value: T }\n")
	env := newTypesByName(types)
	for word, want := range map[string]string{
		"Range":   "",
		"Record":  "",
		"string":  "",
		"Date":    "",
		"Box":     "",
		"Logger":  "uses `Logger`, a type the bridge cannot see through: a class or library type crosses as a plain JSON object",
		"Holder":  "uses `Holder`, which mentions `Logger`, a class or library type",
		"Missing": "uses `Missing`, a type the bridge cannot see through: a class or library type crosses as a plain JSON object",
	} {
		if got := env.Opaque(word); got != want {
			t.Errorf("Opaque(%q) = %q, want %q", word, got, want)
		}
	}
}

func TestFilesSharingAnImportClosureParseItOnceAndGetTheSameTypes(t *testing.T) {
	root := tree(t, map[string]string{
		"src/types/index.ts": "export * from './a'\nexport * from './b'\n",
		"src/types/a.ts":     "export interface A { x: number }\n",
		"src/types/b.ts":     "export interface B { y: string }\n",
	})
	importers := []string{"src/c1.ts", "src/c2.ts", "src/c3.ts"}
	for _, file := range importers {
		if err := os.WriteFile(filepath.Join(root, file),
			[]byte("import { A } from './types'\nexport function f(a: A): number { return a.x }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cache := newTypeCache()
	for _, file := range importers {
		text, _ := os.ReadFile(filepath.Join(root, file))
		cached := cache.typesInScope(root, file, string(text))
		if fresh := newTypeCache().typesInScope(root, file, string(text)); !reflect.DeepEqual(cached, fresh) {
			t.Errorf("%s: %v differs from %v", file, cached, fresh)
		}
		var got []string
		for _, ty := range cached {
			got = append(got, ty.Name)
		}
		if !reflect.DeepEqual(got, []string{"A", "B"}) {
			t.Errorf("%s: %v", file, got)
		}
	}
	// Three importers, the barrel and its two files: six files, each parsed once. Parsing the
	// closure per importer would make it twelve.
	if cache.parses != 6 || len(cache.files) != 6 {
		t.Errorf("parses %d, files %d", cache.parses, len(cache.files))
	}
}

func TestAWorkspacePackageIsFollowedToItsSourceEntry(t *testing.T) {
	root := tree(t, map[string]string{
		"packages/core/package.json": `{"name":"@x/core"}`,
		"packages/core/src/index.ts": "export interface Cfg { run: () => void }\n",
		"packages/app/package.json":  `{"name":"app"}`,
		"packages/app/src/use.ts":    "import { Cfg } from '@x/core'\nexport function use(c: Cfg): number { return 1 }\n",
	})
	p := &Plugin{}
	ue, err := p.Exports(root, "packages/app/src/use.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(ue.Exports) != 0 || len(ue.Kept) != 1 || ue.Kept[0].Reason != "uses `Cfg`, which has function members" {
		t.Errorf("%+v", ue)
	}
}

func TestAClassTheBridgeCanCarryIsListedWithItsAliasesResolved(t *testing.T) {
	root := tree(t, map[string]string{
		"src/c.ts": "type Id = string\nexport class Counter {\n  constructor(start: Id) {}\n  add(text: Id): number { return 1 }\n}\n",
	})
	ue, err := (&Plugin{}).Exports(root, "src/c.ts")
	if err != nil || len(ue.Classes) != 1 {
		t.Fatalf("%+v %v", ue, err)
	}
	c := ue.Classes[0]
	if c.Blocker != nil || c.Constructor[0].TSType != "string" || c.Methods[0].Params[0].TSType != "string" {
		t.Errorf("%+v", c)
	}
}
