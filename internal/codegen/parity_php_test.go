package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/php"
)

// The `#[cfg(test)]` tests of rust-anything's src/codegen_php.rs. The Go wrapper reads where each
// export is declared from the original's files (php.Decl), where the reference keeps a
// `prototype` string in the manifest: each test writes the files the prototypes describe.

// phpUnit writes files under a temporary root and returns the root and a manifest of their
// functions and public static methods, clashing names qualified as `bridge` does.
func phpUnit(t *testing.T, files map[string]string, order ...string) (string, *core.Manifest) {
	t.Helper()
	root := t.TempDir()
	var fns []lang.Fn
	var decls []php.Decl
	for _, rel := range order {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(files[rel]), 0o644); err != nil {
			t.Fatal(err)
		}
		f, d := php.Read(rel, []byte(files[rel]))
		fns, decls = append(fns, f...), append(decls, d...)
	}
	php.QualifyClashing(fns, decls)
	m := &core.Manifest{Unit: "src/Words.php", Language: core.LangPHP, ModuleName: "static-text" + core.ModuleSuffix}
	for _, f := range fns {
		m.Exports = append(m.Exports, f.Export)
	}
	return root, m
}

func phpWrapperOf(t *testing.T, root string, m *core.Manifest) string {
	t.Helper()
	w, err := PHPWrapper(m, root)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestParityQualifiedSplitsNamespacesAndFallsBackToName(t *testing.T) {
	files := map[string]string{
		"src/plain.php":      "<?php\nfunction plain(string $s) { return $s; }\n",
		"src/one.php":        "<?php\nnamespace Text;\nfunction one(string $s) { return $s; }\n",
		"src/several.php":    "<?php\nnamespace Acme\\Text;\nfunction several (string $s) { return $s; }\n",
		"src/StaticText.php": "<?php\nnamespace Acme\\StaticText;\nfinal class Words {\n    public static function count(string $s) { return 1; }\n}\n",
	}
	root, m := phpUnit(t, files, "src/plain.php", "src/one.php", "src/several.php", "src/StaticText.php")
	targets, err := PHPTargets(m, root)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"plain": "plain", "one": `Text\one`, "several": `Acme\Text\several`, "count": `Acme\StaticText\Words::count`} {
		if targets[name] != want {
			t.Errorf("%s: %q, want %q", name, targets[name], want)
		}
	}
	_, decls := php.Read("src/several.php", []byte(files["src/several.php"]))
	if decls[0].Namespace != `Acme\Text` {
		t.Errorf("namespace %q", decls[0].Namespace)
	}
}

func TestParityStaticMethodsAreWrittenAsAClass(t *testing.T) {
	root, m := phpUnit(t, map[string]string{
		"src/Words.php":  "<?php\nnamespace Acme\\StaticText;\nfinal class Words {\n    public static function count(string $text) { return 1; }\n    public static function clamp(int $value) { return $value; }\n}\n",
		"src/text.php":   "<?php\nnamespace Acme\\Text;\nfunction slugify(string $text) { return $text; }\n",
		"src/Global.php": "<?php\nfinal class GlobalWords {\n    public static function globalCount(string $text) { return 1; }\n}\n",
	}, "src/Words.php", "src/text.php", "src/Global.php")
	w := phpWrapperOf(t, root, m)
	for _, want := range []string{
		"namespace Acme\\StaticText {", "namespace Acme\\Text {", "final class Words",
		"public static function count(string $text)", "public static function clamp(int $value)",
		`\GoAnything\NativeStaticTextGo::call('count', [$text]);`, "function slugify(string $text)",
		"namespace {\n    final class GlobalWords",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("no %q in\n%s", want, w)
		}
	}
	if strings.Contains(w, "public static function slugify") || strings.Count(w, "final class Words") != 1 {
		t.Errorf("%s", w)
	}
}

func TestParityAParameterNamedAnswerCannotShadowTheResponse(t *testing.T) {
	root, m := phpUnit(t, map[string]string{"src/bump.php": "<?php\nnamespace Acme;\nfunction bump(int &$answer) { $answer++; return $answer; }\n"}, "src/bump.php")
	w := phpWrapperOf(t, root, m)
	for _, want := range []string{
		`$__response = \GoAnything`,
		`$answer = \GoAnything\Codec::dec($__response['args_after']['answer']);`,
		`::finish($__response);`,
	} {
		if !strings.Contains(w, want) {
			t.Errorf("no %q in\n%s", want, w)
		}
	}
}

func TestParityTheResponseVariableAvoidsEveryParameterName(t *testing.T) {
	root, m := phpUnit(t, map[string]string{"src/bump.php": "<?php\nnamespace Acme;\nfunction bump(int &$__response) { $__response++; return 1; }\n"}, "src/bump.php")
	w := phpWrapperOf(t, root, m)
	for _, want := range []string{
		`$___response = \GoAnything`,
		`$__response = \GoAnything\Codec::dec($___response['args_after']['__response']);`,
		`::finish($___response);`,
	} {
		if !strings.Contains(w, want) {
			t.Errorf("no %q in\n%s", want, w)
		}
	}
}

