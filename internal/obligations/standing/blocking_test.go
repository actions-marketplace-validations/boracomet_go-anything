package standing

// The parts of rust-anything's tests/obligations_blocking.rs that go through Waive, Attest, the
// decisions file, the journal and the wildcard sweep. The reference reads the result with
// `standing()`, which lives elsewhere: here the result is read with LoadWorld (what blocks and
// what is decided) and the files written. The Go registry does not list the commands and flags
// of a TypeScript CLI yet (its families are `unknown`), so a test that waived a command waives a
// wildcard here, which goes through the same path.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

// tsCLI is rust-anything's tests/fixtures/obligations-ts-cli/src/cli.ts.
const tsCLI = `import { Command, Option } from "commander";

const program = new Command();

program
  .name("tool")
  .option("-v, --verbose", "print more")
  .option("--no-color", "disable colours");

program
  .command("serve <dir>")
  .alias("s")
  .description("serve a directory")
  .option("-p, --port <number>", "port to listen on", process.env.PORT ?? "8080")
  .addOption(new Option("-H, --host <name>").env("TOOL_HOST"))
  .action((dir: string) => {
    console.log(dir, process.env.NODE_ENV);
  });

const build = program.command("build");
build.option("-w, --watch");
build.option("--out <dir>");

program.parse(process.argv);
`

// tsCLIRepo is a copy of the `obligations-ts-cli` fixture in its own folder.
func tsCLIRepo(t *testing.T) string {
	t.Helper()
	root := wcRoot(t)
	wcPut(t, root, "package.json", "{\n  \"name\": \"obligations-ts-cli\",\n  \"version\": \"1.0.0\",\n  \"bin\": { \"tool\": \"src/cli.ts\" }\n}\n")
	wcPut(t, root, "src/cli.ts", tsCLI)
	return root
}

// cliCase is a recorded CLI case, as `app record` writes it.
func cliCase(t *testing.T, root, name, args string) {
	t.Helper()
	wcPut(t, root, "go/app-cases/"+name+".toml", "args = ["+args+"]\n")
}

// wildcardRepo has one case whose expected stdout holds a `...` line.
func wildcardRepo(t *testing.T) string {
	root := tsCLIRepo(t)
	cliCase(t, root, "c1", `"build"`)
	wcPut(t, root, "go/app-cases/c1.stdout", "a\n...\nb\n")
	return root
}

