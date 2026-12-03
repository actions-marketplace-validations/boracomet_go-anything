package obligations

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The rule that decides whether a family is complete, without reading a single file: the Go
// counterpart of rust-anything's `obligations::tests` (mod.rs).

func ev(l core.Lang, found, unresolved int) evidence {
	e := evidence{lang: l, shape: "library", hasDetector: l == core.LangTS || l == core.LangPython, found: found, unresolved: unresolved}
	if unresolved > 0 {
		e.firstUnresolved = "src/a.ts:3"
	}
	return e
}

func rule(f Family, e evidence) Completeness {
	c, _ := completeness(f, e)
	return c
}

var surfaceOnly4 = []Family{Command, Flag, Route, Env}

func TestALanguageWithoutADetectorIsUnknownNeverNoneFound(t *testing.T) {
	for _, f := range surfaceOnly4 {
		c, reason := completeness(f, ev(core.LangRuby, 0, 0))
		if c != Unknown {
			t.Errorf("%s: %s", f, c)
		}
		if !strings.Contains(reason, "Ruby") || !strings.Contains(reason, f.Noun()) {
			t.Errorf("%s: %q", f, reason)
		}
	}
}

func TestAFamilyNoDetectorReadsIsUnknownEvenInALanguageThatHasOthers(t *testing.T) {
	e := ev(core.LangPython, 0, 0)
	e.hasDetector = false
	for _, f := range surfaceOnly4 {
		if c, reason := completeness(f, e); c != Unknown || !strings.Contains(reason, "no "+f.Noun()+" detector for Python yet") {
			t.Errorf("%s: %s %q", f, c, reason)
		}
	}
}

func TestUnresolvedSitesMakeAFamilyPartialOrUnknown(t *testing.T) {
	for _, f := range surfaceOnly4 {
		c, reason := completeness(f, ev(core.LangTS, 2, 3))
		if c != Partial || !strings.Contains(reason, "3 sites") || !strings.Contains(reason, "src/a.ts:3") {
			t.Errorf("%s: %s %q", f, c, reason)
		}
		if got := rule(f, ev(core.LangPython, 0, 1)); got != Unknown {
			t.Errorf("%s with one site and nothing found: %s", f, got)
		}
	}
}

func TestNothingFoundIsNoneFoundOnlyWithoutTheEntryPoint(t *testing.T) {
	for _, l := range []core.Lang{core.LangTS, core.LangPython} {
		if c, reason := completeness(Env, ev(l, 0, 0)); c != NoneFound || reason != "no inventoried file reads the environment" {
			t.Errorf("env: %s %q", c, reason)
		}
		for _, f := range []Family{Command, Flag, Route} {
			if c, reason := completeness(f, ev(l, 0, 0)); c != NoneFound || !strings.Contains(reason, "entry point") {
				t.Errorf("%s: %s %q", f, c, reason)
			}
		}
		cli := ev(l, 0, 0)
		cli.hasCLI = true
		for _, f := range []Family{Command, Flag} {
			if c, reason := completeness(f, cli); c != Unknown || !strings.Contains(reason, "no argument parser was recognised") {
				t.Errorf("%s with a CLI entry point: %s %q", f, c, reason)
			}
		}
		if rule(Route, cli) != NoneFound {
			t.Error("a CLI has no route")
		}
		server := ev(l, 0, 0)
		server.hasServer = true
		if c, reason := completeness(Route, server); c != Unknown || !strings.Contains(reason, "no route was recognised") {
			t.Errorf("route with a server entry point: %s %q", c, reason)
		}
		if rule(Command, server) != NoneFound {
			t.Error("a server has no command")
		}
	}
}

func TestAParserSeenInUseMakesNothingFoundNoneFoundNotUnknown(t *testing.T) {
	parser := []string{"commander"}
	for _, l := range []core.Lang{core.LangTS, core.LangPython} {
		for _, hasCLI := range []bool{false, true} {
			e := ev(l, 0, 0)
			e.hasCLI, e.recognised = hasCLI, parser
			for _, f := range []Family{Command, Flag} {
				c, reason := completeness(f, e)
				if c != NoneFound || !strings.Contains(reason, "commander declares no "+f.Noun()) {
					t.Errorf("%s: %s %q", f, c, reason)
				}
			}
		}
		// An unenumerated site wins over the recognised parser.
		gap := ev(l, 0, 1)
		gap.hasCLI, gap.recognised = true, parser
		if rule(Flag, gap) != Unknown {
			t.Error("a site must win over a recognised parser")
		}
		// A recognised framework with no route proves nothing.
		server := ev(l, 0, 0)
		server.hasServer, server.recognised = true, parser
		if rule(Route, server) != Unknown {
			t.Error("a framework with no route proves nothing")
		}
	}
}

