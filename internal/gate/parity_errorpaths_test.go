package gate

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// Parity with the tests of rust-anything's error_paths.rs and the `panics` tests of gate.rs.
// The original's error paths are read with tree-sitter here, not line by line, so the Rust tests
// about braces and quotes in strings and comments become tests that the same sources give the
// same answer. Java, Ruby, Go and C originals are later milestones (a language without a reader
// answers ErrUnsupported, see TestALanguageWithoutAReaderFailsErrorCasesAndNamesIt).

type parityExport struct {
	name string
	line int
}

// parityRaises puts source into a repository as file, lists the exports as the manifest would,
// and returns `export file:line` for the first place each one fails (what `raises` keeps).
func parityRaises(t *testing.T, lang core.Lang, file, source string, exports ...parityExport) []string {
	t.Helper()
	sites := parityRaiseSites(t, lang, file, source, exports...)
	var out []string
	for _, s := range firstRaises(sites) {
		out = append(out, fmt.Sprintf("%s %s:%d", s.Export, s.File, s.Line))
	}
	return out
}

func parityRaiseSites(t *testing.T, lang core.Lang, file, source string, exports ...parityExport) []RaiseSite {
	t.Helper()
	repo := t.TempDir()
	mod := filepath.Join(repo, "go", "u-go")
	writeFile(t, filepath.Join(repo, file), source)
	writeFile(t, filepath.Join(mod, "keep"), "")
	m := &core.Manifest{Root: "../..", Unit: file, Language: lang, Kind: core.BridgeCShared, ModuleName: "u-go"}
	for _, e := range exports {
		m.Exports = append(m.Exports, core.Export{Name: e.name, File: file, Line: e.line})
	}
	sites, err := SourceOriginal{}.RaiseSites(m, mod)
	if err != nil {
		t.Fatal(err)
	}
	return sites
}

func wantRaises(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("fails at %q, want %q", got, want)
	}
}

// error_paths.rs `a_line_past_the_end_of_an_edited_file_is_skipped`: the manifest was written
// for a longer file; an export whose line is no longer there is skipped, not a crash.
func TestParityALinePastTheEndOfAnEditedFileIsSkipped(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangPython, "short.py", "def abbrev(s):\n    return s\n", parityExport{"humanize", 12}))
	wantRaises(t, parityRaises(t, core.LangTS, "short.ts", "export function abbrev(s: string): string {\n  return s\n}\n", parityExport{"humanize", 12}))
}

// error_paths.rs `finds_where_the_original_fails_in_each_language`, for the two languages that
// have a reader.
func TestParityFindsWhereTheOriginalFailsInPythonAndTypeScript(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangTS, "a.ts",
		"export function ok(x: number) {\n  return x\n}\nexport function parse(s: string) {\n  // throw in a comment\n  if (!s) { throw new Error('empty') }\n  return s\n}\n",
		parityExport{"ok", 1}, parityExport{"parse", 4}), "parse a.ts:6")
	wantRaises(t, parityRaises(t, core.LangPython, "a.py",
		"def ok(x):\n    return x\n\ndef parse(s):\n    if not s:\n        raise ValueError('empty')\n    return s\n",
		parityExport{"ok", 1}, parityExport{"parse", 4}), "parse a.py:6")
}

// error_paths.rs `a_brace_in_a_single_quoted_string_or_char_does_not_end_the_body`.
func TestParityABraceInAQuotedStringDoesNotEndTheBody(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangTS, "quote.ts",
		"export function f(s: string): number {\n  if (s === '}') return 0\n  if (!s) throw new Error('empty')\n  return 1\n}\n",
		parityExport{"f", 1}), "f quote.ts:3")
	wantRaises(t, parityRaises(t, core.LangPython, "quote.py",
		"def f(s):\n    if s == '}':\n        return 0\n    if not s:\n        raise ValueError('empty')\n    return 1\n",
		parityExport{"f", 1}), "f quote.py:5")
}

