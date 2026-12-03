package harness_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// copyKotlinFixture copies testdata/fixtures/kotlin (rust-anything's tests/fixtures/kotlin) into a
// temporary repository.
func copyKotlinFixture(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "kotlin")
	dst := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// kotlinPortWith is the correct port of Strings.kt (testdata/fixtures/kotlin/port.go.txt), with
// placeholders changed to plant a wrong one.
func kotlinPortWith(mod string, changes map[string]string) string {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "kotlin", "port.go.txt"))
	if err != nil {
		panic(err)
	}
	fill := map[string]string{
		"MOD": mod, "SLUG": "", "FREQ": "", "DIVZERO": "ArithmeticException",
		"DIV": "(int32(total) + int32(perPage) - 1) / int32(perPage)",
	}
	for k, v := range changes {
		fill[k] = v
	}
	src := string(data)
	for k, v := range fill {
		src = strings.ReplaceAll(src, "{{"+k+"}}", v)
	}
	return src
}

func needKotlin(t *testing.T) {
	need(t, "kotlinc", "java", "go")
}

func TestKotlinPortedMatchesAndWrongPortsFail(t *testing.T) {
	needKotlin(t)
	repo := copyKotlinFixture(t)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/main/kotlin/com/example/text/Strings.kt", Lang: core.LangKotlin, Name: "text-go"})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	var names []string
	for _, e := range out.Manifest.Exports {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "slugify,words,frequencies,gcd,pages" {
		t.Fatalf("exports %v", names)
	}
	wrapper, err := os.ReadFile(filepath.Join(dir, "kotlin", "src", "main", "kotlin", "com", "example", "text", "Strings.kt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"package com.example.text", "fun slugify(text: String, max: Int): String = run {", "object Nums {", "@JvmStatic", "GANative.call(\"gcd\""} {
		if !strings.Contains(string(wrapper), want) {
			t.Errorf("the wrapper lacks %q:\n%s", want, wrapper)
		}
	}
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 60})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases < 5*60 {
		t.Fatalf("recorded %+v", rec)
	}
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	threw := false
	for _, c := range cases {
		threw = threw || c.Error != nil && c.ErrorClass() == "ArithmeticException"
	}
	if !threw {
		t.Fatal("Kotlin's `/ by zero` was not recorded as an ArithmeticException")
	}

	writePort(t, dir, kotlinPortWith("text_go", nil))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	t.Run("bench times the original and the port", func(t *testing.T) {
		rows, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 5 {
			t.Fatalf("%d rows: %+v", len(rows), rows)
		}
		for _, r := range rows {
			if r.OriginalNs <= 0 || r.GoNs <= 0 || r.Cases == 0 {
				t.Errorf("row %+v", r)
			}
		}
	})
	t.Run("wrong error class", func(t *testing.T) {
		plant(t, dir, kotlinPortWith("text_go", map[string]string{"DIVZERO": "IllegalStateException"}), "pages", "throw", "error class")
	})
	t.Run("off by one", func(t *testing.T) {
		plant(t, dir, kotlinPortWith("text_go", map[string]string{"SLUG": "-1"}), "slugify", "return", "value|length")
	})
	t.Run("a count one too many", func(t *testing.T) {
		plant(t, dir, kotlinPortWith("text_go", map[string]string{"FREQ": "+1"}), "frequencies", "return", "value")
	})
	t.Run("Go's lower-casing of İ", func(t *testing.T) {
		src := strings.Replace(kotlinPortWith("text_go", nil), "case r == 0x130:\n\t\t\tout = append(out, 'i', 0x307)\n\t\t\tcontinue\n", "", 1)
		writePort(t, dir, src)
		mustBuild(t, dir)
		d := diff(t, dir)
		for _, m := range d.Mismatches {
			if m.Fn != "slugify" && m.Fn != "frequencies" {
				t.Fatalf("a wrong lower-casing failed %s:%s", m.Fn, describe(d))
			}
		}
		if d.Failed == 0 {
			t.Fatal("diff passed Go's lower-casing of İ, which Kotlin writes as i + U+0307")
		}
	})
	t.Run("an unported function panics", func(t *testing.T) {
		src := strings.Replace(kotlinPortWith("text_go", nil), "\tx, y := a, b\n", "\tpanic(\"go-anything: not ported: gcd\")\n\tx, y := a, b\n", 1)
		writePort(t, dir, src)
		mustBuild(t, dir)
		d := diff(t, dir)
		if d.Failed == 0 {
			t.Fatal("diff passed a port that panics")
		}
		for _, m := range d.Mismatches {
			if m.Fn != "gcd" {
				t.Fatalf("a panic in gcd also failed %s", m.Fn)
			}
		}
	})
}

// rust-anything's tests/native.rs kotlin_jni_library_changes_the_callers_list_and_prints_through_the_caller:
// a function that sorts the caller's list and one that prints are bridged; a port that does neither
// is refused for both.
func TestKotlinChangesTheCallersListAndPrintsThroughTheCaller(t *testing.T) {
	needKotlin(t)
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	src := "package acme\n\nfun sortInPlace(xs: MutableList<Int>) { xs.sort() }\n\n" +
		"fun say(s: String): Int {\n    println(s)\n    return s.length\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "Fx.kt"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "Fx.kt", Lang: core.LangKotlin, Name: "fx-go"})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	if len(out.Manifest.Exports) != 2 {
		t.Fatalf("exports %+v kept %+v", out.Manifest.Exports, out.Manifest.Kept)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	lines := `{"fn": "sortInPlace", "args": [[3, 1, 2]]}
{"fn": "sortInPlace", "args": [[]]}
{"fn": "say", "args": ["hi"]}
{"fn": "say", "args": ["héllo"]}
`
	if err := os.WriteFile(inputs, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 20, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	port := func(sort, say string) string {
		return "package port\n\nimport (\n\t\"slices\"\n\t\"strings\"\n\t\"unicode/utf16\"\n)\n\n" +
			"func SortInPlace(xs *[]int64) error {\n\t" + sort + "\n\treturn nil\n}\n\n" +
			"func Say(s string, stdout *strings.Builder) (int64, error) {\n\t" + say + "\n\treturn int64(len(utf16.Encode([]rune(s)))), nil\n}\n\nvar _ = slices.Sort[[]int64]\n"
	}
	writePort(t, dir, port("slices.Sort(*xs)", "stdout.WriteString(s + \"\\n\")"))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	writePort(t, dir, port("_ = xs", "_ = stdout"))
	mustBuild(t, dir)
	d := diff(t, dir)
	failing := map[string]bool{}
	for _, m := range d.Mismatches {
		failing[m.Fn] = true
	}
	if !failing["say"] || !failing["sortInPlace"] || len(failing) != 2 {
		t.Fatalf("a port that neither sorts nor prints failed %v:%s", failing, describe(d))
	}
}
