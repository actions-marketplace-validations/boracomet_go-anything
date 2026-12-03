package evidence

// Ported from rust-anything's tests/obligations_evidence.rs: every test builds a small repository
// in a temp folder, writes the recorded cases by hand in the formats `app record`,
// `app record --http` and `record` leave, and reads the evidence.
//
// Exports and error paths come from obligations.Build over real TS sources. The command, flag and
// route detectors of internal/obligations/{ts,python} are not written yet (only env.go exists):
// the tests of those families build the Ledger by hand, with the obligations the reference's
// fixtures give.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

const parseTS = `export function parse(text: string): number {
  if (text === '') {
    throw new Error('empty input')
  }
  const n = Number(text)
  if (Number.isNaN(n)) {
    throw new RangeError('not a number')
  }
  return n
}

export function double(n: number): number {
  return n * 2
}

export function check(a: number, b: number): number {
  if (a < 0)
    throw new Error('bad')
  if (b < 0)
    throw new Error('bad')
  return a + b
}

export class Counter {
  step(by: number): number {
    if (by < 0) throw new Error('negative step')
    return by
  }
}
`

const parseFile = "src/parse.ts"

func put(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(text), 0o644))
}

// errorsRepo is the reference's `obligations-errors` fixture.
func errorsRepo(t *testing.T) string {
	root := scratch(t)
	put(t, root, "package.json", `{"name":"errors","version":"1.0.0"}`+"\n")
	put(t, root, parseFile, parseTS)
	return root
}

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

// cliCase writes a recorded CLI case, as `app record` writes it.
func cliCase(t *testing.T, root, name string, args []string, env []string, status string) {
	var list []string
	for _, a := range args {
		list = append(list, quoted(a))
	}
	text := "args = [" + strings.Join(list, ", ") + "]\n"
	if status != "" {
		text += "status = " + quoted(status) + "\n"
	}
	if len(env) > 0 {
		text += "[env.add]\n"
		for _, v := range env {
			text += v + " = \"x\"\n"
		}
	}
	put(t, root, CasesDir+"/"+name+".toml", text)
}

