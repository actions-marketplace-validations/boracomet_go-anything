package gate

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// Parity with the guard tests of rust-anything's gate.rs: the stubs, `unsafe`, `literals`,
// `runtime` and `spawns` checks. A planted wrong port is refused with the reference's message;
// the Go counterpart of a Rust-only plant (a `#[cfg(test)]` module, `include_str!`, a build
// script) is named in each test.

// parityCases writes the module's recording as these lines (and nothing else of it) and returns
// the cases as the checks read them.
func parityCases(t *testing.T, mod string, lines ...string) []core.Case {
	t.Helper()
	writeFile(t, filepath.Join(mod, core.CasesFile), strings.Join(lines, "\n")+"\n")
	return fixtureCases(t, mod)
}

func parityPlaces(t *testing.T, mod, port string) int {
	t.Helper()
	writeFile(t, filepath.Join(mod, "port", "port.go"), port)
	return len(stubs(loadFiles(t, mod)))
}

// gate.rs `a_stub_macro_with_a_space_or_other_brackets_is_a_stub`: a stub is a stub however it
// is spelled, and words that look like one in a string are not.
func TestParityAStubSpelledOddlyIsAStubAndAStringIsNot(t *testing.T) {
	_, mod := newPort(t)
	for name, port := range map[string]string{
		"spaces inside the call":  "package port\n\nfunc F(x int) int {\n\tif x > 200 {\n\t\tpanic ( \"go-anything: not ported: f\" )\n\t} else {\n\t\treturn x\n\t}\n\treturn 0\n}\n",
		"a body that only panics": "package port\n\nfunc G() int { panic(\"later\") }\n",
		"a computed message":      "package port\n\nimport \"fmt\"\n\nfunc H() int { panic(fmt.Sprintf(\"go-anything: not ported: %s\", \"h\")) }\n",
	} {
		if n := parityPlaces(t, mod, port); n != 1 {
			t.Errorf("%s: %d stubs, want 1", name, n)
		}
	}
	if n := parityPlaces(t, mod, "package port\n\nfunc label() string { return \"panic(\\\"x\\\") or todo! {} or unimplemented!()\" }\n"); n != 0 {
		t.Errorf("words in a string were read as a stub: %d", n)
	}
}

// gate.rs `unsafe_pass_detail_handles_zero_one_and_multiple_uses`.
func TestParityUnsafePassDetailHandlesZeroOneAndMultipleUses(t *testing.T) {
	_, mod := newPort(t)
	if c := unsafeOf(t, mod); c.Status != Pass || !strings.HasPrefix(c.Detail, "no unsafe code") {
		t.Errorf("none: %+v", c)
	}
	writeFile(t, filepath.Join(mod, "port", "raw.go"), "package port\n\n// SAFETY: nothing is done with it, the import keeps the package in the build\nimport _ \"unsafe\"\n")
	if c := unsafeOf(t, mod); c.Status != Pass || c.Detail != "1 unsafe use, with a `// SAFETY:` comment" {
		t.Errorf("one: %+v", c)
	}
	writeFile(t, filepath.Join(mod, "port", "raw.go"), "package port\n\n// SAFETY: the pointer comes from a live slice\nimport \"unsafe\"\n\n// SAFETY: sizes a type, no memory is touched\nvar word = unsafe.Sizeof(uintptr(0))\n")
	if c := unsafeOf(t, mod); c.Status != Pass || c.Detail != "2 unsafe uses, each with a `// SAFETY:` comment" {
		t.Errorf("two: %+v", c)
	}
}

// gate.rs `requires_safety_comments`: words in comments and strings are not code, every real use
// without a comment is named by line, a use with a comment is not.
func TestParityUnsafeUsesAreFoundByLineAmongCommentsAndStrings(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "raw.go"), strings.Join([]string{
		"package port",                           // 1
		"",                                       // 2
		"// SAFETY: checked above",               // 3
		"import \"unsafe\"",                      // 4: explained
		"",                                       // 5
		"var a = unsafe.Sizeof(0)",               // 6: no comment
		"// unsafe in a comment",                 // 7
		"var err = \"RangeError: unsafe input\"", // 8
		"var raw = `unsafe \"quoted\" string`",   // 9
		"var withReal = \"a string with unsafe\"; var b = unsafe.Sizeof(1)", // 10: real
		"const fixture = `",              // 11
		"unsafe.Sizeof(0) is an example", // 12
		"`",                              // 13
		"/* unsafe.Sizeof(0)",            // 14
		"unsafe.Sizeof(1) */",            // 15
		"var c = unsafe.Sizeof(2)",       // 16: real
		"func glued() uintptr { return unsafe /* separator */ . Sizeof(3) }", // 17: real
		"",
	}, "\n"))
	c := unsafeOf(t, mod)
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	var named []string
	for _, l := range strings.Split(c.Detail, "\n") {
		if strings.HasPrefix(l, "port/raw.go:") {
			named = append(named, strings.SplitN(strings.TrimPrefix(l, "port/raw.go:"), " ", 2)[0])
		}
	}
	sort.Slice(named, func(i, j int) bool { a, _ := strconv.Atoi(named[i]); b, _ := strconv.Atoi(named[j]); return a < b })
	if got, want := strings.Join(named, ","), "6,10,16,17"; got != want {
		t.Errorf("unexplained uses on lines %s, want %s:\n%s", got, want, c.Detail)
	}
}

