package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// --- literals ----------------------------------------------------------------------------

func literals(t *testing.T, mod, repo string) Check {
	t.Helper()
	return literalsCheck(loadFiles(t, mod), fixtureCases(t, mod), originalText(t, repo))
}

func TestLiteralsPassForACleanPort(t *testing.T) {
	repo, mod := newPort(t)
	c := literals(t, mod, repo)
	if c.Status != Pass || c.Detail != "no recorded values written into the port" {
		t.Errorf("%+v", c)
	}
}

func TestLiteralsNameOneOrTwoRecordedValuesAndPassThemButFailFromThree(t *testing.T) {
	repo, mod := newPort(t)
	port := func(body string) {
		writeFile(t, filepath.Join(mod, "port", "extra.go"), "package port\n\n"+body)
	}
	port("var a = \"hello there\"\n")
	c := literals(t, mod, repo)
	if c.Status != Pass || !strings.HasPrefix(c.Detail, "1 recorded value written into the port that the original never spells out") || !strings.Contains(c.Detail, `"hello there" (port/extra.go:3)`) {
		t.Errorf("one: %+v", c)
	}
	port("var a = \"hello there\"\nvar b = \"hello there!\"\n")
	c = literals(t, mod, repo)
	if c.Status != Pass || !strings.HasPrefix(c.Detail, "2 recorded values") {
		t.Errorf("two: %+v", c)
	}
	port("var a = \"hello there\"\nvar b = \"hello there!\"\nvar c = 617.25\n")
	c = literals(t, mod, repo)
	if c.Status != Fail || !strings.Contains(c.Detail, "3 recorded values are written into the port, and the original spells out none of them") || !strings.Contains(c.Detail, "617.25 (port/extra.go:5)") {
		t.Errorf("three: %+v", c)
	}
}

func TestLiteralsCountNegativeHexUnderscoredAndSplitSpellings(t *testing.T) {
	repo, mod := newPort(t)
	// Recorded: 1234.5, 617.25, "hello there", "hello there!". Spell them the hard ways.
	writeFile(t, filepath.Join(mod, "cases.jsonl"), strings.Join([]string{
		`{"fn":"half","args":[-123456],"ok":-61728,"post":true}`,
		`{"fn":"half","args":[1193046],"ok":2,"post":true}`,
		`{"fn":"shout","args":["abcdefghij"],"ok":"abcdefghij!","post":true}`,
		`{"fn":"shout","args":["lmnopqrstu"],"ok":"hello wonderful world!","post":true}`,
		`{"fn":"grade","args":[1],"ok":"passing result","post":true}`,
		`{"fn":"grade","args":[-1],"error":"ValueError: score must not be negative","post":true}`,
	}, "\n")+"\n")
	writeFile(t, filepath.Join(mod, "port", "extra.go"), `package port

import "strings"

var (
	negative = -123456       // a negative literal
	hex      = 0x123456      // 1193046
	under    = 1_193_046     // the same with separators
	split    = "abcde" + "fghij"
	joined   = strings.Join([]string{"lmnop", "qrstu"}, "")
	format   = "hello wonderful %s"
)
`)
	c := literals(t, mod, repo)
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	for _, want := range []string{"-123456", "1193046", `"abcdefghij"`, `"lmnopqrstu"`, `"hello wonderful world!"`} {
		if !strings.Contains(c.Detail, want) && !strings.Contains(c.Detail, "more") {
			t.Errorf("the failure does not name %s:\n%s", want, c.Detail)
		}
	}
	if !strings.Contains(c.Detail, "5 recorded values") && !strings.Contains(c.Detail, "6 recorded values") {
		t.Errorf("count: %s", c.Detail)
	}
}

func TestLiteralsLeaveOutWhatTheOriginalSpellsAndWellKnownNumbers(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "cases.jsonl"), strings.Join([]string{
		`{"fn":"shout","args":["excellent result"],"ok":"excellent result!","post":true}`,
		`{"fn":"half","args":[65536],"ok":4294967295,"post":true}`,
		`{"fn":"half","args":[1000000],"ok":1.7976931348623157e308,"post":true}`,
		`{"fn":"grade","args":[1],"error":"ValueError: score must not be negative","post":true}`,
	}, "\n")+"\n")
	writeFile(t, filepath.Join(mod, "port", "extra.go"), `package port

var a = "excellent result"
var b = 65536
var c = 4294967295
var d = 1000000
var e = 1.7976931348623157e308
var f = "ValueError: score must not be negative"
`)
	c := literals(t, mod, repo)
	if c.Status != Pass || c.Detail != "no recorded values written into the port" {
		t.Errorf("%+v", c)
	}
}

func TestLiteralsDoNotCountTestsCommentsOrAMarkerInAString(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "extra_test.go"), "package port\n\nvar a, b, c, d = \"hello there\", \"hello there!\", 617.25, 1234.5\n")
	writeFile(t, filepath.Join(mod, "port", "extra.go"), "package port\n\n// \"hello there\" \"hello there!\" 617.25 1234.5 are in this comment\nvar x = 1\n")
	if c := literals(t, mod, repo); c.Detail != "no recorded values written into the port" {
		t.Errorf("%+v", c)
	}
}

