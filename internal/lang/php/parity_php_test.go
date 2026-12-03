package php

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// The `#[cfg(test)]` tests of rust-anything's src/lang/php.rs that php_test.go does not already
// port, one Go test each. A reference `prototype` is a Decl's target and its parameter list.

const refSrc = `<?php
declare(strict_types=1);
namespace App\Text;
use App\Util\Str;
use GuzzleHttp\Client;
use Symfony\Component\Yaml\Yaml;
require_once __DIR__ . '/helpers.php';

/**
 * @param string $s
 * @param list<string> $stop
 * @return string
 */
function slugify(string $s, $stop = [], string $sep = '-', ?int $max = null): string {
    if ($s === '') { throw new \InvalidArgumentException("empty"); }
    $x = intdiv(7, 2) % 3;
    return strtolower(preg_replace('/(?<=a)b/u', $sep, $s));
}

function words($text) { foreach (explode(' ', $text) as $w) { yield $w; } }

final class Words extends Base {
    public static function count(string $s, int ...$rest): int { return str_word_count($s); }
    public static function scale($x, float $factor = 1.5) { return $x * $factor; }
    private static function hidden() {}
    public function instance() {}
}
eval('1;');
`

func prototypes(decls []Decl) []string {
	out := []string{}
	for _, d := range decls {
		out = append(out, d.Target()+"("+d.Params+")")
	}
	return out
}

func readFns(path, src string) []lang.Fn {
	fns, _ := Read(path, []byte(src))
	return fns
}

func TestParityFindsFunctionsAndStaticMethods(t *testing.T) {
	fns, decls := Read("src/Text/slug.php", []byte(refSrc))
	want := []string{
		`App\Text\slugify(string $s, $stop = [], string $sep = '-', ?int $max = null)`,
		`App\Text\words($text)`,
		`App\Text\Words::count(string $s, int ...$rest)`,
		`App\Text\Words::scale($x, float $factor = 1.5)`,
	}
	if got := prototypes(decls); !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	var types []string
	for _, p := range fns[0].Params {
		types = append(types, p.TSType)
	}
	if !reflect.DeepEqual(types, []string{"string", "string[]", "string", "int | undefined"}) || fns[0].Returns != "string" || fns[0].Blocker != "" {
		t.Errorf("slugify: %v %+v", types, fns[0])
	}
	if !strings.Contains(fns[1].Blocker, "generator") || !strings.Contains(fns[2].Blocker, "...$args") {
		t.Errorf("words %q, count %q", fns[1].Blocker, fns[2].Blocker)
	}
	if fns[3].Params[1].TSType != "number" || !strings.Contains(fns[3].Blocker, "cannot replace the file") {
		t.Errorf("scale: %+v", fns[3])
	}
}