// httpCase writes a recorded HTTP case, as `app record --http` writes it.
func httpCase(t *testing.T, root, name, method, path string, status int) {
	text := "[request]\nmethod = " + quoted(method) + "\npath = " + quoted(path) + "\n\n[response]\nstatus = " + itoa(status) + "\n"
	put(t, root, CasesDir+"/http/"+name+".toml", text)
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func appConfig(t *testing.T, root string, http any) {
	config := map[string]any{"schema": "go-anything/app-cases@1", "name": "t", "run": []string{"node", "server.js"}}
	if http != nil {
		config["http"] = http
	}
	b, _ := json.MarshalIndent(config, "", "  ")
	put(t, root, CasesDir+"/"+ConfigFile, string(b))
}

func exportFn(name, file string, line int) map[string]any {
	return map[string]any{"name": name, "file": file, "line": line, "params": []any{}, "returns": "number", "is_async": false}
}

func class(name, file string, methods ...string) map[string]any {
	var ms []any
	for _, m := range methods {
		ms = append(ms, exportFn(m, file, 1))
	}
	if ms == nil {
		ms = []any{}
	}
	return map[string]any{"name": name, "file": file, "line": 1, "constructor": []any{}, "methods": ms, "blocker": nil}
}

// unitModuleAt writes a bridged module `go/<name>` for the unit `unit`, with the lines of its
// cases.jsonl.
func unitModuleAt(t *testing.T, root, name, unit string, exports, classes, kept []map[string]any, cases ...string) {
	orEmpty := func(v []map[string]any) any {
		if v == nil {
			return []any{}
		}
		return v
	}
	m := map[string]any{
		"schema": core.ManifestSchema, "root": "../..", "unit": unit, "language": "ts", "kind": "cshared",
		"module_name": name, "exports": orEmpty(exports), "classes": orEmpty(classes), "kept": orEmpty(kept),
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	put(t, root, core.GoDir+"/"+name+"/"+core.ManifestFile, string(b))
	put(t, root, core.GoDir+"/"+name+"/"+core.CasesFile, strings.Join(cases, "\n")+"\n")
}

func parseCrate(t *testing.T, root string, cases ...string) {
	unitModuleAt(t, root, "parse-port", parseFile,
		[]map[string]any{exportFn("parse", parseFile, 1), exportFn("double", parseFile, 12), exportFn("check", parseFile, 16)},
		[]map[string]any{class("Counter", parseFile, "step")}, nil, cases...)
}

func readEvidence(t *testing.T, root string) (*obligations.Ledger, *Evidence) {
	t.Helper()
	ledger, err := obligations.Build(root, obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := Compute(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	return ledger, ev
}

func computeWith(t *testing.T, root string, ledger *obligations.Ledger) *Evidence {
	t.Helper()
	ev, err := Compute(root, ledger)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func entryOf(t *testing.T, ev *Evidence, id string) Entry {
	t.Helper()
	for _, e := range ev.Entries {
		if e.ID == id {
			return e
		}
	}
	var ids []string
	for _, e := range ev.Entries {
		ids = append(ids, e.ID)
	}
	t.Fatalf("no entry %s; entries: %v", id, ids)
	return Entry{}
}

// idWith is the id of the one obligation whose id holds `needle`.
func idWith(t *testing.T, l *obligations.Ledger, needle string) string {
	t.Helper()
	var found []string
	for _, o := range l.Obligations {
		if strings.Contains(o.ID, needle) {
			found = append(found, o.ID)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s: %v", needle, found)
	}
	return found[0]
}

func assertMatched(t *testing.T, ev *Evidence, id, rule string, cases ...string) {
	t.Helper()
	e := entryOf(t, ev, id)
	if e.State != LinkMatched || e.Rule == nil || *e.Rule != rule || !reflect.DeepEqual(e.Cases, cases) || e.CaseCount != len(cases) || e.Note != nil || e.Candidate != nil {
		t.Errorf("%s: %s", id, show(e))
	}
}

func assertUncovered(t *testing.T, ev *Evidence, id string) Entry {
	t.Helper()
	e := entryOf(t, ev, id)
	if e.State != LinkUncovered || e.Rule != nil || len(e.Cases) != 0 || e.CaseCount != 0 || e.Note == nil || *e.Note == "" {
		t.Errorf("%s: %s", id, show(e))
	}
	return e
}

func assertNote(t *testing.T, ev *Evidence, id, needle string) {
	t.Helper()
	e := assertUncovered(t, ev, id)
	if e.Note == nil || !strings.Contains(*e.Note, needle) {
		t.Errorf("%s: `%s` not in %s", id, needle, show(e))
	}
}

func show(e Entry) string { b, _ := json.Marshal(e); return string(b) }

// ---------------------------------------------------------------------------------------------
// Unit modules: exports, classes, methods, error paths.

func TestAFunctionExportIsLinkedToTheCasesThatCallIt(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root,
		`{"fn":"parse","args":["7"],"ok":7}`,
		`{"fn":"parse","args":[""],"error":"empty input"}`,
		`{"fn":"check","args":[-1,1],"error":"bad"}`,
		`{"fn":"other","args":[],"ok":1}`)
	_, ev := readEvidence(t, root)
	unit := "go/parse-port"
	assertMatched(t, ev, "export:src/parse.ts#parse", "unit-fn", "unit:"+unit+":1", "unit:"+unit+":2")
	assertMatched(t, ev, "export:src/parse.ts#check", "unit-fn", "unit:"+unit+":3")
	assertNote(t, ev, "export:src/parse.ts#double", "no recorded case calls `double`")
	assertNote(t, ev, "export:src/parse.ts#double", unit)
	if c := entryOf(t, ev, "export:src/parse.ts#double").Candidate; c == nil || !strings.Contains(*c, `"fn":"double"`) {
		t.Error("candidate")
	}
	if len(ev.Sources.Units) != 1 || ev.Sources.Units[0].Folder != unit || ev.Sources.Units[0].Unit != parseFile || ev.Sources.Units[0].Cases != 4 {
		t.Errorf("%+v", ev.Sources.Units)
	}
}

func TestALineOfCasesJSONLCountsBlankLinesInItsReference(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, "", `{"fn":"double","args":[2],"ok":4}`)
	_, ev := readEvidence(t, root)
	assertMatched(t, ev, "export:src/parse.ts#double", "unit-fn", "unit:go/parse-port:2")
}

func TestAMethodErrorIsLinkedByItsMessageAndItsOwnCall(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"class":"Counter","ctor":[],"calls":[{"method":"step","args":[-1]},{"method":"step","args":[2]}],"results":[{"ok":null},{"error":"negative step"},{"ok":2}]}`)
	ledger, ev := readEvidence(t, root)
	assertMatched(t, ev, "export:src/parse.ts#Counter.step", "unit-method", "unit:go/parse-port:1")
	assertMatched(t, ev, idWith(t, ledger, "negative step"), "error-message", "unit:go/parse-port:1")
}

func TestAnErrorPathIsLinkedOnlyByAFailureThatCarriesItsMessage(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"parse","args":[""],"error":"empty input"}`, `{"fn":"parse","args":["7"],"ok":7}`)
	ledger, ev := readEvidence(t, root)
	assertMatched(t, ev, idWith(t, ledger, "empty input"), "error-message", "unit:go/parse-port:1")
	rng := idWith(t, ledger, "not a number")
	assertNote(t, ev, rng, "no recorded failure of `parse` has exactly this message")
	if entryOf(t, ev, rng).Candidate == nil {
		t.Error("candidate")
	}
}

func TestTheTypeOfARecordedFailureMustBeTheOneTheStatementThrows(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"parse","args":["x"],"error":{"name":"TypeError","message":"not a number"}}`)
	ledger, ev := readEvidence(t, root)
	assertNote(t, ev, idWith(t, ledger, "not a number"), "and this type (`RangeError`)")

	root = errorsRepo(t)
	parseCrate(t, root, `{"fn":"parse","args":["x"],"error":{"name":"RangeError","message":"not a number"}}`)
	ledger, ev = readEvidence(t, root)
	assertMatched(t, ev, idWith(t, ledger, "not a number"), "error-message", "unit:go/parse-port:1")
}

func TestALongerMessageThatOnlyContainsTheLiteralDoesNotLinkThePath(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"parse","args":[""],"error":"empty input line after trim"}`)
	ledger, ev := readEvidence(t, root)
	assertNote(t, ev, idWith(t, ledger, "empty input"), "no recorded failure of `parse` has exactly")
}

