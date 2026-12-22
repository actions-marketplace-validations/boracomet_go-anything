package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// A Python and a TypeScript original with two classes that both have a method `add`: the one of
// Tally fails on purpose, the one of Plain does not. No function is exported.
var classOriginals = []struct {
	lang         core.Lang
	file, source string
	ctor         string // the constructor as the checks name it
	raises       string // where the constructor, then Tally.add fail
	error        string // what a recorded failing step holds
}{
	{core.LangPython, "tally.py", `class Plain:
    def add(self, n: int) -> int:
        return n


class Tally:
    def __init__(self, sep: str) -> None:
        if not sep:
            raise ValueError("empty separator")
        self._sep = sep

    def add(self, n: int) -> int:
        if n < 0:
            raise ValueError("negative")
        return n
`, "Tally.__init__", "Tally.__init__ tally.py:9|Tally.add tally.py:14", `{"error":"ValueError: no"}`},
	{core.LangTS, "tally.ts", `export class Plain {
  add(n: number): number {
    return n
  }
}

export class Tally {
  #sep: string
  constructor(sep: string) {
    if (!sep) throw new Error('empty separator')
    this.#sep = sep
  }
  add(n: number): number {
    if (n < 0) throw new RangeError('negative')
    return n
  }
}
`, "Tally.constructor", "Tally.constructor tally.ts:10|Tally.add tally.ts:14", `{"error":"no","error_type":"Error"}`},
}

const classPort = `package port

import "errors"

type Plain struct{}

func NewPlain() (*Plain, error) { return &Plain{}, nil }

func (p *Plain) Add(n int64) (int64, error) { return n, nil }

type Tally struct{ sep string }

func NewTally(sep string) (*Tally, error) {
	if sep == "" {
		return nil, errors.New("ValueError: empty separator")
	}
	return &Tally{sep: sep}, nil
}

func (t *Tally) Add(n int64) (int64, error) {
	if n < 0 {
		return 0, errors.New("ValueError: negative")
	}
	return n, nil
}
`

// newClassPort is a port module of original i with the given port and recorded cases.
func newClassPort(t *testing.T, i int, port, cases string) string {
	t.Helper()
	o := classOriginals[i]
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(repo, o.file), o.source)
	if err := os.Remove(filepath.Join(mod, "port", "port_test.go")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(mod, "port", "port.go"), port)
	line := func(text string) int {
		return strings.Count(o.source[:strings.LastIndex(o.source, text)], "\n") + 1
	}
	m := mustManifest(t, mod)
	number := []core.Param{{Name: "n", TSType: "number"}}
	m.Unit, m.Language, m.Exports = o.file, o.lang, []core.Export{}
	m.Classes = []core.Class{
		{Name: "Plain", File: o.file, Line: 1, Constructor: []core.Param{},
			Methods: []core.Export{{Name: "add", File: o.file, Line: 2, Params: number, Returns: "number"}}},
		{Name: "Tally", File: o.file, Line: line("class Tally"), Constructor: []core.Param{{Name: "sep", TSType: "string"}},
			Methods: []core.Export{{Name: "add", File: o.file, Line: line("add("), Params: number, Returns: "number"}}},
	}
	if err := m.Write(mod); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(mod, core.CasesFile), cases)
	rerecord(t, mod)
	return mod
}

const (
	plainCase  = `{"class":"Plain","ctor":[],"calls":[{"args":[1],"method":"add"}],"results":[{"ok":true},{"ok":1}]}` + "\n"
	happyTally = `{"class":"Tally","ctor":[","],"calls":[{"args":[1],"method":"add"}],"results":[{"ok":true},{"ok":1}]}` + "\n"
)

// failingCases are the recorded cases with a failing constructor and a failing call of Tally.
func failingCases(step string) (ctor, add string) {
	return `{"class":"Tally","ctor":[""],"calls":[],"results":[` + step + `]}` + "\n",
		`{"class":"Tally","ctor":[","],"calls":[{"args":[1],"method":"add"},{"args":[-1],"method":"add"}],"results":[{"ok":true},{"ok":1},` + step + `]}` + "\n"
}

func forEachClassOriginal(t *testing.T, f func(t *testing.T, i int)) {
	for i, o := range classOriginals {
		t.Run(string(o.lang), func(t *testing.T) {
			t.Parallel()
			f(t, i)
		})
	}
}

// `error cases` said "the original fails on purpose nowhere" for a class that raises.
func TestAClassThatRaisesNeedsARecordedFailingCase(t *testing.T) {
	t.Parallel()
	forEachClassOriginal(t, func(t *testing.T, i int) {
		o := classOriginals[i]
		ctor, add := failingCases(o.error)
		at := strings.Split(o.raises, "|")
		says := func(site string) string { return strings.Replace(site, " ", " fails at ", 1) }

		out := runGate(t, newClassPort(t, i, classPort, plainCase+happyTally), gateOpts(), withHarness(&fakeHarness{}))
		wantRefused(t, out, "error cases", says(at[0]), says(at[1]))
		if c := checkOf(t, out, "error cases"); strings.Contains(c.Detail, "Plain") {
			t.Errorf("the class that never fails is named:\n%s", c.Detail)
		}

		// A failing call says nothing about the constructor.
		out = runGate(t, newClassPort(t, i, classPort, plainCase+happyTally+add), gateOpts(), withHarness(&fakeHarness{}))
		wantRefused(t, out, "error cases", says(at[0]))
		if c := checkOf(t, out, "error cases"); strings.Contains(c.Detail, "Tally.add") {
			t.Errorf("the method with a recorded failing call is named:\n%s", c.Detail)
		}

		out = runGate(t, newClassPort(t, i, classPort, plainCase+happyTally+add+ctor), gateOpts(), withHarness(&fakeHarness{}))
		wantPassed(t, out, "error cases")
		if c := checkOf(t, out, "error cases"); !strings.Contains(c.Detail, "each of the 2 functions that fail in the original has a recorded failing case") {
			t.Errorf("error cases: %s", c.Detail)
		}
		wantPassed(t, out, "panics")
	})
}

