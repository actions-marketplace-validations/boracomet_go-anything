package boundaries

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/syntax"
)

func scanOne(t *testing.T, lang core.Lang, g syntax.Grammar, source, name string, params ...string) Function {
	t.Helper()
	e := core.Export{Name: name}
	for _, p := range params {
		e.Params = append(e.Params, core.Param{Name: p})
	}
	out, err := Scan(lang, g, []byte(source), []core.Export{e})
	if err != nil {
		t.Fatal(err)
	}
	return out[name]
}

func keysOf(f Function) []string {
	var out []string
	for _, c := range f.Constants {
		out = append(out, c.Key())
	}
	return out
}

// Each language: an operator with a constant of the file, a negative literal, a switch or a
// match, an equality with a string, and whatever else the language compares with.
func TestScanEveryLanguage(t *testing.T) {
	for _, c := range []struct {
		lang         core.Lang
		grammar      syntax.Grammar
		source, name string
		params, want []string
	}{
		{core.LangTS, syntax.TypeScript, "const FREE = 7_350;\nexport function f(a: number, s: string): number { const b = a; if (a >= FREE || -1.5 < (a)) return g(a, 1); switch (s) { case \"x\": return 1; case 'y': return 2 } if ([\"p\",\"q\"].includes(s) || s.length > 80) return 0; return s === `t` ? 1 : 2 }\nconst g = (x: number) => x > 3 ? 1 : 2;\n", "f", []string{"a", "s"}, []string{"a = 7350", "a = -1.5", "a = 3", `s = "x"`, `s = "y"`, `s = "p"`, `s = "q"`, "the length of s = 80", `s = "t"`}},
		{core.LangPython, syntax.Python, `FREE = 7_350
LIM: float = -1.5
def f(a, s: str = "z"):
    b = a
    if 0 < a <= FREE: return g(a, k=s)
    if s in ("p", 'q') or s == "r": return 1
    if len(s) > 80: return 0
    match s:
        case "x" | "y": return 2
        case 3: return 1
        case -4: return 1
        case _: return 1
    return a if a != 4 else 0
`, "f", []string{"a", "s"}, []string{"a = 0", "a = 7350", `s = "p"`, `s = "q"`, `s = "r"`, "the length of s = 80", `s = "x"`, `s = "y"`, "s = 3", "s = -4", "a = 4"}},
		{core.LangC, syntax.C, `#define FREE 7350
static const int LIM = 7351;
enum { A = 5 };
int f(int a, const char *s) { int b = a; if (a >= FREE || a < -2) return g(a); switch (a) { case 3: return 1; case 'x': return 2; } return a == LIM ? 1 : 0; }
`, "f", []string{"a", "s"}, []string{"a = 7350", "a = -2", "a = 3", "a = 120", "a = 7351"}},
		{core.LangRuby, syntax.Ruby, `FREE = 7_350
module M
  def self.f(a, s = "z", k: 1)
    return g(a) if a >= FREE && a < -2
    case s
    when "x", "y" then 1
    when 3 then 4
    end
    if s == 'r' then 2 end
    s.length > 80
  end
end
def h(a)
  a > 1
end
`, "f", []string{"a", "s"}, []string{"a = 7350", "a = -2", `s = "x"`, `s = "y"`, "s = 3", `s = "r"`, "the length of s = 80"}},
		{core.LangJava, syntax.Java, `class A { static final int FREE = 7_350; static final long L = 5L;
 static int f(int a, String s) { int b = a; if (a >= FREE || a < -2) return g(a); switch (s) { case "x": return 1; case "y", "z": return 2; } if (s.equals("r") || "q".equals(s)) return 1; return switch (a) { case 3 -> 1; default -> 2; }; } }
`, "f", []string{"a", "s"}, []string{"a = 7350", "a = -2", `s = "x"`, `s = "y"`, `s = "z"`, `s = "r"`, `s = "q"`, "a = 3"}},
		{core.LangKotlin, syntax.Kotlin, `const val FREE = 7_350
fun f(a: Int, s: String): Int { val b = a; if (a >= FREE || a < -2) return g(a)
 if (s == "r") return 1
 if (s in listOf("p")) return 2
 return when (s) { "x", "y" -> 1
  else -> when { a > 3 -> 1
   else -> 2 } } }
`, "f", []string{"a", "s"}, []string{"a = 7350", "a = -2", `s = "r"`, `s = "p"`, `s = "x"`, `s = "y"`, "a = 3"}},
		{core.LangPHP, syntax.PHP, `<?php
const FREE = 7_350;
define('LIM', 9);
class K { const Z = 4; }
function f(int $a, string $s = 'z') { $b = $a; if ($a >= FREE || $a < -2 || $a > LIM || $a > self::Z) return g($a); switch ($s) { case 'x': return 1; } if ($s === "r") return 2; return match($s) { 'm', "n" => 1, default => 2 }; }
`, "f", []string{"a", "s"}, []string{"a = 7350", "a = -2", "a = 9", "a = 4", `s = "x"`, `s = "r"`, `s = "m"`, `s = "n"`}},
		{core.LangCSharp, syntax.CSharp, `static class A { const int FREE = 7_350; public static int F(int a, string s) { var b = a; if (a >= FREE || a < -2) return G(a); switch (s) { case "x": return 1; } if (s == "r") return 2; if (a is > 5 or 6) return 3; return s switch { "m" => 1, _ => 2 }; } }
`, "F", []string{"a", "s"}, []string{"a = 7350", "a = -2", `s = "x"`, `s = "r"`, "a = 5", "a = 6", `s = "m"`}},
		{core.LangPowerShell, syntax.PowerShell, `$Free = 7350
$script:Lim = 9
function Get-Fee { param([int]$A, [string]$S = 'z') 
 $b = $A
 if ($A -ge $Free -or $A -lt -2 -or $A -gt $script:Lim) { return Get-G $A }
 switch ($S) { 'x' { 1 } "y" { 2 } default { 3 } }
 if ($S -eq 'r') { return 1 }
}
function H($a) { $a -gt 1 }
`, "Get-Fee", []string{"A", "S"}, []string{"A = 7350", "A = -2", "A = 9", `S = "x"`, `S = "r"`}},
		{core.LangSwift, syntax.Swift, `let FREE = 7_350
public func f(_ a: Int, s: String) -> Int { let b = a; if a >= FREE || a < -2 { return g(a) }
 switch s { case "x", "y": return 1
 default: break }
 if s == "r" { return 2 }
 guard a > 3 else { return 1 }
 return 0 }
`, "f", []string{"a", "s"}, []string{"a = 7350", "a = -2", `s = "x"`, `s = "y"`, `s = "r"`, "a = 3"}},
		{core.LangRust, syntax.Rust, `const FREE: i64 = 7_350;
pub fn f(a: i64, s: &str) -> i64 { let b = a; if a >= FREE || a < -2 || a > 5i64 { return g(a); } match s { "x" | "y" => return 1, _ => {} } if s == "r" { return 1; } match a { 3 => 1, 4..=9 => 2, _ => 3 } }
`, "f", []string{"a", "s"}, []string{"a = 7350", "a = -2", "a = 5", `s = "x"`, `s = "y"`, `s = "r"`, "a = 3", "a = 4", "a = 9"}},
	} {
		got := keysOf(scanOne(t, c.lang, c.grammar, c.source, c.name, c.params...))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.lang, got, c.want)
		}
	}
}