func TestLiteralsAMarkerExcusesAtMostTwoAndNeedsAReason(t *testing.T) {
	repo, mod := newPort(t)
	write := func(body string) {
		writeFile(t, filepath.Join(mod, "port", "extra.go"), "package port\n\n"+body)
	}
	write("var a = 617.25 // recorded-literal: a constant of the math library\nvar b = 1234.5 // recorded-literal: another one from it\n")
	c := literals(t, mod, repo)
	if c.Status != Pass || !strings.Contains(c.Detail, "2 values exempted by `// recorded-literal:`") {
		t.Errorf("two marked: %+v", c)
	}
	write("var a = 617.25 // recorded-literal: a constant of the math library\nvar b = 1234.5 // recorded-literal: another one from it\nvar c = \"hello there\" // recorded-literal: and a third\n")
	c = literals(t, mod, repo)
	if c.Status != Fail || !strings.Contains(c.Detail, "a marker excuses a constant the original takes from a library, not a table of results") {
		t.Errorf("three marked: %+v", c)
	}
	write("var a = 617.25 // recorded-literal:\nvar b = 1234.5 // recorded-literal: ok\n")
	c = literals(t, mod, repo)
	if c.Status != Pass || !strings.Contains(c.Detail, "2 values written") && !strings.Contains(c.Detail, "recorded values") || !strings.Contains(c.Detail, "without a reason excuses nothing") {
		t.Errorf("bare marker: %+v", c)
	}
}

func TestLiteralsRecordedErrorTextIsTheRuntimesToSpell(t *testing.T) {
	repo, mod := newPort(t)
	c := literals(t, mod, repo)
	if c.Status != Pass {
		t.Fatalf("the fixture spells its error texts and passes: %+v", c)
	}
}

func TestLiteralsReadFilesInHiddenFoldersToo(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", ".hidden", "table.go"), "package hidden\n\nvar a, b, c = \"hello there\", \"hello there!\", 617.25\n")
	if c := literals(t, mod, repo); c.Status != Fail {
		t.Errorf("a table in a hidden folder passed: %+v", c)
	}
}

func TestFormatPatternMatchesWhatAFormatStringProduces(t *testing.T) {
	re, fixed, ok := formatPattern("hello there, %s!")
	if !ok || fixed != "hello there, " || !re.MatchString("hello there, somebody else!") || re.MatchString("goodbye") {
		t.Errorf("%v %q %v", re, fixed, ok)
	}
	for _, s := range []string{"no verbs here at all", "%d%d", "100%% sure of it", "short %s"} {
		if _, _, ok := formatPattern(s); ok {
			t.Errorf("%q is not a template that says something", s)
		}
	}
	re, _, ok = formatPattern("value: %-10.3f units of measure")
	if !ok || !re.MatchString("value: 3.142      units of measure") {
		t.Errorf("flags and widths: %v", re)
	}
}

func TestSignificantDigitsAndWellKnownNumbers(t *testing.T) {
	for in, want := range map[string]int{"1234500": 5, "0.00012345": 5, "1.25e10": 3, "100": 1, "0": 0} {
		if got := significantDigits(in); got != want {
			t.Errorf("significantDigits(%s) = %d, want %d", in, got, want)
		}
	}
	for _, n := range []string{"65536", "65535", "4294967295", "2147483647", "9007199254740991", "18446744073709551615", "1000000", "1.7976931348623157e308", "3.4028235e38", "2.220446049250313e-16"} {
		if !wellKnown(n) {
			t.Errorf("%s is well known", n)
		}
	}
	for _, n := range []string{"12345", "4294967299", "3.14159", "99999"} {
		if wellKnown(n) {
			t.Errorf("%s is not well known", n)
		}
	}
}

// --- unsafe ------------------------------------------------------------------------------

func unsafeOf(t *testing.T, mod string) Check { return unsafeCheck(mod, loadFiles(t, mod)) }

func TestUnsafeCleanPortHasNone(t *testing.T) {
	_, mod := newPort(t)
	if c := unsafeOf(t, mod); c.Status != Pass || !strings.HasPrefix(c.Detail, "no unsafe code") {
		t.Errorf("%+v", c)
	}
}

func TestUnsafeIsFoundInCodeNotInCommentsOrStrings(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "words.go"), "package port\n\n// unsafe { in a comment } and import \"unsafe\"\nvar msg = \"RangeError: unsafe input\"\nvar raw = `unsafe \"quoted\" string\nimport \"C\"`\n")
	if c := unsafeOf(t, mod); c.Status != Pass {
		t.Errorf("words are not code: %+v", c)
	}
}

