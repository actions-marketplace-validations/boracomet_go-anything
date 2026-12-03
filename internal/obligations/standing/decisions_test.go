package standing

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

// journalWith is a journal where each ADR is titled and cites what it is given between backticks.
func journalWith(entries ...any) *Journal {
	var b strings.Builder
	b.WriteString("# Decisions\n")
	for i := 0; i < len(entries); i += 2 {
		fmt.Fprintf(&b, "\n## %s: a decision\nStatus: accepted\n", entries[i].(string))
		for _, name := range entries[i+1].([]string) {
			fmt.Fprintf(&b, "Decision: `%s`\n", name)
		}
	}
	return ParseJournal(b.String())
}

// titled is the journal that goodDecisions assumes: each ADR names what its entry decides.
func titled(ids ...string) *Journal {
	all := []string{"export:a#f", "command", "export:b#g", "flag"}
	var entries []any
	for _, id := range ids {
		entries = append(entries, id, all)
	}
	return journalWith(entries...)
}

func faultsOf(t *testing.T, text string, j *Journal) []string {
	t.Helper()
	_, err := parseDecisions(text, j)
	if err == nil {
		t.Fatal("the file is wrong")
	}
	message := err.Error()
	if !strings.HasPrefix(message, "invalid "+DecisionsFile+":") {
		t.Fatal(message)
	}
	var out []string
	for _, l := range strings.Split(message, "\n")[1:] {
		out = append(out, strings.TrimPrefix(strings.TrimSpace(l), "- "))
	}
	return out
}

func hasFault(list []string, needle string) bool {
	for _, f := range list {
		if strings.Contains(f, needle) {
			return true
		}
	}
	return false
}

const goodDecisions = `
[[waive]]
adr = "ADR-001"
date = "2026-11-26"
reason = "helpers reached through the commands"
pattern = "export:*"
items = ["export:a#f", "export:b#g"]

[[attest]]
adr = "ADR-002"
date = "2026-11-26"
family = "command"
reason = "the usage text lists them"
state = "enumerated"
obligations = 6
unlisted = 0
fingerprint = "9f3a0c1d2b4e5f60"
`

func TestAGoodFileIsReadInFull(t *testing.T) {
	d, err := parseDecisions(goodDecisions, titled("ADR-001", "ADR-002"))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Waives) != 1 || !slices.Equal(d.Waives[0].Items, []string{"export:a#f", "export:b#g"}) {
		t.Fatal(d.Waives)
	}
	if d.Waives[0].Pattern == nil || *d.Waives[0].Pattern != "export:*" {
		t.Fatal(d.Waives[0].Pattern)
	}
	a := d.Attests[0]
	if a.Family != obligations.Command || a.State != obligations.Enumerated || a.Obligations != 6 {
		t.Fatal(a)
	}
	if w := d.Waived()["export:b#g"]; w == nil || w.ADR != "ADR-001" {
		t.Fatal(w)
	}
	if d.Attestation(obligations.Flag) != nil {
		t.Fatal("flag is not attested")
	}
}

func TestEveryFaultIsListedAndNothingIsApplied(t *testing.T) {
	text := `
colour = "red"

[[waive]]
adr = "ADR-009"
date = "2026-02-30"
reason = ""
items = []
extra = 1

[[waive]]
adr = ""
date = "2026-11-26"
reason = "two\nlines"
items = ["a", "a", 3]
pattern = ""

[[attest]]
adr = "ADR-001"
date = "yesterday"
family = "colour"
reason = "ok"
state = "complete"
obligations = -1
fingerprint = "XYZ"
`
	list := faultsOf(t, text, titled("ADR-001"))
	for _, needle := range []string{
		"unknown key `colour`",
		"[[waive]] #1: ADR-009 is not in go/DECISIONS.md: a waiver only holds with its decision record",
		"[[waive]] #1: `date` `2026-02-30` is not a date",
		"[[waive]] #1: `reason`: the reason is empty",
		"[[waive]] #1: `items` is empty",
		"[[waive]] #1: unknown key `extra`",
		"[[waive]] #2: `adr` is missing or empty",
		"[[waive]] #2: `reason`: the reason must be on one line",
		"[[waive]] #2: `a` is listed twice in `items`",
		"[[waive]] #2: `items` holds something that is not a non-empty string",
		"[[waive]] #2: `pattern` must be a non-empty string",
		"[[attest]] #1: `date` `yesterday`",
		"[[attest]] #1: unknown family `colour`",
		"[[attest]] #1: `state` is `complete`",
		"[[attest]] #1: `obligations` must be a whole number",
		"[[attest]] #1: `unlisted` must be a whole number",
		"[[attest]] #1: `fingerprint` `XYZ` is not 16 lowercase hexadecimal digits",
	} {
		if !hasFault(list, needle) {
			t.Errorf("missing %q in %q", needle, list)
		}
	}
}