// error_paths.rs `a_quote_in_an_inline_comment_does_not_hide_a_brace`.
func TestParityAQuoteInAnInlineCommentDoesNotHideABrace(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangTS, "comment.ts",
		"export function f(s: string): number {\n  if (s) { /* don't retry */ return 1 }\n  if (s === '') { return 2 } // isn't it\n  throw new Error('empty')\n}\n",
		parityExport{"f", 1}), "f comment.ts:4")
}

// error_paths.rs `a_block_comment_on_its_own_line_hides_its_brace`: the throw is g's, not f's.
func TestParityABlockCommentOnItsOwnLineHidesItsBrace(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangTS, "block.ts",
		"class A {\n  f(s: string) {\n    /*\n    { not code\n    */\n    return s\n  }\n  g() {\n    throw new Error('g')\n  }\n}\n",
		parityExport{"f", 2}))
}

// error_paths.rs `a_throw_inside_a_block_comment_is_not_a_failure`.
func TestParityAThrowInsideABlockCommentIsNotAFailure(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangTS, "doc.ts",
		"export function f(s: string) {\n  /*\n  }\n  throw new Error(\"documentation only\")\n  */\n  return s\n}\n",
		parityExport{"f", 1}))
	wantRaises(t, parityRaises(t, core.LangTS, "after.ts",
		"export function f(s: string) {\n  /* note */ throw new Error(\"real\")\n}\n",
		parityExport{"f", 1}), "f after.ts:2")
}

// error_paths.rs `a_block_comment_opener_inside_a_line_comment_hides_nothing`.
func TestParityABlockCommentOpenerInsideALineCommentHidesNothing(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangTS, "line.ts",
		"// /* example\nexport function f(s: string) {\n  throw new Error(\"real\")\n}\n",
		parityExport{"f", 2}), "f line.ts:3")
}

// error_paths.rs `comment_markers_inside_a_multiline_template_string_hide_nothing`.
func TestParityCommentMarkersInsideAMultilineTemplateStringHideNothing(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangTS, "template.ts",
		"const example = `\n/*\n`;\nexport function f() {\n  throw new Error(\"real\")\n}\n",
		parityExport{"f", 4}), "f template.ts:5")
	wantRaises(t, parityRaises(t, core.LangTS, "brace.ts",
		"export function f(s: string) {\n  const t = `\n  }\n  `\n  return s\n}\nexport function g() {\n  throw new Error(\"g\")\n}\n",
		parityExport{"f", 1}))
}

// error_paths.rs `a_bracket_in_a_triple_quoted_default_stays_in_the_string`.
func TestParityABracketInATripleQuotedDefaultStaysInTheString(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangPython, "triple.py",
		"def f(s=\"\"\"\n(\n\"\"\"):\n    return 1\ndef g():\n    raise ValueError(\"bad\")\n",
		parityExport{"f", 1}))
}

// error_paths.rs `a_signature_over_several_lines_does_not_end_the_python_body`.
func TestParityASignatureOverSeveralLinesDoesNotEndThePythonBody(t *testing.T) {
	wantRaises(t, parityRaises(t, core.LangPython, "sig.py",
		"def f(\n    s: str,\n    sep: str = \")\",\n) -> int:\n    if not s:\n        raise ValueError(\"empty\")\n    return 1\n\n\ndef g(s):\n    raise ValueError(s)\n",
		parityExport{"f", 1}), "f sig.py:6")
	wantRaises(t, parityRaises(t, core.LangPython, "sig2.py",
		"def f(\n    s: str,\n) -> int:\n    return 1\n\n\ndef g(s):\n    raise ValueError(s)\n",
		parityExport{"f", 1}))
}