func TestASurfaceFamilyWithItemsAndNoGapIsEnumeratedNeverComplete(t *testing.T) {
	for _, f := range surfaceOnly4 {
		if c, reason := completeness(f, ev(core.LangTS, 4, 0)); c != Enumerated || reason != notAProof {
			t.Errorf("%s: %s %q", f, c, reason)
		}
	}
}

// No input evidence makes a surface family say `complete`: not the items found, not a recognised
// parser, not a missing entry point.
func TestNoEvidenceMakesASurfaceFamilyComplete(t *testing.T) {
	parser := []string{"commander"}
	for _, f := range surfaceOnly4 {
		for _, l := range []core.Lang{core.LangTS, core.LangPython, core.LangRuby} {
			for _, found := range []int{0, 3} {
				for _, unresolved := range []int{0, 2} {
					for _, cs := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
						for _, recognised := range [][]string{nil, parser} {
							e := ev(l, found, unresolved)
							e.hasCLI, e.hasServer, e.recognised = cs[0], cs[1], recognised
							c := rule(f, e)
							if c == Complete {
								t.Fatalf("%s %s found=%d unresolved=%d %v: complete", f, l, found, unresolved, cs)
							}
							wantOpen := unresolved > 0 || !e.hasDetector
							if found == 0 && unresolved == 0 && e.hasDetector {
								switch f {
								case Command, Flag:
									wantOpen = cs[0] && len(recognised) == 0
								case Route:
									wantOpen = cs[1]
								}
							}
							if c.IsOpen() != wantOpen {
								t.Errorf("%s %s found=%d unresolved=%d %v %v: %s", f, l, found, unresolved, cs, recognised, c)
							}
						}
					}
				}
			}
		}
	}
}

func TestOnlyTheExportFamilyCanBeComplete(t *testing.T) {
	if c, reason := completeness(Export, ev(core.LangTS, 5, 0)); c != Complete || reason != "" {
		t.Errorf("exports read in full: %s %q", c, reason)
	}
	if c, reason := completeness(Export, ev(core.LangTS, 5, 2)); c != Partial || !strings.Contains(reason, "2 sites could not be enumerated (first at src/a.ts:3)") {
		t.Errorf("exports with a site: %s %q", c, reason)
	}
	if c, _ := completeness(Export, ev(core.LangPython, 0, 1)); c != Unknown {
		t.Errorf("no export found and a site: %s", c)
	}
	// A language read without a tree is never complete, with or without a site.
	if c, reason := completeness(Export, ev(core.LangRuby, 3, 0)); c != Partial || !strings.Contains(reason, "Ruby") {
		t.Errorf("Ruby exports: %s %q", c, reason)
	}
	if c, _ := completeness(Export, ev(core.LangRuby, 0, 0)); c != Unknown {
		t.Errorf("Ruby with no export: %s", c)
	}
	// The error paths are never complete: what called code raises cannot be read in a statement.
	if c, reason := completeness(ErrorPath, ev(core.LangPython, 3, 0)); c != Partial || reason != errorPathLimit {
		t.Errorf("error paths: %s %q", c, reason)
	}
	if c, reason := completeness(ErrorPath, ev(core.LangRuby, 0, 0)); c != Unknown || !strings.Contains(reason, "no error-path detector for Ruby yet") {
		t.Errorf("error paths of a language without a reader: %s %q", c, reason)
	}
	if c, _ := completeness(ErrorPath, ev(core.LangTS, 0, 1)); c != Unknown {
		t.Errorf("error paths with a site and nothing found: %s", c)
	}
}

