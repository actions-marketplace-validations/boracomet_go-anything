package evidence

// Ported from the unit tests of rust-anything's src/obligations/evidence/{unit,routes,bindings,
// sources,mod}.rs.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/obligations"
)

func jv(t *testing.T, s string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return v
}

// --- unit.rs ---

func TestAnErrorBuiltWithOneSimpleLiteralIsRead(t *testing.T) {
	for stmt, want := range map[string][2]string{
		"throw new Error('empty input')":          {"Error", "empty input"},
		"throw new RangeError(\"not a number\");": {"RangeError", "not a number"},
		"throw TypeError( 'bad type' )":           {"TypeError", "bad type"},
		"raise ValueError(\"bad value\")":         {"ValueError", "bad value"},
		"raise errors.Bad('too bad')":             {"errors.Bad", "too bad"},
		"throw new Error('no')":                   {"Error", "no"},
	} {
		got := ReadThrown(stmt)
		if !got.Simple || got.Type != want[0] || got.Message != want[1] {
			t.Errorf("%s: %+v", stmt, got)
		}
	}
	if simpleName("errors.Bad") != "Bad" {
		t.Error("simple name")
	}
}

func TestAFormTheRuleDoesNotReadIsUnreadable(t *testing.T) {
	for _, s := range []string{
		"throw e", "throw new Error(msg)", "throw new Error(`bad ${x}`)", "raise ValueError(f'bad {x}')",
		"raise ValueError(rf\"bad {x}\")", "raise ValueError(b'bytes')", "throw new Error('it\\'s bad')",
		"raise ValueError('''bad''')", "throw new Error('unclosed)", "throw new Error('')", "throw new Error('a' + x)",
		"throw new Error('abc', { cause: e })", "raise ValueError('abc', 2)", "raise ValueError(\"a\" \"b\")",
		"raise ValueError('abc') from err", "throw new Error('abc').foo", "raise", "return 1",
	} {
		if got := ReadThrown(s); got.Simple || got.Unreadable == "" {
			t.Errorf("%s must be unreadable: %+v", s, got)
		}
	}
}

func TestARecordedErrorHasTheShapeOfItsLanguage(t *testing.T) {
	o := outcome(jv(t, `{"fn":"f","error":"not a number"}`), false)
	if o.kind != failed || o.ty != nil || o.message != "not a number" {
		t.Errorf("ts: %+v", o)
	}
	o = outcome(jv(t, `{"error":{"name":"RangeError","message":"not a number"}}`), false)
	if o.kind != failed || o.ty == nil || *o.ty != "RangeError" || o.message != "not a number" {
		t.Errorf("object: %+v", o)
	}
	o = outcome(jv(t, `{"error":"ValueError: bad: really"}`), true)
	if o.kind != failed || *o.ty != "ValueError" || o.message != "bad: really" {
		t.Errorf("py: %+v", o)
	}
	if outcome(jv(t, `{"error":"no type here"}`), true).kind != opaque {
		t.Error("a python error without a type must be opaque")
	}
	o = outcome(jv(t, `{"error":"bad","error_type":"IllegalArgumentException"}`), false)
	if o.kind != failed || *o.ty != "IllegalArgumentException" {
		t.Errorf("java: %+v", o)
	}
	if outcome(jv(t, `{"panic":"boom"}`), false).kind != opaque || outcome(jv(t, `{"ok":1}`), false).kind != passed {
		t.Error("panic / ok")
	}
}

func TestTheUnitCoversItsFileItsFolderOrTheObligationsUnit(t *testing.T) {
	if !covers("src/parse.ts", "src/parse.ts", nil) || !covers("src/", "src/parse.ts", nil) || !covers("src", "src/parse.ts", nil) || !covers("other", "src/x.ts", sp("other")) {
		t.Error("covers")
	}
	if covers("src/other.ts", "src/parse.ts", nil) || covers("sr", "src/parse.ts", nil) || covers("", "src/parse.ts", nil) {
		t.Error("does not cover")
	}
}

func TestAClassCaseAlignsOnlyWhenEveryCallHasAResult(t *testing.T) {
	if !aligned(jv(t, `{"class":"C","calls":[{"method":"a"}],"results":[{"ok":true},{"ok":1}]}`)) {
		t.Error("aligned")
	}
	if aligned(jv(t, `{"class":"C","calls":[{"method":"a"}],"results":[{"error":"x"}]}`)) {
		t.Error("ctor failed")
	}
}

