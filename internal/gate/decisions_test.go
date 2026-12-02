package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// oversizedPythonPort is a unit of 10 lines of Python and a port of 119 one-line functions and the package line: 12.0x.
func oversizedPythonPort(t *testing.T) (repo, mod string, m *core.Manifest, files []*goFile, sources []string) {
	t.Helper()
	repo, mod = newPort(t)
	var py, goSrc strings.Builder
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&py, "x%d = %d\n", i, i)
	}
	writeFile(t, filepath.Join(repo, "scrape.py"), py.String())
	goSrc.WriteString("package port\n\n")
	for i := 0; i < 119; i++ {
		fmt.Fprintf(&goSrc, "func f%d() int { return %d }\n", i, i)
	}
	writeFile(t, filepath.Join(mod, "port", "port.go"), goSrc.String())
	m = mustManifest(t, mod)
	m.Unit = "scrape.py"
	sources = []string{filepath.Join(repo, "scrape.py")}
	return repo, mod, m, loadFiles(t, mod), sources
}

func writeADR(t *testing.T, repo string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, "go", "DECISIONS.md"), "# Decisions\n\n## ADR-001: Allow `scrape.py` a larger port\nStatus: accepted\n")
}

func allowSize(t *testing.T, repo, max string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, "go", "obligations-decisions.toml"),
		"[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"re-implements html.parser and the bs4 tree builder\"\nunit = \"scrape.py\"\nmax = "+max+"\n")
}

// Ports of the three tests of the reference's gate.rs.
func TestASizeDecisionLetsALargerPortPassAndSaysSo(t *testing.T) {
	repo, _, m, files, sources := oversizedPythonPort(t)
	writeADR(t, repo)
	var notes []string
	before := sizeCheck(files, m, sources, nil, repo, &notes)
	allowSize(t, repo, "15")
	after := sizeCheck(files, m, sources, nil, repo, &notes)
	if before.Status != Fail {
		t.Errorf("without a decision: %+v", before)
	}
	if after.Status != Pass || !strings.HasSuffix(after.Detail, "(12.0x); allowed up to 15x by ADR-001: re-implements html.parser and the bs4 tree builder") {
		t.Errorf("with the decision: %+v", after)
	}
	want := "`size` passed at 12.0x on ADR-001 of go/DECISIONS.md, which allows up to 15x: re-implements html.parser and the bs4 tree builder"
	if len(notes) != 1 || notes[0] != want {
		t.Errorf("notes: %q", notes)
	}
}

func TestAPortOverItsSizeDecisionStillFails(t *testing.T) {
	repo, _, m, files, sources := oversizedPythonPort(t)
	writeADR(t, repo)
	allowSize(t, repo, "5.5")
	var notes []string
	c := sizeCheck(files, m, sources, nil, repo, &notes)
	if c.Status != Fail || !strings.HasSuffix(c.Detail, "(12.0x); over the 5.5x that ADR-001 allows") {
		t.Errorf("%+v", c)
	}
	if len(notes) != 0 {
		t.Errorf("notes: %q", notes)
	}
}

func TestAnOversizedPortFailsWhenTheDecisionsCannotBeRead(t *testing.T) {
	repo, _, m, files, sources := oversizedPythonPort(t)
	writeADR(t, repo)
	allowSize(t, repo, "2")
	c := sizeCheck(files, m, sources, nil, repo, new([]string))
	if c.Status != Fail || !strings.Contains(c.Detail, "the size decisions could not be read: invalid go/obligations-decisions.toml") {
		t.Errorf("%+v", c)
	}
}

// An unreadable decisions file only matters to a port over 3x.
func TestADecisionsFileIsOnlyReadForAPortOverTheLimit(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(repo, "go", "obligations-decisions.toml"), "this is not toml [")
	m := mustManifest(t, mod)
	src, _ := SourceOriginal{}.SourceFiles(m, mod)
	if c := sizeCheck(loadFiles(t, mod), m, src, nil, repo, new([]string)); c.Status != Pass {
		t.Errorf("%+v", c)
	}
}

