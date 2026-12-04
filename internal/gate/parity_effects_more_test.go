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

// Ports of the rows of rust-anything's tests/unobserved_effects.rs for Java, Kotlin, C# and
// PowerShell, which became source languages after parity_effects_langs_test.go was written, and
// the Go rows, whose counterpart here is Rust (go-anything has Rust where rust-anything has Go as a
// source language). The helpers are parity_effects_test.go's.

func TestParityEffectsJavaBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangJava, "M.java", "package com.example;\nimport java.util.*;\npublic final class M {\n"+
		"public static void sortInPlace(List<Integer> xs) { Collections.sort(xs); }\n"+
		"public static int grow(List<Integer> xs) { xs.add(1); return xs.size(); }\n"+
		"public static int shout(int n) { System.out.println(n); return n; }\n"+
		"public static int warn(int n) { System.err.println(n); return n; }\n"+
		"public static int twice(int n) { return n * 2; }\n}\n")
	pxWantBridged(t, "M.java", exports, kept, "sortInPlace", "grow", "shout", "twice")
	pxWantKept(t, "M.java", kept, [][2]string{{"warn", "prints"}})
}

func TestParityEffectsKotlinBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangKotlin, "M.kt", "package acme\n"+
		"fun sortInPlace(xs: MutableList<Int>) { xs.sort() }\n"+
		"fun grow(xs: MutableList<Int>): Int { xs.add(1); return xs.size }\n"+
		"fun say(n: Int): Int { println(n); return n }\n"+
		"fun warn(n: Int): Int { System.err.println(n); return n }\n"+
		"fun twice(n: Int): Int = n * 2\n")
	pxWantBridged(t, "M.kt", exports, kept, "sortInPlace", "grow", "say", "twice")
	pxWantKept(t, "M.kt", kept, [][2]string{{"warn", "prints"}})
}

func TestParityEffectsCSharpBridgesCollectionMutatorsAndPrintersAndKeepsWhatItCannotSee(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangCSharp, "M.cs", "namespace Acme;\nusing System;\npublic static class M\n{\n"+
		"public static void SortInPlace(int[] xs) { Array.Sort(xs); }\n"+
		"public static int Grow(System.Collections.Generic.List<int> xs) { xs.Add(1); return xs.Count; }\n"+
		"public static int Say(int n) { Console.WriteLine(n); return n; }\n"+
		"public static int Warn(int n) { Console.Error.WriteLine(n); return n; }\n"+
		"public static void Quiet(int n) { }\n"+
		"public static int Twice(int n) { return n * 2; }\n}\n")
	pxWantBridged(t, "M.cs", exports, kept, "SortInPlace", "Grow", "Say", "Twice")
	pxWantKept(t, "M.cs", kept, [][2]string{{"Warn", "prints"}, {"Quiet", "returns nothing"}})
}

func TestParityEffectsPowerShellKeepsMutators(t *testing.T) {
	pxAssertSplit(t, core.LangPowerShell, "m.psm1",
		"function Add-Item {\n    param([System.Collections.ArrayList]$List, [int]$X)\n    $null = $List.Add($X)\n    $List.Count\n}\n"+
			"function Get-Twice {\n    param([int]$N)\n    $N * 2\n}\n"+
			"Export-ModuleMember -Function Add-Item, Get-Twice\n",
		"Get-Twice", [][2]string{{"Add-Item", "mutates its argument `List`"}})
}

// The Java and C# rows of a_function_that_returns_nothing_is_kept_even_when_it_does_nothing_visible
// (the TS, Python and PHP rows are in the other two files).
func TestParityEffectsAJavaOrCSharpFunctionThatReturnsNothingIsKept(t *testing.T) {
	pxAssertSplit(t, core.LangJava, "V.java",
		"package com.example;\npublic final class V {\npublic static void noop(int n) {}\npublic static int one(int n) { return n; }\n}\n",
		"one", [][2]string{{"noop", "returns nothing"}})
	pxAssertSplit(t, core.LangCSharp, "V.cs",
		"namespace Acme;\npublic static class V\n{\npublic static void Noop(int n) {}\npublic static int One(int n) { return n; }\n}\n",
		"One", [][2]string{{"Noop", "returns nothing"}})
}

// prxBridgeOne bridges src/lib.rs of a one-file library crate with the real Rust plugin.
func prxBridgeOne(t *testing.T, source string) (exports, kept []string) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "Cargo.toml"), []byte("[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n"), 0o644)
	if err := os.WriteFile(filepath.Join(root, "src", "lib.rs"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/lib.rs", Lang: core.LangRust, Out: filepath.Join(root, "port"), Name: "sample-go", Force: true})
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

// The half of go_bridges_slice_mutators_and_printers_and_keeps_what_it_cannot_see that has a
// Rust counterpart: the pure neighbour is bridged and a function that writes to standard error is
// kept because it prints. The Go row's mutator and printer are bridged; Rust's `&mut` parameters
// and `println!` stay in Rust (internal/lang/rust/exports.go), so that half stays not applicable.
func TestParityEffectsRustKeepsAStandardErrorPrinterAndBridgesItsPureNeighbour(t *testing.T) {
	exports, kept := prxBridgeOne(t,
		"pub fn warn(s: &str) -> usize { eprintln!(\"{}\", s); s.len() }\n\n"+
			"pub fn total(xs: Vec<i64>) -> i64 { xs.iter().sum() }\n")
	if !slices.Equal(exports, []string{"total"}) {
		t.Errorf("bridged %v, kept %v", exports, kept)
	}
	pxWantKept(t, "src/lib.rs", kept, [][2]string{{"warn", "prints"}})
}

// go_function_returning_only_an_error_is_bridged_because_the_error_is_recorded, with Rust as the
// source: `Result<(), String>` returns only an error, which the recording keeps.
func TestParityEffectsRustFunctionReturningOnlyAnErrorIsBridged(t *testing.T) {
	exports, kept := prxBridgeOne(t,
		"pub fn check(n: i64) -> Result<(), String> { if n < 0 { return Err(\"neg\".to_string()); } Ok(()) }\n")
	if !slices.Equal(exports, []string{"check"}) {
		t.Fatalf("bridged %v, kept %v", exports, kept)
	}
}

// go_keeps_a_named_type_it_cannot_generate, with Rust as the source: a function whose parameter
// is a type of the crate is kept with the type named in its reason, and the plain neighbour is
// bridged.
func TestParityEffectsRustKeepsANamedTypeItCannotGenerate(t *testing.T) {
	exports, kept := prxBridgeOne(t,
		"pub enum Color { Red, Other }\n\npub struct Opt { pub v: Option<i64> }\n\n"+
			"pub fn paint(c: Color) -> String { match c { Color::Red => \"red\".into(), _ => \"other\".into() } }\n\n"+
			"pub fn use_opt(o: Opt) -> i64 { 1 }\n\n"+
			"pub fn norm(x: i64) -> i64 { x }\n")
	if !slices.Equal(exports, []string{"norm"}) {
		t.Errorf("bridged %v, kept %v", exports, kept)
	}
	for _, k := range [][2]string{{"paint", "Color"}, {"use_opt", "Opt"}} {
		if why := pfxKeptFor(kept, k[0]); !strings.Contains(why, k[1]) {
			t.Errorf("`%s` should be kept naming `%s`; kept %v", k[0], k[1], kept)
		}
	}
}