func TestACallIsACaseWithAResultOfTheRightKind(t *testing.T) {
	for s, want := range map[string]bool{
		`{"fn":"f","args":[]}`: false, `{"fn":"f","ok":null}`: true, `{"fn":"f","error":"x"}`: true,
		`{"fn":"f","panic":"x"}`: true, `{"fn":"g","ok":1}`: false,
	} {
		if isCall(jv(t, s), "fn", "f") != want {
			t.Errorf("%s", s)
		}
	}
	for s, want := range map[string]bool{`{"class":"C","calls":[]}`: false, `{"class":"C","results":[]}`: false, `{"class":"C","results":[{"ok":true}]}`: true} {
		if isCall(jv(t, s), "class", "C") != want {
			t.Errorf("%s", s)
		}
	}
}

func TestAFileIsComparedWithSlashesWhateverTheManifestWrites(t *testing.T) {
	if !sameFile(`src\parse.ts`, "src/parse.ts") || !sameFile("src/parse.ts", "src/parse.ts") {
		t.Error("same")
	}
	if sameFile("src/other.ts", "src/parse.ts") || sameFile("src/parse.tsx", "src/parse.ts") {
		t.Error("different")
	}
}

// --- routes.rs ---

func testRoute(name string, detail *string) route {
	return routeOf(obligations.Obligation{ID: "route:a.ts#" + name, Family: obligations.Route, Name: name, Site: "a.ts:1", Detail: detail})
}

func fits(r route, path string) fitResult {
	return fit(&r, strings.Split(strings.TrimPrefix(path, "/"), "/"), false)
}

func request(name, method, path string, status int) RecordedRequest {
	return RecordedRequest{Name: name, Method: method, Path: path, FullPath: path, Status: status}
}

type rd struct {
	name   string
	detail *string
}

func index(routes []rd, unread int, reqs ...RecordedRequest) *routesIndex {
	var rs []route
	for _, r := range routes {
		rs = append(rs, testRoute(r.name, r.detail))
	}
	return routesFrom(rs, unread, reqs, nil)
}

func linked(x *routesIndex, name string) []string { return x.links["route:a.ts#"+name].sorted() }

func TestASoleExactRouteWithA2xxResponseIsLinked(t *testing.T) {
	i := index([]rd{{"GET /a", nil}, {"GET /b", nil}}, 0, request("r", "GET", "/a", 200))
	if got := linked(i, "GET /a"); !reflect.DeepEqual(got, []string{"http:r"}) {
		t.Errorf("%v", got)
	}
	if len(linked(i, "GET /b")) != 0 {
		t.Error("b")
	}
}

func TestOnlyA2xxResponseCountsAndTheOthersAreCited(t *testing.T) {
	for _, status := range []int{100, 301, 302, 304, 400, 401, 404, 405, 500} {
		i := index([]rd{{"GET /a", nil}}, 0, request("r", "GET", "/a", status))
		if len(linked(i, "GET /a")) != 0 || i.discarded["route:a.ts#GET /a"] == nil {
			t.Errorf("status %d", status)
		}
	}
	for _, status := range []int{200, 201, 204, 299} {
		i := index([]rd{{"GET /a", nil}}, 0, request("r", "GET", "/a", status))
		if !reflect.DeepEqual(linked(i, "GET /a"), []string{"http:r"}) {
			t.Errorf("status %d", status)
		}
	}
}

func TestACompetitorThatReadsTheRequestLooselyPreventsTheLink(t *testing.T) {
	i := index([]rd{{"GET /about", nil}, {"GET /:slug", nil}}, 0, request("r", "GET", "/About", 200))
	if len(linked(i, "GET /:slug")) != 0 || len(linked(i, "GET /about")) != 0 {
		t.Error("case")
	}
	i = index([]rd{{"GET /about", nil}, {"GET /about/", nil}}, 0, request("r", "GET", "/about/", 200))
	if len(linked(i, "GET /about/")) != 0 || len(linked(i, "GET /about")) != 0 {
		t.Error("slash")
	}
}

func TestARouteThatCannotBeLinkedStillCompetesWithAnExactOne(t *testing.T) {
	relative := sp("list; relative to a mount prefix that was not read")
	for _, c := range []rd{{"GET /users", relative}, {"USE /users", nil}, {"GET /users/<path:p>", nil}, {"ALL /users", nil}} {
		i := index([]rd{{"GET /users", nil}, c}, 0, request("r", "GET", "/users", 200))
		if len(linked(i, "GET /users")) != 0 {
			t.Errorf("%v must prevent the link", c.name)
		}
	}
}