func TestParityAClassIsBridgedOnlyWhenItsPublicMembersAreStaticMethods(t *testing.T) {
	sources := map[string]string{
		"src/Pure.php":       "<?php\nnamespace App;\nfinal class Pure {\n    public static function a(int $x): int { return $x; }\n    private static function helper(): int { return 1; }\n    private function hidden(): void {}\n}\n",
		"src/Blend.php":      "<?php\nnamespace App;\nfinal class Blend {\n    public static function b(int $x): int { return $x; }\n    public function c(): string { return 'c'; }\n}\n",
		"src/Consts.php":     "<?php\nnamespace App;\nfinal class Consts {\n    public const LIMIT = 3;\n    public static function d(int $x): int { return min($x, self::LIMIT); }\n}\n",
		"src/Child.php":      "<?php\nnamespace App;\nfinal class Child extends Pure {\n    public static function e(): int { return 1; }\n}\n",
		"src/Gen.php":        "<?php\nnamespace App;\nfinal class Gen {\n    public static function g(): \\Generator { yield 1; }\n    public static function h(int $x): int { return $x; }\n}\n",
		"src/Def.php":        "<?php\nnamespace App;\nfinal class Def {\n    private const LIMIT = 3;\n    public static function f(int $x = self::LIMIT): int { return $x; }\n}\n",
		"src/Uses.php":       "<?php\nnamespace App;\nfinal class Uses {\n    use Helper;\n    public static function i(): int { return 1; }\n}\n",
		"src/Props.php":      "<?php\nnamespace App;\nfinal class Props {\n    public static $cache = 1;\n    public static function k(): int { return 1; }\n}\n",
		"src/Impl.php":       "<?php\nnamespace App;\nfinal class Impl implements Marker {\n    public static function l(): int { return 1; }\n}\n",
		"src/Guarded.php":    "<?php\nnamespace App;\nfinal class Guarded {\n    protected const LIMIT = 3;\n    protected int $cache = 1;\n    protected function hidden(): void {}\n    public static function m(): int { return 1; }\n}\n",
		"src/Cache.php":      "<?php\nnamespace App;\nfinal class Cache {\n    private static $seen = 0;\n    public static function n(): int { return 1; }\n}\n",
		"src/Field.php":      "<?php\nnamespace App;\nfinal class Field {\n    public int $x = 1;\n    public static function o(): int { return 1; }\n}\n",
		"src/Extensible.php": "<?php\nnamespace App;\nclass Extensible {\n    public static function p(): int { return 1; }\n}\n",
	}
	by := map[string]string{}
	for file, src := range sources {
		for _, f := range readFns(file, src) {
			by[f.Name] = f.Blocker
		}
	}
	for name, want := range map[string]string{
		"a": "", "b": "instance methods", "d": "public constants", "e": "extends or implements",
		"g": "Generator", "h": "has a method that stays in PHP", "f": "names a class constant",
		"i": "uses a trait", "k": "static properties", "l": "extends or implements", "m": "",
		"n": "static properties", "o": "public properties", "p": "is not final",
	} {
		got, ok := by[name]
		switch {
		case !ok:
			t.Errorf("no %s", name)
		case want == "" && got != "":
			t.Errorf("%s: %q, want none", name, got)
		case !strings.Contains(got, want):
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestParityAClassWithANonPublicConstructorStays(t *testing.T) {
	for _, src := range []string{
		"<?php final class Ctor { private function __construct() {} public static function f(): int { return 1; } }",
		"<?php final class Ctor { protected function __construct() {} public static function f(): int { return 1; } }",
		"<?php final class Ctor { PRIVATE function __construct() {} PUBLIC static function f(): int { return 1; } }",
	} {
		fns := readFns("src/Ctor.php", src)
		if len(fns) == 0 {
			t.Errorf("%s: nothing read", src)
		}
		for _, f := range fns {
			if !strings.Contains(f.Blocker, "instance methods") {
				t.Errorf("%s: %+v", src, f)
			}
		}
	}
}

func TestParityMixedCaseModifiersAreReadLikeTheirLowercaseSpelling(t *testing.T) {
	fns := readFns("src/Cased.php", "<?php FINAL CLASS Cased { PRIVATE static function hidden(int $x): int { return $x; } PUBLIC STATIC function p(int $x): int { return $x; } }")
	if len(fns) != 1 || fns[0].Name != "p" || fns[0].Blocker != "" {
		t.Fatalf("%+v", fns)
	}
}

func TestParityAReferenceReturningMethodKeepsTheClass(t *testing.T) {
	fns := readFns("src/Ref.php", "<?php final class Ref { public static function &identity(int &$x): int { return $x; } public static function count(int $x): int { return $x; } }")
	if len(fns) != 2 {
		t.Fatalf("%+v", fns)
	}
	for _, f := range fns {
		if !strings.Contains(f.Blocker, "returns by reference") {
			t.Errorf("%+v", f)
		}
	}
}

func blockerOfFirst(t *testing.T, path, src string) string {
	t.Helper()
	fns := readFns(path, src)
	if len(fns) == 0 {
		t.Fatalf("nothing read from %s", src)
	}
	return fns[0].Blocker
}

func TestParityADefaultThatCreatesAnObjectKeepsTheClass(t *testing.T) {
	for _, src := range []string{
		"<?php\nnamespace App;\nuse stdClass as Value;\nfinal class Defaults { public static function f($x = new Value()): mixed { return $x; } }",
		"<?php\nnamespace App;\nfinal class Defaults { public static function f($x = [new \\stdClass()]): mixed { return $x; } }",
	} {
		if b := blockerOfFirst(t, "src/Defaults.php", src); !strings.Contains(b, "creates an object") {
			t.Errorf("%s: %q", src, b)
		}
	}
	for _, src := range []string{
		"<?php\nnamespace App;\nfinal class Defaults { public static function f(string $s = 'new Value()'): string { return $s; } }",
		"<?php\nnamespace App;\nfinal class Defaults { public static function f(string $s = \"first\nnew Value()\nthird\"): string { return $s; } }",
	} {
		if b := blockerOfFirst(t, "src/Defaults.php", src); b != "" {
			t.Errorf("%s: %q", src, b)
		}
	}
}

func TestParityADefaultThatDependsOnTheFileOrLineKeepsTheClass(t *testing.T) {
	for src, name := range map[string]string{
		"<?php final class Loc { public static function f(int $n = __LINE__): int { return $n; } }":       "__LINE__",
		"<?php final class Loc { public static function f(string $p = __FILE__): string { return $p; } }": "__FILE__",
		"<?php final class Loc { public static function f(string $d = __DIR__): string { return $d; } }":  "__DIR__",
		"<?php final class Loc { public static function f(int $n = __line__): int { return $n; } }":       "__LINE__",
	} {
		if b := blockerOfFirst(t, "src/Loc.php", src); !strings.Contains(b, "depends on the file or line") || !strings.Contains(b, name) {
			t.Errorf("%s: %q", src, b)
		}
	}
	for _, src := range []string{
		"<?php final class Loc { public static function f(string $s = '__LINE__'): string { return $s; } }",
		"<?php final class Loc { public static function f(string $s = \"first\n__LINE__\nthird\"): string { return $s; } }",
	} {
		if b := blockerOfFirst(t, "src/Loc.php", src); b != "" {
			t.Errorf("%s: %q", src, b)
		}
	}
}

func TestParityADefaultThatNamesAClassConstantKeepsTheClass(t *testing.T) {
	for _, src := range []string{
		"<?php final class Def { public static function f(int $x = Def::LIMIT): int { return $x; } }",
		"<?php final class Def { public static function f(int $x = Other::LIMIT): int { return $x; } }",
		"<?php final class Def { private const LIMIT = 3; public static function f(int $x = self :: LIMIT): int { return $x; } }",
	} {
		if b := blockerOfFirst(t, "src/Def.php", src); !strings.Contains(b, "class constant") {
			t.Errorf("%s: %q", src, b)
		}
	}
	if b := blockerOfFirst(t, "src/Literal.php", "<?php final class Literal { public static function f(string $s = 'a::b'): string { return $s; } }"); b != "" {
		t.Errorf("a string: %q", b)
	}
}

func TestParityADefaultThatNamesAnImportedConstantKeepsTheClass(t *testing.T) {
	for _, src := range []string{
		"<?php\nnamespace App;\nuse const PHP_INT_MAX as LIMIT;\nfinal class Defaults { public static function f(int $x = LIMIT): int { return $x; } }",
		"<?php\nnamespace App;\nuse const Foo\\{BAR as LIMIT};\nfinal class Defaults { public static function f(int $x = LIMIT): int { return $x; } }",
	} {
		if b := blockerOfFirst(t, "src/Defaults.php", src); !strings.Contains(b, "imported constant (`LIMIT`)") {
			t.Errorf("%s: %q", src, b)
		}
	}
	for _, src := range []string{
		"<?php\nnamespace App;\nfinal class Defaults { public static function f(int $x = PHP_INT_MAX): int { return $x; } }",
		"<?php\nnamespace App;\nuse const PHP_INT_MAX as LIMIT;\nfinal class Defaults { public static function f(string $s = 'LIMIT'): string { return $s; } }",
	} {
		if b := blockerOfFirst(t, "src/Defaults.php", src); b != "" {
			t.Errorf("%s: %q", src, b)
		}
	}
}

func TestParityAClassFileMustBeReplaceableAsAWhole(t *testing.T) {
	for _, src := range []string{
		"<?php final class A { public static function a(): int { return 1; } } final class B { public function b(): int { return 2; } }",
		"<?php define('LIMIT', 3); final class A { public static function a(): int { return 1; } }",
		"<?php function helper(): int { return 1; } final class A { public static function a(): int { return 1; } }",
		"<?php declare(ticks=1) { require 'bootstrap.php'; } final class A { public static function a(): int { return 1; } }",
	} {
		found := false
		for _, f := range readFns("src/A.php", src) {
			found = found || (f.Name == "a" && strings.Contains(f.Blocker, "cannot replace the file"))
		}
		if !found {
			t.Errorf("%s: %+v", src, readFns("src/A.php", src))
		}
	}
	clean := readFns("src/A.php", "<?php declare(strict_types=1); final class A { public static function a(): int { return 1; } }")
	if len(clean) != 1 || clean[0].Name != "a" || clean[0].Blocker != "" {
		t.Errorf("%+v", clean)
	}
}

func TestParityADefaultThatEndsInAParenthesisKeepsTheOuterParenthesis(t *testing.T) {
	_, decls := Read("src/Def.php", []byte("<?php final class Def { public static function size(array $xs = array()): int { return count($xs); } }"))
	if got := prototypes(decls); !reflect.DeepEqual(got, []string{"Def::size(array $xs = array())"}) {
		t.Errorf("%q", got)
	}
}

func TestParityResolvesImportNamesFromAGroupUse(t *testing.T) {
	facts := scan("<?php\nnamespace App;\nuse Vendor\\Library\\{One, Two as Alias, function helpers\\trim_value};\nuse Other\\Three;\n")
	if facts.ParseErrors != 0 {
		t.Errorf("parse errors %d", facts.ParseErrors)
	}
	var specs []string
	for _, i := range facts.Imports {
		specs = append(specs, i.Specifier)
	}
	want := []string{`Vendor\Library\One`, `Vendor\Library\Two`, `Vendor\Library\helpers\trim_value`, `Other\Three`}
	if !reflect.DeepEqual(specs, want) {
		t.Errorf("%q", specs)
	}
}

func TestParityScansImportsAndRisks(t *testing.T) {
	facts := scan(refSrc)
	var specs []string
	for _, i := range facts.Imports {
		specs = append(specs, i.Specifier)
	}
	if want := []string{`App\Util\Str`, `GuzzleHttp\Client`, `Symfony\Component\Yaml\Yaml`, "./helpers.php"}; !reflect.DeepEqual(specs, want) {
		t.Errorf("imports %q", specs)
	}
	for _, r := range []risks.Risk{risks.Exceptions, risks.RegexSyntax, risks.DivisionSemantics, risks.Generators,
		risks.ClassInheritance, risks.DynamicCode, risks.StringOffsets} {
		if _, ok := facts.Risks[r]; !ok {
			t.Errorf("no %v in %v", r, facts.Risks)
		}
	}
	if got := packageOf(`GuzzleHttp\Client`); got != "guzzlehttp/guzzle" {
		t.Errorf("%q", got)
	}
	if got := packageOf(`Symfony\Component\HttpFoundation\Request`); got != "symfony/http-foundation" {
		t.Errorf("%q", got)
	}
	if got, ok := pcreBody("'#a+#i'"); !ok || got != "a+" {
		t.Errorf("%q %v", got, ok)
	}
	if got, ok := pcreBody("'{x}u'"); !ok || got != "x" {
		t.Errorf("%q %v", got, ok)
	}
}

func TestParityReadsComposer(t *testing.T) {
	root := t.TempDir()
	text := `{"name": "acme/tool", "require": {"php": ">=8.1", "ext-json": "*", "guzzlehttp/guzzle": "^7"},
               "require-dev": {"phpunit/phpunit": "^10"}, "autoload": {"psr-4": {"Acme\\": "src/"}},
               "autoload-dev": {"psr-4": {"Acme\\Tests\\": "tests/"}}}`
	if err := os.WriteFile(filepath.Join(root, "composer.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := discover(root)
	if err != nil {
		t.Fatal(err)
	}
	p := ws.Packages[0]
	if p.Name != "acme/tool" || !reflect.DeepEqual(p.Deps, []string{"guzzlehttp/guzzle"}) || !reflect.DeepEqual(p.DevDeps, []string{"phpunit/phpunit"}) || p.SrcRoot != "src" {
		t.Errorf("%+v", p)
	}
	ns, _ := ownNamespaces.Load(namespaceKey(p))
	if !reflect.DeepEqual(ns, []string{"Acme", `Acme\Tests`}) {
		t.Errorf("namespaces %v", ns)
	}
}

func TestParityABuiltinTypeSurvivesANullableMarkAndAUnionOrIntersection(t *testing.T) {
	for _, plain := range []string{"int", "?int", "INT", "string | null", "int|string", "int&string", "(int|string)", "?array", "mixed", "true|false", "void", "never"} {
		if !plainType(plain) {
			t.Errorf("%q is plain", plain)
		}
	}
	for _, known := range []string{"User", `\App\User`, "(A&B)|null", "int|User"} {
		if plainType(known) {
			t.Errorf("%q is not plain", known)
		}
	}
}

func TestParityABareArrayIsArrayIterableOrNullAndNothingElse(t *testing.T) {
	for _, bare := range []string{"array", "?array", "iterable", "iterable|null", "NULL", "?ITERABLE"} {
		if !bareArray(bare) {
			t.Errorf("%q is bare", bare)
		}
	}
	for _, typed := range []string{"array<string>", "array|string", "int", "User"} {
		if bareArray(typed) {
			t.Errorf("%q is not bare", typed)
		}
	}
}

func TestParityALiteralDefaultNamesItsDialectType(t *testing.T) {
	for in, want := range map[string]string{
		"'-'": "string", `"x"`: "string", "'0'": "string", "TRUE": "boolean", "false": "boolean",
		"0": "int", "-3": "int", "1.5": "number", "[]": "unknown[]", "self::X": "", "PHP_EOL": "",
	} {
		if got := literalType(in); got != want {
			t.Errorf("literalType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParityADefaultInParenthesesKeepsItsParentheses(t *testing.T) {
	_, decls := Read("src/pad.php", []byte("<?php\nfunction pad(string $s, $opts = array()) { return $s; }\n"))
	if got := prototypes(decls); !reflect.DeepEqual(got, []string{"pad(string $s, $opts = array())"}) {
		t.Errorf("%q", got)
	}
}

func TestParityUniqueStaticMethodKeepsBareNameWhileClashesQualify(t *testing.T) {
	strSrc := "<?php\nnamespace Acme\\Clash;\nfinal class Str {\n    public static function length(string $s): int { return strlen($s); }\n    public static function count(string $s): int { return strlen($s); }\n}\n"
	arrSrc := "<?php\nnamespace Acme\\Clash;\nfinal class Arr {\n    public static function length(string $s): int { return str_word_count($s); }\n}\n"
	fnNames := func(fns []lang.Fn) []string {
		var out []string
		for _, f := range fns {
			out = append(out, f.Name)
		}
		return out
	}
	single, sd := Read("src/Str.php", []byte(strSrc))
	if got := fnNames(single); !reflect.DeepEqual(got, []string{"length", "count"}) {
		t.Fatalf("%v", got)
	}
	arr, ad := Read("src/Arr.php", []byte(arrSrc))
	combined, cd := append(single, arr...), append(sd, ad...)
	QualifyClashing(combined, cd)
	if got := fnNames(combined); !reflect.DeepEqual(got, []string{"Str::length", "count", "Arr::length"}) {
		t.Errorf("%v", got)
	}
	f1, d1 := Read("src/funcs.php", []byte("<?php\nfunction normalize(string $s): string { return $s; }\n"))
	f2, d2 := Read("src/Text.php", []byte("<?php\nfinal class Text {\n    public static function normalize(string $s): string { return $s; }\n}\n"))
	mixed, md := append(f1, f2...), append(d1, d2...)
	QualifyClashing(mixed, md)
	if got := fnNames(mixed); !reflect.DeepEqual(got, []string{"normalize", "Text::normalize"}) {
		t.Errorf("%v", got)
	}
}

func TestParityAPhpdocTypeWithASpaceKeepsItsArguments(t *testing.T) {
	for in, want := range map[string][2]string{
		"array<string, int> $counts":  {"array<string, int>", "$counts"},
		"?int $x":                     {"?int", "$x"},
		"array{a: int, b: string} $x": {"array{a: int, b: string}", "$x"},
		"string":                      {"string", ""},
	} {
		typ, rest, ok := typeAndRest(in)
		if !ok || typ != want[0] || rest != want[1] {
			t.Errorf("typeAndRest(%q) = %q %q %v", in, typ, rest, ok)
		}
	}
	if _, _, ok := typeAndRest("   "); ok {
		t.Error("a blank tag has a type")
	}
	if got := ToTS("array<string, int>"); got != "Record<string, int>" {
		t.Errorf("%q", got)
	}
}

func TestParityAComposerJSONWithAByteOrderMarkIsRead(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "composer.json"), []byte("\uFEFF{\"name\":\"acme/demo\",\"require\":{\"guzzlehttp/guzzle\":\"^7\"},\"autoload\":{\"psr-4\":{\"Acme\\\\\":\"src/\"}}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := discover(root)
	if err != nil {
		t.Fatal(err)
	}
	p := ws.Packages[0]
	ns, _ := ownNamespaces.Load(namespaceKey(p))
	if p.Name != "acme/demo" || !reflect.DeepEqual(p.Deps, []string{"guzzlehttp/guzzle"}) || p.SrcRoot != "src" || !reflect.DeepEqual(ns, []string{"Acme"}) {
		t.Fatalf("%+v %v", p, ns)
	}
}