// A panic in the port of a class was never looked at.
func TestAPanicInAMethodThatFailsInTheOriginalIsRefused(t *testing.T) {
	t.Parallel()
	forEachClassOriginal(t, func(t *testing.T, i int) {
		o := classOriginals[i]
		ctor, add := failingCases(o.error)
		gated := func(old, new string) *Outcome {
			t.Helper()
			port := strings.Replace(classPort, old, new, 1)
			if port == classPort {
				t.Fatalf("the port has no %q", old)
			}
			return runGate(t, newClassPort(t, i, port, plainCase+happyTally+add+ctor), gateOpts(), withHarness(&fakeHarness{}))
		}
		wantRefused(t, gated(`return 0, errors.New("ValueError: negative")`, `panic("negative")`), "panics", "panic( in Tally.Add")
		wantRefused(t, gated(`return nil, errors.New("ValueError: empty separator")`, `panic("empty separator")`), "panics", "panic( in NewTally")
		// Plain.add never fails in the original: the method of its name in Tally does not make it.
		wantPassed(t, gated(`Add(n int64) (int64, error) { return n, nil }`, `Add(n int64) (int64, error) { if n > 1<<60 { panic("never") }; return n, nil }`), "panics")
	})
}

func TestRaiseSitesOfAClassAreThoseOfItsOwnBody(t *testing.T) {
	sites := func(lang core.Lang, file, source string, classes ...core.Class) string {
		t.Helper()
		repo := t.TempDir()
		writeFile(t, filepath.Join(repo, file), source)
		m := &core.Manifest{Root: ".", Unit: file, Language: lang, ModuleName: "u-go", Classes: classes}
		got, err := SourceOriginal{}.RaiseSites(m, repo)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range got {
			out = append(out, s.Export+" "+s.File+":"+itoa(s.Line))
		}
		return strings.Join(out, "|")
	}
	class := func(name, file string, line int, methods ...string) core.Class {
		c := core.Class{Name: name, File: file, Line: line}
		for _, m := range methods {
			c.Methods = append(c.Methods, core.Export{Name: m, File: file, Line: line + 1})
		}
		return c
	}
	for _, o := range classOriginals {
		second := strings.Count(o.source[:strings.Index(o.source, "class Tally")], "\n") + 1
		if got := sites(o.lang, o.file, o.source, class("Plain", o.file, 1, "add"), class("Tally", o.file, second, "add")); got != o.raises {
			t.Errorf("%s: got %s, want %s", o.lang, got, o.raises)
		}
	}
	// The class inside is another one, and the `__init__` that runs is the last one.
	if got := sites(core.LangPython, "a.py", `from typing import overload


class A:
    @overload
    def __init__(self, x: int) -> None: ...
    @overload
    def __init__(self, x: str) -> None: ...
    def __init__(self, x):
        if not x:
            raise ValueError("empty")

    class Inner:
        def f(self):
            raise KeyError("inner")

    def f(self) -> int:
        return 1
`, class("A", "a.py", 4, "f")); got != "A.__init__ a.py:11" {
		t.Errorf("got %s", got)
	}
	// The manifest has the name callers see; another class of the file can have it inside.
	if got := sites(core.LangTS, "a.ts", `class Inner {
  f(): number { throw new Error('f') }
}
class Box {
  f(): number { return 1 }
}
export { Inner as Box }
`, class("Box", "a.ts", 1, "f")); got != "Box.f a.ts:2" {
		t.Errorf("got %s", got)
	}
}

// A method that fails only through what it calls has no `raise` of its own: its recorded failing
// step puts it among the functions `panics` follows.
func TestAFailedStepOfAScenarioCountsForTheMethodItCalled(t *testing.T) {
	c, err := core.ParseCase([]byte(`{"class":"Tally","ctor":[","],"calls":[{"args":[],"method":"a"},{"args":[],"method":"get_it"},{"args":[],"method":"b"}],"results":[{"ok":true},{"ok":1},{"error":"KeyError: 'x'"},{"ok":null}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := sortedKeys(recordedErrors(core.LangPython, []core.Case{c})); strings.Join(got, "|") != "Tally.get_it" {
		t.Errorf("recorded errors: %v", got)
	}
	m := &core.Manifest{Language: core.LangPython, Classes: []core.Class{{Name: "Tally", Methods: []core.Export{{Name: "a"}, {Name: "get_it"}, {Name: "b"}}}}}
	if got := sortedKeys(failingExports(m, nil, []core.Case{c})); strings.Join(got, "|") != "Tally.GetIt" {
		t.Errorf("failing exports: %v", got)
	}
	if got := sortedKeys(failingExports(m, []RaiseSite{{Export: "Tally.__init__"}}, nil)); strings.Join(got, "|") != "NewTally" {
		t.Errorf("failing exports: %v", got)
	}
}

// The type can hold the method through another one; then no method of the name is left out.
func TestAPanicInAMethodAClassEmbedsIsFound(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "tally.go"), "package port\n\ntype base struct{}\n\nfunc (b *base) Add() int { panic(\"base\") }\n\n// Tally embeds the method.\ntype Tally struct{ base }\n")
	if c := panicsOf(t, mod, "Tally.Add"); c.Status != Fail || !strings.Contains(c.Detail, "panic( in Add (called from Tally.Add)") {
		t.Errorf("%+v", c)
	}
}
