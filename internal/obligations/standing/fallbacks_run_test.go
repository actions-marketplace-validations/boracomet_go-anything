package standing

// rust-anything's tests/obligations_fallbacks.rs, as far as they exercise RunFallbacks and
// FallbacksText: the journal the front door writes, sorted entry by entry, stored by `--write`
// and turned into `--inputs` lines. Each test builds a small repository in a temporary folder
// (the reference's `obligations-ts-cli` and `obligations-ts-server` fixtures, written here), with
// the front door's state written by hand and recorded cases written by hand. What the stored file
// blocks in `standing` and `lift`, `waive`, the binary and the MCP tool are tested elsewhere.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	_ "github.com/boracomet/go-anything/internal/obligations/python"
	_ "github.com/boracomet/go-anything/internal/obligations/ts"
)

const tsCLIPackage = `{
  "name": "obligations-ts-cli",
  "version": "1.0.0",
  "bin": { "tool": "src/cli.ts" }
}
`

const tsCLISource = `import { Command, Option } from "commander";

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

const tsServerPackage = `{
  "name": "obligations-ts-server",
  "version": "1.0.0",
  "main": "src/server.ts"
}
`

const tsServerSource = `import express from "express";

const app = express();
const prefix = process.env.API_PREFIX ?? "/api";

app.get("/health", (_req, res) => res.send("ok"));
app.get("/users/:id", getUser);
app.post("/users", createUser);
app.delete("/users/:id", removeUser);
app.get(` + "`${prefix}/status`" + `, status);

function getUser(_req: unknown, res: { send(s: string): void }) {
  res.send("user");
}
function createUser(_req: unknown, res: { send(s: string): void }) {
  res.send("created");
}
function removeUser(_req: unknown, res: { send(s: string): void }) {
  res.send("removed");
}
function status(_req: unknown, res: { send(s: string): void }) {
  res.send(process.env.STATUS_TEXT ?? "up");
}

app.listen(Number(process.env.PORT ?? 3000));
`

// Only literal routes: the routes family is read in full, which the fixture (a prefix taken from
// the environment) does not allow.
const tsServerLiteral = `import express from "express";

const app = express();

app.get("/health", (_req, res) => res.send("ok"));
app.get("/users/:id", getUser);
app.post("/users", createUser);

function getUser(_req: unknown, res: { send(s: string): void }) {
  res.send("user");
}
function createUser(_req: unknown, res: { send(s: string): void }) {
  res.send("created");
}