func TestScanTypeScript(t *testing.T) {
	for _, c := range []struct{ name, source, want string }{
		{"a comment and a string are not code", "export function f(a: number, s: string) { /* a >= 5 */ // a > 6\n return g('a >= 7', `a < ${s}`) }", ""},
		{"computed constants", "const DAY = 24 * 60 * 60; const LIMITS = DAY * 2 - 1;\nexport function f(a: number) { return a > LIMITS }", "a = 172799"},
		{"a constant declared twice has no value", "let N = 5; N = 6;\nexport function f(a: number) { return a > N }", ""},
		{"a local hides the file's constant", "const N = 5;\nexport function f(a: number) { const N = 9; return a > N }", "a = 9"},
		{"a parameter that is changed is not the argument any more", "export function f(a: number) { a = a * 2; return a > 9 }", " = 9"},
		{"a parameter that is counted up", "export function f(a: number) { a++; return a > 9 }", " = 9"},
		{"a copy of the parameter", "export function f(a: number) { const n = a; return n > 9 }", "a = 9"},
		{"a helper gets the argument", "const big = (x: number) => x >= 50;\nexport function f(b: number, a: number) { return big(a) }", "a = 50"},
		{"a helper that calls itself", "function g(x: number): number { return x > 3 ? g(x - 1) : x }\nexport function f(a: number) { return g(a) }", "a = 3| = 3"},
		{"a callback's own parameter is not the export's", "export function f(a: number[], s: string) { return a.filter(s => s > 'm') }", ` = "m"`},
		{"a callback reads the outer names", "export function f(a: number, s: string[]) { const MIN = 4; return s.filter(x => a > MIN) }", "a = 4"},
		{"a field", "export function f(a: {total: number}) { return a.total >= 100 && a['kind'] === 'x' }", `a.total = 100|a.kind = "x"`},
		{"a computed side", "export function f(a: number, s: number) { return a * s >= 100 }", " = 100"},
		{"typeof", "export function f(a: unknown) { return typeof a === 'string' }", ""},
		{"a list constant and a set", "const OK = ['p', 'q']; const S = new Set(['r']);\nexport function f(s: string) { return OK.includes(s) || S.has(s) }", `s = "p"|s = "q"|s = "r"`},
		{"a nested switch keeps its labels", "export function f(a: number, s: string) { switch (a) { case 1: switch (s) { case 'x': return 1 } } return 0 }", `a = 1|s = "x"`},
		{"a loop is not a comparison with its list", "export function f(a: number) { for (const k in {x: 1}) { if (k) return 1 } return a }", ""},
		{"escapes", "export function f(s: string) { return s === 'a\\n' || s === '\\u0041' }", `s = "a\n"`},
		{"literals", "export function f(a: number) { return a > 0x10 || a > 1e3 || a > 0.25 || a > 1_000_000 || a > 10n }", "a = 16|a = 1000|a = 0.25|a = 1000000|a = 10"},
		{"a cast", "export function f(a: unknown) { return a! < 2 || (a as number) > 5 }", "a = 2|a = 5"},
	} {
		got := strings.Join(keysOf(scanOne(t, core.LangTS, syntax.TypeScript, c.source, "f", "a", "s")), "|")
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestScanPython(t *testing.T) {
	for _, c := range []struct{ name, source, want string }{
		{"a search in a string", "def f(a, s):\n    return s in 'aeiou'\n", ""},
		{"not in", "def f(a, s):\n    return s not in {'x', 'y'}\n", `s = "x"|s = "y"`},
		{"a keyword argument to a helper", "def g(x, y):\n    return y > 5\ndef f(a, s):\n    return g(1, y=a)\n", "a = 5"},
		{"a docstring and a comment", "def f(a, s):\n    \"\"\"a > 5\"\"\"\n    # a > 6\n    return a\n", ""},
		{"a count is not a length", "def f(a, s):\n    return s.count('x') > 80\n", " = 80"},
		{"a class constant", "class K:\n    TOP = 12\ndef f(a, s):\n    return a > K.TOP\n", "a = 12"},
	} {
		got := strings.Join(keysOf(scanOne(t, core.LangPython, syntax.Python, c.source, "f", "a", "s")), "|")
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestScanCapsTheConstants(t *testing.T) {
	var b strings.Builder
	b.WriteString("def f(a, s):\n    x = a * 2\n    if x > 999: return 1\n")
	for i := range MaxPerFunction + 5 {
		fmt.Fprintf(&b, "    if a == %d: return %d\n", i+10, i)
	}
	f := scanOne(t, core.LangPython, syntax.Python, b.String(), "f", "a", "s")
	if len(f.Constants) != MaxPerFunction || f.Dropped != 6 {
		t.Fatalf("%d constants, %d dropped", len(f.Constants), f.Dropped)
	}
	// The computed comparison, which no case can be held to, is what goes first.
	if slices.Contains(keysOf(f), " = 999") {
		t.Error("a constant compared with no parameter was kept before one that is")
	}
}

func TestHitBy(t *testing.T) {
	src := "export function f(a: number, s: string) { return a >= 7350 || a > 0.1 || s === 'x' || s.length > 3 || a.total > 5 }"
	f := scanOne(t, core.LangTS, syntax.TypeScript, src, "f", "a", "s")
	by := map[string]Constant{}
	for _, c := range f.Constants {
		by[c.Key()] = c
	}
	for _, c := range []struct {
		key, value string
		want       bool
	}{
		{"a = 7350", `7350`, true}, {"a = 7350", `7350.0`, true}, {"a = 7350", `7351`, false}, {"a = 7350", `"7350"`, false},
		{"a = 7350", `{"$float":"7350.0"}`, true}, {"a = 7350", `{"$num":"NaN"}`, false}, {"a = 7350", `1e999999999`, false},
		{"a = 0.1", `0.1`, true}, {"a = 0.1", `0.10000001`, false},
		{`s = "x"`, `"x"`, true}, {`s = "x"`, `"X"`, false},
		{"the length of s = 3", `"abc"`, true}, {"the length of s = 3", `"aé"`, true}, {"the length of s = 3", `"abcd"`, false},
		{"a.total = 5", `{"total":5}`, true}, {"a.total = 5", `{"$object":"O","attrs":{"total":5}}`, true}, {"a.total = 5", `{"total":6}`, false}, {"a.total = 5", `5`, false},
	} {
		k, ok := by[c.key]
		if !ok {
			t.Fatalf("no constant %q in %q", c.key, keysOf(f))
		}
		v, err := jsonv.Parse([]byte(c.value))
		if err != nil {
			t.Fatal(err)
		}
		if k.HitBy(v) != c.want {
			t.Errorf("%s hit by %s: %v", c.key, c.value, !c.want)
		}
	}
}