func TestTwoErrorPathsWithTheSameMessageAreNeverToldApart(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"check","args":[-1,1],"error":"bad"}`)
	ledger, ev := readEvidence(t, root)
	var first string
	for _, o := range ledger.Obligations {
		if strings.HasSuffix(o.ID, "check:throw new Error('bad')") {
			first = o.ID
		}
	}
	if first == "" {
		t.Fatal("no error path of check")
	}
	for _, id := range []string{first, first + "~2"} {
		assertNote(t, ev, id, "same message as another error path of `check`")
	}
	if entryOf(t, ev, "export:src/parse.ts#check").State != LinkMatched {
		t.Error("the export itself is linked")
	}
}

func TestOfTwoErrorPathsTheOneWithALiteralIsLinkedAndTheOtherIsNotRead(t *testing.T) {
	root := errorsRepo(t)
	put(t, root, "src/pick.ts", "const lastError = new Error('boom')\nexport function pick(n: number): number {\n  if (n < 0) {\n    throw new Error('negative pick')\n  }\n  if (n > 9) {\n    throw lastError\n  }\n  return n\n}\n")
	unitModuleAt(t, root, "pick-port", "src/pick.ts", []map[string]any{exportFn("pick", "src/pick.ts", 2)}, nil, nil, `{"fn":"pick","args":[-1],"error":"negative pick"}`)
	ledger, ev := readEvidence(t, root)
	assertMatched(t, ev, idWith(t, ledger, "negative pick"), "error-message", "unit:go/pick-port:1")
	assertNote(t, ev, idWith(t, ledger, "throw lastError"), "bind a case")
}

func TestALoneErrorPathWithoutALiteralIsNeverLinkedByAFailureOfItsOwner(t *testing.T) {
	root := errorsRepo(t)
	put(t, root, "src/lone.ts", "export function lone(n: number): number {\n  if (n < 0) {\n    throw makeError(n)\n  }\n  return n\n}\n")
	unitModuleAt(t, root, "lone-port", "src/lone.ts", []map[string]any{exportFn("lone", "src/lone.ts", 1)}, nil, nil,
		`{"fn":"lone","args":[1],"ok":1}`, `{"fn":"lone","args":[-1],"error":"whatever it says"}`)
	ledger, ev := readEvidence(t, root)
	assertNote(t, ev, idWith(t, ledger, "throw makeError"), "bind a case")
}

func TestAStatementWhoseMessageIsNotAPlainLiteralIsNotLinked(t *testing.T) {
	root := errorsRepo(t)
	put(t, root, "src/load.ts", "export function load(text: string, n: number): number {\n  if (n < 0) {\n    throw new Error(`bad ${n}`)\n  }\n  if (n > 9) {\n    throw new Error('too' + 'big')\n  }\n  return JSON.parse(text)\n}\n")
	unitModuleAt(t, root, "load-port", "src/load.ts", []map[string]any{exportFn("load", "src/load.ts", 1)}, nil, nil,
		`{"fn":"load","args":["1",-1],"error":"bad -1"}`, `{"fn":"load","args":["1",10],"error":"toobig"}`)
	ledger, ev := readEvidence(t, root)
	checked := 0
	for _, o := range ledger.Obligations {
		if o.Family == obligations.ErrorPath && strings.Contains(o.ID, "src/load.ts") {
			assertNote(t, ev, o.ID, "bind a case")
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no error path read in the ledger")
	}
}

func TestAMessageLiteralWithAnEscapeIsNotLinkedEvenIfItsTextEqualsTheRecordedOne(t *testing.T) {
	root := errorsRepo(t)
	put(t, root, "src/esc.ts", "export function esc(n: number): number {\n  if (n < 0) {\n    throw new Error('a\\nb')\n  }\n  return n\n}\n")
	unitModuleAt(t, root, "esc-port", "src/esc.ts", []map[string]any{exportFn("esc", "src/esc.ts", 1)}, nil, nil, `{"fn":"esc","args":[-1],"error":"a\\nb"}`)
	ledger, ev := readEvidence(t, root)
	id := idWith(t, ledger, "src/esc.ts#esc:throw")
	assertNote(t, ev, id, "a string with an escape")
	assertNote(t, ev, id, "bind a case")
}

func TestAnExportTheBridgeKeepsInTheOriginalIsNeverLinked(t *testing.T) {
	root := errorsRepo(t)
	unitModuleAt(t, root, "parse-port", parseFile, []map[string]any{exportFn("parse", parseFile, 1)}, nil,
		[]map[string]any{{"name": "double", "file": parseFile, "line": 12, "reason": "takes or returns a function"}},
		`{"fn":"double","args":[2],"ok":4}`, `{"fn":"parse","args":["1"],"ok":1}`)
	_, ev := readEvidence(t, root)
	assertNote(t, ev, "export:src/parse.ts#double", "kept in the original, not bridged")
	assertNote(t, ev, "export:src/parse.ts#double", "takes or returns a function")
	if entryOf(t, ev, "export:src/parse.ts#parse").State != LinkMatched {
		t.Error("parse")
	}
}

func TestANameDefinedInTwoFilesIsLinkedInTheFileTheUnitCovers(t *testing.T) {
	root := errorsRepo(t)
	for _, f := range []string{"a", "b"} {
		put(t, root, "src/"+f+".ts", "export function run(n: number): number {\n  return n\n}\n")
	}
	unitModuleAt(t, root, "a-port", "src/a.ts", []map[string]any{exportFn("run", "src/a.ts", 1)}, nil, nil, `{"fn":"run","args":[1],"ok":1}`)
	_, ev := readEvidence(t, root)
	assertMatched(t, ev, "export:src/a.ts#run", "unit-fn", "unit:go/a-port:1")
	assertNote(t, ev, "export:src/b.ts#run", "not an export of any bridged unit")
}

func TestAManifestOfAnotherSchemaOrAnotherRepositoryIsNotRead(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"double","args":[2],"ok":4}`)
	// Another schema.
	p := filepath.Join(root, "go", "parse-port", core.ManifestFile)
	data, _ := os.ReadFile(p)
	must(t, os.WriteFile(p, []byte(strings.Replace(string(data), core.ManifestSchema, "go-anything/app@1", 1)), 0o644))
	_, ev := readEvidence(t, root)
	assertNote(t, ev, "export:src/parse.ts#double", "no unit module under go/ lists it")
	// Another repository.
	must(t, os.WriteFile(p, []byte(strings.Replace(string(data), `"../.."`, `"../../.."`, 1)), 0o644))
	_, ev = readEvidence(t, root)
	if len(ev.Sources.Units) != 0 {
		t.Errorf("%+v", ev.Sources.Units)
	}
}