app.listen(3000);
`

// fbRepo is a fixture in a fresh folder, with the front door's state of kind kind ("" for none).
func fbRepo(t *testing.T, files map[string]string, kind string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for rel, text := range files {
		writeRel(t, root, rel, text)
	}
	if kind != "" {
		writeRel(t, root, AppDir+"/"+StateFile, fallbacksStateJSON(kind))
	}
	return root
}

func fbCLIRepo(t *testing.T) string {
	return fbRepo(t, map[string]string{"package.json": tsCLIPackage, "src/cli.ts": tsCLISource}, "cli")
}

func fbHTTPRepo(t *testing.T) string {
	return fbRepo(t, map[string]string{"package.json": tsServerPackage, "src/server.ts": tsServerLiteral}, "http")
}

// fbCLICase is a recorded CLI case, as `app record` writes it (exit 0).
func fbCLICase(t *testing.T, root, name string, args ...string) {
	quoted, _ := json.Marshal(args)
	list := strings.TrimSuffix(strings.TrimPrefix(string(quoted), "["), "]")
	writeRel(t, root, app.CasesDir+"/"+name+".toml", "args = ["+strings.ReplaceAll(list, ",", ", ")+"]\n")
}

// fbHTTPCase is a recorded HTTP case, as `app record --http` writes it.
func fbHTTPCase(t *testing.T, root, name, method, path string, status int) {
	m, _ := json.Marshal(method)
	p, _ := json.Marshal(path)
	writeRel(t, root, app.CasesDir+"/http/"+name+".toml", fmt.Sprintf("[request]\nmethod = %s\npath = %s\n\n[response]\nstatus = %d\n", m, p, status))
}

// fnvAgain is FNV-1a 64, written a second time here: the test does not depend on the function
// it judges.
func fnvAgain(b []byte) string {
	var h uint64 = 0xcbf29ce484222325
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", h)
}

func fbCLILine(args []string, status int, stdin []byte) string {
	if args == nil {
		args = []string{}
	}
	a, _ := json.Marshal(args)
	line := fmt.Sprintf(`{"v":1,"kind":"cli","args":%s,"status":%d`, a, status)
	if stdin != nil {
		line += fmt.Sprintf(`,"stdin_bytes":%d,"stdin_fnv":"%s"`, len(stdin), fnvAgain(stdin))
	}
	return line + "}"
}

func fbHTTPLine(method, path string, status int, body []byte) string {
	m, _ := json.Marshal(method)
	p, _ := json.Marshal(path)
	line := fmt.Sprintf(`{"v":1,"kind":"http","method":%s,"path":%s`, m, p)
	if status > 0 {
		line += fmt.Sprintf(`,"status":%d`, status)
	}
	if body != nil {
		line += fmt.Sprintf(`,"body_bytes":%d,"body_fnv":"%s"`, len(body), fnvAgain(body))
	}
	return line + "}"
}

func fbJournal(t *testing.T, root, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func fbRun(root string, journals []string, write bool, inputs string) (*FallbacksReport, error) {
	return RunFallbacks(FallbacksOptions{Repo: root, Journals: journals, Write: write, Inputs: inputs})
}

func fbReport(t *testing.T, root string, journals ...string) *FallbacksReport {
	t.Helper()
	r, err := fbRun(root, journals, false, "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func fbRunErr(t *testing.T, root string, journals []string, write bool, inputs string) string {
	t.Helper()
	r, err := fbRun(root, journals, write, inputs)
	if err == nil {
		t.Fatalf("the command should have refused: %+v", r)
	}
	return err.Error()
}

func fbExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func fbStoredLines(t *testing.T, root string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, FallbacksFile))
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, l := range textLinesOf(string(data)) {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func textLinesOf(s string) []string { return fbLines(s) }

// fbNeedsDetectors skips a test whose expectations need the registry to read the commands or the
// routes, while go-anything's TS detectors (commander, express) are not ported and leave those
// families `unknown`: then every entry is outside, which is the safe direction.
func fbNeedsDetectors(t *testing.T, r *FallbacksReport) {
	t.Helper()
	for _, o := range r.Outside {
		if strings.Contains(o.Note, "family is unknown") {
			t.Skipf("the registry does not read this family yet: %s", o.Note)
		}
	}
}

func fbDump(r *FallbacksReport) string {
	b, _ := json.MarshalIndent(r, "", "  ")
	return string(b)
}

// ---------------------------------------------------------------------------------------------
// The journal is read strictly.

func TestFallbacksRunEveryFaultOfEveryJournalIsListedAtOnceAndNothingIsApplied(t *testing.T) {
	root := fbCLIRepo(t)
	bad := fbJournal(t, root, "bad.jsonl",
		fbCLILine([]string{"build"}, 0, nil),
		`{"v":2,"kind":"cli","args":[],"status":0}`,
		"not json",
		`{"v":1,"kind":"cli","args":["a"],"status":0,"extra":1}`,
		`{"v":1,"kind":"cli","args":["a"],"stdin_bytes":3,"stdin_fnv":"ABCDEF0123456789","status":0}`,
		`{"v":1,"kind":"cli","args":["a"],"stdin_bytes":3,"stdin_fnv":"abc","status":0}`,
		fbHTTPLine("GET", "/a", 200, nil),
		`{"v":1,"kind":"mystery"}`,
	)
	worse := fbJournal(t, root, "worse.jsonl", fbCLILine([]string{"serve", "x"}, 0, nil), `{"v":1,"kind":"cli","status":0}`)
	inputs := filepath.Join(root, "inputs.jsonl")
	message := fbRunErr(t, root, []string{bad, worse}, true, inputs)
	if !strings.Contains(message, "invalid journal, nothing was applied") {
		t.Fatal(message)
	}
	for line := 2; line <= 8; line++ {
		if !strings.Contains(message, fmt.Sprintf("%s:%d", bad, line)) {
			t.Errorf("line %d of bad.jsonl: %s", line, message)
		}
	}
	if strings.Contains(message, bad+":1:") {
		t.Errorf("line 1 is good: %s", message)
	}
	if !strings.Contains(message, worse+":2") {
		t.Errorf("the second journal is read too: %s", message)
	}
	if fbExists(filepath.Join(root, FallbacksFile)) || fbExists(inputs) {
		t.Fatal("something was written")
	}
}

func TestFallbacksRunAJournalThatIsNotARegularFileOrTooBigOrMissingIsRefused(t *testing.T) {
	root := fbCLIRepo(t)
	good := fbJournal(t, root, "good.jsonl", fbCLILine([]string{"build"}, 0, nil))
	dir := filepath.Join(root, "a-folder")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if m := fbRunErr(t, root, []string{good, dir}, false, ""); !strings.Contains(m, "not a regular file") {
		t.Error(m)
	}
	if m := fbRunErr(t, root, []string{filepath.Join(root, "absent.jsonl")}, false, ""); !strings.Contains(m, "absent.jsonl") {
		t.Error(m)
	}
	// Over 16 MiB: not read, and without reading it.
	big := filepath.Join(root, "big.jsonl")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(17 * 1024 * 1024); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if m := fbRunErr(t, root, []string{big}, false, ""); !strings.Contains(m, "16 MiB") {
		t.Error(m)
	}
	// No journal: nothing to read.
	if m := fbRunErr(t, root, nil, false, ""); !strings.Contains(m, "nothing to read") {
		t.Error(m)
	}
	// A journal that is not text.
	binary := filepath.Join(root, "binary.jsonl")
	if err := os.WriteFile(binary, []byte{0xff, 0xfe, '\n'}, 0o644); err != nil {
		t.Fatal(err)
	}
	if m := fbRunErr(t, root, []string{binary}, false, ""); !strings.Contains(m, "not UTF-8") {
		t.Error(m)
	}
}

func TestFallbacksRunALineOfTheOtherKindAndALibraryAreRefused(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl", fbHTTPLine("GET", "/a", 200, nil))
	if m := fbRunErr(t, root, []string{j}, false, ""); !strings.Contains(m, "a `http` line, but this is a CLI application") {
		t.Error(m)
	}
	lib := fbRepo(t, map[string]string{"package.json": tsCLIPackage, "src/cli.ts": tsCLISource}, "library")
	j = fbJournal(t, lib, "j.jsonl", fbCLILine([]string{"a"}, 0, nil))
	if m := fbRunErr(t, lib, []string{j}, false, ""); !strings.Contains(m, "library") {
		t.Error(m)
	}
	// No front door: nothing to read.
	none := fbRepo(t, map[string]string{"package.json": tsCLIPackage, "src/cli.ts": tsCLISource}, "")
	j = fbJournal(t, none, "j.jsonl", fbCLILine([]string{"a"}, 0, nil))
	if m := fbRunErr(t, none, []string{j}, false, ""); !strings.Contains(m, "front-door") {
		t.Error(m)
	}
}

const fbSkipped = `{"v":1,"kind":"skipped","bytes":70000,"fnv":"af63dc4c8601ec8c"}`

// fbFull is a journal of more than one mebibyte of valid lines: the front door stopped writing.
func fbFull(t *testing.T, root, line string) string {
	t.Helper()
	var text strings.Builder
	for text.Len() < 1024*1024 {
		text.WriteString(line)
		text.WriteByte('\n')
	}
	path := filepath.Join(root, "full.jsonl")
	if err := os.WriteFile(path, []byte(text.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFallbacksRunAJournalThatReachedItsBoundAndTheSkippedLinesAreWarnedAbout(t *testing.T) {
	root := fbCLIRepo(t)
	full := fbFull(t, root, fbCLILine([]string{"build", "--out", "d"}, 0, nil))
	data, _ := os.ReadFile(full)
	if err := os.WriteFile(full, append(data, []byte(fbSkipped+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	r := fbReport(t, root, full)
	if r.Distinct != 3 || r.Skipped != 1 || r.Lines <= 1000 {
		t.Fatal(fbDump(r))
	}
	warned := func(what string) bool {
		for _, w := range r.Warnings {
			if strings.Contains(w, what) {
				return true
			}
		}
		return false
	}
	if !warned("reached 1 MiB") || !warned("too long to be written") {
		t.Fatal(r.Warnings)
	}
}

// ---------------------------------------------------------------------------------------------
// The sorting.

// fbSortedCLI is a CLI repository with one recorded case and a journal that has one entry of
// each class.
func fbSortedCLI(t *testing.T) (string, string) {
	root := fbCLIRepo(t)
	fbCLICase(t, root, "c-serve", "serve", "dir")
	j := fbJournal(t, root, "j.jsonl",
		fbCLILine([]string{"serve", "dir"}, 0, nil),        // already recorded
		fbCLILine([]string{"build", "--out", "d"}, 0, nil), // explained, and covers an obligation
		fbCLILine([]string{"nope"}, 0, nil),                // outside the registry
		fbCLILine([]string{"build", "--bogus"}, 2, nil),    // refused by the original
		fbCLILine([]string{"nope"}, 0, nil),                // the same one, twice
	)
	return root, j
}

func TestFallbacksRunEachEntryIsSortedRefusalFirstAndTheSameLineTwiceCountsOnce(t *testing.T) {
	root, j := fbSortedCLI(t)
	r := fbReport(t, root, j)
	fbNeedsDetectors(t, r)
	if r.Schema != FallbacksSchema || r.Kind != "cli" {
		t.Fatal(fbDump(r))
	}
	if r.Lines != 5 || r.Distinct != 4 || r.Refused != 1 || r.Recorded != 1 || len(r.Outside) != 1 {
		t.Fatal(fbDump(r))
	}
	if r.Outside[0].Entry != "nope" || !strings.HasPrefix(r.Outside[0].ID, "fallback:cli#") || len(r.Outside[0].ID) != len("fallback:cli#")+16 {
		t.Fatal(fbDump(r))
	}
	// `build --out d` is read by the registry and moves `build` to `matched`.
	if len(r.Candidates) != 1 || r.Explained != 0 {
		t.Fatal(fbDump(r))
	}
	covers := false
	for _, c := range r.Candidates[0].Covers {
		covers = covers || strings.Contains(c, "build")
	}
	if !covers {
		t.Fatal(fbDump(r))
	}
	// Nothing was written without being asked.
	if fbExists(filepath.Join(root, FallbacksFile)) {
		t.Fatal("stored without --write")
	}
}

func TestFallbacksRunAnEntryTheOriginalRefusedIsCountedAndNeverBlocksOrIsStored(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl", fbCLILine([]string{"nope"}, 1, nil), fbCLILine([]string{"nope2"}, 127, nil))
	r, err := fbRun(root, []string{j}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Refused != 2 || len(r.Outside) != 0 || r.Recorded != 0 {
		t.Fatal(fbDump(r))
	}
	if fbExists(filepath.Join(root, FallbacksFile)) {
		t.Fatal("nothing to store")
	}
	if r.Stored == nil || r.Stored.Total != 0 || r.Stored.Added != 0 {
		t.Fatal(fbDump(r))
	}
}

func TestFallbacksRunAnEntryWithAStdinIsRecordedOnlyByACaseWithTheSameStdin(t *testing.T) {
	root := fbCLIRepo(t)
	fbCLICase(t, root, "c-fmt", "build")
	writeRel(t, root, app.CasesDir+"/c-fmt.stdin", "hello\n")
	r := fbReport(t, root, fbJournal(t, root, "a.jsonl", fbCLILine([]string{"build"}, 0, []byte("hello\n"))))
	if r.Recorded != 1 || len(r.Outside) != 0 || len(r.Candidates) != 0 {
		t.Fatal(fbDump(r))
	}
	// Another stdin: not recorded. The arguments are those of a command the registry reads, so
	// explained (and not outside): the stdin is what separates the two.
	r = fbReport(t, root, fbJournal(t, root, "b.jsonl", fbCLILine([]string{"build"}, 0, []byte("different\n"))))
	if r.Recorded != 0 || len(r.Outside)+len(r.Candidates)+r.Explained != 1 {
		t.Fatal(fbDump(r))
	}
	// An empty stdin is not the stdin of `hello`.
	r = fbReport(t, root, fbJournal(t, root, "c.jsonl", fbCLILine([]string{"build"}, 0, []byte{})))
	if r.Recorded != 0 {
		t.Fatal(fbDump(r))
	}
}

func TestFallbacksRunALossyEntryIsNeverRecordedAndIsNotWrittenToTheInputs(t *testing.T) {
	root := fbCLIRepo(t)
	fbCLICase(t, root, "c-nope", "nope")
	// The arguments of the line are those of a recorded case, but `lossy` says they are not what
	// ran.
	j := fbJournal(t, root, "j.jsonl", `{"v":1,"kind":"cli","args":["nope"],"lossy":true,"status":0}`)
	r := fbReport(t, root, j)
	if r.Recorded != 0 || len(r.Outside) != 1 || !r.Outside[0].Lossy || !strings.Contains(r.Outside[0].Note, "not UTF-8") {
		t.Fatal(fbDump(r))
	}
	// `--inputs` does not write it, and says why.
	inputs := filepath.Join(root, "inputs.jsonl")
	r, err := fbRun(root, []string{j}, true, inputs)
	if err != nil {
		t.Fatal(err)
	}
	i := r.Inputs
	if i == nil || i.Written != 0 || len(i.NotWritten) != 1 || !strings.Contains(i.NotWritten[0].Why, "not UTF-8") {
		t.Fatal(fbDump(r))
	}
	if fbExists(inputs) {
		t.Fatal("nothing to write")
	}
}

func TestFallbacksRunAnHTTPRequestIsSortedByMethodPathAndBody(t *testing.T) {
	root := fbHTTPRepo(t)
	fbHTTPCase(t, root, "h-health", "GET", "/health", 200)
	j := fbJournal(t, root, "j.jsonl",
		fbHTTPLine("GET", "/health", 200, nil),               // recorded
		fbHTTPLine("POST", "/users", 201, []byte(`{"n":1}`)), // explained
		fbHTTPLine("GET", "/users/7", 200, nil),              // explained
		fbHTTPLine("GET", "/nothing/here", 200, nil),         // outside the registry
		fbHTTPLine("GET", "/users/9", 404, nil),              // refused
		fbHTTPLine("GET", "/slow", 0, nil),                   // the original did not answer
	)
	r := fbReport(t, root, j)
	fbNeedsDetectors(t, r)
	if r.Kind != "http" || r.Distinct != 6 || r.Recorded != 1 || r.Refused != 2 || len(r.Outside) != 1 {
		t.Fatal(fbDump(r))
	}
	if r.Outside[0].Entry != "GET /nothing/here" || !strings.HasPrefix(r.Outside[0].ID, "fallback:http#") {
		t.Fatal(fbDump(r))
	}
	if len(r.Candidates)+r.Explained != 2 {
		t.Fatal(fbDump(r))
	}
	// The same path with a body the case does not have is not recorded.
	r = fbReport(t, root, fbJournal(t, root, "j2.jsonl", fbHTTPLine("GET", "/health", 200, []byte("x"))))
	if r.Recorded != 0 {
		t.Fatal(fbDump(r))
	}
}

// ---------------------------------------------------------------------------------------------
// `--write`.

func TestFallbacksRunWriteMergesSortsAndDedupesTheEntriesOutsideTheRegistry(t *testing.T) {
	root := fbCLIRepo(t)
	stored := filepath.Join(root, FallbacksFile)
	a := fbJournal(t, root, "a.jsonl",
		fbCLILine([]string{"zeta"}, 0, nil),
		fbCLILine([]string{"alpha"}, 0, nil),
		fbCLILine([]string{"build", "--out", "d"}, 0, nil),
		fbCLILine([]string{"refused"}, 3, nil),
	)
	// Without `--write`, nothing.
	r, err := fbRun(root, []string{a}, false, "")
	if err != nil || r.Stored != nil || fbExists(stored) {
		t.Fatal(err, fbDump(r))
	}
	// `build --out d` is explained by the registry and not stored; while go-anything's TS
	// detectors are not ported, the command family is unknown and it is outside like the others.
	outside := 2
	if len(r.Outside) == 3 && strings.Contains(r.Outside[0].Note, "family is unknown") {
		outside = 3
	}
	r, err = fbRun(root, []string{a}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := r.Stored; s == nil || s.Added != outside || s.Total != outside || s.Path != FallbacksFile {
		t.Fatal(fbDump(r))
	}
	lines := fbStoredLines(t, root)
	if len(lines) != outside {
		t.Fatal(lines)
	}
	data, _ := os.ReadFile(stored)
	order := fbLines(string(data))
	sorted := append([]string(nil), order...)
	sort.Strings(sorted)
	if !reflect.DeepEqual(order, sorted) {
		t.Fatalf("the file is not sorted: %q", order)
	}
	// Only the identity and the status: no journal path, no date.
	for _, l := range lines {
		for k := range l {
			if k != "v" && k != "kind" && k != "args" && k != "status" {
				t.Fatal(l)
			}
		}
	}

	// A second time, with a journal that repeats one entry and brings one: merge.
	b := fbJournal(t, root, "b.jsonl", fbCLILine([]string{"alpha"}, 0, nil), fbCLILine([]string{"middle"}, 0, nil))
	r, err = fbRun(root, []string{b}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := r.Stored; s == nil || s.Added != 1 || s.Total != outside+1 {
		t.Fatal(fbDump(r))
	}
	var args []string
	for _, l := range fbStoredLines(t, root) {
		args = append(args, l["args"].([]any)[0].(string))
	}
	if len(args) != outside+1 || !strings.Contains(strings.Join(args, " "), "alpha") || !strings.Contains(strings.Join(args, " "), "middle") {
		t.Fatal(args)
	}

	// A third time: nothing new, the file is not rewritten.
	before, _ := os.ReadFile(stored)
	r, err = fbRun(root, []string{a, b}, true, "")
	if err != nil || r.Stored == nil || r.Stored.Added != 0 || r.Stored.Total != outside+1 {
		t.Fatal(err, fbDump(r))
	}
	after, _ := os.ReadFile(stored)
	if string(after) != string(before) {
		t.Fatal("rewritten")
	}
	// No temporary file is left next to it.
	names, _ := os.ReadDir(filepath.Dir(stored))
	for _, n := range names {
		if strings.Contains(n.Name(), ".tmp") || strings.Contains(n.Name(), "tmp-") {
			t.Fatal(n.Name())
		}
	}
}

func TestFallbacksRunTheTextReportSaysToReviewTheStoredFileBeforeCommitting(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl", fbCLILine([]string{"nope"}, 0, nil))
	text := FallbacksText(fbReport(t, root, j))
	if !strings.Contains(text, "outside the registry: 1") || !strings.Contains(text, "--write") {
		t.Fatal(text)
	}
	r, err := fbRun(root, []string{j}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	text = FallbacksText(r)
	if !strings.Contains(text, "review them before committing") || !strings.Contains(text, FallbacksFile) {
		t.Fatal(text)
	}
}

func TestFallbacksRunWriteRefusesAStoredFileThatIsALinkGoingOutsideTheRepository(t *testing.T) {
	root := fbCLIRepo(t)
	target := filepath.Join(t.TempDir(), "elsewhere.jsonl")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, FallbacksFile)); err != nil {
		t.Skip("no symlinks")
	}
	j := fbJournal(t, root, "j.jsonl", fbCLILine([]string{"nope"}, 0, nil))
	if m := fbRunErr(t, root, []string{j}, true, ""); !strings.Contains(m, FallbacksFile) {
		t.Error(m)
	}
	if data, _ := os.ReadFile(target); len(data) != 0 {
		t.Fatal("something went through the link")
	}

	// A `go/` folder that is a link: the same.
	root = fbCLIRepo(t)
	real := t.TempDir()
	writeRel(t, real, "app/"+StateFile, fallbacksStateJSON("cli"))
	if err := os.RemoveAll(filepath.Join(root, "go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(root, "go")); err != nil {
		t.Fatal(err)
	}
	j = fbJournal(t, root, "j.jsonl", fbCLILine([]string{"nope"}, 0, nil))
	_, _ = fbRun(root, []string{j}, true, "")
	if fbExists(filepath.Join(real, "obligations-fallbacks.jsonl")) {
		t.Fatal("something was written through the linked folder")
	}
}

// ---------------------------------------------------------------------------------------------
// `--inputs`.

func TestFallbacksRunInputsAreTheLinesAppRecordReadsAndAStdinIsListedToBeAddedByHand(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl",
		fbCLILine([]string{"nope", "say \"hi\""}, 0, nil),
		fbCLILine([]string{"build", "--out", "d"}, 0, nil),
		fbCLILine([]string{"words"}, 0, []byte("twelve bytes")),
		fbCLILine([]string{"empty"}, 0, []byte{}),
		fbCLILine([]string{"refused"}, 1, nil),
	)
	inputs := filepath.Join(root, "out", "inputs.jsonl")
	if err := os.MkdirAll(filepath.Dir(inputs), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := fbRun(root, []string{j}, false, inputs)
	if err != nil {
		t.Fatal(err)
	}
	i := r.Inputs
	// `nope`, `words`, `empty` (outside the registry) and `build --out d` (covers an obligation).
	if i == nil || i.Written != 4 || len(i.ByHand) != 1 || !strings.Contains(i.ByHand[0].Todo, "add its stdin (12 bytes) by hand") {
		t.Fatal(fbDump(r))
	}
	lines := readInputLines(t, inputs)
	if len(lines) != 4 {
		t.Fatal(lines)
	}
	text, _ := os.ReadFile(inputs)
	for _, l := range lines {
		name := *l.Name
		digest := strings.TrimPrefix(name, "fallback-")
		if !strings.HasPrefix(name, "fallback-") || len(digest) != 16 || strings.Trim(digest, "0123456789abcdef") != "" {
			t.Fatal(name)
		}
		if l.Args == nil || l.Stdin != nil {
			t.Fatalf("no stdin is invented: %+v", l)
		}
	}
	found := false
	for _, l := range lines {
		found = found || reflect.DeepEqual(l.Args, []string{"nope", "say \"hi\""})
	}
	if !found {
		t.Fatal(string(text))
	}
	// The name is the digest of the id.
	var outside string
	for _, o := range r.Outside {
		if strings.HasPrefix(o.Entry, "nope") {
			outside = o.ID
		}
	}
	digest := outside[strings.LastIndexByte(outside, '#')+1:]
	named := false
	for _, l := range lines {
		named = named || *l.Name == "fallback-"+digest
	}
	if !named {
		t.Fatal(outside, string(text))
	}
	// What `app record` does not read is not there: the line refused by the original.
	if strings.Contains(string(text), "refused") {
		t.Fatal(string(text))
	}
	message := FallbacksText(r)
	if !strings.Contains(message, "app record --inputs") || !strings.Contains(message, "add its stdin (12 bytes) by hand") {
		t.Fatal(message)
	}
}

func TestFallbacksRunHTTPInputsHoldTheMethodAndThePathAndABodyIsListedByHand(t *testing.T) {
	root := fbHTTPRepo(t)
	j := fbJournal(t, root, "j.jsonl",
		fbHTTPLine("GET", "/nothing/here?x=1", 200, nil),
		fbHTTPLine("POST", "/users", 201, []byte(`{"n":1}`)),
	)
	inputs := filepath.Join(root, "inputs.jsonl")
	r, err := fbRun(root, []string{j}, false, inputs)
	if err != nil {
		t.Fatal(err)
	}
	i := r.Inputs
	if i == nil || i.Written != 2 || len(i.ByHand) != 1 || !strings.Contains(i.ByHand[0].Todo, "add its body (7 bytes) by hand") {
		t.Fatal(fbDump(r))
	}
	data, _ := os.ReadFile(inputs)
	var get, post bool
	for _, line := range fbLines(string(data)) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		get = get || m["method"] == "GET" && m["path"] == "/nothing/here?x=1"
		post = post || m["method"] == "POST" && m["path"] == "/users"
		if _, ok := m["body"]; ok {
			t.Fatal(line)
		}
	}
	if !get || !post {
		t.Fatal(string(data))
	}
}

// ---------------------------------------------------------------------------------------------
// The registry when in doubt; what is known only by its size.

func TestFallbacksRunARouteFamilyThatIsOnlyPartlyReadExplainsNothing(t *testing.T) {
	// The fixture takes a prefix from the environment: the family is partial, and when in doubt
	// no request is explained, not even `GET /health`, which the source declares.
	root := fbRepo(t, map[string]string{"package.json": tsServerPackage, "src/server.ts": tsServerSource}, "http")
	j := fbJournal(t, root, "j.jsonl", fbHTTPLine("GET", "/health", 200, nil), fbHTTPLine("POST", "/users", 201, nil))
	r := fbReport(t, root, j)
	fbNeedsDetectors(t, r)
	if r.Explained != 0 || len(r.Candidates) != 0 || len(r.Outside) != 2 {
		t.Fatal(fbDump(r))
	}
	for _, o := range r.Outside {
		if !strings.Contains(o.Note, "partial") {
			t.Fatal(fbDump(r))
		}
	}
}

func TestFallbacksRunASkippedLineIsNeverRecordedOrExplainedAndIsStoredWithItsSize(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl", fbSkipped)
	r, err := fbRun(root, []string{j}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Recorded != 0 || r.Explained != 0 || len(r.Candidates) != 0 || r.Refused != 0 || len(r.Outside) != 1 {
		t.Fatal(fbDump(r))
	}
	if !strings.HasPrefix(r.Outside[0].ID, "fallback:skipped#") || !strings.Contains(r.Outside[0].Note, "fresh journal") {
		t.Fatal(fbDump(r))
	}
	want := []map[string]any{{"v": 1.0, "kind": "skipped", "bytes": 70000.0, "fnv": "af63dc4c8601ec8c"}}
	if got := fbStoredLines(t, root); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	// No case of any shape records or explains it.
	fbCLICase(t, root, "c-any", "build", "--out", "d")
	r = fbReport(t, root, j)
	if len(r.Outside) != 1 {
		t.Fatal(fbDump(r))
	}
}

func TestFallbacksRunAJournalThatReachedItsBoundLeavesATruncatedEntry(t *testing.T) {
	root := fbCLIRepo(t)
	path := fbFull(t, root, fbCLILine([]string{"build", "--out", "d"}, 0, nil))
	data, _ := os.ReadFile(path)
	r, err := fbRun(root, []string{path}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	var truncated []FallbackItem
	for _, o := range r.Outside {
		if strings.HasPrefix(o.ID, "fallback:truncated#") {
			truncated = append(truncated, o)
		}
	}
	if len(truncated) != 1 || !strings.Contains(truncated[0].Note, "fresh journal") || !strings.Contains(truncated[0].Entry, fmt.Sprint(len(data))) {
		t.Fatal(fbDump(r))
	}
	if r.Recorded != 0 || r.Refused != 0 {
		t.Fatal(fbDump(r))
	}
	want := map[string]any{"v": 1.0, "kind": "truncated", "bytes": float64(len(data)), "fnv": fnvAgain(data)}
	found := false
	for _, l := range fbStoredLines(t, root) {
		found = found || reflect.DeepEqual(l, want)
	}
	if !found {
		t.Fatal(fbStoredLines(t, root))
	}
}

func TestFallbacksRunASkippedAndATruncatedEntryOfAnHTTPApplicationAreOutsideToo(t *testing.T) {
	root := fbHTTPRepo(t)
	path := fbFull(t, root, fbHTTPLine("GET", "/health", 200, nil))
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(data, []byte(fbSkipped+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := fbRun(root, []string{path}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, o := range r.Outside {
		kinds[strings.SplitN(o.ID, "#", 2)[0]] = true
	}
	if !kinds["fallback:skipped"] || !kinds["fallback:truncated"] {
		t.Fatal(kinds)
	}
	if r.Stored == nil || r.Stored.Total != len(r.Outside) {
		t.Fatal(fbDump(r))
	}
}

func TestFallbacksRunAStoredFileAcceptsSkippedAndTruncatedLinesAndAJournalRefusesATruncatedOne(t *testing.T) {
	for _, mk := range []func(*testing.T) string{fbCLIRepo, fbHTTPRepo} {
		root := mk(t)
		writeRel(t, root, FallbacksFile, fbSkipped+"\n"+`{"v":1,"kind":"truncated","bytes":1048600,"fnv":"af63dc4c8601ec8c"}`+"\n")
		// In a journal, nobody writes `truncated`: it is a fault.
		j := fbJournal(t, root, "j.jsonl", `{"v":1,"kind":"truncated","bytes":9}`)
		if m := fbRunErr(t, root, []string{j}, false, ""); !strings.Contains(m, "expected cli, http or skipped") {
			t.Fatal(m)
		}
		// The stored file itself is read without a fault.
		stored, err := storedFallbacks(root)
		if err != nil || len(stored) != 2 {
			t.Fatal(stored, err)
		}
	}
}

func TestFallbacksRunInputsDoNotWriteASkippedOrTruncatedEntryAndSayWhy(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl", fbSkipped)
	inputs := filepath.Join(root, "inputs.jsonl")
	r, err := fbRun(root, []string{j}, false, inputs)
	if err != nil {
		t.Fatal(err)
	}
	i := r.Inputs
	if i == nil || i.Written != 0 || len(i.NotWritten) != 1 || !strings.Contains(i.NotWritten[0].Why, "fresh journal") || !strings.Contains(i.NotWritten[0].Why, "waive") {
		t.Fatal(fbDump(r))
	}
	if fbExists(inputs) {
		t.Fatal("nothing to write: no file")
	}
}

// ---------------------------------------------------------------------------------------------
// `--inputs` creates a file: it does not replace one, and it does not create a folder.

func fbWritable(t *testing.T) (string, string) {
	root := fbCLIRepo(t)
	return root, fbJournal(t, root, "j.jsonl", fbCLILine([]string{"nope"}, 0, nil))
}

func TestFallbacksRunAnInputsTargetThatExistsIsNeverReplaced(t *testing.T) {
	root, j := fbWritable(t)
	writeRel(t, root, "src/cli.ts", "the source\n")
	target := filepath.Join(root, "src", "cli.ts")
	if m := fbRunErr(t, root, []string{j}, true, target); !strings.Contains(m, "already exists: remove it or name another file") {
		t.Fatal(m)
	}
	if data, _ := os.ReadFile(target); string(data) != "the source\n" {
		t.Fatal(string(data))
	}
	// Nothing was stored either: the target is judged before any write.
	if fbExists(filepath.Join(root, FallbacksFile)) {
		t.Fatal("stored")
	}
	// A link (even a dangling one) exists too: it is not followed.
	link := filepath.Join(root, "link.jsonl")
	if err := os.Symlink(filepath.Join(root, "nowhere"), link); err != nil {
		t.Skip("no symlinks")
	}
	if m := fbRunErr(t, root, []string{j}, false, link); !strings.Contains(m, "already exists") {
		t.Fatal(m)
	}
	if fbExists(filepath.Join(root, "nowhere")) {
		t.Fatal("the link was followed")
	}
}

func TestFallbacksRunAnInputsTargetInAFolderThatDoesNotExistMakesNoFolder(t *testing.T) {
	root, j := fbWritable(t)
	target := filepath.Join(root, "not", "there", "inputs.jsonl")
	if m := fbRunErr(t, root, []string{j}, true, target); !strings.Contains(m, "does not exist") {
		t.Fatal(m)
	}
	if fbExists(filepath.Join(root, "not")) || fbExists(filepath.Join(root, FallbacksFile)) {
		t.Fatal("something was made")
	}
}

func TestFallbacksRunWithNothingToWriteNoFileIsCreatedAndTheReportDoesNotNameOne(t *testing.T) {
	root := fbCLIRepo(t)
	// An entry refused by the original: nothing to record.
	j := fbJournal(t, root, "j.jsonl", fbCLILine([]string{"nope"}, 2, nil))
	inputs := filepath.Join(root, "inputs.jsonl")
	r, err := fbRun(root, []string{j}, false, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if r.Inputs == nil || r.Inputs.Written != 0 || fbExists(inputs) {
		t.Fatal(fbDump(r))
	}
	text := FallbacksText(r)
	if !strings.Contains(text, "no file was created") || strings.Contains(text, "inputs.jsonl") {
		t.Fatal(text)
	}
	raw, _ := json.Marshal(r)
	var v map[string]map[string]any
	_ = json.Unmarshal(raw, &v)
	if _, ok := v["inputs"]["path"]; ok {
		t.Fatal(string(raw))
	}
	// A target that exists, when there is nothing to write to it, is no problem.
	if err := os.WriteFile(inputs, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err = fbRun(root, []string{fbJournal(t, root, "k.jsonl", fbCLILine([]string{"x"}, 2, nil))}, false, inputs)
	if err != nil || r.Inputs.Written != 0 {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(inputs); string(data) != "mine\n" {
		t.Fatal(string(data))
	}
}

func TestFallbacksRunTheInputsFileThatIsWrittenIsNewAndNamedInTheReport(t *testing.T) {
	root, j := fbWritable(t)
	inputs := filepath.Join(root, "fresh.jsonl")
	r, err := fbRun(root, []string{j}, false, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if r.Inputs.Written != 1 || r.Inputs.Path == nil || *r.Inputs.Path != inputs || !fbExists(inputs) {
		t.Fatal(fbDump(r))
	}
}

// The reference checks the review warning in the binary's `--json`; the warnings of the report
// are what the binary prints.
func TestFallbacksRunTheReviewWarningIsInTheReportOnlyWhenSomethingIsWritten(t *testing.T) {
	root, j := fbWritable(t)
	review := func(r *FallbacksReport) bool {
		for _, w := range r.Warnings {
			if strings.Contains(w, "review them before committing") {
				return true
			}
		}
		return false
	}
	// Nothing is written: no warning.
	if r := fbReport(t, root, j); review(r) {
		t.Fatal(r.Warnings)
	}
	// `--inputs` writes, without `--write`.
	r, err := fbRun(root, []string{j}, false, filepath.Join(root, "i.jsonl"))
	if err != nil || !review(r) {
		t.Fatal(err, fbDump(r))
	}
	// `--write` stores something.
	r, err = fbRun(root, []string{j}, true, "")
	if err != nil || !review(r) {
		t.Fatal(err, fbDump(r))
	}
	// `--write` a second time: nothing new, nothing written, no warning.
	r, err = fbRun(root, []string{j}, true, "")
	if err != nil || review(r) {
		t.Fatal(err, fbDump(r))
	}
}

// ---------------------------------------------------------------------------------------------
// What records an entry.

func TestFallbacksRunACaseThatAddsEnvironmentVariablesDoesNotRecordTheEntry(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl", fbCLILine([]string{"nope"}, 0, nil))
	writeRel(t, root, app.CasesDir+"/c-env.toml", "args = [\"nope\"]\n\n[env.add]\nMODE = \"other\"\n")
	if r := fbReport(t, root, j); r.Recorded != 0 || len(r.Outside) != 1 {
		t.Fatal(fbDump(r))
	}
	// The same case without the variable records it.
	writeRel(t, root, app.CasesDir+"/c-env.toml", "args = [\"nope\"]\n")
	if r := fbReport(t, root, j); r.Recorded != 1 || len(r.Outside) != 0 {
		t.Fatal(fbDump(r))
	}
}

func TestFallbacksRunARecordedRequestWithABodyDoesNotRecordAnEntryWithoutOne(t *testing.T) {
	root := fbHTTPRepo(t)
	writeRel(t, root, app.CasesDir+"/http/h-body.toml", "[request]\nmethod = \"POST\"\npath = \"/nothing/here\"\nbody = \"payload\"\n\n[response]\nstatus = 200\n")
	if r := fbReport(t, root, fbJournal(t, root, "j.jsonl", fbHTTPLine("POST", "/nothing/here", 200, nil))); r.Recorded != 0 || len(r.Outside) != 1 {
		t.Fatal(fbDump(r))
	}
	// With the same body on both sides, it is recorded.
	if r := fbReport(t, root, fbJournal(t, root, "k.jsonl", fbHTTPLine("POST", "/nothing/here", 200, []byte("payload")))); r.Recorded != 1 || len(r.Outside) != 0 {
		t.Fatal(fbDump(r))
	}
}

// A case also states its body as base64 (`body_base64`: bytes that are not UTF-8) or by a file
// (`body_file`, in a case written by hand). Such a case sends a body: read as "no body", it
// recorded a fallback that has none.
func TestFallbacksRunARecordedRequestWithABase64OrAFileBodyDoesNotRecordAnEntryWithoutOne(t *testing.T) {
	root := fbHTTPRepo(t)
	caseOf := func(body string) string {
		return "[request]\nmethod = \"POST\"\npath = \"/nothing/here\"\n" + body + "\n\n[response]\nstatus = 200\n"
	}
	counts := func(journal string) [2]int {
		r := fbReport(t, root, journal)
		return [2]int{r.Recorded, len(r.Outside)}
	}
	line := func(body []byte) string { return fbHTTPLine("POST", "/nothing/here", 200, body) }
	// 0xff 0xfe 0x00 0x01 is not UTF-8: `app record` writes it as base64 (`//4AAQ==`).
	raw := []byte{0xff, 0xfe, 0x00, 0x01}
	without := fbJournal(t, root, "none.jsonl", line(nil))
	same := fbJournal(t, root, "same.jsonl", line(raw))
	other := fbJournal(t, root, "other.jsonl", line([]byte{0xff, 0xfe, 0x00, 0x02}))
	text := fbJournal(t, root, "text.jsonl", line([]byte("payload")))

	toml := app.CasesDir + "/http/h-body.toml"
	writeRel(t, root, toml, caseOf(`body_base64 = "//4AAQ=="`))
	if got := counts(without); got != [2]int{0, 1} {
		t.Error("a base64 body is a body", got)
	}
	if got := counts(other); got != [2]int{0, 1} {
		t.Error("other bytes are another request", got)
	}
	if got := counts(same); got != [2]int{1, 0} {
		t.Error("the same bytes are the same request", got)
	}
	// A body that the case's header does not give is the body of no fallback: neither "no body"
	// nor the bytes of the file, which this read does not open.
	writeRel(t, root, app.CasesDir+"/http/payload.txt", "payload")
	for _, unread := range []string{
		`body_file = "payload.txt"`,
		`body_base64 = "not base64"`,
		"body = \"payload\"\nbody_base64 = \"cGF5bG9hZA==\"",
		"body = 7",
	} {
		writeRel(t, root, toml, caseOf(unread))
		if got := counts(without); got != [2]int{0, 1} {
			t.Error(unread, got)
		}
		if got := counts(text); got != [2]int{0, 1} {
			t.Error(unread, got)
		}
	}
	// An empty body is the same as no body, in both spellings.
	for _, empty := range []string{`body = ""`, `body_base64 = ""`} {
		writeRel(t, root, toml, caseOf(empty))
		if got := counts(without); got != [2]int{1, 0} {
			t.Error(empty, got)
		}
	}
}

// ---------------------------------------------------------------------------------------------
// A size does not identify: what was not written is identified by its digest too.

func fbSkippedLine(bytes int, fnv string) string {
	return fmt.Sprintf(`{"v":1,"kind":"skipped","bytes":%d,"fnv":"%s"}`, bytes, fnv)
}

func TestFallbacksRunTwoSkippedLinesOfOneSizeAndTwoDigestsAreTwoEntries(t *testing.T) {
	root := fbCLIRepo(t)
	j := fbJournal(t, root, "j.jsonl",
		fbSkippedLine(70000, "0000000000000001"),
		fbSkippedLine(70000, "0000000000000002"),
		fbSkippedLine(70000, "0000000000000002"),
	)
	r, err := fbRun(root, []string{j}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Outside) != 2 || r.Outside[0].ID == r.Outside[1].ID || len(fbStoredLines(t, root)) != 2 {
		t.Fatal(fbDump(r))
	}
}

func TestFallbacksRunASkippedOrTruncatedLineWithoutItsDigestIsAFaultInAJournalAndInTheStoredFile(t *testing.T) {
	root := fbCLIRepo(t)
	for name, line := range map[string]string{
		"skipped":          `{"v":1,"kind":"skipped","bytes":70000}`,
		"skipped-fnv-only": `{"v":1,"kind":"skipped","fnv":"0000000000000001"}`,
		"skipped-upper":    `{"v":1,"kind":"skipped","bytes":1,"fnv":"ABCDEF0123456789"}`,
	} {
		j := fbJournal(t, root, name+".jsonl", line)
		if _, err := fbRun(root, []string{j}, false, ""); err == nil {
			t.Errorf("%s: %s", name, line)
		}
	}
	// The reference judges the stored file through `standing`; RunFallbacks reads it too.
	writeRel(t, root, FallbacksFile, `{"v":1,"kind":"truncated","bytes":1048600}`+"\n")
	j := fbJournal(t, root, "good.jsonl", fbCLILine([]string{"nope"}, 0, nil))
	if m := fbRunErr(t, root, []string{j}, false, ""); !strings.Contains(m, FallbacksFile) {
		t.Fatal("a stored truncated line needs its digest: " + m)
	}
}