func TestAWaiverNamedTwiceAndAnAttestationRepeatedAreFaults(t *testing.T) {
	text := goodDecisions + "\n[[waive]]\nadr = \"ADR-003\"\ndate = \"2026-11-27\"\nreason = \"again\"\nitems = [\"export:a#f\"]\n\n[[attest]]\nadr = \"ADR-004\"\ndate = \"2026-11-27\"\nfamily = \"command\"\nreason = \"again\"\nstate = \"enumerated\"\nobligations = 6\nunlisted = 0\nfingerprint = \"9f3a0c1d2b4e5f60\"\n"
	list := faultsOf(t, text, titled("ADR-001", "ADR-002", "ADR-003", "ADR-004"))
	if !slices.Contains(list, "`export:a#f` is waived twice (ADR-001 and ADR-003)") {
		t.Fatal(list)
	}
	if !hasFault(list, "`command` is attested twice with the same fingerprint") {
		t.Fatal(list)
	}
}

func TestANewAttestationOfAFamilyReplacesTheOldOneWithoutDeletingIt(t *testing.T) {
	text := goodDecisions + "\n[[attest]]\nadr = \"ADR-003\"\ndate = \"2026-11-27\"\nfamily = \"command\"\nreason = \"after the change\"\nstate = \"enumerated\"\nobligations = 7\nunlisted = 0\nfingerprint = \"0000000000000001\"\n"
	d, err := parseDecisions(text, titled("ADR-001", "ADR-002", "ADR-003"))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Attests) != 2 || d.Attestation(obligations.Command).ADR != "ADR-003" {
		t.Fatal(d.Attests)
	}
}

func TestTheTablesMustBeArraysOfTablesAndTheTextMustParse(t *testing.T) {
	list := faultsOf(t, "waive = 3\nattest = \"x\"\n", titled())
	if !hasFault(list, "`waive` must be written as `[[waive]]` tables") || !hasFault(list, "`attest` must be written as `[[attest]]` tables") {
		t.Fatal(list)
	}
	_, err := parseDecisions("this is = = not toml", titled())
	if err == nil || !strings.HasPrefix(err.Error(), "invalid go/obligations-decisions.toml: ") {
		t.Fatal(err)
	}
}

func TestAnADRTitledTwiceIsAFaultForEveryDecisionThatCitesIt(t *testing.T) {
	text := "[[waive]]\nadr = \"ADR-007\"\ndate = \"2026-11-26\"\nreason = \"r\"\nitems = [\"export:a#f\"]\n\n[[attest]]\nadr = \"ADR-007\"\ndate = \"2026-11-26\"\nfamily = \"command\"\nreason = \"r\"\nstate = \"enumerated\"\nobligations = 1\nunlisted = 0\nfingerprint = \"9f3a0c1d2b4e5f60\"\n"
	j := ParseJournal("## ADR-007: a\n`export:a#f` `command`\n\n## ADR-007: b\n`export:a#f` `command`\n")
	_, err := parseDecisions(text, j)
	if err == nil {
		t.Fatal("ambiguous record")
	}
	for _, entry := range []string{"[[waive]] #1", "[[attest]] #1"} {
		want := entry + ": ADR-007 is titled 2 times in go/DECISIONS.md (lines 1, 4)"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %s", want, err)
		}
	}
}

