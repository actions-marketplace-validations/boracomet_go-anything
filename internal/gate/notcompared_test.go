package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

const levyTS = `import { appendFileSync } from 'node:fs'
export function levy(amount: number): number {
  if (amount < 0) throw new RangeError('negative')
  if (amount % 9973 === 7608) throw new TypeError('blocked amount')
  return Math.floor(amount * 0.02)
}
export function note(text: string): string {
  // appendFileSync('a.log', text)
  return open(text)
}
function open(text: string) { return text }
`

var levyExports = []core.Export{{Name: "levy", File: "levy.ts", Line: 2}, {Name: "note", File: "levy.ts", Line: 7}}

const (
	levyNegative = `{"fn":"levy","args":[-1],"error":"negative","error_type":"RangeError"}`
	levyBlocked  = `{"fn":"levy","args":[7608],"error":"blocked amount","error_type":"TypeError"}`
	levyReturns  = `{"fn":"levy","args":[100],"ok":2}`
)

// notCompared writes a one-file repository with a recording and runs the checks of what the
// recording did not compare, after an `error cases` check that passed.
func notCompared(t *testing.T, file, source string, exports []core.Export, classes []core.Class, cases ...string) (map[string]Check, string, *core.Manifest) {
	t.Helper()
	root := t.TempDir()
	moduleDir := filepath.Join(root, "go", "unit-go")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, file), source)
	write(filepath.Join(moduleDir, core.CasesFile), strings.Join(cases, "\n")+"\n")
	m := &core.Manifest{Root: "../..", Unit: file, Language: core.LangTS, ModuleName: "unit-go", Exports: exports, Classes: classes}
	if strings.HasSuffix(file, ".py") {
		m.Language = core.LangPython
	}
	return checksOf(moduleDir, m), moduleDir, m
}

func checksOf(moduleDir string, m *core.Manifest) map[string]Check {
	out := map[string]Check{}
	for _, c := range notComparedChecks(moduleDir, m, nil, pass("error cases", "each has a recorded failing case")) {
		out[c.Name] = c
	}
	return out
}

func wantStatus(t *testing.T, c Check, want Status, parts ...string) {
	t.Helper()
	if c.Status != want {
		t.Errorf("%s: status %v, want %v: %s", c.Name, c.Status, want, c.Detail)
	}
	for _, p := range parts {
		if !strings.Contains(c.Detail, p) {
			t.Errorf("%s does not say %q: %s", c.Name, p, c.Detail)
		}
	}
}

func TestAnErrorPathNoCallReachedIsAWarningWithTheNextCommand(t *testing.T) {
	got, _, _ := notCompared(t, "levy.ts", levyTS, levyExports, nil, levyReturns, levyNegative)
	c := got["error cases"]
	wantStatus(t, c, Warn, "no recorded call reached 1 error path", "levy.ts:4 levy: throw new TypeError('blocked amount')",
		`{"fn":"levy","args":["<input that reaches: throw new TypeError('blocked amount')>"]}`, "--inputs <file>",
		"obligations waive", "error:levy.ts#levy:throw new TypeError")
	if strings.Contains(c.Detail, "levy.ts:3") {
		t.Errorf("the path that was reached is listed: %s", c.Detail)
	}
	if !c.Passed() {
		t.Error("a warning must not fail the gate")
	}
}

func TestEveryErrorPathReachedStaysAPass(t *testing.T) {
	got, _, _ := notCompared(t, "levy.ts", levyTS, levyExports, nil, levyNegative, levyBlocked)
	if c := got["error cases"]; c.Status != Pass || c.Detail != "each has a recorded failing case" {
		t.Errorf("%+v", c)
	}
}

func TestAnErrorPathTheRuleCannotReadIsCountedAndDoesNotWarn(t *testing.T) {
	source := strings.ReplaceAll(levyTS, "'blocked amount'", "makeMessage(amount)")
	got, _, _ := notCompared(t, "levy.ts", source, levyExports, nil, levyNegative)
	c := got["error cases"]
	wantStatus(t, c, Pass, "levy.ts:4")
	first, _, _ := strings.Cut(c.Detail, "\n")
	if !strings.Contains(first, "not known whether a recorded call reached 1 error path") {
		t.Errorf("the line a pass prints does not count it: %s", first)
	}
}

func TestAPythonKeyErrorIsMatchedWithTheQuotesPythonAdds(t *testing.T) {
	find := []core.Export{{Name: "find", File: "find.py", Line: 1}}
	recorded := `{"fn":"find","args":[""],"error":"KeyError: 'empty'"}`
	got, _, _ := notCompared(t, "find.py", "def find(a: str) -> str:\n    if a == '':\n        raise KeyError('empty')\n    if a == 'x':\n        raise ValueError('x')\n    return a\n", find, nil, recorded)
	wantStatus(t, got["error cases"], Warn, "reached 1 error path", "find.py:5 find: raise ValueError('x')")

	got, _, _ = notCompared(t, "find.py", "def find(a: str) -> str:\n    if a == '':\n        raise KeyError(\"can't\")\n    return a\n", find, nil,
		`{"fn":"find","args":[""],"error":"KeyError: \"can't\""}`)
	wantStatus(t, got["error cases"], Pass)

	// Two raises of one key: which of them was reached is not known.
	got, _, _ = notCompared(t, "find.py", "def find(a: str) -> str:\n    if a == '':\n        raise KeyError('empty')\n    if a == 'x':\n        raise KeyError('empty')\n    return a\n", find, nil, recorded)
	wantStatus(t, got["error cases"], Pass, "not known whether a recorded call reached 2 error paths")
}

