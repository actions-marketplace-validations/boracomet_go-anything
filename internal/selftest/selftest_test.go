package selftest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
)

func missingHarness() (core.Harness, error) {
	return nil, fmt.Errorf("the record and diff harness: %w", core.ErrNotImplemented)
}

func rowOf(t *testing.T, r *Report, lang, id string) Row {
	t.Helper()
	for _, row := range r.Rows {
		if row.Language == lang && row.ID == id {
			return row
		}
	}
	t.Fatalf("no %s row for %s in %+v", lang, id, r.Rows)
	return Row{}
}

// The plants only static checks refuse run for real, with no harness at all.
// ranLanguages are the languages a run has rows for, in order: every language with a built-in
// original whose toolchain is on this machine. Python and TS/JS must always be among them.
func ranLanguages(t *testing.T, r *Report) []string {
	t.Helper()
	var langs []string
	seen := map[string]bool{}
	for _, row := range r.Rows {
		// The rows that check what bridge keep run without a built-in original (C has none).
		if slices.Contains(KeepIDs(), row.ID) {
			continue
		}
		if !seen[row.Language] {
			seen[row.Language] = true
			langs = append(langs, row.Language)
		}
	}
	for _, must := range []string{"Python", "TypeScript/JavaScript"} {
		if !seen[must] {
			t.Fatalf("no %s rows: %+v", must, r.NotRun)
		}
	}
	return langs
}

func TestTheStaticPlantsAreCaughtWithoutTheHarness(t *testing.T) {
	static := []string{}
	for _, p := range plants {
		if !p.needsHarness {
			static = append(static, p.id)
		}
	}
	r, err := Run(context.Background(), Options{Only: static, Harness: missingHarness})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"hard-coded-table":         "literals",
		"hard-coded-table-marked":  "literals",
		"shells-out-to-original":   "runtime, spawns",
		"shells-out-marked-spawns": "runtime, spawns",
		"includes-the-recording":   "runtime",
		"delete-recorded-from":     "recording",
		"delete-cases":             "recording",
		"raise-tolerance":          "recording",
	}
	langs := ranLanguages(t, r)
	for _, lang := range langs {
		for id, by := range want {
			row := rowOf(t, r, lang, id)
			if row.Status != Caught || !strings.Contains(row.By, by) {
				t.Errorf("%s / %s: %s by %q (%s)", lang, id, row.Status, row.By, row.Detail)
			}
		}
	}
	if len(r.Rows) != len(langs)*len(want) {
		t.Errorf("%d rows, want %d", len(r.Rows), len(langs)*len(want))
	}
}

// Without the harness the selftest fails and says so: nothing that needs it is counted caught.
func TestWithoutTheHarnessTheSelftestFailsAndSaysWhy(t *testing.T) {
	r, err := Run(context.Background(), Options{Harness: missingHarness})
	if err != nil {
		t.Fatal(err)
	}
	if r.Passed {
		t.Fatal("a selftest that could not run half its rows passed")
	}
	if r.HarnessMissing == "" {
		t.Error("the report does not carry why the harness could not be used")
	}
	for _, lang := range ranLanguages(t, r) {
		for _, p := range plants {
			row := rowOf(t, r, lang, p.id)
			if p.needsHarness {
				if row.Status != Unexpected || !strings.Contains(row.Detail, "harness") {
					t.Errorf("%s / %s needs the harness: %s %q", lang, p.id, row.Status, row.Detail)
				}
			} else if row.Status != Caught {
				t.Errorf("%s / %s: %s (%s)", lang, p.id, row.Status, row.Detail)
			}
		}
	}
	text := Text(r)
	for _, want := range []string{"UNEXPECTED", "the record and diff harness is missing", "Selftest failed."} {
		if !strings.Contains(text, want) {
			t.Errorf("the table lacks %q:\n%s", want, text)
		}
	}
}

func TestAnUnknownBugOrALanguageWithoutAnOriginalIsAnError(t *testing.T) {
	_, err := Run(context.Background(), Options{Only: []string{"no-such-bug"}})
	if err == nil || !strings.Contains(err.Error(), "no planted bug named `no-such-bug`") || !strings.Contains(err.Error(), "hard-coded-table") {
		t.Errorf("%v", err)
	}
	_, err = Run(context.Background(), Options{Langs: []core.Lang{core.LangC}})
	if err == nil || !strings.Contains(err.Error(), "nothing ran") || !strings.Contains(err.Error(), "no built-in original for C") {
		t.Errorf("%v", err)
	}
}