func journalOf(entries map[string][]string) journal {
	var b strings.Builder
	b.WriteString("# Decisions\n")
	for _, id := range []string{"ADR-001", "ADR-002"} {
		names, ok := entries[id]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "\n## %s: a decision\nStatus: accepted\n", id)
		for _, n := range names {
			fmt.Fprintf(&b, "Decision: `%s`\n", n)
		}
	}
	return parseJournal(b.String())
}

func TestASizeAllowanceIsReadAndTheLastOneForAUnitCounts(t *testing.T) {
	entry := func(adr, max string) string {
		return fmt.Sprintf("[[size]]\nadr = %q\ndate = \"2026-12-02\"\nreason = \"r\"\nunit = \"src/scrape.py\"\nmax = %s\n", adr, max)
	}
	j := journalOf(map[string][]string{"ADR-001": {"src/scrape.py"}, "ADR-002": {"src/scrape.py"}})
	d, err := parseDecisions(entry("ADR-001", "6")+"\n"+entry("ADR-002", "4.5"), j)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.sizes) != 2 {
		t.Fatalf("%d sizes", len(d.sizes))
	}
	if s := d.size("src/scrape.py"); s == nil || s.ADR != "ADR-002" || s.Max != 4.5 {
		t.Errorf("%+v", s)
	}
	if d.size("src/other.py") != nil {
		t.Error("a unit with no decision has one")
	}
}

func TestASizeAllowanceNeedsAUnitItsADRNamesAndAMaxOverTheCap(t *testing.T) {
	text := "[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"r\"\nmax = 3\nlines = 9\n\n" +
		"[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"r\"\nunit = \"src/b.py\"\nmax = \"6\"\n\n" +
		"[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"r\"\nunit = \"src/c.py\"\nmax = 6\n"
	_, err := parseDecisions(text, journalOf(map[string][]string{"ADR-001": {"src/b.py"}}))
	if err == nil {
		t.Fatal("a wrong file was read")
	}
	for _, fault := range []string{
		"[[size]] #1: unknown key `lines`",
		"[[size]] #1: `unit` is missing or empty",
		"[[size]] #1: `max` must be a number greater than 3",
		"[[size]] #2: `max` must be a number greater than 3",
		"[[size]] #3: ADR-001 does not mention `src/c.py`",
	} {
		if !strings.Contains(err.Error(), fault) {
			t.Errorf("no %q in\n%v", fault, err)
		}
	}
}

func TestADecisionNeedsItsADRDateAndReason(t *testing.T) {
	j := journalOf(map[string][]string{"ADR-001": {"u.py"}})
	text := "[[size]]\nadr = \"ADR-020\"\ndate = \"2026-02-30\"\nreason = \"two\\nlines\"\nunit = \"u.py\"\nmax = 5\n\n" +
		"[[size]]\ndate = \"2026-12-02\"\nunit = \"u.py\"\nmax = 5\n"
	_, err := parseDecisions(text, j)
	if err == nil {
		t.Fatal("a wrong file was read")
	}
	for _, fault := range []string{
		"ADR-020 is not in go/DECISIONS.md: a size allowance only holds with its decision record",
		"`date` `2026-02-30` is not a date written YYYY-MM-DD",
		"`reason`: the reason must be on one line",
		"[[size]] #2: `adr` is missing or empty",
		"[[size]] #2: `reason` is missing: say why",
	} {
		if !strings.Contains(err.Error(), fault) {
			t.Errorf("no %q in\n%v", fault, err)
		}
	}
}