func TestAnErrorOfAConstructorIsReadFromTheFirstResult(t *testing.T) {
	source := "export class Box {\n  private n: number\n  constructor(n: number) {\n    if (n < 1) throw new RangeError('too small')\n    this.n = n\n  }\n  get(): number { return this.n }\n}\n"
	box := []core.Class{{Name: "Box", File: "box.ts", Line: 1, Methods: []core.Export{{Name: "get", File: "box.ts", Line: 7}}}}
	ok := `{"class":"Box","ctor":[1],"calls":[{"method":"get","args":[]}],"results":[{"ok":null},{"ok":1}]}`
	threw := `{"class":"Box","ctor":[0],"calls":[],"results":[{"error":"too small","error_type":"RangeError"}]}`
	got, _, _ := notCompared(t, "box.ts", source, nil, box, ok)
	wantStatus(t, got["error cases"], Warn, "box.ts:4 Box.constructor", `{"class":"Box","ctor":["<input that reaches`)
	got, _, _ = notCompared(t, "box.ts", source, nil, box, ok, threw)
	wantStatus(t, got["error cases"], Pass)
}

func TestAWaivedErrorPathIsQuiet(t *testing.T) {
	got, moduleDir, m := notCompared(t, "levy.ts", levyTS, levyExports, nil, levyNegative)
	wantStatus(t, got["error cases"], Warn)
	root := filepath.Join(moduleDir, "..", "..")
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{ "name": "levy" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := standing.Waive(root, []string{"error:levy.ts#levy:throw new TypeError('blocked amount')"}, "blocked by the bank"); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, checksOf(moduleDir, m)["error cases"], Pass)
}

func TestAnErrorOfAFunctionExportedUnderAnotherNameIsMatched(t *testing.T) {
	source := "function slug(s) {\n  if (s === '') throw new TypeError('empty one')\n  return s\n}\nmodule.exports = { slugify: slug }\n"
	exports := []core.Export{{Name: "slugify", File: "a.cjs", Line: 1}}
	got, _, _ := notCompared(t, "a.cjs", source, exports, nil, `{"fn":"slugify","args":[""],"error":"empty one","error_type":"TypeError"}`)
	if c := got["error cases"]; c.Detail != "each has a recorded failing case" {
		t.Errorf("%+v", c)
	}
	got, _, _ = notCompared(t, "a.cjs", source, exports, nil, `{"fn":"slugify","args":["a"],"ok":"a"}`)
	wantStatus(t, got["error cases"], Warn, `{"fn":"slugify"`)
}

func TestAFileWriteIsNamedAndALocalOpenOrACommentIsNot(t *testing.T) {
	got, _, _ := notCompared(t, "levy.ts", levyTS, levyExports, nil, levyReturns)
	wantStatus(t, got["side effects"], Pass, "direct calls only")

	source := strings.ReplaceAll(levyTS, "return open(text)", "appendFileSync('a.log', text); return text")
	got, _, _ = notCompared(t, "levy.ts", source, levyExports, nil, levyReturns)
	c := got["side effects"]
	wantStatus(t, c, Warn, "makes 1 direct call whose effect is not compared", "levy.ts:9 note: `fs.appendFileSync` changes a file")
	if !c.Passed() {
		t.Error("a warning must not fail the gate")
	}
}

func TestTheFunctionAModuleExportsWithoutANameIsRead(t *testing.T) {
	const body = "{ if (s === 'zz') throw new TypeError('rare one'); fs.writeFileSync('x', s); return s }"
	for _, c := range []struct{ file, source string }{
		{"a.cjs", "const fs = require('fs')\nmodule.exports = function (s) " + body + "\n"},
		{"a.cjs", "const fs = require('fs')\nexports = module.exports = function (s) " + body + "\n"},
		{"a.cjs", "const fs = require('fs')\nmodule.exports = async (s) => " + body + "\n"},
		{"a.cjs", "const fs = require('fs')\nconst fix = (s) => " + body + "\nmodule.exports = (s) => fix(s)\n"},
		{"a.mjs", "import fs from 'node:fs'\nexport default function (s) " + body + "\n"},
		{"a.mjs", "import fs from 'node:fs'\nexport default (s) => " + body + "\n"},
	} {
		got, _, _ := notCompared(t, c.file, c.source, []core.Export{{Name: "default", File: c.file, Line: 2}}, nil, `{"fn":"default","args":["a"],"ok":"a"}`)
		if !strings.Contains(got["side effects"].Detail, "writeFileSync") || !strings.Contains(got["error cases"].Detail, "rare one") {
			t.Errorf("%s: %+v", c.source, got)
		}
	}
}