func TestParityADefaultThatEndsInAParenthesisIsWrittenWhole(t *testing.T) {
	root, m := phpUnit(t, map[string]string{"src/Def.php": "<?php final class Def { public static function size(array $xs = array()): int { return count($xs); } }"}, "src/Def.php")
	if w := phpWrapperOf(t, root, m); !strings.Contains(w, "public static function size(array $xs = array())") {
		t.Errorf("%s", w)
	}
}

func TestParityAMultilineStringDefaultKeepsItsBytes(t *testing.T) {
	root, m := phpUnit(t, map[string]string{"src/Def.php": "<?php final class Def { public static function text(string $s = \"first\nnew Value()\nthird\"): string { return $s; } }"}, "src/Def.php")
	if w := phpWrapperOf(t, root, m); !strings.Contains(w, "public static function text(string $s = \"first\nnew Value()\nthird\")") {
		t.Errorf("%s", w)
	}
	root, m = phpUnit(t, map[string]string{"src/f.php": "<?php function text(string $s = \"first\nnew Value()\nthird\"): string { return $s; }"}, "src/f.php")
	if w := phpWrapperOf(t, root, m); !strings.Contains(w, "function text(string $s = \"first\nnew Value()\nthird\")") {
		t.Errorf("%s", w)
	}
}

func TestParityAStaticMethodTargetIsItsQualifiedCallable(t *testing.T) {
	root, m := phpUnit(t, map[string]string{"src/Words.php": "<?php\nnamespace Acme\\StaticText;\nfinal class Words {\n    public static function count(string $text) { return 1; }\n}\n"}, "src/Words.php")
	targets, err := PHPTargets(m, root)
	if err != nil || targets["count"] != `Acme\StaticText\Words::count` {
		t.Fatalf("%v %v", targets, err)
	}
}

// The Go wrapper writes back the parameters the manifest says the original changes, by name: the
// port's pointer parameters are those same parameters (codegen.Plan), so there is no second list
// to read them from as the reference reads the port's `&mut` parameters.
func TestParityChangedArgumentsAreReadByThePortsMutParameters(t *testing.T) {
	root, m := phpUnit(t, map[string]string{"src/fill.php": "<?php\nfunction fill(array &$a, $b, array &$c) { $a[] = 1; $c[] = 2; }\n"}, "src/fill.php")
	w := phpWrapperOf(t, root, m)
	if !strings.Contains(w, `$a = \GoAnything\Codec::dec($__response['args_after']['a']);`) ||
		!strings.Contains(w, `$c = \GoAnything\Codec::dec($__response['args_after']['c']);`) ||
		strings.Contains(w, `$b = \GoAnything`) {
		t.Errorf("%s", w)
	}
	funcs, err := Plan(m)
	if err != nil {
		t.Fatal(err)
	}
	var mutated []string
	for _, p := range funcs[0].Params {
		if p.Mutated {
			mutated = append(mutated, p.Name)
		}
	}
	if strings.Join(mutated, ",") != "a,c" {
		t.Errorf("the port's pointer parameters: %v", mutated)
	}
}

func TestParityTheWrapperNamesFFIEnableWhenFFIIsRefused(t *testing.T) {
	root, m := phpUnit(t, map[string]string{"src/pad.php": "<?php\nfunction pad(string $s) { return $s; }\n"}, "src/pad.php")
	w := phpWrapperOf(t, root, m)
	if !strings.Contains(w, "} catch (\\FFI\\Exception $e) {") || !strings.Contains(w, "ffi.enable") {
		t.Fatalf("%s", w)
	}
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php is not installed: the lint half needs it")
	}
	file := filepath.Join(t.TempDir(), "pad.php")
	if err := os.WriteFile(file, []byte(w), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("php", "-l", file).CombinedOutput(); err != nil {
		t.Fatalf("%v %s\n%s", err, out, w)
	}
}

func TestParityClashingStaticMethodsKeepBarePHPNamesAndWriteBackRightByRefParam(t *testing.T) {
	root, m := phpUnit(t, map[string]string{
		"src/First.php":  "<?php\nnamespace Acme\\Clash;\nfinal class First {\n    public static function fill(array &$a, int $n) { $a[] = $n; }\n}\n",
		"src/Second.php": "<?php\nnamespace Acme\\Clash;\nfinal class Second {\n    public static function fill(int $n, array &$b) { $b[] = $n; }\n}\n",
	}, "src/First.php", "src/Second.php")
	w := phpWrapperOf(t, root, m)
	if strings.Count(w, "public static function fill(") != 2 {
		t.Errorf("%s", w)
	}
	for _, want := range []string{
		"call('First::fill', [$a, $n])", `$a = \GoAnything\Codec::dec($__response['args_after']['a']);`,
		"call('Second::fill', [$n, $b])", `$b = \GoAnything\Codec::dec($__response['args_after']['b']);`,
	} {
		if !strings.Contains(w, want) {
			t.Errorf("no %q in\n%s", want, w)
		}
	}
	targets, err := PHPTargets(m, root)
	if err != nil || targets["First::fill"] != `Acme\Clash\First::fill` || targets["Second::fill"] != `Acme\Clash\Second::fill` {
		t.Errorf("%v %v", targets, err)
	}
}