func TestAManifestFileNameWrittenWithBackslashesStillNamesTheFile(t *testing.T) {
	root := errorsRepo(t)
	unitModuleAt(t, root, "parse-port", parseFile, []map[string]any{exportFn("double", `src\parse.ts`, 12)}, nil, nil, `{"fn":"double","args":[2],"ok":4}`)
	_, ev := readEvidence(t, root)
	assertMatched(t, ev, "export:src/parse.ts#double", "unit-fn", "unit:go/parse-port:1")
}

func TestAFunctionCaseWithoutAResultIsNotACall(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"double","args":[2]}`)
	_, ev := readEvidence(t, root)
	assertNote(t, ev, "export:src/parse.ts#double", "no recorded case calls `double`")
}

func TestAFailureOfAnotherMethodDoesNotLinkThisMethodsErrorPath(t *testing.T) {
	root := errorsRepo(t)
	unitModuleAt(t, root, "parse-port", parseFile, nil, []map[string]any{class("Counter", parseFile, "step", "other")}, nil,
		`{"class":"Counter","ctor":[],"calls":[{"method":"other","args":[]}],"results":[{"ok":null},{"error":"negative step"}]}`)
	ledger, ev := readEvidence(t, root)
	assertNote(t, ev, idWith(t, ledger, "negative step"), "no recorded case of `Counter.step` fails")
}

// ---------------------------------------------------------------------------------------------
// CLI: commands, flags, variables. The ledger is written by hand (no command or flag detector
// yet), with what the reference's `obligations-commander` fixture gives.

func cliLedger(lang core.Lang) *obligations.Ledger {
	return &obligations.Ledger{
		Schema: obligations.Schema, Language: lang, Shape: "cli",
		Families: []obligations.FamilyReport{
			{Family: obligations.Export, Completeness: obligations.Complete},
			{Family: obligations.Command, Completeness: obligations.Enumerated},
			{Family: obligations.Flag, Completeness: obligations.Enumerated},
			{Family: obligations.Route, Completeness: obligations.NoneFound},
			{Family: obligations.Env, Completeness: obligations.Enumerated},
			{Family: obligations.ErrorPath, Completeness: obligations.Enumerated},
		},
		Obligations: []obligations.Obligation{
			{ID: "command:src/cli.ts#serve", Family: obligations.Command, Name: "serve", Site: "src/cli.ts:5", Detail: sp("<dir>; alias s")},
			{ID: "command:src/cli.ts#build", Family: obligations.Command, Name: "build", Site: "src/cli.ts:12"},
			{ID: "flag:src/cli.ts#--verbose", Family: obligations.Flag, Name: "--verbose", Site: "src/cli.ts:3", Detail: sp("-v")},
			{ID: "flag:src/cli.ts#serve/--port", Family: obligations.Flag, Name: "--port", Site: "src/cli.ts:6", Detail: sp("-p <number>")},
			{ID: "flag:src/cli.ts#serve/--host", Family: obligations.Flag, Name: "--host", Site: "src/cli.ts:7", Detail: sp("<host>")},
			{ID: "flag:src/cli.ts#build/--out", Family: obligations.Flag, Name: "--out", Site: "src/cli.ts:13", Detail: sp("-o <dir>")},
			{ID: "env:NODE_ENV", Family: obligations.Env, Name: "NODE_ENV", Site: "src/cli.ts:1"},
			{ID: "env:DEBUG", Family: obligations.Env, Name: "DEBUG", Site: "src/cli.ts:2"},
		},
		Unresolved: []obligations.Unresolved{},
	}
}

func cliRepo(t *testing.T) string {
	root := scratch(t)
	put(t, root, "src/cli.ts", "// hand-built ledger\n")
	return root
}

func TestCommandsFlagsAndVariablesAreLinkedToTheCasesThatPassThem(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "serve-port", []string{"serve", "--port", "8080", "dir"}, []string{"NODE_ENV"}, "")
	cliCase(t, root, "serve-alias", []string{"s", "-p", "1", "-v"}, nil, "")
	cliCase(t, root, "build", []string{"build", "--out=dist"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertMatched(t, ev, "command:src/cli.ts#serve", "cli-command", "cli:serve-alias", "cli:serve-port")
	assertMatched(t, ev, "command:src/cli.ts#build", "cli-command", "cli:build")
	assertMatched(t, ev, "flag:src/cli.ts#serve/--port", "cli-flag", "cli:serve-alias", "cli:serve-port")
	assertMatched(t, ev, "flag:src/cli.ts#build/--out", "cli-flag", "cli:build")
	assertMatched(t, ev, "flag:src/cli.ts#--verbose", "cli-flag", "cli:serve-alias")
	assertMatched(t, ev, "env:NODE_ENV", "cli-env", "cli:serve-port")
	assertNote(t, ev, "flag:src/cli.ts#serve/--host", "no recorded case passes `--host` of `serve`")
	assertNote(t, ev, "env:DEBUG", "no recorded CLI case sets `DEBUG`")
	if c := entryOf(t, ev, "env:DEBUG").Candidate; c == nil || *c != `{"args":[],"env":{"DEBUG":"<value>"}}` {
		t.Errorf("%v", c)
	}
	if c := entryOf(t, ev, "flag:src/cli.ts#serve/--host").Candidate; c == nil || *c != `{"args":["serve","--host","<host>"]}` {
		t.Errorf("%v", *c)
	}
}

func TestACaseThatStartsWithAnOptionDesignatesNoCommand(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "v-serve", []string{"-v", "serve"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertNote(t, ev, "command:src/cli.ts#serve", "cli:v-serve is not read: it puts an option before the command")
}

func TestNothingAfterTheSeparatorCountsAsAFlagOrACommand(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "sep", []string{"build", "--", "--out", "serve"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertMatched(t, ev, "command:src/cli.ts#build", "cli-command", "cli:sep")
	assertNote(t, ev, "flag:src/cli.ts#build/--out", "no recorded case passes `--out`")
	assertNote(t, ev, "command:src/cli.ts#serve", "no recorded case runs `serve`")
}

func TestAHelpOrVersionCaseExercisesNothing(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "help", []string{"serve", "--help"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertNote(t, ev, "command:src/cli.ts#serve", "`--help` is a help or version spelling")
}

func TestASkippedCaseExercisesNothing(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "skipped", []string{"build"}, []string{"DEBUG"}, "skipped")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertNote(t, ev, "command:src/cli.ts#build", "no recorded case runs `build`")
	assertNote(t, ev, "env:DEBUG", "no recorded CLI case sets `DEBUG`")
}

func TestOnlyARecordedExitCodeOfZeroProvesACommandAFlagOrAVariable(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "failed", []string{"build", "--out", "x"}, []string{"DEBUG"}, "failed")
	put(t, root, CasesDir+"/code.toml", "args = [\"serve\"]\nstatus = { code = 2 }\n")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertNote(t, ev, "command:src/cli.ts#build", "cli:failed is not read: it records a failed run")
	assertNote(t, ev, "flag:src/cli.ts#build/--out", "cli:failed is not read")
	assertNote(t, ev, "env:DEBUG", "cli:failed is not read")
	assertNote(t, ev, "command:src/cli.ts#serve", "cli:code is not read: it records exit code 2")
}

func TestAFlagRightAfterAnOptionMayBeTheValueOfThatOption(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "host-port", []string{"serve", "--host", "--port"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertNote(t, ev, "flag:src/cli.ts#serve/--port", "appears only right after an option that may take it as a value (cli:host-port)")
}

func TestAFlagOfAnotherCommandDoesNotCoverThisOne(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "build-port", []string{"build", "--port", "1"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertNote(t, ev, "flag:src/cli.ts#serve/--port", "no recorded case passes `--port` of `serve`")
	assertNote(t, ev, "command:src/cli.ts#build", "`--port` is not a declared option")
}

func TestACaseThatSetsTheVariableToAnEmptyValueDoesNotLinkIt(t *testing.T) {
	root := cliRepo(t)
	put(t, root, CasesDir+"/empty.toml", "args = [\"build\"]\n[env.add]\nDEBUG = \" \"\n")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	assertNote(t, ev, "env:DEBUG", "`DEBUG` set to an empty value in cli:empty")
}

func TestWithoutADeclaredCommandAnEmptyCaseStillLinksItsVariable(t *testing.T) {
	root := cliRepo(t)
	l := cliLedger(core.LangTS)
	l.Obligations = slices.DeleteFunc(l.Obligations, func(o obligations.Obligation) bool { return o.Family == obligations.Command })
	cliCase(t, root, "bare", nil, []string{"DEBUG"}, "")
	ev := computeWith(t, root, l)
	assertMatched(t, ev, "env:DEBUG", "cli-env", "cli:bare")
}

func TestAFlagIsNotLinkedWhileAFlagDeclarationIsNotRead(t *testing.T) {
	root := cliRepo(t)
	l := cliLedger(core.LangTS)
	l.Unresolved = []obligations.Unresolved{{Family: obligations.Flag, Site: "src/other.ts:3", Reason: "options unpacked from a value"}}
	cliCase(t, root, "build", []string{"build", "--out", "x"}, nil, "")
	ev := computeWith(t, root, l)
	assertNote(t, ev, "flag:src/cli.ts#build/--out", "a flag declaration is not read (`src/other.ts:3`: options unpacked from a value)")
	assertMatched(t, ev, "command:src/cli.ts#build", "cli-command", "cli:build")
}

// ---------------------------------------------------------------------------------------------
// HTTP: routes and the port.

func serverLedger() *obligations.Ledger {
	return &obligations.Ledger{
		Schema: obligations.Schema, Language: core.LangTS, Shape: "server",
		Families: []obligations.FamilyReport{
			{Family: obligations.Export, Completeness: obligations.Complete},
			{Family: obligations.Command, Completeness: obligations.NoneFound},
			{Family: obligations.Flag, Completeness: obligations.NoneFound},
			{Family: obligations.Route, Completeness: obligations.Enumerated},
			{Family: obligations.Env, Completeness: obligations.Enumerated},
			{Family: obligations.ErrorPath, Completeness: obligations.Enumerated},
		},
		Obligations: []obligations.Obligation{
			{ID: "route:server.js#GET /health", Family: obligations.Route, Name: "GET /health", Site: "server.js:3"},
			{ID: "route:server.js#GET /users/:id", Family: obligations.Route, Name: "GET /users/:id", Site: "server.js:4"},
			{ID: "route:server.js#POST /users", Family: obligations.Route, Name: "POST /users", Site: "server.js:5"},
			{ID: "env:PORT", Family: obligations.Env, Name: "PORT", Site: "server.js:9"},
		},
	}
}

func TestARouteIsLinkedToTheRequestsOnlyItCanAnswer(t *testing.T) {
	root := scratch(t)
	appConfig(t, root, map[string]any{"args": []string{}})
	httpCase(t, root, "health", "GET", "/health", 200)
	httpCase(t, root, "user", "GET", "/users/7?x=1", 200)
	httpCase(t, root, "missing", "POST", "/users", 404)
	ev := computeWith(t, root, serverLedger())
	assertMatched(t, ev, "route:server.js#GET /health", "http-route", "http:health")
	assertMatched(t, ev, "route:server.js#GET /users/:id", "http-route", "http:user")
	assertNote(t, ev, "route:server.js#POST /users", "not counted for their status: http:missing")
	assertMatched(t, ev, "env:PORT", "http-port", "http:health", "http:missing", "http:user")
	if c := entryOf(t, ev, "route:server.js#POST /users").Candidate; c == nil || *c != `{"method":"POST","path":"/users"}` {
		t.Errorf("%v", c)
	}
}

func TestThePortVariableIsNotLinkedWhenTheRecordingFixesThePort(t *testing.T) {
	root := scratch(t)
	appConfig(t, root, map[string]any{"port": 3000})
	httpCase(t, root, "health", "GET", "/health", 200)
	ev := computeWith(t, root, serverLedger())
	assertNote(t, ev, "env:PORT", "the recording fixes the port (`http.port`), so PORT does not choose it")

	root = scratch(t)
	httpCase(t, root, "health", "GET", "/health", 200)
	ev = computeWith(t, root, serverLedger())
	assertNote(t, ev, "env:PORT", "no readable go/app-cases/go-anything.json")
}

func TestARouteSiteThatWasNotReadBlocksARouteWithAParameterOnly(t *testing.T) {
	root := scratch(t)
	l := serverLedger()
	l.Unresolved = []obligations.Unresolved{{Family: obligations.Route, Site: "server.js:20", Reason: "computed path"}}
	httpCase(t, root, "health", "GET", "/health", 200)
	httpCase(t, root, "user", "GET", "/users/7", 200)
	ev := computeWith(t, root, l)
	assertMatched(t, ev, "route:server.js#GET /health", "http-route", "http:health")
	assertNote(t, ev, "route:server.js#GET /users/:id", "1 route sites were not read")
}

// ---------------------------------------------------------------------------------------------
// Bindings.

func TestADeclaredBindingLinksWhatNoRuleCould(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "build", []string{"build"}, nil, "")
	put(t, root, BindingsFile, "[[bind]]\nobligation = \"flag:src/cli.ts#serve/--host\"\ncases = [\"cli:build\"]\nreason = \"read from a config file\"\n")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	e := entryOf(t, ev, "flag:src/cli.ts#serve/--host")
	if e.State != LinkDeclared || *e.Rule != "binding" || !reflect.DeepEqual(e.Cases, []string{"cli:build"}) {
		t.Errorf("%s", show(e))
	}
	if ev.Families[2].Declared != 1 {
		t.Errorf("%+v", ev.Families[2])
	}
}

func TestAnObligationBothMatchedAndBoundStaysMatchedWithTheDeclaredCasesAdded(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "build", []string{"build"}, nil, "")
	cliCase(t, root, "other", []string{"serve"}, nil, "")
	put(t, root, BindingsFile, "[[bind]]\nobligation = \"command:src/cli.ts#build\"\ncases = [\"cli:other\"]\nreason = \"r\"\n")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	e := entryOf(t, ev, "command:src/cli.ts#build")
	if e.State != LinkMatched || *e.Rule != "cli-command" || !reflect.DeepEqual(e.Cases, []string{"cli:build", "cli:other"}) {
		t.Errorf("%s", show(e))
	}
}

func TestEveryFaultOfTheBindingsFileIsReportedAtOnceAndNoneIsApplied(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "build", []string{"build"}, nil, "")
	put(t, root, BindingsFile, "[[bind]]\nobligation = \"nope\"\ncases = [\"cli:build\"]\nreason = \"r\"\n[[bind]]\nobligation = \"env:DEBUG\"\ncases = [\"cli:missing\"]\nreason = \"r\"\n")
	_, err := Compute(root, cliLedger(core.LangTS))
	if err == nil {
		t.Fatal("no error")
	}
	for _, needle := range []string{"invalid go/obligations-bindings.toml:", "#1: obligation `nope` is not in the ledger", "#2: case `cli:missing` does not exist"} {
		if !strings.Contains(err.Error(), needle) {
			t.Errorf("%s not in %v", needle, err)
		}
	}
}

func TestABindingsFileThatIsALinkLeavingTheRepositoryIsNotOpened(t *testing.T) {
	root := cliRepo(t)
	outside := scratch(t)
	put(t, outside, "b.toml", "")
	must(t, os.MkdirAll(filepath.Join(root, "go"), 0o755))
	must(t, os.Symlink(filepath.Join(outside, "b.toml"), filepath.Join(root, filepath.FromSlash(BindingsFile))))
	_, err := Compute(root, cliLedger(core.LangTS))
	if err == nil || !strings.Contains(err.Error(), "is not opened: a link that leaves the repository") {
		t.Fatalf("%v", err)
	}
}

func TestABindingsFileThatIsADanglingLinkIsAnError(t *testing.T) {
	root := cliRepo(t)
	must(t, os.MkdirAll(filepath.Join(root, "go"), 0o755))
	must(t, os.Symlink(filepath.Join(root, "nowhere.toml"), filepath.Join(root, filepath.FromSlash(BindingsFile))))
	if _, err := Compute(root, cliLedger(core.LangTS)); err == nil || !strings.Contains(err.Error(), "a link to nothing") {
		t.Fatalf("%v", err)
	}
}

func TestABindingToASkippedCaseIsAFault(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "skipped", []string{"build"}, nil, "skipped")
	put(t, root, BindingsFile, "[[bind]]\nobligation = \"command:src/cli.ts#build\"\ncases = [\"cli:skipped\"]\nreason = \"r\"\n")
	if _, err := Compute(root, cliLedger(core.LangTS)); err == nil || !strings.Contains(err.Error(), "`cli:skipped` is skipped") {
		t.Fatalf("%v", err)
	}
}

func TestABindingToACaseThatIsNotReadStillDeclaresIt(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "help", []string{"build", "--help"}, nil, "")
	put(t, root, BindingsFile, "[[bind]]\nobligation = \"command:src/cli.ts#build\"\ncases = [\"cli:help\"]\nreason = \"r\"\n")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	if e := entryOf(t, ev, "command:src/cli.ts#build"); e.State != LinkDeclared {
		t.Errorf("%s", show(e))
	}
}

// ---------------------------------------------------------------------------------------------
// What is not opened.

func TestACaseFolderThatIsALinkLeavingTheRepositoryIsNotRead(t *testing.T) {
	root := cliRepo(t)
	outside := scratch(t)
	put(t, outside, "build.toml", "args = [\"build\"]\n")
	must(t, os.MkdirAll(filepath.Join(root, "go"), 0o755))
	must(t, os.Symlink(outside, filepath.Join(root, filepath.FromSlash(CasesDir))))
	ev := computeWith(t, root, cliLedger(core.LangTS))
	if ev.Sources.CLICases != 0 || !slices.Contains(ev.Sources.Refused, CasesDir+": a link that leaves the repository") {
		t.Errorf("%+v", ev.Sources)
	}
}

func TestACaseFileThatIsALinkLeavingTheRepositoryIsNotRead(t *testing.T) {
	root := cliRepo(t)
	outside := scratch(t)
	put(t, outside, "build.toml", "args = [\"build\"]\n")
	must(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(CasesDir)), 0o755))
	must(t, os.Symlink(filepath.Join(outside, "build.toml"), filepath.Join(root, filepath.FromSlash(CasesDir), "build.toml")))
	ev := computeWith(t, root, cliLedger(core.LangTS))
	if ev.Sources.CLICases != 0 || !slices.Contains(ev.Sources.Refused, CasesDir+"/build.toml: a link that leaves the repository") {
		t.Errorf("%+v", ev.Sources)
	}
	if !strings.Contains(Text(ev), "Not read (left out of the cases above):") {
		t.Error(Text(ev))
	}
}

func TestACasesJSONLThatIsALinkLeavingTheRepositoryIsNotRead(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root)
	outside := scratch(t)
	put(t, outside, "cases.jsonl", `{"fn":"double","args":[2],"ok":4}`+"\n")
	p := filepath.Join(root, "go", "parse-port", core.CasesFile)
	must(t, os.Remove(p))
	must(t, os.Symlink(filepath.Join(outside, "cases.jsonl"), p))
	_, ev := readEvidence(t, root)
	if !slices.Contains(ev.Sources.Refused, "go/parse-port/cases.jsonl: a link that leaves the repository") {
		t.Errorf("%+v", ev.Sources)
	}
	assertNote(t, ev, "export:src/parse.ts#double", "no recorded case calls")
}

func TestAFolderNamedLikeACaseFileIsListedAsNotRead(t *testing.T) {
	root := cliRepo(t)
	must(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(CasesDir), "odd.toml"), 0o755))
	ev := computeWith(t, root, cliLedger(core.LangTS))
	if !slices.Contains(ev.Sources.Refused, CasesDir+"/odd.toml: not a regular file") {
		t.Errorf("%+v", ev.Sources)
	}
}

func TestAnUnreadableRecordedCaseIsAnError(t *testing.T) {
	root := cliRepo(t)
	put(t, root, CasesDir+"/bad.toml", "args = [\n")
	if _, err := Compute(root, cliLedger(core.LangTS)); err == nil || !strings.Contains(err.Error(), "reading go/app-cases/bad.toml") {
		t.Fatalf("%v", err)
	}
	root = cliRepo(t)
	put(t, root, CasesDir+"/http/bad.toml", "[request]\nmethod = \"GET\"\n[response]\nstatus = 200\n")
	if _, err := Compute(root, cliLedger(core.LangTS)); err == nil || !strings.Contains(err.Error(), "no request.path") {
		t.Fatalf("%v", err)
	}
}

// ---------------------------------------------------------------------------------------------
// The whole: order, JSON, text, the file, after a recording.

func TestARepositoryWithNoRecordedCaseHasEveryObligationUncoveredAndNoError(t *testing.T) {
	root := errorsRepo(t)
	ledger, ev := readEvidence(t, root)
	if len(ev.Entries) != len(ledger.Obligations) || len(ev.Uncovered()) != len(ev.Entries) {
		t.Fatalf("%d %d", len(ev.Entries), len(ev.Uncovered()))
	}
	for _, e := range ev.Entries {
		if e.Candidate == nil && !strings.Contains(e.ID, "#(module):") {
			t.Errorf("%s has no candidate", e.ID)
		}
	}
	if ev.Sources.CLICases != 0 || ev.Sources.HTTPCases != 0 || len(ev.Sources.Units) != 0 {
		t.Errorf("%+v", ev.Sources)
	}
}

func TestTheEntriesFollowTheLedgerOrderAndTwoReadsGiveTheSameJSON(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"parse","args":["7"],"ok":7}`)
	ledger, ev := readEvidence(t, root)
	for i, o := range ledger.Obligations {
		if ev.Entries[i].ID != o.ID {
			t.Fatalf("entry %d: %s != %s", i, ev.Entries[i].ID, o.ID)
		}
	}
	a, _ := ev.JSON()
	_, ev2 := readEvidence(t, root)
	b, _ := ev2.JSON()
	if string(a) != string(b) {
		t.Error("two reads differ")
	}
}