func TestAnExportWhoseBodyIsNotFoundIsUnknownAndNotClean(t *testing.T) {
	got, _, _ := notCompared(t, "levy.ts", levyTS, []core.Export{{Name: "elsewhere", File: "levy.ts", Line: 900}}, nil, levyReturns)
	wantStatus(t, got["side effects"], Warn, "not known: elsewhere in levy.ts")
	wantStatus(t, got["error cases"], Pass, "not every error path is listed")
}

func TestALanguageWithoutAReaderSaysNothingLooked(t *testing.T) {
	_, moduleDir, m := notCompared(t, "levy.ts", levyTS, levyExports, nil, levyReturns)
	m.Language, m.Unit = core.LangJava, "Levy.java"
	m.Exports = []core.Export{{Name: "levy", File: "Levy.java", Line: 3}}
	raised := []RaiseSite{{Export: "levy", File: "Levy.java", Line: 4, Text: `if (a < 0) throw new IllegalStateException("closed");`}}
	got := notComparedChecks(moduleDir, m, raised, pass("error cases", "x"))
	wantStatus(t, got[1], Warn, "nothing looked for", "Java")
	// Its registry lists no error path, so the way out through a waiver is not offered.
	wantStatus(t, got[0], Warn, `Levy.java:4 levy: throw new IllegalStateException("closed");`, "--inputs <file>")
	if strings.Contains(got[0].Detail, "waive") {
		t.Errorf("a waiver the registry would refuse is offered: %s", got[0].Detail)
	}
}

func TestAResultThatIsAFunctionFailsAndAFunctionInsideOneIsSaid(t *testing.T) {
	results := func(line string) *Check { return functionResultsCheck(evidence.ParseCases(line)) }
	c := results(`{"fn":"adder","args":[1],"ok":{"$function":""}}`)
	if c == nil || c.Passed() || !strings.Contains(c.Fix, "--keep adder") {
		t.Errorf("%+v", c)
	}
	c = results(`{"class":"Box","ctor":[],"calls":[{"method":"get","args":[]}],"results":[{"ok":null},{"ok":{"$function":"g"}}]}`)
	if c == nil || c.Passed() || !strings.Contains(c.Detail, "`Box.get`") || !strings.Contains(c.Fix, "--keep Box`") {
		t.Errorf("%+v", c)
	}
	c = results(`{"fn":"box","args":[],"ok":{"n":1,"on":{"$function":"on"}}}`)
	if c == nil {
		t.Fatal("a function inside a result is not said")
	}
	wantStatus(t, *c, Warn, "`box` returned data with a function inside")
	c = results(`{"fn":"adder","args":[1],"ok":{"$function":""}}` + "\n" + `{"fn":"box","args":[],"ok":{"on":{"$function":"on"}}}`)
	wantStatus(t, *c, Fail, "`adder` returned a function", "`box` returned data with a function inside")
	for _, ok := range []string{`{"n":1}`, `{"$object":{"$function":"status"}}`, `[{"$object":{"$function":"status"}}]`} {
		if c := results(`{"fn":"box","args":[],"ok":` + ok + `}`); c != nil {
			t.Errorf("%s: %+v", ok, c)
		}
	}
}

func TestAlmostOnlyErrorsIsSaidForOneReturnAndNotForAHundred(t *testing.T) {
	said := func(returned, threw int) []string {
		var lines []string
		for range returned {
			lines = append(lines, levyReturns)
		}
		for range threw {
			lines = append(lines, levyNegative)
		}
		_, moduleDir, m := notCompared(t, "levy.ts", levyTS, levyExports, nil, lines...)
		return almostOnlyErrors(moduleDir, m)
	}
	if got := said(1, 230); len(got) != 1 || !strings.Contains(got[0], "`levy`") || !strings.Contains(got[0], "1 of its 231 recorded calls") {
		t.Errorf("%q", got)
	}
	if got := said(100, 20); got != nil {
		t.Errorf("%q", got)
	}
}

// Each place is named; only a unit with very many of them is cut, and the count says so.
func TestEveryPlaceIsListedUpToALimit(t *testing.T) {
	source := func(n int) string {
		return "import os\n\ndef f(x: int) -> int:\n" + strings.Repeat("    os.remove('a')\n", n) + "    return x\n"
	}
	exports := []core.Export{{Name: "f", File: "a.py", Line: 3}}
	got, _, _ := notCompared(t, "a.py", source(7), exports, nil, `{"fn":"f","args":[1],"ok":1}`)
	wantStatus(t, got["side effects"], Warn, "a.py:4 f:", "a.py:10 f:")
	got, _, _ = notCompared(t, "a.py", source(notComparedListed+2), exports, nil, `{"fn":"f","args":[1],"ok":1}`)
	wantStatus(t, got["side effects"], Warn, "and 2 more")
}
