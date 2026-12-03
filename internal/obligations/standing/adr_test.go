package standing

import (
	"slices"
	"strings"
	"testing"
)

func strp(s string) *string { return &s }

func TestDatesComeFromTheUnixEpochInUTC(t *testing.T) {
	for secs, want := range map[int64]string{
		0:             "1970-01-01",
		86_399:        "1970-01-01",
		86_400:        "1970-01-02",
		951_782_400:   "2000-02-29",
		1_704_067_199: "2023-12-31",
		1_704_067_200: "2024-01-01",
		1_709_164_800: "2024-02-29",
		1_709_251_200: "2024-03-01",
		1_795_651_200: "2026-11-26",
	} {
		if got := dateOf(secs); got != want {
			t.Errorf("dateOf(%d) = %s, want %s", secs, got, want)
		}
	}
}

func TestADateIsValidOnlyWhenTheCalendarHasIt(t *testing.T) {
	for _, ok := range []string{"2026-11-26", "2024-02-29", "2000-02-29", "1999-12-31"} {
		if !isDate(ok) {
			t.Errorf("%s should be a date", ok)
		}
	}
	for _, bad := range []string{"2026-02-29", "1900-02-29", "2026-13-01", "2026-00-10", "2026-04-31",
		"2026-4-1", "26-04-01", "2026/04/01", "2026-04-01 ", ""} {
		if isDate(bad) {
			t.Errorf("%q should not be a date", bad)
		}
	}
}

func TestTheNextNumberFollowsTheLargestOneAndNeverRenumbers(t *testing.T) {
	check := func(text *string, want string) {
		t.Helper()
		if got := nextID(text); got != want {
			t.Errorf("nextID = %s, want %s", got, want)
		}
	}
	check(nil, "ADR-001")
	check(strp("# Decisions\n"), "ADR-001")
	check(strp("# D\n\n## ADR-002: b\n\n## ADR-009: a\n\n## ADR-004: c\n"), "ADR-010")
	// Four digits and a title without a colon count; a deeper title or a mention does not.
	check(strp("## ADR-0999: x\n## ADR-1000\n### ADR-5000: nested\ntext ## ADR-7000: inline\n"), "ADR-1001")
}

func TestANumberTitledTwiceStillGivesTheLargestPlusOne(t *testing.T) {
	text := "## ADR-003: a\n\n## ADR-007: b\n\n## ADR-007: c\n"
	if got := nextID(&text); got != "ADR-008" {
		t.Fatal(got)
	}
	j := ParseJournal(text)
	if got := j.LinesOf("ADR-007"); !slices.Equal(got, []int{3, 5}) {
		t.Fatal(got)
	}
	if _, ok := j.Section("ADR-007"); ok {
		t.Fatal("a number titled twice has no section")
	}
	if _, ok := j.Section("ADR-003"); !ok {
		t.Fatal("ADR-003 has a section")
	}
}

func TestTitlesAreReadAtTheStartOfALineOnly(t *testing.T) {
	j := ParseJournal("## ADR-001: a\nsee ## ADR-002: b\n### ADR-003: c\n## ADR-004: d\n## ADR-0050x\n")
	var found []string
	for _, id := range []string{"ADR-001", "ADR-002", "ADR-003", "ADR-004", "ADR-0050x"} {
		if len(j.LinesOf(id)) > 0 {
			found = append(found, id)
		}
	}
	if !slices.Equal(found, []string{"ADR-001", "ADR-004"}) {
		t.Fatal(found)
	}
}

func TestATitleInsideACodeBlockIsNotATitle(t *testing.T) {
	text := "# D\n\n## ADR-001: real\nbody\n\n```md\n## ADR-009: example\n```\n\n~~~\n## ADR-010: tilde example\n~~~\n\n## ADR-002: second\n"
	j := ParseJournal(text)
	if len(j.LinesOf("ADR-009")) != 0 || len(j.LinesOf("ADR-010")) != 0 {
		t.Fatal("a title in a block counted")
	}
	if got := nextID(&text); got != "ADR-003" {
		t.Fatal(got)
	}
	// The block is part of the section it is in, and does not close it.
	first, _ := j.Section("ADR-001")
	if !strings.Contains(first, "ADR-009: example") || !strings.Contains(first, "ADR-010: tilde example") || strings.Contains(first, "second") {
		t.Fatal(first)
	}
}

func TestAFenceClosesOnlyWithTheSameCharacterAndEnoughOfIt(t *testing.T) {
	// ```` opens; ``` does not close; ~~~ does not close; ```` closes.
	j := ParseJournal("````\n```\n## ADR-005: still code\n~~~\n````\n## ADR-006: real\n")
	if len(j.LinesOf("ADR-005")) != 0 || !slices.Equal(j.LinesOf("ADR-006"), []int{6}) {
		t.Fatal(j.LinesOf("ADR-005"), j.LinesOf("ADR-006"))
	}
	// An unclosed fence covers the end of the text.
	if len(ParseJournal("## ADR-001: a\n```\n## ADR-002: b\n").LinesOf("ADR-002")) != 0 {
		t.Fatal("unclosed fence")
	}
	// A block indented by four spaces is not a fence.
	if got := ParseJournal("    ```\n## ADR-003: c\n").LinesOf("ADR-003"); !slices.Equal(got, []int{2}) {
		t.Fatal(got)
	}
	// A backtick fence whose info line holds a backtick is not a fence.
	if got := ParseJournal("```a`b\n## ADR-004: d\n").LinesOf("ADR-004"); !slices.Equal(got, []int{2}) {
		t.Fatal(got)
	}
}