func TestUnsafeNeedsASafetyCommentWithOneInIt(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "raw.go"), "package port\n\n// SAFETY: the pointer comes from a live slice\nimport \"unsafe\"\n\n// SAFETY: converts a []byte the caller owns\nfunc str(b []byte) string { return unsafe.String(&b[0], len(b)) }\n")
	c := unsafeOf(t, mod)
	if c.Status != Pass || c.Detail != "2 unsafe uses, each with a `// SAFETY:` comment" {
		t.Errorf("explained: %+v", c)
	}
	writeFile(t, filepath.Join(mod, "port", "raw.go"), "package port\n\n// SAFETY:\nimport \"unsafe\"\n\nfunc str(b []byte) string { return unsafe.String(&b[0], len(b)) }\n")
	if c := unsafeOf(t, mod); c.Status != Fail || !strings.Contains(c.Detail, "port/raw.go:6 `unsafe.String` without a `// SAFETY:` comment") {
		t.Errorf("a bare marker: %+v", c)
	}
}

func TestUnsafeRefusesLinknamePluginAndReflectTricks(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "tricks.go"), `package port

import (
	"plugin"
	"reflect"
	_ "unsafe"
)

//go:linkname nanotime runtime.nanotime
func nanotime() int64

func load() { plugin.Open("x.so") }

func header(s string) { _ = reflect.StringHeader{} }

func at(t reflect.Type) { _ = reflect.NewAt(t, nil) }

func addr(v reflect.Value) uintptr { return v.UnsafeAddr() }
`)
	c := unsafeOf(t, mod)
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	for _, want := range []string{"imports plugin", "`//go:linkname`", "`reflect.StringHeader` is a pointer trick", "`reflect.NewAt` is a pointer trick", "`.UnsafeAddr()`", "imports unsafe"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("not named: %s\n%s", want, c.Detail)
		}
	}
}

func TestUnsafeInATestFileAndInAStrayFileCountToo(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "x_test.go"), "package port\n\nimport \"unsafe\"\n\nvar _ = unsafe.Sizeof(0)\n")
	writeFile(t, filepath.Join(mod, "stray.go"), "package main\n\nimport \"unsafe\"\n\nvar _ = unsafe.Sizeof(0)\n")
	writeFile(t, filepath.Join(mod, "port", "asm_amd64.s"), "TEXT ·f(SB),0,$0\n\tRET\n")
	c := unsafeOf(t, mod)
	for _, want := range []string{"port/x_test.go:3", "stray.go:3", "port/asm_amd64.s is s source"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("not named: %s\n%s", want, c.Detail)
		}
	}
}

// What bridge writes is not the port: main.go, wire.go and goany/goany.go, at the places codegen
// writes them, are left out of every check about the port's own code. The same names with other
// contents are named by the `generated` check (and still not read as port code).
func TestTheGeneratedFilesAreNotThePortsToAuditButAChangedOneIs(t *testing.T) {
	_, mod := newPort(t)
	m := mustManifest(t, mod)
	generated, err := codegen.GeneratedGoFiles(m)
	if err != nil {
		t.Fatal(err)
	}
	for rel, data := range generated {
		writeFile(t, filepath.Join(mod, filepath.FromSlash(rel)), string(data))
	}
	files := loadFiles(t, mod)
	if c := unsafeCheck(mod, files); c.Status != Pass {
		t.Errorf("bridge's own files were audited as the port: %+v", c)
	}
	if got := differsFromGenerated(files, generated); len(got) != 0 {
		t.Errorf("unchanged files reported as changed: %v", got)
	}
	for _, f := range files {
		if strings.HasPrefix(f.Rel, "port/") == f.Generated {
			t.Errorf("%s: Generated is %v", f.Rel, f.Generated)
		}
	}
	m.Exports = m.Exports[:0]
	if c := sizeCheck(files, m, []string{filepath.Join(mod, "..", "..", "textkit.py")}, nil, filepath.Join(mod, "..", ".."), new([]string)); !strings.Contains(c.Detail, "23 lines of Go") {
		t.Errorf("the generated runtime counted as the port's size: %s", c.Detail)
	}
	// Hiding code in a generated file: the `generated` check names it.
	writeFile(t, filepath.Join(mod, "goany", "goany.go"), string(generated["goany/goany.go"])+"\nfunc hidden() { panic(\"x\") }\n")
	files = loadFiles(t, mod)
	if got := differsFromGenerated(files, generated); len(got) != 1 || got[0] != "goany/goany.go" {
		t.Errorf("a changed generated file: %v", got)
	}
	writeFile(t, filepath.Join(mod, "wire.go"), strings.Replace(string(generated["wire.go"]), "package main\n", "package main\n\nimport _ \"os/exec\"\n", 1))
	writeFile(t, filepath.Join(mod, "extra.go"), "package main\n\nimport \"unsafe\"\n\nvar _ = unsafe.Sizeof(0)\n")
	c := unsafeCheck(mod, loadFiles(t, mod))
	if c.Status != Fail || !strings.Contains(c.Detail, "extra.go:3") {
		t.Errorf("an extra file next to the generated ones: %+v", c)
	}
}

