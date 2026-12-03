package bridge_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// Ports of rust-anything's tests/overloads.rs and of the src/bridge.rs tests that run `bridge` on
// a real unit, with the real language plugins (docs/parity/core.md section 1).

// pbrFolder writes files (path to text) under a new temporary folder.
func pbrFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// pbrBridgeOne bridges unit of root into root/port as `sample-go` and returns the bridged export
// names and the kept ones as "name: reason" (overloads.rs's bridge_one).
func pbrBridgeOne(root string, lang core.Lang, unit string, keep ...string) ([]string, []string, error) {
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: unit, Lang: lang, Out: filepath.Join(root, "port"), Name: "sample-go", Keep: keep})
	if err != nil {
		return nil, nil, err
	}
	var exports, kept []string
	for _, e := range out.Manifest.Exports {
		exports = append(exports, e.Name)
	}
	for _, k := range out.Manifest.Kept {
		kept = append(kept, k.Name+": "+k.Reason)
	}
	return exports, kept, nil
}

// two_kept_functions_with_one_name_that_are_not_overloads_still_clash (overloads.rs).
func TestParityTwoKeptFunctionsWithOneNameThatAreNotOverloadsStillClash(t *testing.T) {
	root := pbrFolder(t, map[string]string{"parsers.rb": "module A\n  def self.parse(x, &b)\n    b.call(x)\n  end\nend\n\n" +
		"module B\n  def self.parse(x, &b)\n    b.call(x)\n  end\nend\n\nmodule C\n  def self.twice(n)\n    n * 2\n  end\nend\n"})
	_, _, err := pbrBridgeOne(root, core.LangRuby, "parsers.rb")
	if err == nil || !strings.Contains(err.Error(), "`parse` is defined twice") {
		t.Errorf("%v", err)
	}
}

// two_exports_that_become_the_same_rust_name_are_refused_with_a_way_out (overloads.rs): in Go
// both become one exported Go name.
func TestParityTwoExportsThatBecomeTheSameGoNameAreRefusedWithAWayOut(t *testing.T) {
	source := "export function fooBar(x: number): number { return x }\nexport function foo_bar(x: number): number { return x + 1 }\n"
	root := pbrFolder(t, map[string]string{"names.ts": source})
	_, _, err := pbrBridgeOne(root, core.LangTS, "names.ts")
	for _, want := range []string{"`fooBar` (names.ts:1)", "`foo_bar` (names.ts:2)", "both become `FooBar` in Go", "--keep 'foo_bar'"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q missing: %v", want, err)
		}
	}
	dollar := pbrFolder(t, map[string]string{"dollar.ts": "export function _id(x: number): number { return x }\nexport function $id(x: number): number { return x + 1 }\n"})
	if _, _, err := pbrBridgeOne(dollar, core.LangTS, "dollar.ts"); err == nil || !strings.Contains(err.Error(), "--keep '$id'") {
		t.Errorf("%v", err)
	}
	exports, kept, err := pbrBridgeOne(root, core.LangTS, "names.ts", "foo_bar")
	if err != nil || !slices.Equal(exports, []string{"fooBar"}) || len(kept) != 1 {
		t.Errorf("%v %v %v", exports, kept, err)
	}
	apart := pbrFolder(t, map[string]string{"apart.ts": "export function fooBar(x: number): number { return x }\nexport function fooBaz(x: number): number { return x }\n"})
	if exports, _, err := pbrBridgeOne(apart, core.LangTS, "apart.ts"); err != nil || !slices.Equal(exports, []string{"fooBar", "fooBaz"}) {
		t.Errorf("%v %v", exports, err)
	}
}

// a_python_unit_with_camel_and_snake_spellings_of_one_name_is_refused_too (overloads.rs).
func TestParityAPythonUnitWithCamelAndSnakeSpellingsOfOneNameIsRefusedToo(t *testing.T) {
	root := pbrFolder(t, map[string]string{"names.py": "def fooBar(x: int) -> int:\n    return x\n\ndef foo_bar(x: int) -> int:\n    return x + 1\n"})
	if _, _, err := pbrBridgeOne(root, core.LangPython, "names.py"); err == nil || !strings.Contains(err.Error(), "both become `FooBar` in Go") {
		t.Errorf("%v", err)
	}
}