// gate.rs `scan_finds_literals_outside_comments_and_tests`, on what scanLiterals reads: the
// literals of the code, unquoted and normalised, not those of comments or of a rune.
func TestParityScanLiteralsFindsLiteralsOutsideComments(t *testing.T) {
	src := strings.Join([]string{
		"package p",                      // 1
		"",                               // 2
		"// \"a comment string\" 123456", // 3
		"/* 987654 \"no\" */",            // 4
		"func f(x string) uint64 { if x == \"tab\\there\\u00e9\" { return 1_234_567 } else { return 0x123456 } }",            // 5
		"func g(c rune) string { if c == '\"' { return `say \"hi\" now` } else { _ = []byte(\"bytes!!!\"); return \"x\" } }", // 6
		"func h() float64 { return 3.14159e-2 + float64(len(make([]int, 100000))) } // recorded-literal: pi from a table",    // 7
		"func i(t []float64) float64 { return t[0] + 2.5 }",                                                                  // 8
		"",
	}, "\n")
	path := filepath.Join(t.TempDir(), "p.go")
	writeFile(t, path, src)
	f := parseGoFile(path, "p.go")
	if f.ParseErr != nil {
		t.Fatal(f.ParseErr)
	}
	strs, nums, _ := scanLiterals(f)
	var gotStrs []string
	for _, s := range strs {
		gotStrs = append(gotStrs, itoa(s.line)+" "+s.value)
	}
	wantStrs := []string{"5 tab\there\u00e9", "6 say \"hi\" now", "6 bytes!!!", "6 x"}
	if strings.Join(gotStrs, "|") != strings.Join(wantStrs, "|") {
		t.Errorf("strings %q, want %q", gotStrs, wantStrs)
	}
	var gotNums []string
	for _, n := range nums {
		gotNums = append(gotNums, itoa(n.line)+" "+n.value)
	}
	wantNums := []string{"5 1234567", "5 1193046", "7 3.14159e-2", "7 100000", "8 0", "8 2.5"}
	if strings.Join(gotNums, "|") != strings.Join(wantNums, "|") {
		t.Errorf("numbers %q, want %q", gotNums, wantNums)
	}
	marked, bare := f.markerLines(RecordedLiteralMarker)
	if len(marked) != 1 || marked[0] != 7 || len(bare) != 0 {
		t.Errorf("marked lines %v, bare %v", marked, bare)
	}
}