func world(t *testing.T, root string) *World {
	t.Helper()
	w, err := LoadWorld(root)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func wildcardIDs(w *World) []string {
	var out []string
	for _, f := range w.wildcards {
		out = append(out, f.ID)
	}
	return out
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(root, rel string) bool {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}

func nothingWritten(t *testing.T, root string) {
	t.Helper()
	if exists(root, ADRFile) || exists(root, DecisionsFile) {
		t.Fatal("a refusal writes nothing")
	}
}

func mustErr(t *testing.T, err error, needles ...string) string {
	t.Helper()
	if err == nil {
		t.Fatal("an error was expected")
	}
	for _, n := range needles {
		if !strings.Contains(err.Error(), n) {
			t.Fatalf("%q missing from: %s", n, err)
		}
	}
	return err.Error()
}

func TestADotsLineInAnExpectedFileBlocksUntilItIsWaivedByID(t *testing.T) {
	root := wildcardRepo(t)
	w := world(t, root)
	ids := wildcardIDs(w)
	if len(ids) != 1 || !strings.HasPrefix(ids[0], "wildcard:cli:c1#stdout@") || len(ids[0]) != len("wildcard:cli:c1#stdout@")+16 {
		t.Fatal(ids)
	}
	if w.wildcards[0].Case != "cli:c1" || !w.waivable()[ids[0]] {
		t.Fatalf("%+v", w.wildcards)
	}
	done, err := Waive(root, ids, "the output carries a timing line")
	if err != nil {
		t.Fatal(err)
	}
	if done.ADR != "ADR-001" || len(done.Items) != 1 || done.Items[0] != ids[0] {
		t.Fatalf("%+v", done)
	}
	after := world(t, root)
	if wv := after.decisions.Waived()[ids[0]]; wv == nil || wv.ADR != "ADR-001" {
		t.Fatal("the wildcard is not waived")
	}
	adr := read(t, root, ADRFile)
	if !strings.HasPrefix(adr, "# Decisions\n") || !strings.Contains(adr, "## ADR-001: Waive 1 obligation") ||
		!strings.Contains(adr, ids[0]) || !strings.Contains(adr, "the output carries a timing line") {
		t.Fatal(adr)
	}
	toml := read(t, root, DecisionsFile)
	if !strings.Contains(toml, "[[waive]]") || !strings.Contains(toml, `adr = "ADR-001"`) ||
		!strings.Contains(toml, ids[0]) || !strings.Contains(toml, "the output carries a timing line") {
		t.Fatal(toml)
	}
}

func TestADotsLineTheOriginalPrintedInARecordedCaseDoesNotBlock(t *testing.T) {
	root := wildcardRepo(t)
	entries := "go/app-cases/go-anything.cases.json"
	wcPut(t, root, entries, `{"schema":"go-anything-cases/1","cases":{"c1":{"digest":"0","wild":["stderr"]}}}`)
	if ids := wildcardIDs(world(t, root)); len(ids) != 0 {
		t.Fatal(ids)
	}
	// The same file blocks as soon as the recording says it made a wildcard of that field.
	wcPut(t, root, entries, `{"schema":"go-anything-cases/1","cases":{"c1":{"digest":"0","wild":["stdout"]}}}`)
	if ids := wildcardIDs(world(t, root)); len(ids) != 1 || !strings.HasPrefix(ids[0], "wildcard:cli:c1#stdout@") {
		t.Fatal(ids)
	}
	// An entry for another case says nothing about this one: it reads its wildcards everywhere.
	wcPut(t, root, entries, `{"schema":"go-anything-cases/1","cases":{"other":{"digest":"0","wild":[]}}}`)
	if ids := wildcardIDs(world(t, root)); len(ids) != 1 {
		t.Fatal(ids)
	}
}

func TestCasesThatReplayReadsFromSpecCasesStopTheReading(t *testing.T) {
	root := wildcardRepo(t)
	if ids := wildcardIDs(world(t, root)); len(ids) != 1 {
		t.Fatal(ids)
	}
	if err := os.MkdirAll(filepath.Join(root, "spec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "go", "app-cases"), filepath.Join(root, "spec", "cases")); err != nil {
		t.Fatal(err)
	}
	wcPut(t, root, "spec/cases/go-anything.json", "{}")
	_, err := LoadWorld(root)
	mustErr(t, err, "spec/cases")
}

func TestAChangedExpectedFileBlocksAgainUnderANewID(t *testing.T) {
	root := wildcardRepo(t)
	old := wildcardIDs(world(t, root))
	if _, err := Waive(root, old, "timing"); err != nil {
		t.Fatal(err)
	}
	if w := world(t, root); w.decisions.Waived()[old[0]] == nil {
		t.Fatal("not waived")
	}
	wcPut(t, root, "go/app-cases/c1.stdout", "a\n...\nsomething else\n")
	w := world(t, root)
	now := wildcardIDs(w)
	if len(now) != 1 || now[0] == old[0] || w.decisions.Waived()[now[0]] != nil {
		t.Fatal(now, old)
	}
	// The old waiver no longer waives anything that blocks.
	if w.waivable()[old[0]] {
		t.Fatal("the old id still blocks")
	}
	// A file without the line no longer blocks at all.
	wcPut(t, root, "go/app-cases/c1.stdout", "a\nb\n")
	if ids := wildcardIDs(world(t, root)); len(ids) != 0 {
		t.Fatal(ids)
	}
}

func TestAnHTTPBodyWithADotsLineBlocksToo(t *testing.T) {
	root := tsCLIRepo(t)
	wcPut(t, root, "go/app-cases/http/h.toml", "[request]\nmethod = \"GET\"\npath = \"/health\"\n\n[response]\nstatus = 200\n")
	wcPut(t, root, "go/app-cases/http/h.body", "ok\n...\n")
	if ids := wildcardIDs(world(t, root)); len(ids) != 1 || !strings.HasPrefix(ids[0], "wildcard:http:h#body@") {
		t.Fatal(ids)
	}
}

func TestAnExpectedFileThatIsALinkOutOfTheRepositoryBlocksAndCannotBeWaived(t *testing.T) {
	root, outside := tsCLIRepo(t), wcRoot(t)
	wcPut(t, outside, "secret.txt", "...\n")
	cliCase(t, root, "c1", `"build"`)
	wcLink(t, filepath.Join(outside, "secret.txt"), filepath.Join(root, "go", "app-cases", "c1.stdout"))
	id := "wildcard:unread:go/app-cases/c1.stdout"
	w := world(t, root)
	found := false
	for _, f := range w.wildcards {
		found = found || (f.ID == id && f.Unread != nil)
	}
	if !found || w.waivable()[id] {
		t.Fatalf("%+v", w.wildcards)
	}
	_, err := Waive(root, []string{id}, "x")
	mustErr(t, err, id)
	nothingWritten(t, root)

	// Written by hand, with a real ADR that names it, the waiver still does not make it waivable.
	wcPut(t, root, ADRFile, "# Decisions\n\n## ADR-001: by hand\nStatus: accepted\nDecision: `"+id+"`\n")
	wcPut(t, root, DecisionsFile, "[[waive]]\nadr = \"ADR-001\"\ndate = \"2026-01-02\"\nreason = \"because\"\nitems = [\""+id+"\"]\n")
	if w := world(t, root); w.waivable()[id] {
		t.Fatal("an unread file became waivable")
	}
	if read(t, outside, "secret.txt") != "...\n" {
		t.Fatal("the file outside changed")
	}
}

func TestAPatternThatMatchesNothingBlockingIsRefused(t *testing.T) {
	root := tsCLIRepo(t)
	_, err := Waive(root, []string{"nothing:*"}, "x")
	mustErr(t, err, "nothing to waive")
	nothingWritten(t, root)
}

func TestWaivingWhatCannotBeWaivedIsRefusedAndWritesNothing(t *testing.T) {
	// The reference also refuses an obligation that has a case; the Go registry lists no command
	// of this fixture yet, so that part is not ported.
	root := wildcardRepo(t)
	_, err := Waive(root, []string{"export:src/none.ts#f"}, "x")
	mustErr(t, err, "nothing to waive: `export:src/none.ts#f` is not in the ledger")
	nothingWritten(t, root)

	// One bad argument among good ones refuses the whole call.
	id := wildcardIDs(world(t, root))[0]
	if _, err := Waive(root, []string{id, "export:src/none.ts#f"}, "x"); err == nil {
		t.Fatal("refused")
	}
	nothingWritten(t, root)

	// Waived once, a second time is refused.
	if _, err := Waive(root, []string{id}, "why"); err != nil {
		t.Fatal(err)
	}
	adr, toml := read(t, root, ADRFile), read(t, root, DecisionsFile)
	_, err = Waive(root, []string{id}, "again")
	mustErr(t, err, "nothing to waive: `"+id+"` is already waived")
	if read(t, root, ADRFile) != adr || read(t, root, DecisionsFile) != toml {
		t.Fatal("a refusal changed the files")
	}
}

func TestAnEmptyOrMultiLineReasonIsRefused(t *testing.T) {
	root := tsCLIRepo(t)
	for _, reason := range []string{"", "   ", "first line\nsecond line"} {
		if _, err := Waive(root, []string{"command:src/cli.ts#build"}, reason); err == nil {
			t.Fatalf("%q must be refused", reason)
		}
		nothingWritten(t, root)
	}
	if _, err := Attest(root, []obligations.Family{obligations.Flag}, ""); err == nil {
		t.Fatal("an empty reason")
	}
	nothingWritten(t, root)
}

func TestASecondDecisionGetsTheNextADRNumber(t *testing.T) {
	root := wildcardRepo(t)
	if _, err := Waive(root, wildcardIDs(world(t, root)), "first"); err != nil {
		t.Fatal(err)
	}
	second, err := Attest(root, []obligations.Family{obligations.Flag}, "second")
	if err != nil {
		t.Fatal(err)
	}
	if second.ADR != "ADR-002" {
		t.Fatal(second.ADR)
	}
	adr := read(t, root, ADRFile)
	if strings.Count(adr, "## ADR-") != 2 || strings.Count(adr, "# Decisions") != 1 {
		t.Fatal(adr)
	}
	// The file the two commands wrote reads back.
	if w := world(t, root); len(w.decisions.Waives) != 1 || len(w.decisions.Attests) != 1 {
		t.Fatalf("%+v", w.decisions)
	}
}

func TestEveryFamilyTheLedgerCannotProveCompleteIsAttestedWithItsFingerprint(t *testing.T) {
	root := tsCLIRepo(t)
	w := world(t, root)
	var open []obligations.Family
	for _, f := range w.ledger.Families {
		if f.Completeness != obligations.Complete {
			open = append(open, f.Family)
		}
	}
	if len(open) == 0 {
		t.Fatal("the fixture has open families")
	}
	done, err := Attest(root, open, "read by hand")
	if err != nil {
		t.Fatal(err)
	}
	if done.ADR != "ADR-001" || len(done.Families) != len(open) {
		t.Fatalf("%+v", done)
	}
	after := world(t, root)
	for _, f := range open {
		a, snap := after.decisions.Attestation(f), after.Snapshot(f)
		if a == nil || a.Fingerprint != snap.Fingerprint || a.State != snap.State {
			t.Fatalf("%s: %+v %+v", f, a, snap)
		}
	}
	adr := read(t, root, ADRFile)
	if !strings.Contains(adr, "Attest ") || !strings.Contains(adr, "read by hand") {
		t.Fatal(adr)
	}
}

func TestACompleteFamilyCannotBeAttested(t *testing.T) {
	root := tsCLIRepo(t)
	if s := world(t, root).Snapshot(obligations.Export); s == nil || s.State != obligations.Complete {
		t.Skipf("export is not complete here: %+v", s)
	}
	_, err := Attest(root, []obligations.Family{obligations.Export}, "x")
	mustErr(t, err, "nothing to attest: export is complete")
	nothingWritten(t, root)
}

func TestAFamilyAttestedWithTheCurrentLedgerIsNotAttestedTwice(t *testing.T) {
	root := tsCLIRepo(t)
	if _, err := Attest(root, []obligations.Family{obligations.Env}, "first"); err != nil {
		t.Fatal(err)
	}
	adr, toml := read(t, root, ADRFile), read(t, root, DecisionsFile)
	_, err := Attest(root, []obligations.Family{obligations.Env}, "second")
	mustErr(t, err, "nothing to attest: env is already attested")
	if read(t, root, ADRFile) != adr || read(t, root, DecisionsFile) != toml {
		t.Fatal("a refusal changed the files")
	}
}

func TestRemovingTheADRMakesTheDecisionsFileInvalid(t *testing.T) {
	root := wildcardRepo(t)
	if _, err := Waive(root, wildcardIDs(world(t, root)), "because"); err != nil {
		t.Fatal(err)
	}
	wcPut(t, root, ADRFile, strings.ReplaceAll(read(t, root, ADRFile), "## ADR-001", "## NOTE-001"))
	_, err := LoadWorld(root)
	msg := mustErr(t, err, "ADR-001 is not in go/DECISIONS.md: a waiver only holds with its decision record")
	if !strings.HasPrefix(msg, "invalid go/obligations-decisions.toml:") {
		t.Fatal(msg)
	}
}

func TestAFaultyDecisionsFileListsEveryFaultAndAppliesNothing(t *testing.T) {
	root := tsCLIRepo(t)
	wcPut(t, root, ADRFile, "# Decisions\n\n## ADR-001: one\n")
	wcPut(t, root, DecisionsFile,
		"[[waive]]\nadr = \"ADR-012\"\ndate = \"2026-01-02\"\nreason = \"fine\"\nitems = [\"command:src/cli.ts#build\"]\n\n"+
			"[[waive]]\nadr = \"ADR-001\"\ndate = \"yesterday\"\nreason = \"\"\nitems = []\nextra = 1\n\n"+
			"[[attest]]\nadr = \"ADR-001\"\ndate = \"2026-01-02\"\nfamily = \"flag\"\nreason = \"fine\"\nstate = \"enumerated\"\nobligations = 3\nunlisted = 0\nfingerprint = \"XYZ\"\n")
	_, err := LoadWorld(root)
	msg := mustErr(t, err,
		"ADR-012 is not in go/DECISIONS.md: a waiver only holds with its decision record",
		"`date` `yesterday` is not a date written YYYY-MM-DD",
		"`items` is empty",
		"unknown key `extra`",
		"`fingerprint` `XYZ` is not 16 lowercase hexadecimal digits")
	if !strings.HasPrefix(msg, "invalid go/obligations-decisions.toml:\n") {
		t.Fatal(msg)
	}
	// Nothing of the file is applied: the commands stop on it, in the same answer.
	_, err = Waive(root, []string{"command:src/cli.ts#serve"}, "x")
	if msg := mustErr(t, err); !strings.HasPrefix(msg, "invalid go/obligations-decisions.toml:") {
		t.Fatal(msg)
	}
}

func TestADecisionsFileThatIsNotTOMLIsInvalid(t *testing.T) {
	root := tsCLIRepo(t)
	wcPut(t, root, DecisionsFile, "this is [not toml\n")
	_, err := LoadWorld(root)
	if msg := mustErr(t, err); !strings.HasPrefix(msg, "invalid go/obligations-decisions.toml:") {
		t.Fatal(msg)
	}
}

func TestAnAbsentDecisionsFileMeansNoDecision(t *testing.T) {
	root := tsCLIRepo(t)
	w := world(t, root)
	if len(w.decisions.Waives)+len(w.decisions.Attests)+len(w.decisions.Sizes) != 0 {
		t.Fatalf("%+v", w.decisions)
	}
	if exists(root, DecisionsFile) {
		t.Fatal("reading writes nothing")
	}
}

func TestADecisionsFileOrAJournalThatIsALinkOutIsRefusedAndLeftAlone(t *testing.T) {
	outside := wcRoot(t)
	wcPut(t, outside, "other.md", "# not ours\n")
	wcPut(t, outside, "other.toml", "# not ours either\n")

	// The journal is a link: the ADR cannot be written, so nothing is written.
	root := wildcardRepo(t)
	id := wildcardIDs(world(t, root))[0]
	wcLink(t, filepath.Join(outside, "other.md"), filepath.Join(root, filepath.FromSlash(ADRFile)))
	if _, err := Waive(root, []string{id}, "x"); err == nil {
		t.Fatal("a journal link out")
	}
	if _, err := Attest(root, []obligations.Family{obligations.Flag}, "x"); err == nil {
		t.Fatal("a journal link out")
	}
	if exists(root, DecisionsFile) || read(t, outside, "other.md") != "# not ours\n" {
		t.Fatal("written")
	}

	// The decisions file is a link: refused, and the journal is not touched either.
	root = wildcardRepo(t)
	wcLink(t, filepath.Join(outside, "other.toml"), filepath.Join(root, filepath.FromSlash(DecisionsFile)))
	if _, err := Waive(root, []string{id}, "x"); err == nil {
		t.Fatal("a decisions link out")
	}
	if exists(root, ADRFile) || read(t, outside, "other.toml") != "# not ours either\n" {
		t.Fatal("written")
	}
	if _, err := LoadWorld(root); err == nil {
		t.Fatal("the reading must stop")
	}

	// A link that points nowhere yet: writing would create the file outside the repository.
	root = wildcardRepo(t)
	wcLink(t, filepath.Join(outside, "new.md"), filepath.Join(root, filepath.FromSlash(ADRFile)))
	wcLink(t, filepath.Join(outside, "new.toml"), filepath.Join(root, filepath.FromSlash(DecisionsFile)))
	if _, err := Waive(root, []string{id}, "x"); err == nil {
		t.Fatal("a dangling link")
	}
	if _, err := Attest(root, []obligations.Family{obligations.Flag}, "x"); err == nil {
		t.Fatal("a dangling link")
	}
	if exists(outside, "new.md") || exists(outside, "new.toml") {
		t.Fatal("written outside")
	}

	// `go` itself leaves the repository.
	root = tsCLIRepo(t)
	elsewhere := wcRoot(t)
	wcLink(t, elsewhere, filepath.Join(root, "go"))
	if _, err := Attest(root, []obligations.Family{obligations.Flag}, "x"); err == nil {
		t.Fatal("go is a link out")
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatal("written outside")
	}
}

func TestAJournalThatEndsInAnUnclosedCodeBlockIsRefusedAndLeftAlone(t *testing.T) {
	root := wildcardRepo(t)
	id := wildcardIDs(world(t, root))[0]
	journal := "# Decisions\n\n## ADR-001: real\nStatus: accepted\n\n```md\n## ADR-002: example\n"
	wcPut(t, root, ADRFile, journal)
	// The new ADR would be written inside the block, where its own reading would not see it.
	_, err := Waive(root, []string{id}, "by hand")
	mustErr(t, err, "not closed", "nothing was written")
	if read(t, root, ADRFile) != journal || exists(root, DecisionsFile) {
		t.Fatal("written")
	}
	_, err = Attest(root, []obligations.Family{obligations.Command}, "by hand")
	mustErr(t, err, "not closed")
	if read(t, root, ADRFile) != journal || exists(root, DecisionsFile) {
		t.Fatal("written")
	}
	// With the block closed, the same request is written.
	wcPut(t, root, ADRFile, journal+"```\n")
	done, err := Waive(root, []string{id}, "by hand")
	if err != nil || done.ADR != "ADR-002" {
		t.Fatal(done, err)
	}
}

func handWaive(id string) string {
	return "[[waive]]\nadr = \"ADR-001\"\ndate = \"2026-01-02\"\nreason = \"because\"\nitems = [\"" + id + "\"]\n"
}

func TestAnADRTitledTwiceOrNotNamingTheDecisionOrOnlyInACodeBlockDoesNotHold(t *testing.T) {
	const build = "command:src/cli.ts#build"
	root := tsCLIRepo(t)
	wcPut(t, root, ADRFile, "# Decisions\n\n## ADR-001: a\n`"+build+"`\n\n## ADR-001: b\n`"+build+"`\n")
	wcPut(t, root, DecisionsFile, handWaive(build))
	_, err := LoadWorld(root)
	mustErr(t, err, "ADR-001 is titled 2 times in go/DECISIONS.md (lines 3, 6)")

	root = tsCLIRepo(t)
	wcPut(t, root, ADRFile, "# Decisions\n\n## ADR-001: unrelated\nnotes\n")
	wcPut(t, root, DecisionsFile, handWaive(build))
	_, err = LoadWorld(root)
	mustErr(t, err, "ADR-001 does not mention `"+build+"`")

	root = tsCLIRepo(t)
	wcPut(t, root, ADRFile, "# Decisions\n\n```\n## ADR-001: example\n`"+build+"`\n```\n")
	wcPut(t, root, DecisionsFile, handWaive(build))
	_, err = LoadWorld(root)
	mustErr(t, err, "ADR-001 is not in go/DECISIONS.md")
}

func TestALinkToAFileInsideTheRepositoryIsReplacedNotFollowed(t *testing.T) {
	root := wildcardRepo(t)
	id := wildcardIDs(world(t, root))[0]
	wcPut(t, root, "go/real.md", "# Decisions\n\n## ADR-001: old\n")
	wcPut(t, root, "go/real.toml", "")
	wcLink(t, "real.md", filepath.Join(root, filepath.FromSlash(ADRFile)))
	wcLink(t, "real.toml", filepath.Join(root, filepath.FromSlash(DecisionsFile)))
	if _, err := Waive(root, []string{id}, "because"); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{ADRFile, DecisionsFile} {
		st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || !st.Mode().IsRegular() {
			t.Fatalf("%s is now an ordinary file", rel)
		}
	}
	if read(t, root, "go/real.md") != "# Decisions\n\n## ADR-001: old\n" || read(t, root, "go/real.toml") != "" {
		t.Fatal("the link target changed")
	}
	if !strings.Contains(read(t, root, ADRFile), "## ADR-002: Waive 1 obligation") || !strings.Contains(read(t, root, DecisionsFile), `adr = "ADR-002"`) {
		t.Fatal(read(t, root, ADRFile), read(t, root, DecisionsFile))
	}
}

func TestAReasonWithAControlCharacterIsRefused(t *testing.T) {
	root := tsCLIRepo(t)
	_, err := Waive(root, []string{"env:PORT"}, "red \x1b[31m text")
	mustErr(t, err, "control character")
	if exists(root, ADRFile) {
		t.Fatal("written")
	}
}

func TestWaivesRunAtTheSameTimeEachKeepTheirDecision(t *testing.T) {
	root := tsCLIRepo(t)
	for i := range 6 {
		name := "c" + string(rune('1'+i))
		cliCase(t, root, name, `"build"`)
		wcPut(t, root, "go/app-cases/"+name+".stdout", "a\n...\n")
	}
	ids := wildcardIDs(world(t, root))
	if len(ids) != 6 {
		t.Fatal(ids)
	}
	var wg sync.WaitGroup
	errs := make([]error, len(ids))
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = Waive(root, []string{id}, "in parallel")
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	journal := read(t, root, ADRFile)
	if strings.Count(journal, "\n## ADR-") != len(ids) {
		t.Fatal(journal)
	}
	waived := world(t, root).decisions.Waived()
	for _, id := range ids {
		if waived[id] == nil {
			t.Fatalf("%s is not waived", id)
		}
	}
}

// manyWildcards is a repository with n cases whose stdout holds a `...` line.
func manyWildcards(t *testing.T, n int) (string, []string) {
	root := tsCLIRepo(t)
	for i := range n {
		name := "w" + strings.Repeat("x", i)
		cliCase(t, root, name, `"build"`)
		wcPut(t, root, "go/app-cases/"+name+".stdout", "a\n...\n")
	}
	ids := wildcardIDs(world(t, root))
	if len(ids) != n {
		t.Fatal(ids)
	}
	return root, ids
}

func TestAnADRCitesAtMostTenIDs(t *testing.T) {
	root, all := manyWildcards(t, 12)
	if _, err := Waive(root, all, "the whole demo"); err != nil {
		t.Fatal(err)
	}
	adr := read(t, root, ADRFile)
	if !strings.Contains(adr, "and 2 more, listed in go/obligations-decisions.toml") || strings.Count(adr, "`wildcard:") != 10 {
		t.Fatal(adr)
	}
	// Every id is in the decisions file.
	toml := read(t, root, DecisionsFile)
	for _, id := range all {
		if !strings.Contains(toml, id) {
			t.Fatalf("%s not stored: %s", id, toml)
		}
	}
}

func TestAnADRWrittenByWaiveNamesTheFirstIDEvenPastTheCitedTen(t *testing.T) {
	root, all := manyWildcards(t, 12)
	done, err := Waive(root, all, "the whole demo")
	if err != nil {
		t.Fatal(err)
	}
	// The next read checks again that the section names the first id.
	world(t, root)
	if adr := read(t, root, ADRFile); !strings.Contains(adr, "`"+done.Items[0]+"`") {
		t.Fatal(adr)
	}
}

func TestAPatternStoresTheIDsItExpandedToAndALaterOneBlocks(t *testing.T) {
	root, all := manyWildcards(t, 3)
	done, err := Waive(root, []string{"wildcard:cli:*"}, "all wildcards")
	if err != nil {
		t.Fatal(err)
	}
	if len(done.Items) != len(all) || done.Pattern == nil || *done.Pattern != "wildcard:cli:*" {
		t.Fatalf("%+v", done)
	}
	toml := read(t, root, DecisionsFile)
	if !strings.Contains(toml, `pattern = "wildcard:cli:*"`) {
		t.Fatal(toml)
	}
	for _, id := range done.Items {
		if !strings.HasPrefix(id, "wildcard:cli:") || !strings.Contains(toml, id) {
			t.Fatalf("%s not stored: %s", id, toml)
		}
	}
	// A wildcard added afterwards is not covered by what was written.
	cliCase(t, root, "later", `"build"`)
	wcPut(t, root, "go/app-cases/later.stdout", "z\n...\n")
	w := world(t, root)
	var later string
	for _, id := range wildcardIDs(w) {
		if strings.HasPrefix(id, "wildcard:cli:later#") {
			later = id
		}
	}
	if later == "" || w.decisions.Waived()[later] != nil || !w.waivable()[later] {
		t.Fatal(later)
	}
}
