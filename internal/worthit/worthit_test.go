package worthit

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/profile"
)

func hot(name, file string, pct float64, exported bool) profile.Hot {
	return profile.Hot{Name: name, File: file, Line: 3, Unit: &file, Exported: exported, TotalPct: profile.Float(pct), Portable: true, Params: []string{"x"}}
}

func run(totalMs, ownPct float64, hot ...profile.Hot) *profile.Report {
	return &profile.Report{Language: core.LangPython, Command: []string{"python3", "./bench.py"}, TotalMs: profile.Float(totalMs), RepoPct: profile.Float(ownPct), Hot: hot}
}

// plan is an analysis with one unit per file.
func plan(files map[string]analyze.Status) *analyze.Report {
	r := &analyze.Report{}
	for f, s := range files {
		r.Units = append(r.Units, analyze.UnitReport{ID: f, Files: []string{f}, Status: s})
		r.Summary.Units++
		switch s {
		case analyze.Ready:
			r.Summary.Ready++
		case analyze.Caution:
			r.Summary.Caution++
		case analyze.Blocked:
			r.Summary.Blocked++
		case analyze.Keep:
			r.Summary.Keep++
		}
	}
	return r
}

func ready(files ...string) *analyze.Report {
	all := map[string]analyze.Status{}
	for _, f := range files {
		all[f] = analyze.Ready
	}
	return plan(all)
}

func asked(p *profile.Report, a *analyze.Report, target float64) *Report {
	return assess("/repo", ".", p, a, target)
}

func TestALowShareKeepsTheOriginal(t *testing.T) {
	r := asked(run(1000, 15, hot("parse", "a.py", 15, true)), ready("a.py"), DefaultTarget)
	if r.Verdict != KeepTheOriginal || r.Class != Unsuitable || !strings.Contains(r.Why, "at most 1.18x") {
		t.Errorf("%s %s: %s", r.Verdict, r.Class, r.Why)
	}
	if !strings.HasPrefix(r.Next, "Look at the runtime") {
		t.Error(r.Next)
	}
}

func TestAHotFunctionIsWorthACloserLook(t *testing.T) {
	r := asked(run(1000, 60, hot("other", "a.py", 20, true), hot("parse", "a.py", 44, true)), ready("a.py"), DefaultTarget)
	if r.Verdict != WorthACloserLook || r.Class != Recommended || r.Best == nil || r.Best.Name != "parse" || r.Best.Ceiling != 1.79 {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.Why, "a real port lands below it") || !strings.Contains(r.Next, "--function parse -- python3 ./bench.py") {
		t.Errorf("%s\n%s", r.Why, r.Next)
	}
}

func TestSeveralSmallFunctionsNeedALargerPort(t *testing.T) {
	r := asked(run(1000, 60, hot("a", "a.py", 15, true), hot("b", "a.py", 14, true)), ready("a.py"), DefaultTarget)
	if r.Verdict != OnlyALargerPort || r.Class != Experimental || r.Candidates[0].Class != Experimental {
		t.Errorf("%+v", r)
	}
	none := asked(run(1000, 60, hot("a", "a.py", 55, false)), ready("a.py"), DefaultTarget)
	if none.Verdict != OnlyALargerPort || none.Best != nil || !strings.Contains(none.Why, "`go` can port none of the hot functions") || !strings.Contains(none.Next, "profile") {
		t.Errorf("%s\n%s", none.Why, none.Next)
	}
}

// A function's share holds the library calls it makes, the project's own lines do not.
func TestLibraryTimeUnderAFunctionLiftsTheCeiling(t *testing.T) {
	r := asked(run(1000, 5, hot("render", "a.py", 80, true)), ready("a.py"), DefaultTarget)
	if r.Verdict != WorthACloserLook || r.Best.Ceiling != 5 {
		t.Errorf("%+v", r)
	}
}

func TestAShortRunIsNotEnoughEvidenceOrADoubt(t *testing.T) {
	for _, c := range []struct {
		ms      float64
		verdict Verdict
		class   Class
	}{{99.9, NotEnoughEvidence, NotMeasured}, {100, WorthACloserLook, Experimental}, {299.9, WorthACloserLook, Experimental}, {300, WorthACloserLook, Recommended}} {
		r := asked(run(c.ms, 60, hot("parse", "a.py", 60, true)), ready("a.py"), DefaultTarget)
		if r.Verdict != c.verdict || r.Class != c.class {
			t.Errorf("%v ms: %s %s, not %s %s", c.ms, r.Verdict, r.Class, c.verdict, c.class)
		}
	}
}

func TestTheTargetIsReachedAtTheCeilingNotAboveIt(t *testing.T) {
	p := func() *profile.Report { return run(1000, 50, hot("parse", "a.py", 50, true)) }
	if r := asked(p(), ready("a.py"), 2); r.Verdict != WorthACloserLook {
		t.Errorf("2.00x reaches 2.00x: %s", r.Verdict)
	}
	if r := asked(p(), ready("a.py"), 2.01); r.Verdict != KeepTheOriginal {
		t.Errorf("2.00x does not reach 2.01x: %s", r.Verdict)
	}
	for _, bad := range []float64{1, 0, -2, 100.1, math.Inf(1), math.NaN()} {
		if CheckTarget(bad) == nil {
			t.Errorf("%v is no target", bad)
		}
	}
}