func TestAWebsocketRouteNeverCompetesAndNeverAnswers(t *testing.T) {
	i := index([]rd{{"WEBSOCKET /ws", nil}}, 0, request("r", "WEBSOCKET", "/ws", 200))
	if len(linked(i, "WEBSOCKET /ws")) != 0 {
		t.Error("ws")
	}
	i = index([]rd{{"GET /ws", nil}, {"WEBSOCKET /ws", nil}}, 0, request("r", "GET", "/ws", 200))
	if !reflect.DeepEqual(linked(i, "GET /ws"), []string{"http:r"}) {
		t.Error("get")
	}
}

func TestUnreadRouteSitesBlockAParameterRouteButNotALiteralOne(t *testing.T) {
	reqs := []RecordedRequest{request("p", "GET", "/users/7", 200), request("l", "GET", "/health", 200)}
	routes := []rd{{"GET /users/:id", nil}, {"GET /health", nil}}
	i := index(routes, 2, reqs...)
	if len(linked(i, "GET /users/:id")) != 0 || !reflect.DeepEqual(linked(i, "GET /health"), []string{"http:l"}) || i.blocked["route:a.ts#GET /users/:id"] == nil {
		t.Error("blocked")
	}
	if !reflect.DeepEqual(linked(index(routes, 0, reqs...), "GET /users/:id"), []string{"http:p"}) {
		t.Error("linked without unread sites")
	}
}

func TestParametersOfEverySyntaxTakeOneSegment(t *testing.T) {
	for _, name := range []string{"GET /users/:id", "GET /users/<id>", "GET /users/<int:id>", "GET /users/{id}", "GET /users/{id:int}"} {
		r := testRoute(name, nil)
		if r.unlinkable != "" || fits(r, "/users/42") != fitYes || fits(r, "/users/") != fitNo || fits(r, "/users/42/x") != fitNo || fits(r, "/user/42") != fitNo {
			t.Errorf("%s", name)
		}
	}
}

func TestTheIntConverterRefusesASegmentThatIsNotDigits(t *testing.T) {
	for _, name := range []string{"GET /n/<int:id>", "GET /n/{id:int}"} {
		r := testRoute(name, nil)
		if fits(r, "/n/12") != fitYes || fits(r, "/n/abc") != fitNo || fits(r, "/n/-1") != fitNo || fits(r, "/n/1.5") != fitNo {
			t.Errorf("%s", name)
		}
	}
	if fits(testRoute("GET /n/<id>", nil), "/n/abc") != fitYes {
		t.Error("any")
	}
}

func TestSlugUUIDAndFloatConvertersHaveTheirOwnShape(t *testing.T) {
	if !convFits(convSlug, "a-b-1") || convFits(convSlug, "A-b") || convFits(convSlug, "a--b") {
		t.Error("slug")
	}
	if !convFits(convUUID, "123e4567-e89b-12d3-a456-426614174000") || convFits(convUUID, "123e4567") {
		t.Error("uuid")
	}
	if !convFits(convFloat, "1.5") || convFits(convFloat, "15") {
		t.Error("float")
	}
}

func TestAFormTheRuleCannotEvaluateIsNeverLinked(t *testing.T) {
	for _, name := range []string{"GET /files/<path:p>", "GET /files/*", "GET /a/:id?", `GET /a/:id(\d+)`, "GET /a/(.*)", "GET /a/{p:path}"} {
		if testRoute(name, nil).unlinkable == "" {
			t.Errorf("%s must not be linkable", name)
		}
	}
	star := testRoute("GET /files/*", nil)
	if fits(star, "/files/a/b") != fitMaybe || fits(star, "/other/a") != fitNo {
		t.Error("star")
	}
}

func TestARelativeRouteAndAMiddlewareAreNeverLinkedButStillCompete(t *testing.T) {
	rel := testRoute("GET /users", sp("list; relative to a mount prefix that was not read"))
	if rel.unlinkable == "" || fits(rel, "/users") != fitYes {
		t.Error("relative")
	}
	mw := testRoute("USE /api", nil)
	if mw.unlinkable == "" || !mw.tail || fits(mw, "/api/x/y") != fitMaybe {
		t.Error("middleware")
	}
}