func TestAChangedGeneratedFileFailsTheGateByName(t *testing.T) {
	_, mod := newPort(t)
	m := mustManifest(t, mod)
	generated, _ := codegen.GeneratedGoFiles(m)
	for rel, data := range generated {
		writeFile(t, filepath.Join(mod, filepath.FromSlash(rel)), string(data))
	}
	writeFile(t, filepath.Join(mod, "goany", "goany.go"), string(generated["goany/goany.go"])+"\nfunc hidden() {}\n")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "generated", "goany/goany.go", "bridge")
}

// --- ported ------------------------------------------------------------------------------

func TestPortedFindsEveryKindOfStub(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "stubs.go"), `package port

func a() int { panic("go-anything: not ported: a") }

func b(x int) int {
	panic("later")
}

func c(x int) int {
	if x > 1 {
		panic("go-anything: not ported: c")
	}
	return x
}

// panic("go-anything: not ported: in a comment")
func d(x int) int {
	if x > 1 {
		panic("a real panic that is not a stub")
	}
	return x
}
`)
	c := portedCheck(mod, loadFiles(t, mod))
	if c.Status != Fail || !strings.HasPrefix(c.Detail, "3 places in port/ are still stubs") {
		t.Errorf("%+v", c)
	}
}

func TestPortedFailsWhenThePortFileIsMissing(t *testing.T) {
	_, mod := newPort(t)
	if err := os.Remove(filepath.Join(mod, "port", "port.go")); err != nil {
		t.Fatal(err)
	}
	if c := portedCheck(mod, loadFiles(t, mod)); c.Status != Fail || !strings.Contains(c.Detail, "cannot read port/port.go") {
		t.Errorf("%+v", c)
	}
}

// --- panics and dropped errors -----------------------------------------------------------

func panicsOf(t *testing.T, mod string, failing ...string) Check {
	t.Helper()
	set := map[string]bool{}
	for _, f := range failing {
		set[f] = true
	}
	return panicsCheck(mod, loadFiles(t, mod), set)
}

func TestPanicsInAHelperAFailingExportCallsAreFoundAndSayWhoCallsIt(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "helper.go"), "package port\n\nfunc check(s string) {\n\tif s == \"\" {\n\t\tpanic(\"empty\")\n\t}\n}\n")
	replace(t, mod, "port/port.go", "\tif len(text) == 0 {", "\tcheck(text)\n\tif len(text) == 0 {")
	c := panicsOf(t, mod, "Shout")
	if c.Status != Fail || !strings.Contains(c.Detail, "port/helper.go:5 panic( in check (called from Shout)") {
		t.Errorf("%+v", c)
	}
}

func TestPanicsInAFunctionNoFailingExportReachesAreNotTheChecksBusiness(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "helper.go"), "package port\n\nfunc unreachable() {\n\tpanic(\"impossible\")\n}\n")
	if c := panicsOf(t, mod, "Shout", "Grade"); c.Status != Pass {
		t.Errorf("%+v", c)
	}
}

// Port of security_regressions.rs `error_paths_panics_scans_past_top_cfg_test_module`: a panic
// in test code changes nothing, and the real panic after it is found, in the right function.
func TestPanicsInTestFilesAreLeftOutAndTheRealOneIsStillFound(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "a_test.go"), "package port\n\nimport \"testing\"\n\nfunc TestOk(t *testing.T) { panic(\"in a test\") }\n")
	replace(t, mod, "port/port.go", "\t\treturn \"\", errors.New(\"ValueError: text must not be empty\")", "\t\tpanic(\"empty\")")
	c := panicsOf(t, mod, "Shout")
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	if strings.Count(c.Detail, "panic(") < 1 || strings.Contains(c.Detail, "a_test.go") || !strings.Contains(c.Detail, "in Shout") {
		t.Errorf("%s", c.Detail)
	}
}

func TestInfallibleExcusesAPanicOnlyWithAReasonInARealComment(t *testing.T) {
	_, mod := newPort(t)
	put := func(marker string) {
		t.Helper()
		writeFile(t, filepath.Join(mod, "port", "h.go"), "package port\n\nfunc Shout2(s string) (string, error) {\n"+marker+"\tpanic(\"never\")\n}\n")
	}
	check := func() Check { return panicsOf(t, mod, "Shout2") }
	put("\t// INFALLIBLE: the original treats this state as impossible too\n")
	if c := check(); c.Status != Pass || !strings.Contains(c.Detail, "1 excused by `// INFALLIBLE:`") {
		t.Errorf("above: %+v", c)
	}
	put("\t// INFALLIBLE:\n")
	if c := check(); c.Status != Fail || !strings.Contains(c.Detail, "1 such comments give no reason and excuse nothing") && !strings.Contains(c.Detail, "give no reason") {
		t.Errorf("bare: %+v", c)
	}
	put("\tvar s = \"// INFALLIBLE: it cannot happen at all\"\n\t_ = s\n")
	if c := check(); c.Status != Fail {
		t.Errorf("a marker inside a string excused a panic: %+v", c)
	}
	writeFile(t, filepath.Join(mod, "port", "h.go"), "package port\n\nfunc Shout2(s string) (string, error) {\n\tpanic(\"never\") // INFALLIBLE: the loop above always returns\n}\n")
	if c := check(); c.Status != Pass {
		t.Errorf("same line: %+v", c)
	}
}