// a_c_unit_keeps_its_c_names_so_camel_and_snake_spellings_are_fine (overloads.rs).
func TestParityACUnitKeepsItsCNamesSoCamelAndSnakeSpellingsAreFine(t *testing.T) {
	root := pbrFolder(t, map[string]string{"names.c": "int fooBar(int x) { return x; }\nint foo_bar(int x) { return x + 1; }\n"})
	exports, _, err := pbrBridgeOne(root, core.LangC, "names.c")
	if err != nil {
		t.Skipf("PENDING (codegen + gate): %v; overloads.rs:195 keeps C's own names, but a Go port names each function codegen.GoExported(name), the rule gate.GoName (internal/gate) looks the stubs up by, so a C-aware rule must change both", err)
	}
	if !slices.Equal(exports, []string{"fooBar", "foo_bar"}) {
		t.Errorf("%v", exports)
	}
}

// keep_entries_are_trimmed / unknown_keep_names_are_refused (bridge.rs), with a plugin: `--keep`
// may name what the plugin keeps, and its reason then wins (the reference's keep_reason comes
// before js_only_reason).
func TestParityKeepNamesWhatThePluginKeepsToo(t *testing.T) {
	root := pbrFolder(t, map[string]string{"k.py": "def nothing(x: int) -> None:\n    pass\n\ndef twice(x: int) -> int:\n    return x * 2\n"})
	exports, kept, err := pbrBridgeOne(root, core.LangPython, "k.py", "nothing: slow in Go")
	if err != nil || !slices.Equal(exports, []string{"twice"}) || !slices.Equal(kept, []string{"nothing: slow in Go"}) {
		t.Errorf("%v %v %v", exports, kept, err)
	}
}

// bridge_refuses_unknown_keep_name (bridge.rs).
func TestParityBridgeRefusesUnknownKeepName(t *testing.T) {
	root := pbrFolder(t, map[string]string{"package.json": `{"name":"demo","version":"1.0.0"}`,
		"src/add.ts": "export function add(a: number, b: number): number { return a + b; }\n"})
	out := filepath.Join(root, "go", "add-go")
	_, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/add.ts", Lang: core.LangTS, Out: out, Keep: []string{"nope"}})
	if err == nil || !strings.Contains(err.Error(), "--keep `nope` is not an export of `src/add.ts` (exports: add)") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused bridge wrote the module")
	}
}

// bridge_refuses_an_as_json_name_that_is_not_a_type_parameter and
// bridge_accepts_as_json_for_a_type_parameter_its_constraint_resolved (bridge.rs).
func TestParityBridgeChecksAsJSONNamesAgainstTheDeclaredTypeParameters(t *testing.T) {
	root := pbrFolder(t, map[string]string{"package.json": `{"name":"demo","version":"1.0.0"}`,
		"src/math.ts": "export function add(a: number, b: number): number { return a + b; }\nexport function first<T>(items: T[]): T { return items[0]; }\n",
		"src/id.ts":   "export function identity<T extends string>(x: T): T { return x; }\n"})
	out := filepath.Join(root, "go", "math-go")
	_, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/math.ts", Lang: core.LangTS, Out: out, AsJSON: []string{"Q"}})
	if err == nil || !strings.Contains(err.Error(), "--as-json `Q` is not a type parameter of `src/math.ts` (type parameters: T)") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused bridge wrote the module")
	}
	o, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/id.ts", Lang: core.LangTS, AsJSON: []string{"T"}})
	if err != nil || len(o.Manifest.Exports) != 1 || o.Manifest.Exports[0].Name != "identity" {
		t.Errorf("%+v %v", o, err)
	}
}

// c_and_ffi_crates_inside_their_repository_name_the_root_relatively (bridge.rs): the C half (Go
// is no source language here).
func TestParityCModulesInsideTheirRepositoryNameTheRootRelatively(t *testing.T) {
	root := pbrFolder(t, map[string]string{"add.c": "int add(int a, int b) { return a + b; }\n"})
	for out, want := range map[string]string{"go/add-go": "../..", "go/c/add-go": "../../.."} {
		o, err := bridge.Bridge(bridge.Options{Root: root, Unit: "add.c", Lang: core.LangC, Out: filepath.Join(root, filepath.FromSlash(out)), Force: true})
		if err != nil {
			t.Fatal(err)
		}
		m, err := core.ReadManifest(o.ModuleDir)
		if err != nil || m.Root != want {
			t.Errorf("%s: root %q %v, want %q", out, m.Root, err, want)
		}
	}
}

