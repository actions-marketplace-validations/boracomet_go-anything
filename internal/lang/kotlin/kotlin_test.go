package kotlin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

func read(t *testing.T, path, src string) map[string]string {
	t.Helper()
	fns, decls := Read(path, []byte(src))
	if len(fns) != len(decls) {
		t.Fatalf("%d functions, %d declarations", len(fns), len(decls))
	}
	out := map[string]string{}
	for i, f := range fns {
		out[f.Name] = decls[i].Owner + " | " + f.Blocker
	}
	return out
}

// rust-anything's finds_top_level_and_jvm_static_exports and a_companion_object_static_lives_on_the_class.
func TestTopLevelAndJvmStaticExports(t *testing.T) {
	got := read(t, "src/Text.kt", `package com.x

fun slugify(s: String): String = s
private fun hidden(): Int = 1
object Nums {
    @JvmStatic fun gcd(a: Long, b: Long): Long = a
    fun notStatic(a: Long): Long = a
}
class Box {
    companion object {
        @JvmStatic fun make(n: Int): Int = n
    }
    object Inner {
        @JvmStatic fun deep(n: Int): Int = n
    }
}
`)
	want := map[string]string{
		"slugify": "com.x.TextKt | ",
		"gcd":     "com.x.Nums | ",
		"make":    "com.x.Box | ",
		"deep":    "com.x.Box$Inner | ",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q", k, got[k], v)
		}
	}
}

func TestFileJvmNameAndLowerCaseFile(t *testing.T) {
	if got := read(t, "app.kt", "@file:JvmName(\"Utils\")\npackage p\nfun f(x: Int): Int = x\n"); got["f"] != "p.Utils | " {
		t.Errorf("got %v", got)
	}
	if got := read(t, "app.kt", "package p\nfun f(x: Int): Int = x\n"); got["f"] != "p.AppKt | " {
		t.Errorf("got %v", got)
	}
}

func TestBlockers(t *testing.T) {
	got := read(t, "B.kt", `package b

var counter = 0
suspend fun s(x: Int): Int = x
fun String.ext(): Int = 1
fun <T> g(x: List<T>): Int = 1
fun noType(x: Int) = x
fun usesChar(c: Char): Int = 1
fun usesSet(s: Set<String>): Int = 1
fun touches(x: Int): Int { counter += x; return counter }
fun shadowed(counter: Int): Int = counter
fun env(): String = System.getenv("HOME") ?: ""
fun over(x: Int): Int = x
fun over(x: String): Int = 1
fun va(vararg xs: Int): Int = 1
fun obj(b: Box): Int = 1
`)
	want := map[string]string{
		"s":        "suspend functions keep their continuation in Kotlin",
		"ext":      "extension functions need a receiver",
		"g":        "generic: erased types cannot be recovered",
		"noType":   "expression body has no explicit return type",
		"usesChar": "uses `Char`, a UTF-16 code unit",
		"usesSet":  "uses `Set`, an unordered collection",
		"touches":  "reads app state (`counter`)",
		"shadowed": "",
		"env":      "reads the environment (`System.getenv`): the recording would hold this machine's value",
		"over":     "overloaded: one name, several signatures",
		"va":       "is variadic or takes an inline function",
		"obj":      "uses the class `Box`",
	}
	for k, v := range want {
		_, blocker, _ := strings.Cut(got[k], " | ")
		if blocker != v {
			t.Errorf("%s: blocker %q, want %q", k, blocker, v)
		}
	}
}

func TestTypes(t *testing.T) {
	for in, want := range map[string]string{
		"String":                           "string",
		"Int":                              "int",
		"Double?":                          "number | undefined",
		"List<String>":                     "string[]",
		"Map<String, List<Long>>":          "Record<string, int[]>",
		"IntArray":                         "int[]",
		"Array<out String>":                "string[]",
		"MutableList<Int?>":                "(int | undefined)[]",
		"kotlin.collections.List<Boolean>": "boolean[]",
	} {
		ty, err := ParseType(in, true)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if ty.TS() != want {
			t.Errorf("%s: %s, want %s", in, ty.TS(), want)
		}
	}
	for in, want := range map[string]string{
		"Map<Int, String>": "`Map<Int, String>`: JSON object keys are strings",
		"ByteArray":        "uses `ByteArray`, which the Java wire cannot carry yet",
		"(Int) -> Int":     "takes or returns a function",
		"List<in Int>":     "uses a projection `in Int`",
	} {
		if _, err := ParseType(in, true); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", in, err, want)
		}
	}
}

func TestEffectsAreObserved(t *testing.T) {
	fns, _ := Read("Fx.kt", []byte("package acme\n\nfun sortInPlace(xs: MutableList<Int>) { xs.sort() }\n\n"+
		"fun say(s: String): Int {\n    println(s)\n    return s.length\n}\n\n"+
		"fun quiet(s: String): Int {\n    // println(s)\n    val t = \"println(s)\"\n    return t.length\n}\n\n"+
		"fun loud(s: String): Int {\n    System.err.println(s)\n    return 1\n}\n"))
	by := map[string]int{}
	for i, f := range fns {
		by[f.Name] = i
	}
	if f := fns[by["sortInPlace"]]; len(f.Mutates) != 1 || f.Mutates[0] != "xs" || f.Blocker != "" {
		t.Errorf("sortInPlace: %+v", f)
	}
	if f := fns[by["say"]]; !f.Prints || f.Blocker != "" {
		t.Errorf("say: %+v", f)
	}
	if f := fns[by["quiet"]]; f.Prints {
		t.Errorf("quiet prints only in a comment and a string: %+v", f)
	}
	if f := fns[by["loud"]]; !strings.HasPrefix(f.Blocker, "prints (`System.err`)") {
		t.Errorf("loud: %q", f.Blocker)
	}
}

func TestScanAndDiscover(t *testing.T) {
	facts := Scan("package a\nimport kotlinx.coroutines.launch\nfun f(a: Int, b: Int): Int = a / b\n")
	if len(facts.Risks[risks.Concurrency]) != 1 || len(facts.Risks[risks.DivisionSemantics]) != 1 || len(facts.Imports) != 1 {
		t.Errorf("facts %+v", facts)
	}
	root := t.TempDir()
	for path, text := range map[string]string{
		"build.gradle.kts":                     "dependencies {\n    implementation(\"com.google.code.gson:gson:2.11.0\")\n    testImplementation(\"junit:junit:4.13.2\")\n    // implementation(\"com.example:legacy:1.0\")\n}\n",
		"src/main/kotlin/a/A.kt":               "package a\n",
		"src/test/kotlin/a/ATest.kt":           "package a\n",
		"build/generated/X.kt":                 "package gen\n",
		"src/main/kotlin/build/RealPackage.kt": "package build\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].SrcRoot != "src/main/kotlin" ||
		strings.Join(ws.Packages[0].Deps, ",") != "com.google.code.gson:gson" || strings.Join(ws.Packages[0].DevDeps, ",") != "junit:junit" {
		t.Fatalf("packages %+v", ws.Packages)
	}
	var files []string
	for _, f := range ws.Files {
		files = append(files, f.Path)
	}
	if strings.Join(files, ",") != "src/main/kotlin/a/A.kt,src/main/kotlin/build/RealPackage.kt,src/test/kotlin/a/ATest.kt" {
		t.Errorf("files %v", files)
	}
	if (Plugin{}).Detect(root) != 1_000_000 {
		t.Errorf("detect %d", (Plugin{}).Detect(root))
	}
}