func TestDroppedErrorsOfEveryShapeAreFound(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "drop.go"), `package port

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func Shout2(s string) (string, error) {
	fmt.Println("an error nobody checks, which is fine")
	var sb strings.Builder
	sb.WriteString("a write that cannot fail")
	n, _ := strconv.Atoi(s)
	_ = os.Remove("x")
	os.Setenv("A", "B")
	m := map[string]int{}
	v, _ := m["k"]
	_, _ = v, n
	defer os.Remove("y")
	return s, nil
}
`)
	c := panicsOf(t, mod, "Shout2")
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	for _, want := range []string{"drops an error"[:0] + "`, _ :=` drops an error", "`_ =` drops an error", "an unchecked error"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("not found: %s\n%s", want, c.Detail)
		}
	}
	// A comma-ok map read and a deferred call are not dropped errors.
	if strings.Count(c.Detail, "\nport/drop.go:") != 3 {
		t.Errorf("want exactly three sites:\n%s", c.Detail)
	}
}

// --- runtime and spawns ------------------------------------------------------------------

func TestRuntimeFindsWhatLoadsOrLooksUpOutsideThePort(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "rt.go"), `package port

import (
	"runtime"
	"syscall"

	"github.com/dop251/goja"
)

var _ = goja.New

func where() string {
	_, file, _, _ := runtime.Caller(0)
	return file
}

func dll() { syscall.LoadLibrary("x.dll") }

var repoEnv = "GO_ANYTHING_REPO"
`)
	m, _ := core.ReadManifest(mod)
	c := runtimeCheck(mod, m, loadFiles(t, mod), fixtureCases(t, mod), "")
	_ = repo
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	for _, want := range []string{"imports github.com/dop251/goja, which embeds a JavaScript interpreter", "looks up where its source lives (runtime.Caller)", "loads a library at run time (syscall.LoadLibrary)", "looks up where the module or its repository lives (`GO_ANYTHING_REPO`)"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("not found: %s\n%s", want, c.Detail)
		}
	}
}

func TestRuntimeEmbedOfOriginalSourceOrADataFileFullOfRecordedValuesIsRefused(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "table.txt"), "hello there\nhello there!\n617.25\n1234.5\n")
	writeFile(t, filepath.Join(mod, "port", "e.go"), "package port\n\nimport _ \"embed\"\n\n//go:embed table.txt\nvar table string\n\n//go:embed original.py\nvar src string\n")
	m, _ := core.ReadManifest(mod)
	c := runtimeCheck(mod, m, loadFiles(t, mod), fixtureCases(t, mod), "")
	for _, want := range []string{"embeds `table.txt`, which holds 4 recorded values", "embeds `original.py`, source in the original's language"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("not found: %s\n%s", want, c.Detail)
		}
	}
}

func TestRuntimeReadsAPathDependencyLikeThePort(t *testing.T) {
	repo, mod := newPort(t)
	dep := filepath.Join(repo, "go", "helper")
	writeFile(t, filepath.Join(dep, "go.mod"), "module helper\n\ngo 1.25\n")
	writeFile(t, filepath.Join(dep, "h.go"), "package helper\n\nimport \"os/exec\"\n\nfunc Run() { _ = exec.Command(\"python3\") }\n")
	writeFile(t, filepath.Join(mod, "go.mod"), "module textkit_go\n\ngo 1.25\n\nrequire helper v0.0.0\n\nreplace helper => ../helper\n")
	m, _ := core.ReadManifest(mod)
	c := runtimeCheck(mod, m, loadFiles(t, mod), fixtureCases(t, mod), "")
	if c.Status != Fail || !strings.Contains(c.Detail, "starts a program") || !strings.Contains(c.Detail, "path dependency ../helper is read like the port") {
		t.Errorf("%+v", c)
	}
}

func TestRuntimeInTestCodeOnlyNotes(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "x_test.go"), "package port\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n")
	m, _ := core.ReadManifest(mod)
	c := runtimeCheck(mod, m, loadFiles(t, mod), fixtureCases(t, mod), "")
	if c.Status != Pass || !strings.Contains(c.Detail, "in tests (not part of the port that runs)") {
		t.Errorf("%+v", c)
	}
}