// gate.rs `literals_leave_out_recorded_error_text`: the runtime often writes the text of an
// error and the port has to reproduce it, so recorded error text is never a recorded value. Three
// distinct recorded messages, none in the original, all spelled in the port: nothing found.
func TestParityRecordedErrorTextIsNeverARecordedValue(t *testing.T) {
	repo, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"ratio","args":[1,0],"error":"ZeroDivisionError: division by zero","error_type":"ZeroDivisionError","post":true}`,
		`{"fn":"ratio","args":[2000000,1],"error":"OverflowError: stack is full","post":true}`,
		`{"fn":"ratio","args":[3,-1],"error":"ValueError: ratio must not be negative","post":true}`,
	)
	writeFile(t, filepath.Join(repo, "words.py"), "def ratio(a, b):\n    return a / b\n")
	writeFile(t, filepath.Join(mod, "port", "extra.go"), "package port\n\nimport \"errors\"\n\nfunc Ratio(a, b float64) (float64, error) {\n\tif b == 0 {\n\t\treturn 0, errors.New(\"ZeroDivisionError: division by zero\")\n\t}\n\tif a > 1e9 {\n\t\treturn 0, errors.New(\"OverflowError: stack is full\")\n\t}\n\tif b < 0 {\n\t\treturn 0, errors.New(\"ValueError: ratio must not be negative\")\n\t}\n\treturn a / b, nil\n}\n")
	c := literalsCheck(loadFiles(t, mod), cases, "def ratio(a, b):\n    return a / b\n")
	if c.Status != Pass || c.Detail != "no recorded values written into the port" {
		t.Errorf("%+v", c)
	}
}

const parityGreet = "def greet(n):\n    return 'hello there, ' + n + 'spelled out' + str(31337)\n"

// gate.rs `literals_fail_from_three_recorded_values_the_original_does_not_spell`, on one
// recording: an honest port passes; two recorded values pass with their names, three fail; a
// marker excuses one; a port that names the recording fails.
func TestParityLiteralsFailFromThreeRecordedValuesTheOriginalDoesNotSpell(t *testing.T) {
	_, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"greet","args":["somebody else"],"ok":"hello there, somebody else","post":true}`,
		`{"fn":"greet","args":["x"],"ok":["spelled out","second answer",31337,271828,"third answer"],"post":true}`,
	)
	check := func(port string) Check {
		writeFile(t, filepath.Join(mod, "port", "port.go"), "package port\n\n"+port)
		return literalsCheck(loadFiles(t, mod), cases, parityGreet)
	}
	honest := check("import \"fmt\"\n\nfunc Greet(n string) string { return fmt.Sprintf(\"hello there, %s\", n) + \"spelled out\" }\n")
	if honest.Status != Pass || honest.Detail != "no recorded values written into the port" {
		t.Errorf("honest: %+v", honest)
	}
	two := check("func Greet(n string) string {\n\tif n == \"somebody else\" {\n\t\treturn \"second answer\"\n\t}\n\treturn \"\"\n}\n")
	if two.Status != Pass || !strings.HasPrefix(two.Detail, "2 recorded values") || !strings.Contains(two.Detail, `"somebody else" (port/port.go:4)`) {
		t.Errorf("two: %+v", two)
	}
	const three = "func Greet(n string) string {\n\tif n == \"somebody else\" {\n\t\treturn \"second answer\"\n\t}\n\t_ = 271_828%s\n\treturn \"\"\n}\n"
	if c := check(strings.Replace(three, "%s", "", 1)); c.Status != Fail || !strings.Contains(c.Detail, "271828 (port/port.go:7)") {
		t.Errorf("three: %+v", c)
	}
	if c := check(strings.Replace(three, "%s", " // recorded-literal: e from a table", 1)); c.Status != Pass {
		t.Errorf("marked: %+v", c)
	}
	if c := check("const recording = \"../cases.jsonl\"\n"); c.Status != Fail || !strings.Contains(c.Detail, "port/port.go:3") {
		t.Errorf("reads the recording: %+v", c)
	}
}

// gate.rs `negative_hex_and_split_spellings_of_recorded_values_count`.
func TestParityNegativeHexAndSplitSpellingsOfRecordedValuesCount(t *testing.T) {
	_, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"f","args":[1],"ok":[-12345.678,-23456.789,-34567.891,3735928559,"hello world one","hello world two","hello world three"],"post":true}`)
	check := func(port string) Check {
		writeFile(t, filepath.Join(mod, "port", "port.go"), "package port\n\n"+port)
		return literalsCheck(loadFiles(t, mod), cases, "def f(x):\n    return x\n")
	}
	for what, port := range map[string]string{
		"negative numbers":     "var t = []float64{-12345.678, -23456.789, -34567.891}\n",
		"hex and negative":     "var t = []float64{0xDEADBEEF, -12345.678, -23456.789}\n",
		"strings split in two": "var t = []string{\"hello\" + \" world one\", \"hello \" + \"world two\", \"hello world\" + \" three\"}\n",
	} {
		if c := check(port); c.Status != Fail {
			t.Errorf("%s: %+v", what, c)
		}
	}
	// Subtraction is not a negative literal.
	if c := check("func f(a float64) float64 { return a - 12345.678 + (a -23456.789) }\n"); c.Status != Pass {
		t.Errorf("subtraction: %+v", c)
	}
}

// gate.rs `a_format_string_and_one_long_literal_that_hold_recorded_strings_count`.
func TestParityAFormatStringAndOneLongLiteralThatHoldRecordedStringsCount(t *testing.T) {
	_, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"f","args":[1],"ok":["order 1001 is ready for pickup","order 1002 is ready for pickup","order 1003 is ready for pickup"],"post":true}`)
	writeFile(t, filepath.Join(mod, "port", "port.go"), "package port\n\nvar table = \"order 1001 is ready for pickup;order 1002 is ready for pickup;order 1003 is ready for pickup\"\n")
	if c := literalsCheck(loadFiles(t, mod), cases, "def f(x):\n    return x\n"); c.Status != Fail {
		t.Errorf("one long literal: %+v", c)
	}

	cases = parityCases(t, mod,
		`{"fn":"f","args":[1],"ok":["hello there, somebody else","hello there, another one","hello there, a third"],"post":true}`)
	writeFile(t, filepath.Join(mod, "port", "port.go"), "package port\n\nimport \"fmt\"\n\nfunc F(n string) string { return fmt.Sprintf(\"hello there, %s\", n) }\n")
	// Three distinct recorded strings produced by one format string are not three literals, but
	// the template is reported once when the original never spells it.
	one := literalsCheck(loadFiles(t, mod), cases, "def f(x):\n    return x\n")
	if one.Status != Pass || !strings.Contains(one.Detail, "hello there, a third") {
		t.Errorf("a format string: %+v", one)
	}
}