func TestASectionRunsToTheNextLevelTwoHeading(t *testing.T) {
	j := ParseJournal("## ADR-001: a\none `x`\n### sub\nstill `y`\n## Notes\nnot part\n## ADR-002: b\n")
	a, _ := j.Section("ADR-001")
	if !names(a, "x") || !names(a, "y") || strings.Contains(a, "not part") {
		t.Fatal(a)
	}
	// A name is named only in full and between backticks.
	if names("`export:a#fg`", "export:a#f") || names("export:a#f", "export:a#f") {
		t.Fatal("names matched a part or a bare name")
	}
}

func TestASectionIsAppendedAfterABlankLineInTheProjectFormat(t *testing.T) {
	rec := record{title: "Waive 2 obligations", context: "two things", decision: "waived", consequences: "nothing proves them"}
	first := withSection(nil, "ADR-001", "2026-11-26", rec)
	want := "# Decisions\n\n## ADR-001: Waive 2 obligations\nStatus: accepted (2026-11-26)\nContext: two things\nDecision: waived\nConsequences: nothing proves them\n"
	if first != want {
		t.Fatalf("%q", first)
	}
	second := withSection(&first, "ADR-002", "2026-11-27", rec)
	if !strings.HasPrefix(second, first) || !strings.Contains(second, "\n\n## ADR-002: Waive 2 obligations\nStatus: accepted (2026-11-27)\n") {
		t.Fatalf("%q", second)
	}
	// A text with no final newline, or with several, still gets a blank line.
	if loose := withSection(strp("# Mine\n\nnotes"), "ADR-001", "2026-11-26", rec); !strings.HasPrefix(loose, "# Mine\n\nnotes\n\n## ADR-001:") {
		t.Fatalf("%q", loose)
	}
	if many := withSection(strp("# Mine\n\n\n\n"), "ADR-001", "2026-11-26", rec); !strings.HasPrefix(many, "# Mine\n\n## ADR-001:") {
		t.Fatalf("%q", many)
	}
}

func TestADRNumbersAreComparedByValueNotByText(t *testing.T) {
	j := ParseJournal("## ADR-007: a\n`x`\n\n## ADR-0007: b\n`y`\n")
	// The same number, titled twice, however the one citing it writes it.
	for _, c := range []string{"ADR-007", "ADR-0007", "ADR-7"} {
		if got := j.LinesOf(c); !slices.Equal(got, []int{1, 4}) {
			t.Errorf("%s: %v", c, got)
		}
		if _, ok := j.Section(c); ok {
			t.Errorf("%s has a section", c)
		}
	}
	// A single title: `ADR-7` and `ADR-007` both designate it.
	one := ParseJournal("## ADR-007: a\n`x`\n")
	if !slices.Equal(one.LinesOf("ADR-7"), []int{1}) {
		t.Fatal(one.LinesOf("ADR-7"))
	}
	if _, ok := one.Section("ADR-0007"); !ok {
		t.Fatal("ADR-0007")
	}
	if len(one.LinesOf("ADR-8")) != 0 {
		t.Fatal("ADR-8")
	}
	// What is not an ADR id designates nothing.
	for _, odd := range []string{"", "ADR-", "ADR-x", "adr-7", "ADR-7a", " ADR-7"} {
		if len(one.LinesOf(odd)) != 0 {
			t.Errorf("%q", odd)
		}
	}
}

func TestALevelOneHeadingClosesASectionButNotInsideACodeBlock(t *testing.T) {
	a, _ := ParseJournal("## ADR-001: a\n`x`\n# Other\n`y`\n").Section("ADR-001")
	if !names(a, "x") || names(a, "y") {
		t.Fatal(a)
	}
	a, _ = ParseJournal("## ADR-001: a\n`x`\n```\n# not a heading\n```\n`y`\n").Section("ADR-001")
	if !names(a, "x") || !names(a, "y") {
		t.Fatal(a)
	}
}

func TestVerifyRefusesAJournalTheReaderWouldNotShowTheNewADRIn(t *testing.T) {
	rec := record{title: "Waive 1 obligation", context: "c", decision: "d", consequences: "e"}
	compose := func(existing *string) (string, string) {
		id := nextID(existing)
		return id, withSection(existing, id, "2026-11-26", rec)
	}
	// An unclosed block: the ADR would fall inside it.
	open := "# D\n\n```md\n## ADR-001: example\n"
	id, composed := compose(&open)
	err := verifyADR(&open, composed, id, nil)
	if err == nil || !strings.Contains(err.Error(), "not closed") || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatal(err)
	}
	// A sound journal: the ADR is seen, once.
	sound := "# D\n"
	id, composed = compose(&sound)
	if err := verifyADR(&sound, composed, id, nil); err != nil {
		t.Fatal(err)
	}
	// A thing the decision cites and the section does not name: refused.
	if err := verifyADR(&sound, composed, id, []string{"absent"}); err == nil || !strings.Contains(err.Error(), "would not name") {
		t.Fatal(err)
	}
	// A missing journal: it starts with its title, and the ADR is seen in it.
	id, composed = compose(nil)
	if err := verifyADR(nil, composed, id, nil); err != nil {
		t.Fatal(err)
	}
}