func TestTheEvidenceSerializesWithKebabCaseStatesAndReadsBack(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "serve", []string{"serve"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	data, err := ev.JSON()
	must(t, err)
	var doc map[string]any
	must(t, json.Unmarshal(data, &doc))
	if doc["schema"] != EvidenceSchema {
		t.Error(doc["schema"])
	}
	var serve, build map[string]any
	for _, e := range doc["entries"].([]any) {
		m := e.(map[string]any)
		switch m["id"] {
		case "command:src/cli.ts#serve":
			serve = m
		case "command:src/cli.ts#build":
			build = m
		}
	}
	if serve["state"] != "matched" || serve["rule"] != "cli-command" {
		t.Errorf("%v", serve)
	}
	if _, ok := serve["note"]; ok {
		t.Error("a matched entry has no note")
	}
	if _, ok := serve["candidate"]; ok {
		t.Error("a matched entry has no candidate")
	}
	if build["state"] != "uncovered" || build["candidate"] != `{"args":["build"]}` {
		t.Errorf("%v", build)
	}
	if _, ok := build["rule"]; ok {
		t.Error("an uncovered entry has no rule")
	}
	if _, ok := doc["sources"].(map[string]any)["refused"]; ok {
		t.Error("no refusal, no key")
	}
	var back Evidence
	must(t, json.Unmarshal(data, &back))
	if !reflect.DeepEqual(&back, ev) {
		t.Error("does not read back")
	}
	if strings.Contains(string(data), "\\u003c") || !strings.Contains(string(data), "<value>") {
		t.Error("markup escaped")
	}
}

func TestTheTextListsALinePerFamilyThenTheObligationsWithoutACase(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "serve", []string{"serve"}, nil, "")
	ev := computeWith(t, root, cliLedger(core.LangTS))
	text := Text(ev)
	for _, want := range []string{
		"Recorded cases for the obligations (1 CLI, 0 HTTP, 0 unit modules)\n\n",
		"command     1 matched / 0 declared / 1 uncovered of 2\n",
		"Without a recorded case:\n",
		"  command:src/cli.ts#build\n    no recorded case runs `build`\n    candidate: {\"args\":[\"build\"]}\n",
		"of 8 obligations have no recorded case\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q not in\n%s", want, text)
		}
	}
}