func TestTheSectionMustNameWhatTheDecisionDecides(t *testing.T) {
	waive := func(first string) string {
		return fmt.Sprintf("[[waive]]\nadr = \"ADR-012\"\ndate = \"2026-11-26\"\nreason = \"r\"\nitems = [\"%s\", \"export:b#g\"]\n", first)
	}
	// A section that cites only the second id does not decide the first.
	_, err := parseDecisions(waive("export:a#f"), journalWith("ADR-012", []string{"export:b#g"}))
	if err == nil || !strings.Contains(err.Error(), "[[waive]] #1: ADR-012 does not mention `export:a#f`: ") {
		t.Fatal(err)
	}
	// A longer name that contains the first does not name it either.
	if _, err := parseDecisions(waive("export:a#f"), journalWith("ADR-012", []string{"export:a#fg"})); err == nil {
		t.Fatal("a longer name named it")
	}
	// The first id cited is enough.
	if _, err := parseDecisions(waive("export:a#f"), journalWith("ADR-012", []string{"export:a#f"})); err != nil {
		t.Fatal(err)
	}
	// An attestation must name its family.
	attest := "[[attest]]\nadr = \"ADR-013\"\ndate = \"2026-11-26\"\nfamily = \"flag\"\nreason = \"r\"\nstate = \"enumerated\"\nobligations = 1\nunlisted = 0\nfingerprint = \"9f3a0c1d2b4e5f60\"\n"
	_, err = parseDecisions(attest, journalWith("ADR-013", []string{"command"}))
	if err == nil || !strings.Contains(err.Error(), "[[attest]] #1: ADR-013 does not mention `flag`: ") {
		t.Fatal(err)
	}
	if _, err := parseDecisions(attest, journalWith("ADR-013", []string{"flag"})); err != nil {
		t.Fatal(err)
	}
}

func TestAnADRNamedOnlyInsideACodeBlockDoesNotHoldADecision(t *testing.T) {
	text := "[[waive]]\nadr = \"ADR-020\"\ndate = \"2026-11-26\"\nreason = \"r\"\nitems = [\"export:a#f\"]\n"
	j := ParseJournal("## ADR-001: a\n```\n## ADR-020: x\n`export:a#f`\n```\n")
	_, err := parseDecisions(text, j)
	if err == nil || !strings.Contains(err.Error(), "ADR-020 is not in go/DECISIONS.md") {
		t.Fatal(err)
	}
}

func TestASizeAllowanceIsReadAndTheLastOneForAUnitCounts(t *testing.T) {
	entry := func(adr, max string) string {
		return fmt.Sprintf("[[size]]\nadr = \"%s\"\ndate = \"2026-12-02\"\nreason = \"r\"\nunit = \"src/scrape.py\"\nmax = %s\n", adr, max)
	}
	j := journalWith("ADR-001", []string{"src/scrape.py"}, "ADR-002", []string{"src/scrape.py"})
	d, err := parseDecisions(entry("ADR-001", "6")+"\n"+entry("ADR-002", "4.5"), j)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Sizes) != 2 {
		t.Fatal(d.Sizes)
	}
	if s := d.Size("src/scrape.py"); s == nil || s.ADR != "ADR-002" || s.Max != 4.5 {
		t.Fatal(s)
	}
	if d.Size("src/other.py") != nil {
		t.Fatal("src/other.py has no allowance")
	}
}

func TestASizeAllowanceNeedsAUnitItsADRNamesAndAMaxOverTheCap(t *testing.T) {
	text := "[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"r\"\nmax = 3\nlines = 9\n\n" +
		"[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"r\"\nunit = \"src/b.py\"\nmax = \"6\"\n\n" +
		"[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"r\"\nunit = \"src/c.py\"\nmax = 6\n"
	_, err := parseDecisions(text, journalWith("ADR-001", []string{"src/b.py"}))
	if err == nil {
		t.Fatal("faults expected")
	}
	for _, fault := range []string{
		"[[size]] #1: unknown key `lines`",
		"[[size]] #1: `unit` is missing or empty",
		"[[size]] #1: `max` must be a number greater than 3",
		"[[size]] #2: `max` must be a number greater than 3",
		"[[size]] #3: ADR-001 does not mention `src/c.py`",
	} {
		if !strings.Contains(err.Error(), fault) {
			t.Errorf("missing %q in %s", fault, err)
		}
	}
}

func TestAReasonIsOneNonEmptyLine(t *testing.T) {
	if reasonFault("because") != "" {
		t.Fatal("a plain reason")
	}
	for _, bad := range []string{"", "   ", "a\nb", "a\rb"} {
		if reasonFault(bad) == "" {
			t.Errorf("%q", bad)
		}
	}
}