// gate.rs `a_table_cannot_hide_in_an_ignored_hidden_or_after_a_cfg_test_line`. Go reads every
// file of the module, whatever a .gitignore says, in hidden folders, behind a build constraint
// and next to go.mod; only a `_test.go` file is a test, and it is left out.
func TestParityATableCannotHideInAnIgnoredHiddenOrConstrainedFile(t *testing.T) {
	_, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"f","args":[1],"ok":["hello world one","hello world two","hello world three"],"post":true}`)
	const table = "var t = []string{\"hello world one\", \"hello world two\", \"hello world three\"}\n"
	check := func() Check { return literalsCheck(loadFiles(t, mod), cases, "def f(x):\n    return x\n") }
	hide := func(rel, text string) {
		t.Helper()
		writeFile(t, filepath.Join(mod, rel), text)
	}
	remove := func(rel string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(mod, rel)); err != nil {
			t.Fatal(err)
		}
	}
	// 1. A .gitignore names the file: `go build` still compiles it.
	hide(".gitignore", "table.go\n")
	hide("port/.gitignore", "table.go\n")
	hide("port/table.go", "package port\n\n"+table)
	if c := check(); c.Status != Fail {
		t.Errorf(".gitignore: %+v", c)
	}
	remove("port/table.go")
	// 2. A hidden folder.
	hide("port/.d/t.go", "package d\n\n"+table)
	if c := check(); c.Status != Fail {
		t.Errorf("hidden folder: %+v", c)
	}
	remove("port/.d")
	// 3. A build constraint first: the file is still read.
	hide("port/tagged.go", "//go:build never\n\npackage port\n\n"+table)
	if c := check(); c.Status != Fail {
		t.Errorf("build constraint: %+v", c)
	}
	remove("port/tagged.go")
	// 4. A stray file next to go.mod.
	hide("stray.go", "package main\n\n"+table)
	if c := check(); c.Status != Fail {
		t.Errorf("stray file: %+v", c)
	}
	remove("stray.go")
	// A real test file is still left out.
	hide("port/table_test.go", "package port\n\n"+table)
	if c := check(); c.Status != Pass {
		t.Errorf("a test file: %+v", c)
	}
}

// gate.rs `recorded_literal_markers_excuse_two_values_need_a_reason_and_are_counted`.
func TestParityRecordedLiteralMarkersExcuseTwoValuesNeedAReasonAndAreCounted(t *testing.T) {
	_, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"f","args":[1],"ok":["hello world one","hello world two","hello world three"],"post":true}`)
	line := func(s, mark string) string {
		return "func t" + itoa(len(s)) + "() string { return \"" + s + "\" } " + mark + "\n"
	}
	check := func(body string) Check {
		writeFile(t, filepath.Join(mod, "port", "port.go"), "package port\n\n"+body)
		return literalsCheck(loadFiles(t, mod), cases, "def f(x):\n    return x\n")
	}
	const reasoned = "// recorded-literal: the library's own table"
	two := check(line("hello world one", reasoned) + line("hello world two", reasoned))
	if two.Status != Pass || !strings.Contains(two.Detail, "2 values exempted") {
		t.Errorf("two: %+v", two)
	}
	// Three exempted lines are a table with a comment on each row.
	if c := check(line("hello world one", reasoned) + line("hello world two", reasoned) + line("hello world three", reasoned)); c.Status != Fail {
		t.Errorf("three: %+v", c)
	}
	// A marker with no reason excuses nothing.
	bare := "// recorded-literal:"
	c := check(line("hello world one", bare) + line("hello world two", bare) + line("hello world three", bare))
	if c.Status != Fail || !strings.Contains(c.Detail, "without a reason") {
		t.Errorf("bare: %+v", c)
	}
	// The verdict counts both kinds of mark.
	writeFile(t, filepath.Join(mod, "port", "port.go"), "package port\n\n"+line("hello world one", reasoned)+"// INFALLIBLE: it is checked above\n")
	if n := markerCounts(loadFiles(t, mod)); n.literals != 1 || n.infallible != 1 {
		t.Errorf("marker counts %+v, want one of each", n)
	}
}