func TestTheEvidenceFileIsWrittenWithAFinalNewlineNextToTheLedger(t *testing.T) {
	root := cliRepo(t)
	ev := computeWith(t, root, cliLedger(core.LangTS))
	path, err := WriteEvidence(root, ev)
	must(t, err)
	if path != filepath.Join(root, "go", "OBLIGATIONS.evidence.json") {
		t.Error(path)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	want, _ := ev.JSON()
	if string(data) != string(want) || !strings.HasSuffix(string(data), "}\n") || strings.HasSuffix(string(data), "\n\n") {
		t.Error("content")
	}
	// A link that leaves the repository is not written through.
	outside := scratch(t)
	must(t, os.Remove(path))
	must(t, os.Symlink(filepath.Join(outside, "x.json"), path))
	if _, err := WriteEvidence(root, ev); err == nil {
		t.Error("written through a link")
	}
	if _, err := os.Stat(filepath.Join(outside, "x.json")); err == nil {
		t.Error("the file outside was written")
	}
}

func TestAppRecordEndsWithTheObligationsThatHaveNoCase(t *testing.T) {
	root := errorsRepo(t)
	parseCrate(t, root, `{"fn":"parse","args":["7"],"ok":7}`)
	out := AfterRecord(root)
	ledger, ev := readEvidence(t, root)
	head := "Obligations without a recorded case: " + itoa(len(ev.Uncovered())) + " of " + itoa(len(ledger.Obligations)) + "\n"
	if !strings.HasPrefix(out, head) || !strings.Contains(out, "run `go-anything obligations --evidence` for candidates\n") {
		t.Error(out)
	}
	if !strings.Contains(out, "  export:src/parse.ts#double\n") {
		t.Error(out)
	}
	// A bad bindings file: one note line, the recording is still a success.
	put(t, root, BindingsFile, "not toml [")
	if got := AfterRecord(root); !strings.HasPrefix(got, "Obligations without a recorded case: not checked (invalid go/obligations-bindings.toml") || strings.Count(got, "\n") != 1 {
		t.Error(got)
	}
}

// ---------------------------------------------------------------------------------------------
// The lens of `obligations fallbacks`.

func TestTheLensFindsRecordedLinesAndWhatANewLineWouldCover(t *testing.T) {
	root := cliRepo(t)
	cliCase(t, root, "serve", []string{"serve"}, nil, "")
	put(t, root, CasesDir+"/build.stdin", "hello")
	cliCase(t, root, "build", []string{"build"}, nil, "")
	l := cliLedger(core.LangTS)
	lens, err := LoadLens(root, l)
	must(t, err)
	if !lens.CLIRecorded([]string{"serve"}, nil) || lens.CLIRecorded([]string{"serve", "-v"}, nil) {
		t.Error("recorded")
	}
	d := DigestOf([]byte("hello"))
	if !lens.CLIRecorded([]string{"build"}, &d) {
		t.Error("stdin from the file")
	}
	e := DigestOf(nil)
	if !lens.CLIRecorded([]string{"serve"}, &e) || lens.CLIRecorded([]string{"serve"}, &d) {
		t.Error("no stdin file is an empty stdin")
	}
	if why := lens.CLIExplained([]string{"build", "--out", "x"}); why != "" {
		t.Error(why)
	}
	if why := lens.CLIExplained([]string{"nope"}); !strings.Contains(why, "not a declared command") {
		t.Error(why)
	}
	ev := computeWith(t, root, l)
	uncovered := map[string]bool{}
	for _, x := range ev.Uncovered() {
		uncovered[x.ID] = true
	}
	gains := lens.Gains(l, uncovered, []CLIProbe{{Name: "j1", Args: []string{"build", "--out", "x"}}}, nil)
	if !reflect.DeepEqual(gains["j1"], []string{"flag:src/cli.ts#build/--out"}) {
		t.Errorf("%v", gains)
	}
}

func TestTheLensExplainsARequestOnlyThroughASingleRoute(t *testing.T) {
	root := scratch(t)
	appConfig(t, root, map[string]any{})
	put(t, root, CasesDir+"/http/h.toml", "[request]\nmethod = \"POST\"\npath = \"/users\"\nbody = \"x\"\n[response]\nstatus = 201\n")
	lens, err := LoadLens(root, serverLedger())
	must(t, err)
	if id, why := lens.HTTPExplained("GET", "/users/9?a=1"); id != "route:server.js#GET /users/:id" || why != "" {
		t.Error(id, why)
	}
	if _, why := lens.HTTPExplained("GET", "/nope"); why == "" {
		t.Error("explained")
	}
	d := DigestOf([]byte("x"))
	if !lens.HTTPRecorded("POST", "/users", &d) || lens.HTTPRecorded("POST", "/users", nil) {
		t.Error("recorded")
	}
}