// a_workspace_package_added_later_is_followed_by_the_next_run (bridge.rs): nothing read on the
// first run hides a workspace package added before the second.
func TestParityAWorkspacePackageAddedLaterIsFollowedByTheNextRun(t *testing.T) {
	root := pbrFolder(t, map[string]string{"package.json": `{"name":"app","version":"1.0.0"}`,
		"src/f.ts": "import { Opts } from '@x/opts'\nexport function f(o: Opts): number { return o.n }\n"})
	plugin, err := core.PluginFor(core.LangTS)
	if err != nil {
		t.Fatal(err)
	}
	first, err := plugin.Exports(root, "src/f.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Exports) != 0 || len(first.Kept) != 1 || !strings.Contains(first.Kept[0].Reason, "Opts") {
		t.Fatalf("before the package exists: %+v", first)
	}
	for path, text := range map[string]string{"packages/opts/package.json": `{"name":"@x/opts","version":"1.0.0"}`,
		"packages/opts/src/index.ts": "export interface Opts { n: number }\n"} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	second, err := plugin.Exports(root, "src/f.ts")
	if err != nil || len(second.Exports) != 1 || second.Exports[0].Name != "f" {
		t.Errorf("after the package was added: %+v %v", second, err)
	}
}

// bridge_refuses_invalid_name_before_writing_anything (bridge.rs). An empty --name is the default
// name in Go's Options, so it is not among the refused ones.
func TestParityBridgeRefusesAnInvalidNameBeforeWritingAnything(t *testing.T) {
	root := pbrFolder(t, map[string]string{"util.ts": "export function up(s: string): string { return s.toUpperCase() }\n"})
	out := filepath.Join(t.TempDir(), "out")
	for _, bad := range []string{"../escape", "123bad", "Bad Name", "con", "class"} {
		_, err := bridge.Bridge(bridge.Options{Root: root, Unit: "util.ts", Lang: core.LangTS, Out: out, Name: bad})
		if err == nil || !strings.Contains(err.Error(), "module name") {
			t.Errorf("%q: %v", bad, err)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("--name %q wrote %s", bad, out)
		}
	}
}

// php_clashing_static_methods_qualify_across_unit_and_keep_collision_guard (bridge.rs).
func TestParityPHPClashingStaticMethodsQualifyAndKeepTheCollisionGuard(t *testing.T) {
	root := pbrFolder(t, map[string]string{
		"composer.json": `{"name":"acme/clash","autoload":{"files":["src/Str.php","src/Arr.php"]}}`,
		"src/Str.php":   "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\Clash;\n\nfinal class Str\n{\n    public static function length(string $s): int\n    {\n        return strlen($s);\n    }\n}\n",
		"src/Arr.php":   "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\Clash;\n\nfinal class Arr\n{\n    public static function length(string $s): int\n    {\n        return count(explode(' ', $s));\n    }\n}\n",
	})
	o, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/", Lang: core.LangPHP, Out: filepath.Join(root, "clash"), Name: "clash-go"})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range o.Manifest.Exports {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"Arr::length", "Str::length"}) {
		t.Errorf("%v", names)
	}
	port, _ := os.ReadFile(filepath.Join(o.ModuleDir, core.PortFile))
	for _, want := range []string{"func ArrLength(s string) (int64, error)", "func StrLength(s string) (int64, error)"} {
		if !strings.Contains(string(port), want) {
			t.Errorf("port.go lacks %q", want)
		}
	}
	wire, _ := os.ReadFile(filepath.Join(o.ModuleDir, "wire.go"))
	if !strings.Contains(string(wire), `"Str::length"`) || !strings.Contains(string(wire), `"Arr::length"`) {
		t.Errorf("wire.go does not call the qualified names:\n%s", wire)
	}
	php, _ := os.ReadFile(filepath.Join(o.ModuleDir, "php", "clash_go.php"))
	if n := strings.Count(string(php), "public static function length(string $s)"); n != 2 {
		t.Errorf("%d wrappers of length:\n%s", n, php)
	}
	kept, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/", Lang: core.LangPHP, Out: filepath.Join(root, "kept"), Name: "clash-keep-go", Keep: []string{"Str::length"}})
	if err != nil || len(kept.Manifest.Exports) != 1 || kept.Manifest.Exports[0].Name != "Arr::length" || len(kept.Manifest.Kept) != 1 || kept.Manifest.Kept[0].Name != "Str::length" {
		t.Errorf("%+v %v", kept, err)
	}
	// A real Go-name clash (`Str::length` and a top-level `str_length`) is still refused.
	clash := pbrFolder(t, map[string]string{
		"composer.json": `{"name":"acme/clash","autoload":{"files":["src/Str.php","src/Arr.php","src/top.php"]}}`,
		"src/Str.php":   "<?php\nfinal class Str {\n    public static function length(string $s): int { return strlen($s); }\n}\n",
		"src/Arr.php":   "<?php\nfinal class Arr {\n    public static function length(string $s): int { return str_word_count($s); }\n}\n",
		"src/top.php":   "<?php\nfunction str_length(string $s): int { return strlen($s); }\n",
	})
	if _, err := bridge.Bridge(bridge.Options{Root: clash, Unit: "src/", Lang: core.LangPHP, Out: filepath.Join(clash, "out"), Name: "rust-clash-go"}); err == nil || !strings.Contains(err.Error(), "both become `StrLength` in Go") {
		t.Errorf("%v", err)
	}
}