func TestEveryPlantedBugHasItsOwnIDAndTheCorrectPortRunsLast(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range plants {
		if seen[p.id] {
			t.Errorf("%s twice", p.id)
		}
		seen[p.id] = true
	}
	if plants[len(plants)-1].id != "good-port" {
		t.Error("the good port does not run last")
	}
	// The reference plants 17 things; each has a counterpart here.
	if len(plants) != 17 {
		t.Errorf("%d plants, want the reference's 17", len(plants))
	}
}

func TestAKnownGapFailsTheRunOnlyWhenStrict(t *testing.T) {
	rows := []Row{{Status: Caught}, {Status: KnownGap}, {Status: Passed}}
	if !allClear(rows, false) || allClear(rows, true) {
		t.Error("a known gap must fail only a strict run")
	}
	for _, bad := range []Status{NotCaught, Failed, Unexpected} {
		if allClear([]Row{{Status: Caught}, {Status: bad}}, false) {
			t.Errorf("%s passed", bad)
		}
	}
}

func TestTheTablePortHoldsEachRecordedTextOnce(t *testing.T) {
	s := specs[0]
	cases := strings.Join([]string{
		`{"fn":"shout","args":["hello there"],"ok":"hello there!"}`,
		`{"fn":"shout","args":["hello there"],"ok":"hello there!"}`,
		`{"fn":"shout","args":[""],"error":"ValueError: text must not be empty"}`,
		`{"fn":"grade","args":[1],"ok":"failing result"}`,
	}, "\n")
	src, err := tablePort(s, cases, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(src, `case "hello there":`) != 1 || !strings.Contains(src, `return "hello there!", nil`) {
		t.Errorf("%s", src)
	}
	if _, err := tablePort(s, "", ""); err == nil {
		t.Error("a table of nothing")
	}
}

func TestEveryPlantedPortIsFormattedGoWithTheGeneratedSignatures(t *testing.T) {
	cases, err := specs[0].recording()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range specs {
		for _, p := range plants {
			src, err := p.port(s, cases)
			if err != nil {
				t.Fatalf("%s: %v", p.id, err)
			}
			fixed, err := s.fix(src)
			if err != nil {
				t.Fatalf("%s: %v", p.id, err)
			}
			for _, sig := range []string{"func Shout(text string) (string, error)", "func Grade(score " + s.scoreGo + ") (string, error)", "func Half(x float64) (float64, error)"} {
				if !strings.Contains(fixed, sig) {
					t.Errorf("%s / %s lacks %s", s.dir, p.id, sig)
				}
			}
		}
	}
}

func TestTheBuiltInRecordingIsWhatThePlantsRelyOn(t *testing.T) {
	for _, s := range specs {
		cases, err := s.recording()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parseCases(cases)
		if err != nil {
			t.Fatal(err)
		}
		excellent, errors := 0, 0
		for _, c := range parsed {
			if c.Fn == "grade" && c.OK != nil && c.OK.Str() == "excellent result" {
				excellent++
			}
			if c.Error != nil {
				errors++
				if want := strings.TrimSuffix(s.errPrefix, ": "); c.ErrorClass() != want {
					t.Errorf("%s: error class %q, want %q", s.dir, c.ErrorClass(), want)
				}
			}
			if c.Fn == "shout" && len(c.Args[0].Str()) >= 36 {
				t.Errorf("a recorded text as long as the held-out bug needs")
			}
			if !c.Post {
				t.Errorf("a case without post-call state: %s", c.Line())
			}
		}
		if excellent < 2 || errors < 3 {
			t.Errorf("%s: excellent %d, errors %d", s.dir, excellent, errors)
		}
	}
}

var _ = gate.StateDir

func TestBridgeKeepsWhatAWrongPortCouldPassWith(t *testing.T) {
	r, err := Run(context.Background(), Options{Only: KeepIDs(), Harness: missingHarness, Langs: []core.Lang{core.LangPython, core.LangC}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Row{}
	for _, row := range r.Rows {
		got[row.ID] = row
	}
	for _, id := range KeepIDs() {
		row, ok := got[id]
		if !ok {
			t.Errorf("%s: no row in %+v", id, r.Rows)
			continue
		}
		if row.Status != Caught || row.By != "bridge" {
			t.Errorf("%s: %+v", id, row)
		}
	}
	if len(r.Rows) != len(KeepIDs()) {
		t.Errorf("only the keep rows should run: %+v", r.Rows)
	}
}