func TestAnADRTitledTwiceOrOnlyInACodeBlockDoesNotHold(t *testing.T) {
	entry := "[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"r\"\nunit = \"u.py\"\nmax = 5\n"
	twice := parseJournal("## ADR-001: a\n`u.py`\n\n## ADR-0001: b\n`u.py`\n")
	if _, err := parseDecisions(entry, twice); err == nil || !strings.Contains(err.Error(), "ADR-001 is titled 2 times in go/DECISIONS.md (lines 1, 4)") {
		t.Errorf("%v", err)
	}
	inBlock := parseJournal("# Decisions\n\n```\n## ADR-001: an example\n`u.py`\n```\n")
	if _, err := parseDecisions(entry, inBlock); err == nil || !strings.Contains(err.Error(), "ADR-001 is not in go/DECISIONS.md") {
		t.Errorf("%v", err)
	}
	// The section runs to the next title: a name in the next one is not this ADR's.
	next := parseJournal("## ADR-001: a\nnothing here\n\n## ADR-002: b\n`u.py`\n")
	if _, err := parseDecisions(entry, next); err == nil || !strings.Contains(err.Error(), "ADR-001 does not mention `u.py`") {
		t.Errorf("%v", err)
	}
	if _, err := parseDecisions("[[size]]\n", journalOf(nil)); err == nil {
		t.Error("an empty entry was read")
	}
	if _, err := parseDecisions("[sizes]\nx = 1\n", journalOf(nil)); err == nil || !strings.Contains(err.Error(), "unknown key `sizes`") {
		t.Errorf("%v", err)
	}
	if _, err := parseDecisions("size = 3\n", journalOf(nil)); err == nil || !strings.Contains(err.Error(), "`size` must be written as `[[size]]` tables") {
		t.Errorf("%v", err)
	}
}

func TestAReasonIsOneNonEmptyLine(t *testing.T) {
	if reasonFault("because") != "" || reasonFault("") == "" || reasonFault("   ") == "" || reasonFault("a\nb") == "" || reasonFault("a\rb") == "" || reasonFault("a\x01b") == "" {
		t.Error("reasonFault")
	}
}

func TestTheDecisionsFileIsOpenedUnderTheRepositoryGuard(t *testing.T) {
	repo := t.TempDir()
	outside := filepath.Join(t.TempDir(), "d.toml")
	writeFile(t, outside, "[[size]]\n")
	if err := os.MkdirAll(filepath.Join(repo, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "go", "obligations-decisions.toml")); err != nil {
		t.Skip("no symlinks here")
	}
	if _, err := SizeAllowance(repo, "u.py"); err == nil || !strings.Contains(err.Error(), "a link that leaves the repository") {
		t.Errorf("%v", err)
	}
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, "go", "obligations-decisions.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := SizeAllowance(other, "u.py"); err == nil || !strings.Contains(err.Error(), "not an ordinary file") {
		t.Errorf("a folder: %v", err)
	}
	if s, err := SizeAllowance(t.TempDir(), "u.py"); s != nil || err != nil {
		t.Errorf("no file: %v %v", s, err)
	}
}

// The decision is read from the repository the manifest names, in a whole gate.
func TestAGateSaysWhichSizeDecisionItUsed(t *testing.T) {
	repo, mod := newPort(t)
	var b strings.Builder
	b.WriteString("package port\n\n")
	for i := 0; i < 90; i++ {
		fmt.Fprintf(&b, "func filler%d() int { return %d }\n", i, i)
	}
	writeFile(t, filepath.Join(mod, "port", "filler.go"), b.String())
	writeFile(t, filepath.Join(repo, "go", "DECISIONS.md"), "# Decisions\n\n## ADR-001: Allow `textkit.py` a larger port\nStatus: accepted\n")
	writeFile(t, filepath.Join(repo, "go", "obligations-decisions.toml"),
		"[[size]]\nadr = \"ADR-001\"\ndate = \"2026-12-02\"\nreason = \"it carries what Python has built in\"\nunit = \"textkit.py\"\nmax = 20\n")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	c := checkOf(t, out, "size")
	if c.Status != Pass || !strings.Contains(c.Detail, "allowed up to 20x by ADR-001: it carries what Python has built in") {
		t.Errorf("%+v", c)
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "`size` passed at") || !strings.Contains(Text(out), "note: `size` passed at") {
		t.Errorf("the report does not name the decision:\n%s", Text(out))
	}
}