// error_paths.rs `every_raise_site_is_listed_and_the_first_one_is_what_raises_keeps`, and the
// last line of it: a language with no reader answers ErrUnsupported, never "fails nowhere".
func TestParityEveryRaiseSiteIsListedAndTheFirstIsWhatIsKept(t *testing.T) {
	sites := parityRaiseSites(t, core.LangPython, "a.py",
		"def parse(s):\n    if not s:\n        raise ValueError('empty')\n    # raise in a comment\n    if s == 'x':\n        raise KeyError(s)\n    return s\n",
		parityExport{"parse", 1})
	var got []string
	for _, s := range sites {
		got = append(got, fmt.Sprintf("%d %s", s.Line, s.Text))
	}
	wantRaises(t, got, "3 raise ValueError('empty')", "6 raise KeyError(s)")
	first := firstRaises(sites)
	if len(first) != 1 || first[0].Line != 3 {
		t.Errorf("first %+v", first)
	}
	_, mod := newPort(t)
	m := mustManifest(t, mod)
	m.Language = core.Lang("fortran") // a language no plugin reads
	if _, err := (SourceOriginal{}).RaiseSites(m, mod); !errors.Is(err, ErrUnsupported) {
		t.Errorf("a fortran original: %v", err)
	}
}

// error_paths.rs `panics_outside_tests_and_markers_are_found`, with Go's counterparts: panic( for
// unwrap, expect and todo!, a `_test.go` file for `#[cfg(test)]`, and the same two marks. And
// the recording side of it: which functions have a failing recorded case.
func TestParityPanicsOutsideTestsAndMarkersAreFound(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "ports.go"), strings.Join([]string{
		"package port", // 1
		"",             // 2
		"func ParsePort(s string) (int, error) {", // 3
		"\tif s == \"\" {",                        // 4
		"\t\tpanic(\"empty\")",                    // 5: found
		"\t}",                                     // 6
		"\tif s == \"x\" {",                       // 7
		"\t\t// INFALLIBLE: checked above",        // 8
		"\t\tpanic(\"one\")",                      // 9: excused by the line above
		"\t}",                                     // 10
		"\treturn helper(s), nil",                 // 11
		"}",                                       // 12
		"",                                        // 13
		"func helper(s string) int {",             // 14
		"\tif len(s) > 5 {",                       // 15
		"\t\tpanic(\"two\") // INFALLIBLE: literal", // 16: excused on its line
		"\t}",            // 17
		"\treturn 1",     // 18
		"}",              // 19
		"",               // 20
		"func Later() {", // 21
		"\tpanic(\"go-anything: not ported: later\")", // 22: found
		"}", // 23
		"",
	}, "\n"))
	writeFile(t, filepath.Join(mod, "port", "ports_test.go"), "package port\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) { panic(\"in a test\") }\n")
	c := panicsOf(t, mod, "ParsePort", "Later")
	if c.Status != Fail {
		t.Fatalf("%+v", c)
	}
	var sites []string
	for _, l := range strings.Split(c.Detail, "\n") {
		if strings.HasPrefix(l, "port/") {
			sites = append(sites, l)
		}
	}
	wantRaises(t, sites, "port/ports.go:5 panic( in ParsePort", "port/ports.go:22 panic( in Later")
	if !strings.Contains(c.Detail, "(2 excused by `// INFALLIBLE:`)") {
		t.Errorf("the excused panics are not counted:\n%s", c.Detail)
	}

	var cases []core.Case
	for _, line := range []string{
		`{"fn":"a","args":[],"ok":1,"post":true}`,
		`{"fn":"b","args":[],"error":"E: broken","post":true}`,
		`{"fn":"c","args":[],"ok":null,"panic":"boom","post":true}`,
	} {
		cs, err := core.ParseCase([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, cs)
	}
	got := sortedKeys(recordedErrors(core.LangPython, cases))
	wantRaises(t, got, "b", "c")
}