func TestTheTrailingSlashAndTheCaseAreStrict(t *testing.T) {
	r := testRoute("GET /users", nil)
	if fits(r, "/users") != fitYes || fits(r, "/users/") != fitNo || fits(r, "/Users") != fitNo {
		t.Error("strict")
	}
	if fits(testRoute("GET /", nil), "/") != fitYes {
		t.Error("root")
	}
}

func TestAllMethodsFitEveryRequestAndAWebsocketNone(t *testing.T) {
	if !methodFits("ALL", "DELETE") || !methodFits("ANY", "GET") || !methodFits("GET", "GET") || methodFits("GET", "POST") {
		t.Error("methods")
	}
	if !testRoute("WEBSOCKET /ws", nil).ignored || testRoute("GET /ws", nil).ignored {
		t.Error("ignored")
	}
}

func TestACandidateNamesTheParameters(t *testing.T) {
	o := func(name string) obligations.Obligation {
		return obligations.Obligation{ID: "route:a#" + name, Family: obligations.Route, Name: name, Site: "a:1"}
	}
	for name, want := range map[string]string{
		"GET /users/:id":     `{"method":"GET","path":"/users/<id>"}`,
		"ANY /api/<int:pk>/": `{"method":"GET","path":"/api/<pk>/"}`,
		"POST /u/{id:int}":   `{"method":"POST","path":"/u/<id>"}`,
	} {
		if got := routeCandidate(o(name)); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// --- bindings.rs ---

func runBindings(text string) (map[string]set, error) {
	ids := map[string]bool{"a": true, "b": true}
	refs := map[string]bool{"cli:one": true, "cli:two": true, "cli:skipped": true}
	return parseBindings(text, ids, refs, map[string]bool{"cli:skipped": true})
}

func faults(t *testing.T, text string) string {
	t.Helper()
	_, err := runBindings(text)
	if err == nil {
		t.Fatalf("no fault in %q", text)
	}
	return err.Error()
}

func TestAValidFileBindsCasesToObligations(t *testing.T) {
	bound, err := runBindings("[[bind]]\nobligation = \"a\"\ncases = [\"cli:one\", \"cli:two\"]\nreason = \"why\"\n[[bind]]\nobligation = \"b\"\ncases = [\"cli:one\"]\nreason = \"because\"\n")
	if err != nil || len(bound["a"]) != 2 || len(bound["b"]) != 1 {
		t.Fatalf("%v %v", bound, err)
	}
	if b, err := runBindings(""); err != nil || len(b) != 0 {
		t.Fatal("empty")
	}
}

func TestEveryFaultIsReportedAtOnce(t *testing.T) {
	err := faults(t, "[[bind]]\nobligation = \"zzz\"\ncases = [\"cli:nope\"]\nreason = \"\"\nextra = 1\n[[bind]]\nobligation = \"a\"\ncases = []\n")
	for _, needle := range []string{
		"#1: obligation `zzz` is not in the ledger", "#1: case `cli:nope` does not exist", "#1: `reason` is missing or empty",
		"#1: unknown key `extra`", "#2: `cases` is empty", "#2: `reason` is missing or empty",
	} {
		if !strings.Contains(err, needle) {
			t.Errorf("%s not in %s", needle, err)
		}
	}
}

func TestAMissingKeyAnUnknownTableAndADoubleBindingAreFaults(t *testing.T) {
	for text, needle := range map[string]string{
		"[[bind]]\ncases = [\"cli:one\"]\nreason = \"r\"\n": "`obligation` is missing",
		"[[bind]]\nobligation = \"a\"\nreason = \"r\"\n":    "`cases` must be",
		"[other]\nx = 1\n": "unknown key `other`",
		"bind = 3\n":       "`[[bind]]` tables",
		"not toml [":       "invalid",
		"[[bind]]\nobligation = \"a\"\ncases = [\"cli:one\"]\nreason = \"r\"\n[[bind]]\nobligation = \"a\"\ncases = [\"cli:two\"]\nreason = \"r\"\n": "#2: obligation `a` is bound twice",
	} {
		if err := faults(t, text); !strings.Contains(err, needle) {
			t.Errorf("%q: %s", needle, err)
		}
	}
}

func TestASkippedCaseCannotBeBound(t *testing.T) {
	if err := faults(t, "[[bind]]\nobligation = \"a\"\ncases = [\"cli:skipped\"]\nreason = \"r\"\n"); !strings.Contains(err, "`cli:skipped` is skipped") {
		t.Error(err)
	}
}

func TestACaseThatIsNotAStringIsAFault(t *testing.T) {
	if err := faults(t, "[[bind]]\nobligation = \"a\"\ncases = [1]\nreason = \"r\"\n"); !strings.Contains(err, "not a string") {
		t.Error(err)
	}
}

// --- sources.rs ---

func TestLinesCountBlankOnesAndSkipWhatIsNotAnObject(t *testing.T) {
	var lines []int
	for _, c := range ParseCases("{\"fn\":\"a\"}\n\nnot json\n[1]\n{\"fn\":\"b\"}\n") {
		lines = append(lines, c.Line)
	}
	if !reflect.DeepEqual(lines, []int{1, 5}) {
		t.Errorf("%v", lines)
	}
}

func TestRefusalsAreSortedAndListedOnce(t *testing.T) {
	got := sortedUnique([]string{"go/b: x", "go/a: y", "go/b: x", "go/a: x"})
	if !reflect.DeepEqual(got, []string{"go/a: x", "go/a: y", "go/b: x"}) {
		t.Errorf("%v", got)
	}
}

func scratch(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAMissingFileIsAbsentAndAFolderIsNotARegularFile(t *testing.T) {
	root := scratch(t)
	must(t, os.MkdirAll(filepath.Join(root, "d"), 0o755))
	must(t, os.WriteFile(filepath.Join(root, "f"), []byte("x"), 0o644))
	if !Open(root, "nope").Absent {
		t.Error("absent")
	}
	if o := Open(root, "f"); !o.IsText() || o.Text != "x" {
		t.Error("text")
	}
	if o := Open(root, "d"); o.Refused != "not a regular file" {
		t.Errorf("%+v", o)
	}
}

func TestListingAMissingFolderGivesNothingAndAFileIsRefused(t *testing.T) {
	root := scratch(t)
	must(t, os.WriteFile(filepath.Join(root, "f"), []byte("x"), 0o644))
	if names, err := List(root, "nope"); err != nil || len(names) != 0 {
		t.Error("missing")
	}
	if _, err := List(root, "f"); err == nil || err.Error() != "not a folder" {
		t.Errorf("%v", err)
	}
}

func TestAFolderWithAnEntryWhoseNameIsNotUTF8IsRefusedWhole(t *testing.T) {
	root := scratch(t)
	must(t, os.MkdirAll(filepath.Join(root, "d"), 0o755))
	must(t, os.WriteFile(filepath.Join(root, "d", "ok.txt"), []byte("x"), 0o644))
	if names, err := List(root, "d"); err != nil || !reflect.DeepEqual(names, []string{"ok.txt"}) {
		t.Fatalf("%v %v", names, err)
	}
	// A file system that refuses this name (APFS) cannot hold the case.
	if os.WriteFile(filepath.Join(root, "d", "\xff.txt"), []byte("x"), 0o644) != nil {
		return
	}
	if _, err := List(root, "d"); err == nil || !strings.Contains(err.Error(), "not UTF-8") {
		t.Errorf("%v", err)
	}
}

func TestCasesKeptWhereTheRegistryDoesNotReadThemAreAnError(t *testing.T) {
	root := scratch(t)
	cases := filepath.Join(root, filepath.FromSlash(NewAppCases))
	must(t, os.MkdirAll(cases, 0o755))
	must(t, os.WriteFile(filepath.Join(cases, ConfigFile), []byte("{}"), 0o644))
	_, err := ReadSources(root)
	if err == nil || !strings.Contains(err.Error(), NewAppCases) {
		t.Fatalf("cases the registry does not read were taken for no cases: %v", err)
	}
	must(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(CasesDir)), 0o755))
	if _, err := ReadSources(root); err != nil {
		t.Fatal(err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// --- mod.rs ---

func ob(id string, family obligations.Family) obligations.Obligation {
	return obligations.Obligation{ID: id, Family: family, Name: id, Site: "a.ts:1"}
}

func setOf(items ...string) set {
	s := set{}
	for _, i := range items {
		s[i] = true
	}
	return s
}

func TestADeclaredBindingAddsToAMatchedObligationAndStandsAloneOtherwise(t *testing.T) {
	o := ob("x", obligations.Export)
	declared := setOf("cli:b")
	e := entry(o, Matched("unit-fn", setOf("unit:go/c:1")), declared)
	if e.State != LinkMatched || *e.Rule != "unit-fn" || !reflect.DeepEqual(e.Cases, []string{"cli:b", "unit:go/c:1"}) {
		t.Errorf("%+v", e)
	}
	e = entry(o, Uncovered("why", nil), declared)
	if e.State != LinkDeclared || *e.Rule != "binding" || e.Note != nil || e.Candidate != nil {
		t.Errorf("%+v", e)
	}
	e = entry(o, Uncovered("why", sp("{}")), nil)
	if e.State != LinkUncovered || *e.Note != "why" || *e.Candidate != "{}" {
		t.Errorf("%+v", e)
	}
}

func TestCasesAreCappedAtFiveSortedWithTheTotalKept(t *testing.T) {
	all := set{}
	for i := 1; i <= 8; i++ {
		all[fmt.Sprintf("cli:c%d", i)] = true
	}
	e := entry(ob("x", obligations.Export), Matched("cli-env", all), nil)
	if e.CaseCount != 8 || !reflect.DeepEqual(e.Cases, []string{"cli:c1", "cli:c2", "cli:c3", "cli:c4", "cli:c5"}) {
		t.Errorf("%+v", e)
	}
}

func evidenceOf(entries []Entry, refused []string) *Evidence {
	var fams []FamilyTotals
	for _, f := range obligations.Families {
		fams = append(fams, totals(f, entries))
	}
	return &Evidence{Schema: EvidenceSchema, Sources: EvidenceSources{Units: []UnitSource{}, Refused: refused}, Families: fams, Entries: entries}
}

func byFamily(e *Evidence) map[string][3]int {
	out := map[string][3]int{}
	for _, f := range e.Families {
		out[f.Family.Label()] = [3]int{f.Matched, f.Declared, f.Uncovered}
	}
	return out
}

func TestTheTotalsCountEachStatePerFamily(t *testing.T) {
	entries := []Entry{
		entry(ob("a", obligations.Export), Matched("unit-fn", setOf("cli:x")), nil),
		entry(ob("b", obligations.Export), Uncovered("n", nil), nil),
		entry(ob("c", obligations.Env), Uncovered("n", nil), nil),
	}
	ev := evidenceOf(entries, []string{"go/app-cases/x.toml: a link that leaves the repository"})
	by := byFamily(ev)
	if by["export"] != [3]int{1, 0, 1} || by["env"] != [3]int{0, 0, 1} || by["route"] != [3]int{} {
		t.Errorf("%v", by)
	}
	text := Text(ev)
	for _, want := range []string{
		"export      1 matched / 0 declared / 1 uncovered of 2",
		"Not read (left out of the cases above):\n  go/app-cases/x.toml: a link",
		"2 of 3 obligations have no recorded case",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q not in %s", want, text)
		}
	}
	if strings.Contains(text, "route") {
		t.Error(text)
	}
}

func TestTheTextCapsTheUncoveredListAndPointsToJSON(t *testing.T) {
	var entries []Entry
	for i := 0; i < shownUnresolved+3; i++ {
		entries = append(entries, entry(ob(fmt.Sprintf("env:V%d", i), obligations.Env), Uncovered("n", nil), nil))
	}
	text := Text(evidenceOf(entries, nil))
	if strings.Contains(text, "Not read") || !strings.Contains(text, "... and 3 more (see --json)") {
		t.Error(text)
	}
	if !strings.Contains(text, "env:V0\n") || strings.Contains(text, fmt.Sprintf("env:V%d\n", shownUnresolved)) {
		t.Error(text)
	}
}

func TestACitationShowsThreeCasesAndCountsTheRest(t *testing.T) {
	if got := Cite(setOf("cli:c1", "cli:c2", "cli:c3", "cli:c4", "cli:c5")); got != "cli:c1, cli:c2, cli:c3 (and 2 more)" {
		t.Error(got)
	}
	if got := Cite(setOf("cli:a")); got != "cli:a" {
		t.Error(got)
	}
}

func TestTheFileOfAnObligationIsItsSiteWithoutTheLine(t *testing.T) {
	o := ob("x", obligations.Export)
	o.Site = "src/a b/c.ts:12"
	if FileOf(o) != "src/a b/c.ts" {
		t.Error(FileOf(o))
	}
}