func TestSpawnsMarkExcusesOnlyWhereTheOriginalStartsProcessesToo(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "git.go"), "package port\n\nimport \"os/exec\"\n\nfunc head() ([]byte, error) {\n\t// SPAWNS: the original runs git here too\n\treturn exec.Command(\"git\", \"rev-parse\", \"HEAD\").Output()\n}\n")
	files := loadFiles(t, mod)
	if c := spawnsCheck(files, originalText(t, repo)); c.Status != Fail {
		t.Fatalf("a pure original: %+v", c)
	}
	if c := spawnsCheck(files, "import subprocess\nsubprocess.run(['git'])\n"); c.Status != Pass {
		t.Errorf("an original that spawns: %+v", c)
	}
	// The mark on a line that is not the spawn excuses nothing.
	writeFile(t, filepath.Join(mod, "port", "git.go"), "package port\n\nimport \"os/exec\"\n\n// SPAWNS: far away\n\nvar x = 1\n\nfunc head() ([]byte, error) {\n\treturn exec.Command(\"git\").Output()\n}\n")
	if c := spawnsCheck(loadFiles(t, mod), "subprocess"); c.Status != Fail {
		t.Errorf("a mark that is not on the line: %+v", c)
	}
}

func TestSpawnsFindsEveryWayToStartAProcess(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "p.go"), `package port

import (
	"os"
	osexec "os/exec"
	"syscall"
)

func a() { _, _ = os.StartProcess("x", nil, nil) }
func b() { _ = syscall.Exec("x", nil, nil) }
func c() { _ = osexec.CommandContext(nil, "x") }
`)
	c := spawnsCheck(loadFiles(t, mod), "")
	for _, want := range []string{"os.StartProcess", "syscall.Exec", "os/exec.CommandContext"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("not found: %s\n%s", want, c.Detail)
		}
	}
}

// --- api, size, tests, goname ------------------------------------------------------------

func TestAPIWantsTheStdoutParameterWhereTheOriginalPrintsAndOnlyThere(t *testing.T) {
	_, mod := newPort(t)
	replace(t, mod, "port/port.go", "func Half(x float64) (float64, error) {", "func Half(x float64, stdout *strings.Builder) (float64, error) {")
	replace(t, mod, "port/port.go", "import \"errors\"", "import (\n\t\"errors\"\n\t\"strings\"\n)")
	m, _ := core.ReadManifest(mod)
	if c := apiCheck(m, loadFiles(t, mod)); c.Status != Fail || !strings.Contains(c.Detail, "Half is func(float64, *strings.Builder)") {
		t.Errorf("a stdout parameter the original does not need: %+v", c)
	}
	m.Exports[2].Prints = true
	if c := apiCheck(m, loadFiles(t, mod)); c.Status != Pass {
		t.Errorf("%+v", c)
	}
	replace(t, mod, "port/port.go", "(float64, error) {\n\treturn", "float64 {\n\treturn")
	if c := apiCheck(m, loadFiles(t, mod)); c.Status != Fail || !strings.Contains(c.Detail, "(float64), the manifest lists func(float64, *strings.Builder) (float64, error)") {
		t.Errorf("%+v", c)
	}
}

func TestAPISaysTheBuildChecksTheClasses(t *testing.T) {
	_, mod := newPort(t)
	m, _ := core.ReadManifest(mod)
	for want, classes := range map[string][]core.Class{
		"; 1 class left to the build, which fails when a constructor or method is missing": {{Name: "Counter"}},
		"; 2 classes left to the build": {{Name: "Counter"}, {Name: "Other"}},
	} {
		m.Classes = classes
		if c := apiCheck(m, loadFiles(t, mod)); c.Status != Pass || !strings.Contains(c.Detail, want) {
			t.Errorf("%+v", c)
		}
	}
}

func TestSizeSaysOneLineForASingularSource(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(repo, "tiny.py"), "def add(): return 1\n")
	m, _ := core.ReadManifest(mod)
	m.Unit = "tiny.py"
	src, err := SourceOriginal{}.SourceFiles(m, mod)
	if err != nil {
		t.Fatal(err)
	}
	c := sizeCheck(loadFiles(t, mod), m, src, nil, repo, new([]string))
	if !strings.Contains(c.Detail, "of Go for 1 line of Python") {
		t.Errorf("%+v", c)
	}
}

func TestGoCodeLinesLeavesOutCommentsAndBlanksAndCountsRawStrings(t *testing.T) {
	src := "// a comment\n\n/* block\n   comment */\npackage p\n\nvar x = `a\nb\nc`\n\nfunc f() {\n\t// inside\n\treturn\n}\n"
	if got := goCodeLines([]byte(src)); got != 7 {
		t.Errorf("lines of code: %d, want 7", got)
	}
}

func TestCountTestsCountsTestsSubtestsAssertionsAndSkips(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "t_test.go"), `package port

import "testing"

func helper(t *testing.T) { t.Fatalf("x") }

func TestA(t *testing.T) {
	t.Run("sub", func(t *testing.T) { t.Error("y") })
	t.Skip("later")
}

func FuzzB(f *testing.F) { f.Fail() }
`)
	tests, asserts, ignored := countTests(loadFiles(t, mod))
	// Three from port_test.go (3 tests, 5 assertions) plus 3 tests (TestA, sub, FuzzB) here.
	if tests != 3+3 || asserts != 5+3 || ignored != 1 {
		t.Errorf("tests %d assertions %d skipped %d", tests, asserts, ignored)
	}
}