func TestFamilyAndStateNamesRoundTripAndTheErrorListsTheValidOnes(t *testing.T) {
	for _, f := range Families {
		if got, err := ParseFamily(f.Label()); err != nil || got != f {
			t.Errorf("%s: %v %v", f, got, err)
		}
	}
	for _, c := range []Completeness{Complete, Enumerated, Partial, Unknown, NoneFound} {
		if got, err := ParseCompleteness(c.Label()); err != nil || got != c {
			t.Errorf("%s: %v %v", c, got, err)
		}
	}
	if _, err := ParseFamily("routes"); err == nil || !strings.Contains(err.Error(), "unknown family `routes` (one of export, command, flag, route, env, error-path)") {
		t.Errorf("%v", err)
	}
	if _, err := ParseCompleteness("done"); err == nil || !strings.Contains(err.Error(), "one of complete, enumerated, partial, unknown, none-found") {
		t.Errorf("%v", err)
	}
	if !Partial.IsOpen() || !Unknown.IsOpen() || Complete.IsOpen() || Enumerated.IsOpen() || NoneFound.IsOpen() {
		t.Error("only partial and unknown are open")
	}
	if !Enumerated.NeedsAttestation() || !NoneFound.NeedsAttestation() || Complete.NeedsAttestation() || Unknown.NeedsAttestation() {
		t.Error("only enumerated and none-found need a person's word")
	}
}

func TestIDsAreBuiltFromTheFileAndTheNameAndNeverFromALine(t *testing.T) {
	if got := exportID("src/a.ts", "Box.first"); got != "export:src/a.ts#Box.first" {
		t.Error(got)
	}
	long := "throw new Error('" + strings.Repeat("x", 100) + "')"
	id := errorID("a.ts", "f", long)
	if want := "error:a.ts#f:" + long[:60]; id != want {
		t.Errorf("%s", id)
	}
	f := func(fam Family, name, scope string) Found { return Found{Family: fam, Name: name, Scope: scope} }
	for _, c := range []struct {
		found Found
		want  string
	}{
		{f(Command, "build", ""), "command:cli.py#build"},
		{f(Flag, "--out", "build"), "flag:cli.py#build/--out"},
		{f(Flag, "--verbose", ""), "flag:cli.py#--verbose"},
		{f(Route, "GET /users/:id", ""), "route:cli.py#GET /users/:id"},
		{f(Env, "HOME", ""), "env:HOME"},
		{f(Export, "x", ""), ""},
		{f(ErrorPath, "x", ""), ""},
	} {
		if got := surfaceID(c.found, "cli.py"); got != c.want {
			t.Errorf("%v: %q, want %q", c.found, got, c.want)
		}
	}
}

func TestTwoIdenticalStatementsOfOneFunctionAreTwoObligations(t *testing.T) {
	mk := func(line int) draft { return mkDraft(ErrorPath, "error:a.ts#f:throw x", "f", "a.ts", line, "", nil) }
	out := disambiguate([]draft{mk(9), mk(3), mk(5)})
	var ids []string
	for _, d := range out {
		ids = append(ids, d.o.ID)
	}
	if strings.Join(ids, " ") != "error:a.ts#f:throw x error:a.ts#f:throw x~2 error:a.ts#f:throw x~3" || out[0].line != 3 {
		t.Errorf("%v (first at line %d)", ids, out[0].line)
	}
}

func TestAnEnvironmentVariableHasOneIDAndTheFirstReadIsItsSite(t *testing.T) {
	env := func(file string, line int) draft { return mkDraft(Env, "env:HOME", "HOME", file, line, "", nil) }
	cmd := func(line int) draft { return mkDraft(Command, "command:cli.py#run", "run", "cli.py", line, "", nil) }
	out := dedupeSurface([]draft{env("b.py", 1), env("a.py", 9), env("a.py", 2), cmd(4), cmd(4), cmd(8)})
	var got []string
	for _, d := range out {
		got = append(got, d.o.ID+"@"+d.o.Site)
	}
	want := "env:HOME@a.py:2 command:cli.py#run@cli.py:4 command:cli.py#run~2@cli.py:8"
	// Sorted by file then line: a.py:2 (env), cli.py:4, cli.py:8.
	if strings.Join(got, " ") != want {
		t.Errorf("%v", got)
	}
}