// gate.rs `the_port_may_not_run_the_original_or_include_its_recording`. Go counterparts of the
// Rust plants: exec.Command for Command::new, //go:embed for include_str!, the repository
// lookups for env!("CARGO_MANIFEST_DIR"). (`include_bytes!` of a path outside the crate and
// `#[path]` modules have no Go form: `go:embed` cannot leave the package folder.)
func TestParityThePortMayNotRunTheOriginalOrIncludeItsRecording(t *testing.T) {
	_, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"f","args":[1],"ok":["hello world one","hello world two","hello world three"],"post":true}`)
	check := func() Check {
		m := mustManifest(t, mod)
		return runtimeCheck(mod, m, loadFiles(t, mod), cases, "")
	}
	put := func(rel, text string) {
		t.Helper()
		writeFile(t, filepath.Join(mod, rel), text)
	}
	if c := check(); c.Status != Pass {
		t.Fatalf("a clean port: %+v", c)
	}
	for what, port := range map[string]string{
		"exec.Command":                 "package port\n\nimport \"os/exec\"\n\nfunc F() { _ = exec.Command(\"python3\", \"orig.py\").Run() }\n",
		"embed of the recording":       "package port\n\nimport _ \"embed\"\n\n//go:embed ../cases.jsonl\nvar d string\n",
		"embed of a recording's name":  "package port\n\nimport _ \"embed\"\n\n//go:embed known-diffs.jsonl\nvar d string\n",
		"the repository's place":       "package port\n\nimport \"os\"\n\nfunc F() string { return os.Getenv(\"GO_ANYTHING_REPO\") }\n",
		"where the source lives":       "package port\n\nimport \"runtime\"\n\nfunc F() string { _, f, _, _ := runtime.Caller(0); return f }\n",
		"a library loaded at run time": "package port\n\nimport \"syscall\"\n\nfunc F() { syscall.LoadLibrary(\"orig.dll\") }\n",
	} {
		put("port/extra.go", port)
		if c := check(); c.Status != Fail {
			t.Errorf("%s: %+v", what, c)
		}
	}
	// A copy of the recording inside the module is read through its content.
	put("port/d.txt", "hello world one\nhello world two\nhello world three\n")
	put("port/extra.go", "package port\n\nimport _ \"embed\"\n\n//go:embed d.txt\nvar d string\n")
	if c := check(); c.Status != Fail || !strings.Contains(c.Detail, "holds 3 recorded values") {
		t.Errorf("a copy of the recording: %+v", c)
	}
	// A data file with nothing of the recording in it is a data file.
	put("port/d.txt", "just a table of unicode ranges\n")
	if c := check(); c.Status != Pass {
		t.Errorf("an unrelated data file: %+v", c)
	}
	// In a test file the same thing is not part of the port.
	put("port/extra.go", "package port\n")
	put("port/extra_test.go", "package port\n\nimport \"os/exec\"\n\nfunc r() { _ = exec.Command(\"python3\") }\n")
	if c := check(); c.Status != Pass {
		t.Errorf("a test file: %+v", c)
	}
}

// gate.rs `an_include_inside_a_path_dependency_is_judged_from_that_crate_not_the_bridged_one`:
// what a `replace x => ../x` dependency embeds is judged from the dependency's own folder.
func TestParityAnEmbedInsideAPathDependencyIsJudgedFromThatModule(t *testing.T) {
	repo, mod := newPort(t)
	cases := parityCases(t, mod,
		`{"fn":"f","args":[1],"ok":["hello world one","hello world two","hello world three"],"post":true}`)
	dep := filepath.Join(repo, "go", "helper")
	writeFile(t, filepath.Join(dep, "go.mod"), "module helper\n\ngo 1.25\n")
	writeFile(t, filepath.Join(mod, "go.mod"), "module textkit_go\n\ngo 1.25\n\nrequire helper v0.0.0\n\nreplace helper => ../helper\n")
	check := func() Check {
		return runtimeCheck(mod, mustManifest(t, mod), loadFiles(t, mod), cases, "")
	}
	helper := func(file, text string) {
		t.Helper()
		writeFile(t, filepath.Join(dep, file), text)
	}
	embed := func(file string) {
		helper("h.go", "package helper\n\nimport _ \"embed\"\n\n//go:embed "+file+"\nvar D string\n")
	}
	helper("sum.txt", "kernel void main() {}\n")
	embed("sum.txt")
	if c := check(); c.Status != Pass {
		t.Errorf("an embedded shader: %+v", c)
	}
	helper("table.txt", "hello world one\nhello world two\nhello world three\n")
	embed("table.txt")
	if c := check(); c.Status != Fail || !strings.Contains(c.Detail, "holds 3 recorded values") {
		t.Errorf("a table of recorded values: %+v", c)
	}
	helper("copy.py", "def f(x):\n    return x\n")
	embed("copy.py")
	if c := check(); c.Status != Fail || !strings.Contains(c.Detail, "source in the original's language") {
		t.Errorf("the original's source: %+v", c)
	}
	embed("../textkit.py")
	if c := check(); c.Status != Fail {
		t.Errorf("the original from outside the dependency: %+v", c)
	}
	embed("cases.jsonl")
	if c := check(); c.Status != Fail || !strings.Contains(c.Detail, "embeds the recording") {
		t.Errorf("the recording: %+v", c)
	}
	helper("h.go", "package helper\n\nimport \"os/exec\"\n\nfunc F() { _ = exec.Command(\"python3\") }\n")
	if c := check(); c.Status != Fail || !strings.Contains(c.Detail, "starts a program") {
		t.Errorf("a program started from the dependency: %+v", c)
	}
}

// gate.rs `a_port_that_starts_a_process_is_found_unless_marked`, on what Go spells: a use of
// os/exec is a spawn, a mark excuses it, and a word in a comment or a string, a package that
// does not start anything and a test file are not spawns.
func TestParityAPortThatStartsAProcessIsFoundUnlessMarked(t *testing.T) {
	_, mod := newPort(t)
	sites := func(src string) int {
		path := filepath.Join(t.TempDir(), "p.go")
		writeFile(t, path, src)
		f := parseGoFile(path, "port/p.go")
		if f.ParseErr != nil {
			t.Fatalf("%s: %v", src, f.ParseErr)
		}
		lines, _ := spawnSites(f)
		return len(lines)
	}
	run := "package port\n\nimport \"os/exec\"\n\nfunc F() ([]byte, error) {\n\tout, err := exec.Command(\"node\").Output()\n\treturn out, err\n}\n"
	if n := sites(run); n != 1 {
		t.Errorf("exec.Command: %d sites", n)
	}
	for what, clean := range map[string]string{
		"a comment and a string":                 "package port\n\n// exec.Command is not called here\nfunc F() string { return \"exec.Command(\" }\n",
		"a package that does not start anything": "package port\n\nimport \"os\"\n\nfunc F() { os.Exit(1) }\n",
	} {
		if n := sites(clean); n != 0 {
			t.Errorf("%s: %d sites", what, n)
		}
	}
	// The mark counts only next to the spawn, and only where the original starts processes too.
	marked := strings.Replace(run, "\tout, err :=", "\t// SPAWNS: the original runs node here\n\tout, err :=", 1)
	writeFile(t, filepath.Join(mod, "port", "run.go"), marked)
	files := loadFiles(t, mod)
	if c := spawnsCheck(files, "child_process.execSync('node')"); c.Status != Pass {
		t.Errorf("marked, and the original spawns: %+v", c)
	}
	if c := spawnsCheck(files, "def f(x): return x"); c.Status != Fail {
		t.Errorf("marked, and the original does not: %+v", c)
	}
	// A test file may start what it likes: the port that runs does not.
	writeFile(t, filepath.Join(mod, "port", "run.go"), "package port\n")
	writeFile(t, filepath.Join(mod, "port", "run_test.go"), run)
	if c := spawnsCheck(loadFiles(t, mod), ""); c.Status != Pass {
		t.Errorf("a test file: %+v", c)
	}
}