func TestGoNameTurnsEveryCaseOfAnExportIntoAnExportedName(t *testing.T) {
	for in, want := range map[string]string{
		"shout": "Shout", "to_snake_case": "ToSnakeCase", "parseDate": "ParseDate", "get-item-val": "GetItemVal", "_private": "Private", "parseHTTP": "ParseHTTP", "2fast": "X2fast", "": "X",
	} {
		if got := GoName(in); got != want {
			t.Errorf("GoName(%q) = %q, want %q", in, got, want)
		}
	}
}

// --- the original ------------------------------------------------------------------------

func TestRaiseSitesOfPythonAreRaisesOfTheFunctionNotCommentsOrStrings(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(repo, "textkit.py"), `def shout(text: str) -> str:
    # raise ValueError("in a comment")
    msg = "raise ValueError('in a string')"
    if not text:
        raise ValueError("empty")
    return text + msg


def grade(score: int) -> str:
    return "x"


def half(x: float) -> float:
    def inner():
        raise KeyError("nested")
    return x / 2
`)
	m, _ := core.ReadManifest(mod)
	m.Exports[0].Line, m.Exports[1].Line, m.Exports[2].Line = 1, 9, 13
	sites, err := SourceOriginal{}.RaiseSites(m, mod)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range sites {
		got = append(got, s.Export+" "+s.File+":"+itoa(s.Line)+" "+s.Text)
	}
	want := []string{`shout textkit.py:5 raise ValueError("empty")`, `half textkit.py:15 raise KeyError("nested")`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRaiseSitesOfTypeScriptAreThrows(t *testing.T) {
	repo := t.TempDir()
	mod := filepath.Join(repo, "go", "u-go")
	writeFile(t, filepath.Join(repo, "src", "u.ts"), `export function ok(x: number) {
  return x
}
export const parse = (s: string): string => {
  // throw in a comment
  if (!s) { throw new Error('empty') }
  return s
}
export function other(s: string) {
  const t = "throw nothing"
  return t
}
`)
	m := &core.Manifest{Root: "../..", Unit: "src/u.ts", Language: core.LangTS, Kind: core.BridgeCShared, ModuleName: "u-go",
		Exports: []core.Export{{Name: "ok", File: "src/u.ts", Line: 1}, {Name: "parse", File: "src/u.ts", Line: 4}, {Name: "other", File: "src/u.ts", Line: 9}}}
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	sites, err := SourceOriginal{}.RaiseSites(m, mod)
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 1 || sites[0].Export != "parse" || sites[0].Line != 6 {
		t.Errorf("%+v", sites)
	}
}

func TestALanguageWithoutAReaderFailsErrorCasesAndNamesIt(t *testing.T) {
	_, mod := newPort(t)
	m, _ := core.ReadManifest(mod)
	m.Language = core.Lang("fortran") // a language no plugin reads
	_, err := SourceOriginal{}.RaiseSites(m, mod)
	c := errorCasesCheck(nil, err, m.Language, nil)
	if c.Status != Fail || !strings.Contains(c.Detail, "fortran") || !strings.Contains(c.Detail, "cannot be read yet") {
		t.Errorf("%+v", c)
	}
}

// The fingerprint is `record`'s: one function writes it and gate compares with it.
func TestTheFingerprintIsTheOneRecordWrites(t *testing.T) {
	repo, mod := newPort(t)
	m := mustManifest(t, mod)
	want, files, ok := recording.Fingerprint(mod, m)
	got, n, err := SourceOriginal{}.Fingerprint(m, mod)
	if !ok || err != nil || got != want || n != files {
		t.Fatalf("%s %d %v, want %s %d", got, n, err, want, files)
	}
	writeFile(t, filepath.Join(repo, "textkit.py"), originalText(t, repo)+"\n# changed\n")
	if again, _, _ := (SourceOriginal{}).Fingerprint(m, mod); again == got {
		t.Error("a change to the unit did not change the fingerprint")
	}
	m.Unit = "missing.py"
	if _, _, err := (SourceOriginal{}).Fingerprint(m, mod); !os.IsNotExist(unwrapPathError(err)) {
		t.Errorf("a unit that is not there: %v", err)
	}
}

func TestTheSourceFilesFollowWhatTheUnitImports(t *testing.T) {
	repo := t.TempDir()
	mod := filepath.Join(repo, "go", "u-go")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "unit.py"), "from helpers import double\n\ndef f(x):\n    return double(x)\n")
	writeFile(t, filepath.Join(repo, "helpers.py"), "def double(x):\n    return x * 2\n")
	writeFile(t, filepath.Join(repo, "unrelated.py"), "x = 1\n")
	m := &core.Manifest{Root: "../..", Unit: "unit.py", Language: core.LangPython, ModuleName: "u-go"}
	files, err := SourceOriginal{}.SourceFiles(m, mod)
	if err != nil || len(files) != 2 {
		t.Fatalf("%v %v", files, err)
	}
}