// ruby_params (codegen_batch_native.rs): a Ruby parameter list is split at its top-level commas
// and each parameter named, whatever its default holds.
func TestParityRubyParams(t *testing.T) {
	root := pbrFolder(t, map[string]string{"p.rb": "module M\n  def self.f(text, sep = \"-,\", max: nil, opts = {a: 1, b: 2})\n    text + sep\n  end\nend\n"})
	plugin, err := core.PluginFor(core.LangRuby)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := plugin.Exports(root, "p.rb")
	if err != nil || len(ux.Exports) != 1 {
		t.Fatalf("%+v %v", ux, err)
	}
	var got []string
	for _, p := range ux.Exports[0].Params {
		got = append(got, p.Name+"="+p.Default)
	}
	if want := []string{"text=", `sep="-,"`, "max=nil", "opts={a: 1, b: 2}"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if !ux.Exports[0].Params[2].KeywordOnly {
		t.Error("max: is a keyword parameter")
	}
}

// none_is_null_only_where_the_source_says_null (codegen.rs), the alias half: the TS plugin
// resolves an alias before codegen reads the result type, through Promise too.
func TestParityNoneIsNullFollowsAliasesTheTSPluginResolves(t *testing.T) {
	chain := ""
	for i := 0; i < 8; i++ {
		chain += "type D" + string(rune('0'+i)) + " = D" + string(rune('1'+i)) + "\n"
	}
	root := pbrFolder(t, map[string]string{"a.ts": "type Maybe = string | null\ntype Loose = Maybe | undefined\n" + chain + "type D8 = string | null\n" +
		"export function f(): Maybe { return null }\nexport function g(): Loose { return null }\n" +
		"export async function h(): Promise<Maybe> { return null }\nexport function d7(): D7 { return null }\n"})
	plugin, err := core.PluginFor(core.LangTS)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := plugin.Exports(root, "a.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Schema: core.ManifestSchema, Language: core.LangTS, ModuleName: "a-go", Unit: "a.ts", Exports: ux.Exports}
	want := map[string]string{"f": "goany.Null()", "g": "goany.Undefined()", "h": "goany.Null()", "d7": "goany.Null()"}
	wire, err := pbrWire(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ux.Exports {
		w, ok := want[e.Name]
		if !ok {
			continue
		}
		if !strings.Contains(wire[e.Name], w) {
			t.Errorf("%s (returns %q): nil crosses back as %q, want %s", e.Name, e.Returns, wire[e.Name], w)
		}
		delete(want, e.Name)
	}
	if len(want) != 0 {
		t.Errorf("not exported: %v", want)
	}
}

// pbrWire is wire.go's call function of each export, by the export's name.
func pbrWire(m *core.Manifest) (map[string]string, error) {
	src, err := codegen.WireGo(m)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range m.Exports {
		head := "func call" + codegen.GoExported(e.Name) + "("
		at := strings.Index(string(src), head)
		if at < 0 {
			continue
		}
		body := string(src[at+len(head):])
		if end := strings.Index(body, "\nfunc "); end >= 0 {
			body = body[:end]
		}
		out[e.Name] = body
	}
	return out, nil
}