func TestDoubtsMakeAPortExperimentalAndACertainOneIsNamedAfterIt(t *testing.T) {
	a := plan(map[string]analyze.Status{"a.py": analyze.Caution, "b.py": analyze.Ready})
	r := asked(run(1000, 90, hot("risky", "a.py", 60, true), hot("safe", "b.py", 40, true)), a, DefaultTarget)
	if r.Best.Name != "risky" || r.Best.Class != Experimental || !strings.Contains(r.Best.Why, "caution") {
		t.Errorf("%+v", r.Best)
	}
	if r.Class != Recommended || !strings.Contains(r.Why, "Recommended: safe (b.py:3)") || !strings.Contains(r.Next, "--function safe") {
		t.Errorf("%s %s\n%s", r.Class, r.Why, r.Next)
	}
	if r := asked(run(1000, 90, hot("x", "a.py", 60, true)), nil, DefaultTarget); r.Class != Experimental || !strings.Contains(r.Why, "was not analyzed") {
		t.Errorf("%s", r.Why)
	}
}

func TestATinyFunctionIsNotRecommendedAlone(t *testing.T) {
	h := hot("tiny", "a.py", 60, true)
	ns := profile.Float(400)
	h.NsPerCall = &ns
	r := asked(run(1000, 90, h), ready("a.py"), DefaultTarget)
	if r.Class != Experimental || !strings.Contains(r.Why, "a call takes 0.4 µs") || strings.Contains(r.Next, "--function") {
		t.Errorf("%s\n%s", r.Why, r.Next)
	}
}

func TestWaitsAreNotPortable(t *testing.T) {
	p := run(1000, 90, hot("parse", "a.py", 90, true))
	p.ChildPct = 55
	r := asked(p, ready("a.py"), DefaultTarget)
	if r.Verdict != KeepTheOriginal || r.Best != nil || r.Next != profile.ChildAdvice {
		t.Errorf("%+v", r)
	}
	h := hot("parse", "a.py", 50, true)
	half := profile.Float(40)
	h.ChildPct = &half
	if r := asked(run(1000, 30, h), ready("a.py"), DefaultTarget); float64(r.Best.Ceiling) != 1.43 {
		t.Errorf("the waits inside a function stay: %v", r.Best.Ceiling)
	}
}

func TestOnlyFunctionsGoAcceptsOutsideTheWorkloadAreNamed(t *testing.T) {
	why := "takes a callback"
	kept := hot("each", "a.py", 80, true)
	kept.JSOnly = &why
	r := asked(run(1000, 90, hot("main", "bench.py", 99, true), kept, hot("private", "a.py", 70, false), hot("parse", "a.py", 40, true)), ready("a.py", "bench.py"), DefaultTarget)
	if len(r.Candidates) != 1 || r.Candidates[0].Name != "parse" {
		t.Errorf("%+v", r.Candidates)
	}
}

func TestNothingPortableIsUnsuitableWhateverTheShares(t *testing.T) {
	r := asked(run(1000, 90, hot("parse", "a.py", 90, true)), plan(map[string]analyze.Status{"a.py": analyze.Blocked, "b.py": analyze.Keep}), DefaultTarget)
	if r.Class != Unsuitable || !strings.Contains(r.Why, "None of its 2 units can be ported: 1 blocked and 1 must stay in Python.") || strings.Contains(r.Next, "--function") {
		t.Errorf("%s %s\n%s", r.Class, r.Why, r.Next)
	}
}

func TestTheWorkloadScriptIsFoundHoweverItIsNamed(t *testing.T) {
	root := t.TempDir()
	for _, c := range []struct {
		command, file string
		in            bool
	}{
		{"./bench.py", "bench.py", true}, {"bench.py", "tools/bench.py", true}, {`tools\bench.py`, "tools/bench.py", true},
		{"bench.py", "mybench.py", false}, {"", "a.py", false}, {filepath.Join(root, "nothing.py"), "nothing.py", false},
	} {
		if got := inCommand(root, []string{"python3", c.command}, c.file); got != c.in {
			t.Errorf("%q names %s: %v", c.command, c.file, got)
		}
	}
}

func TestThePageAndTheJSONSayWhatACeilingLeavesOut(t *testing.T) {
	r := asked(run(1000, 60, hot("parse", "a.py", 44, true)), ready("a.py"), DefaultTarget)
	page := r.Markdown()
	for _, want := range []string{"# Is Go worth it? Worth a closer look", "ceiling 1.79x", "crossing the bridge", "Only `bench` on the finished port"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in\n%s", want, page)
		}
	}
	data, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"schema": "go-anything/worth-it@1"`, `"verdict": "worth-a-closer-look"`, `"class": "recommended"`, `"not_counted"`, `"profile"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
}