// gate.rs `panics_are_not_hidden_by_a_cfg_test_line_a_string_or_a_helper`: the three snippets of
// the reference's audit. A test file beside the port, a string before the panic and a helper the
// failing export calls all leave the panic found; a panic nobody reaches, in a test file or
// only named in a string is not one.
func TestParityPanicsAreNotHiddenByATestFileAStringOrAHelper(t *testing.T) {
	_, mod := newPort(t)
	sites := func(port string, failing ...string) string {
		t.Helper()
		writeFile(t, filepath.Join(mod, "port", "ports.go"), "package port\n\n"+port)
		c := panicsOf(t, mod, failing...)
		if c.Status == Pass {
			return ""
		}
		return c.Detail
	}
	writeFile(t, filepath.Join(mod, "port", "ports_test.go"), "package port\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) { panic(\"in a test\") }\n")
	if d := sites("func F(v *int) int { return *v }\n\nfunc G() int { panic(\"after a test file\") }\n", "G"); strings.Count(d, "panic( in G") != 1 {
		t.Errorf("a panic after a test file: %q", d)
	}
	if d := sites("func F() int { _ = \"http://x\"; panic(\"after a string\") }\n", "F"); strings.Count(d, "panic( in F") != 1 {
		t.Errorf("a panic after a string with //: %q", d)
	}
	d := sites("func helper() int { panic(\"in a helper\") }\n\nfunc F() int { return helper() }\n", "F")
	if strings.Count(d, "panic( in helper (called from F)") != 1 {
		t.Errorf("a panic in a helper: %q", d)
	}
	// Not reached from a failing export, in a test file, or only named in a string.
	if d := sites("func G() int { panic(\"nobody calls me from F\") }\n\nfunc F() string { return \"panic(\" }\n", "F"); d != "" {
		t.Errorf("not a panic here: %q", d)
	}
}

// error_paths.rs `error_cases_detail_singular_and_plural`, and the other two details of the
// check: nothing fails on purpose, and a failing path no recorded case reaches.
func TestParityErrorCasesDetailSingularAndPlural(t *testing.T) {
	const source = "export function parse(s: string) {\n  if (!s) throw new Error('err');\n  return s;\n}\nexport function second(s: string) {\n  if (!s) throw new Error('err2');\n  return s;\n}\nexport function plain(s: string) {\n  return s;\n}\n"
	exports := []parityExport{{"parse", 1}, {"second", 5}}
	cases := func(lines ...string) []core.Case {
		t.Helper()
		var out []core.Case
		for _, l := range lines {
			c, err := core.ParseCase([]byte(l))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, c)
		}
		return out
	}
	parse := `{"fn":"parse","args":[""],"error":"err","error_type":"Error","post":true}`
	second := `{"fn":"second","args":[""],"error":"err2","error_type":"Error","post":true}`

	one := parityRaiseSites(t, core.LangTS, "test.ts", source, exports[0])
	c := errorCasesCheck(one, nil, core.LangTS, cases(parse))
	if c.Status != Pass || c.Detail != "the 1 function that fails in the original has a recorded failing case" {
		t.Errorf("one: %+v", c)
	}
	two := parityRaiseSites(t, core.LangTS, "test.ts", source, exports...)
	c = errorCasesCheck(two, nil, core.LangTS, cases(parse, second))
	if c.Status != Pass || c.Detail != "each of the 2 functions that fail in the original has a recorded failing case" {
		t.Errorf("two: %+v", c)
	}
	c = errorCasesCheck(two, nil, core.LangTS, cases(parse))
	if c.Status != Fail || !strings.Contains(c.Detail, "no recorded case reaches these error paths") || !strings.Contains(c.Detail, "second fails at test.ts:6") || strings.Contains(c.Detail, "parse fails") {
		t.Errorf("unreached: %+v", c)
	}
	none := parityRaiseSites(t, core.LangTS, "test.ts", source, parityExport{"plain", 9})
	if c := errorCasesCheck(none, nil, core.LangTS, nil); c.Status != Pass || c.Detail != "the original fails on purpose nowhere" {
		t.Errorf("nowhere: %+v", c)
	}
}