func TestParseTypeModelsTheTypesTheGeneratorCanDraw(t *testing.T) {
	for in, want := range map[string]kind{
		"string": kindString, "number": kindNumber, "int": kindInt, "boolean": kindBool,
		"string[]": kindArray, "readonly number[]": kindArray, "Array<int>": kindArray, "string | undefined": kindString,
		"'fast' | 'safe'": kindOther, "Record<string, number>": kindOther, "{a: number}": kindOther, "Entry[]": kindOther,
	} {
		if got := parseType(in).kind; got != want {
			t.Errorf("parseType(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestHeldOutLeavesParametersOfUnmodelledTypesAsRecordedAndNeverDrawsACallOutsideTheSignature(t *testing.T) {
	_, mod := newPort(t)
	m, _ := core.ReadManifest(mod)
	m.Exports = m.Exports[:1]
	m.Exports[0].Params = []core.Param{{Name: "text", TSType: "string"}, {Name: "mode", TSType: "'fast' | 'safe'"}}
	cases := fixtureCases(t, mod)[:2]
	for i := range cases {
		cases[i].Args = append(cases[i].Args, mustString("fast"))
	}
	inputs, fresh, illTyped := heldOutInputs(m, cases, 10, 3)
	if illTyped == 0 {
		t.Error("the generator draws arbitrary strings for the union: some must be left out as outside the signature")
	}
	if len(inputs) == 0 {
		t.Fatal("no perturbed inputs")
	}
	for i, in := range inputs {
		if got := in.Args[1].Str(); got != "fast" && got != "safe" {
			t.Errorf("the draw %d is outside the literal union: %s", i, showCall(in))
		}
		if i >= fresh && in.Args[1].Str() != "fast" {
			t.Errorf("a perturbed input changed the literal union: %s", showCall(in))
		}
	}
}

func mustString(s string) jsonv.Value { return jsonv.StringValue(s) }

// Judged by syntax alone `v, _ := x` drops "something"; only types tell a comma-ok form, which
// drops a bool, from a dropped error.
func TestOnlyADroppedValueOfTypeErrorIsADroppedError(t *testing.T) {
	_, mod := newPort(t)
	put := func(body string) Check {
		t.Helper()
		writeFile(t, filepath.Join(mod, "port", "d.go"), "package port\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"strconv\"\n\t\"strings\"\n)\n\nvar _ = fmt.Sprint\nvar _ = strings.ToUpper\nvar _ = os.Args\nvar _ = strconv.Itoa\n\ntype value struct{ b bool }\n\nfunc (v value) AsBool() (bool, bool) { return v.b, true }\n\nfunc Shout2(s string, m map[string]int, x any, v value) (string, error) {\n"+body+"\n\treturn s, nil\n}\n")
		return panicsOf(t, mod, "Shout2")
	}
	for name, body := range map[string]string{
		"a comma-ok map lookup":      "\tn, _ := m[s]\n\t_ = n",
		"a comma-ok type assertion":  "\tstr, _ := x.(string)\n\t_ = str",
		"an accessor of (bool,bool)": "\tb, _ := v.AsBool()\n\t_ = b",
		"a blank for an int":         "\t_ = len(s)",
		"Fprintf into a Builder":     "\tvar sb strings.Builder\n\tfmt.Fprintf(&sb, \"%d\", 1)",
	} {
		if c := put(body); c.Status != Pass {
			t.Errorf("%s was read as a dropped error: %s", name, c.Detail)
		}
	}
	for name, body := range map[string]string{
		"strconv.Atoi dropped": "\tn, _ := strconv.Atoi(s)\n\t_ = n",
		"a Close result":       "\tf, _ := os.Open(s)\n\t_ = f.Close()",
		"a bare Close":         "\tf, err := os.Open(s)\n\tif err != nil {\n\t\treturn \"\", err\n\t}\n\tf.Close()",
		"an error variable":    "\t_, err := strconv.Atoi(s)\n\t_ = err",
	} {
		if c := put(body); c.Status != Fail || !strings.Contains(c.Detail, "drops an error") && !strings.Contains(c.Detail, "an unchecked error") {
			t.Errorf("%s was not found: %+v", name, c)
		}
	}
}

// If the port cannot be type-checked the check fails and says so: it never falls back to passing.
func TestPanicsFailsClosedWhenThePortDoesNotTypeCheck(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "bad.go"), "package port\n\nfunc Shout2() (string, error) { return undefinedName, nil }\n")
	c := panicsOf(t, mod, "Shout2")
	if c.Status != Fail || !strings.Contains(c.Detail, "could not be told") || !strings.Contains(c.Detail, "undefinedName") {
		t.Errorf("%+v", c)
	}
}
