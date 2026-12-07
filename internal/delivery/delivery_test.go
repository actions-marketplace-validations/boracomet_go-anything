package delivery

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/jsonv"
)

func parse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return v
}

func get(t *testing.T, v jsonv.Value, pointer string) jsonv.Value {
	t.Helper()
	got, ok := pointerGet(v, pointer)
	if !ok {
		t.Fatalf("no %s in %s", pointer, v)
	}
	return got
}

func budget(n int) Budget { return Budget{Bytes: n, Limited: true, Source: "test"} }

func scratch(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "results")
	if err := privateDir(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func in(dir string) func() (string, error) { return func() (string, error) { return dir, nil } }

// ledger is an `obligations` ledger with n exports and two flags, as the ledger shapes it.
func ledger(n int) jsonv.Value {
	var b strings.Builder
	b.WriteString(`{"schema":"go-anything/obligations@1","language":"ts","shape":"cli",` +
		fmt.Sprintf(`"families":[{"family":"export","count":%d},{"family":"flag","count":2}],"obligations":[`, n))
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, `{"id":"export:src/m%d.ts#f%d","family":"export","name":"f%d","site":"src/m%d.ts:1","unit":null,"detail":null},`, i, i, i, i)
	}
	b.WriteString(`{"id":"flag:--fast","family":"flag","name":"--fast","site":"src/cli.ts:3","unit":null,"detail":null},` +
		`{"id":"flag:--slow","family":"flag","name":"--slow","site":"src/cli.ts:4","unit":null,"detail":null}],"unresolved":[]}`)
	v, err := jsonv.Parse([]byte(b.String()))
	if err != nil {
		panic(err)
	}
	return v
}

func TestTheBudgetComesFromItsSeed(t *testing.T) {
	if b := BudgetFromSeed(""); !b.Limited || b.Bytes != DefaultBudgetBytes {
		t.Errorf("default: %+v", b)
	}
	if b := BudgetFromSeed(" 4096 "); !b.Limited || b.Bytes != 4096 || b.Source != EnvBudget {
		t.Errorf("4096: %+v", b)
	}
	if b := BudgetFromSeed("0"); b.Limited {
		t.Errorf("0 turns the budget off: %+v", b)
	}
	// A seed that is not a number leaves everything complete, and says why.
	if b := BudgetFromSeed("32k"); b.Limited || !strings.Contains(b.Source, "not a whole number") {
		t.Errorf("32k: %+v", b)
	}
	t.Setenv(EnvBudget, "123")
	if b := BudgetFromEnv(); b.Bytes != 123 {
		t.Errorf("from the environment: %+v", b)
	}
	t.Setenv(EnvBudget, "0")
	if b := BudgetFromEnv(); b.Limited {
		t.Errorf("0 in the environment: %+v", b)
	}
}

func TestAResultThatFitsIsDeliveredWholeAndNothingIsKept(t *testing.T) {
	complete := ledger(3)
	dir := scratch(t)
	got := DeliverIn("obligations", complete, Auto, budget(DefaultBudgetBytes), in(dir))
	if !jsonv.Equal(got, complete) {
		t.Errorf("not delivered whole: %s", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("kept %d files", len(entries))
	}
}

func TestAToolWithoutASummaryViewIsAlwaysComplete(t *testing.T) {
	big := parse(t, `{"passed":true,"checks":["`+strings.Repeat("x", 500)+`"]}`)
	got := DeliverIn("gate", big, Summary, budget(100), func() (string, error) {
		t.Fatal("nothing is kept for a tool without a summary")
		return "", nil
	})
	if !jsonv.Equal(got, big) || HasSummary("gate") || !HasSummary("analyze") {
		t.Errorf("%s", got)
	}
}

func TestAnOversizedResultBecomesItsSummaryAndEveryFamilyShows(t *testing.T) {
	complete := ledger(5000)
	dir := scratch(t)
	got := DeliverIn("obligations", complete, Auto, budget(8192), in(dir))
	if n := len(got.String()); n > 8192 {
		t.Fatalf("%d bytes", n)
	}
	if s := get(t, got, "/schema").Str(); s != "go-anything/obligations-summary@1" {
		t.Errorf("schema %s", s)
	}
	delivery := get(t, got, "/delivery")
	if get(t, delivery, "/complete").Bool() {
		t.Error("complete")
	}
	if n, _ := get(t, delivery, "/complete_bytes").Int(); int(n) != len(complete.String()) {
		t.Errorf("complete_bytes %d, want %d", n, len(complete.String()))
	}
	if n, _ := get(t, delivery, "/budget_bytes").Int(); n != 8192 {
		t.Errorf("budget_bytes %d", n)
	}
	listed := get(t, got, "/obligations").Items()
	flags := 0
	for _, row := range listed {
		if f, _ := row.Get("family"); f.Str() == "flag" {
			flags++
		}
		// Every row points at its own row in the complete result.
		at, ok := row.Get("at")
		if !ok {
			t.Fatalf("a row with no `at`: %s", row)
		}
		original := get(t, complete, at.Str())
		var kept []jsonv.Member
		for _, m := range row.Members() {
			if m.Key != "at" {
				kept = append(kept, m)
			}
		}
		if !jsonv.Equal(jsonv.ObjectValue(kept...), original) {
			t.Errorf("%s points at another row: %s", at.Str(), row)
		}
	}
	// The flags come after 5,000 exports and are still listed.
	if flags == 0 {
		t.Errorf("no flag in %d rows", len(listed))
	}
	found := false
	for _, o := range get(t, delivery, "/omitted").Items() {
		at, _ := o.Get("at")
		total, _ := o.Get("total")
		if n, _ := total.Int(); at.Str() == "/obligations" && n == 5002 {
			found = true
		}
	}
	if !found {
		t.Errorf("omitted: %s", get(t, delivery, "/omitted"))
	}
	// The complete result is kept, byte for byte, under its digest.
	id := get(t, delivery, "/result_id").Str()
	kept, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil || string(kept) != complete.String() {
		t.Errorf("kept %v, %d bytes", err, len(kept))
	}
	if get(t, delivery, "/next/tool").Str() != "result" || get(t, delivery, "/next/arguments/pointer").Str() != "/obligations" {
		t.Errorf("next: %s", get(t, delivery, "/next"))
	}
	if !strings.Contains(get(t, delivery, "/cli").Str(), "go-anything result "+id+" --pointer /obligations") {
		t.Errorf("cli: %s", get(t, delivery, "/cli"))
	}
}

func TestCompleteIsNeverSummarizedAndSummaryAlways(t *testing.T) {
	dir := scratch(t)
	complete := ledger(5000)
	full := DeliverIn("obligations", complete, Complete, budget(10), func() (string, error) {
		t.Fatal("complete keeps nothing")
		return "", nil
	})
	if !jsonv.Equal(full, complete) {
		t.Error("complete was changed")
	}
	summary := DeliverIn("obligations", ledger(1), Summary, budget(DefaultBudgetBytes), in(dir))
	if get(t, summary, "/schema").Str() != "go-anything/obligations-summary@1" {
		t.Errorf("%s", summary)
	}
	if !strings.Contains(get(t, summary, "/delivery/note").Str(), "asked for") {
		t.Errorf("%s", get(t, summary, "/delivery/note"))
	}
	// With the budget off, `summary` still gives the summary, at its fullest.
	off := DeliverIn("obligations", ledger(70), Summary, Budget{Source: "off"}, in(dir))
	if n := len(get(t, off, "/obligations").Items()); n != 52 { // 50 exports and the 2 flags
		t.Errorf("%d rows", n)
	}
	if get(t, off, "/delivery/budget_bytes").Kind() != jsonv.Null {
		t.Errorf("budget_bytes %s", get(t, off, "/delivery/budget_bytes"))
	}
}

func TestASummaryThatCannotFitGivesTheFactsAndTheWayToPage(t *testing.T) {
	dir := scratch(t)
	got := DeliverIn("obligations", ledger(500), Auto, budget(64), in(dir))
	if len(got.Members()) != 2 {
		t.Errorf("%s", got)
	}
	if get(t, got, "/delivery/result_id").Kind() != jsonv.String {
		t.Errorf("%s", got)
	}
}

func TestAResultThatCannotBeKeptSaysSoAndHowToGetItWhole(t *testing.T) {
	got := DeliverIn("obligations", ledger(5000), Auto, budget(8192),
		func() (string, error) { return "", fmt.Errorf("no cache here") })
	delivery := get(t, got, "/delivery")
	if _, ok := delivery.Get("result_id"); ok {
		t.Error("a result_id for a result that was not kept")
	}
	if !strings.Contains(get(t, delivery, "/retention_failure").Str(), "no cache here") {
		t.Errorf("%s", delivery)
	}
	if get(t, delivery, "/rerun/detail").Str() != "complete" {
		t.Errorf("%s", delivery)
	}
}

func TestAnalyzeUnitsAreCompactedStartHereFirst(t *testing.T) {
	unit := func(id string, priority int, status string) string {
		return fmt.Sprintf(`{"id":%q,"package":"p","files":["a.ts","b.ts"],"loc":10,"wave":1,"readiness":50,"status":%q,
			"bridge":"cshared","platforms":[],"risks":[{"risk":"regex-syntax","severity":"high","count":3,"samples":["a.ts:1"]}],
			"internal_deps":[],"workspace_deps":[],"external_deps":[],"direct_tests":0,"fan_in":0,"density":0.0,
			"priority":%d,"exports":1,"bridgeable":1,"parse_errors":0,"notes":["why it is what it is"]}`, id, status, priority)
	}
	complete := parse(t, `{"schema":"go-anything/analyze@1","language":"ts","summary":{"units":3},
		"packages":[{"name":"p","units":["low","high","start"]}],
		"units":[`+unit("low", 1, "ready")+","+unit("high", 90, "ready")+","+unit("start", 5, "blocked")+`],
		"start_here":["start"],"dependencies":[]}`)
	view, _ := summarize("analyze", complete, "go-anything/analyze-summary@1", 50)
	var ids []string
	for _, u := range get(t, view, "/units").Items() {
		id, _ := u.Get("id")
		ids = append(ids, id.Str())
	}
	if strings.Join(ids, ",") != "start,high,low" {
		t.Errorf("order %v", ids)
	}
	start := get(t, view, "/units/0")
	if get(t, start, "/at").Str() != "/units/2" {
		t.Errorf("at %s", start)
	}
	if n, _ := get(t, start, "/file_count").Int(); n != 2 {
		t.Errorf("file_count %s", start)
	}
	if _, ok := get(t, start, "/risks/0").Get("samples"); ok {
		t.Error("risk samples kept")
	}
	// A blocked unit keeps its notes: they are the reason.
	if get(t, start, "/notes/0").Str() != "why it is what it is" {
		t.Errorf("notes %s", start)
	}
	if n, _ := get(t, view, "/units/1/note_count").Int(); n != 1 {
		t.Errorf("note_count %s", get(t, view, "/units/1"))
	}
	if n, _ := get(t, view, "/packages/0/unit_count").Int(); n != 3 {
		t.Errorf("unit_count %s", get(t, view, "/packages/0"))
	}
	if _, ok := get(t, view, "/packages/0").Get("units"); ok {
		t.Error("package units kept")
	}
}

func kept(t *testing.T, dir string, v jsonv.Value) string {
	t.Helper()
	r, err := RetainIn(dir, v.String())
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func TestResultPagesAListAndThePagesJoinIntoTheList(t *testing.T) {
	dir := scratch(t)
	complete := ledger(2000)
	id := kept(t, dir, complete)
	offset, calls := 0, 0
	var joined []jsonv.Value
	for {
		page, err := SelectIn(dir, Selection{ID: id, Pointer: "/obligations", Offset: offset}, budget(4096))
		if err != nil {
			t.Fatal(err)
		}
		if n := len(page.String()); n > 4096 {
			t.Fatalf("a page of %d bytes", n)
		}
		for _, item := range get(t, page, "/items").Items() {
			at, _ := item.Get("at")
			value, _ := item.Get("value")
			if !jsonv.Equal(get(t, complete, at.Str()), value) {
				t.Fatalf("%s is not at its place", at.Str())
			}
			joined = append(joined, value)
		}
		calls++
		next := get(t, page, "/next_offset")
		if next.Kind() == jsonv.Null {
			break
		}
		n, _ := next.Int()
		offset = int(n)
	}
	if calls < 2 {
		t.Errorf("%d calls", calls)
	}
	if !jsonv.Equal(jsonv.ArrayValue(joined...), get(t, complete, "/obligations")) {
		t.Error("the pages do not join into the list")
	}
}

func TestResultFiltersAListByItsFieldsAndLimitsIt(t *testing.T) {
	dir := scratch(t)
	id := kept(t, dir, ledger(500))
	m, err := ParseMatch("family=flag")
	if err != nil {
		t.Fatal(err)
	}
	got, err := SelectIn(dir, Selection{ID: id, Pointer: "/obligations", Matches: []Match{m}}, budget(DefaultBudgetBytes))
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := get(t, got, "/total").Int(); n != 2 {
		t.Errorf("total %s", got)
	}
	if get(t, got, "/items/0/at").Str() != "/obligations/500" || get(t, got, "/items/1/value/name").Str() != "--slow" {
		t.Errorf("%s", got)
	}
	if get(t, got, "/next_offset").Kind() != jsonv.Null {
		t.Errorf("%s", got)
	}
	// limit and offset page the matches.
	one, err := SelectIn(dir, Selection{ID: id, Pointer: "/obligations", Matches: []Match{m}, Limit: 1}, budget(DefaultBudgetBytes))
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := get(t, one, "/listed").Int(); n != 1 {
		t.Errorf("%s", one)
	}
	if n, _ := get(t, one, "/next_offset").Int(); n != 1 {
		t.Errorf("%s", one)
	}
	second, _ := SelectIn(dir, Selection{ID: id, Pointer: "/obligations", Matches: []Match{m}, Offset: 1, Limit: 1}, budget(DefaultBudgetBytes))
	if get(t, second, "/items/0/at").Str() != "/obligations/501" {
		t.Errorf("%s", second)
	}
	// A value that reads as JSON is that value: a number matches a number, not the string.
	num, _ := ParseMatch("count=2")
	families, _ := SelectIn(dir, Selection{ID: id, Pointer: "/families", Matches: []Match{num}}, budget(DefaultBudgetBytes))
	if get(t, families, "/items/0/value/family").Str() != "flag" {
		t.Errorf("%s", families)
	}
	str, _ := ParseMatch("count=\"2\"")
	none, _ := SelectIn(dir, Selection{ID: id, Pointer: "/families", Matches: []Match{str}}, budget(DefaultBudgetBytes))
	if n, _ := get(t, none, "/total").Int(); n != 0 {
		t.Errorf("%s", none)
	}
	if _, err := ParseMatch("nofield"); err == nil {
		t.Error("a match without = is refused")
	}
}

func TestResultOutlinesAnObjectTooLargeToGive(t *testing.T) {
	dir := scratch(t)
	id := kept(t, dir, ledger(2000))
	got, err := SelectIn(dir, Selection{ID: id}, budget(4096))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, e := range get(t, got, "/outline").Items() {
		k, _ := e.Get("key")
		keys = append(keys, k.Str())
	}
	if !strings.Contains(strings.Join(keys, ","), "obligations") {
		t.Errorf("%s", got)
	}
	small, err := SelectIn(dir, Selection{ID: id, Pointer: "/families"}, budget(4096))
	if err != nil {
		t.Fatal(err)
	}
	// A list gives its items; an object that fits is given whole.
	if get(t, small, "/items/1/value/family").Str() != "flag" {
		t.Errorf("%s", small)
	}
	row, err := SelectIn(dir, Selection{ID: id, Pointer: "/obligations/2000"}, budget(4096))
	if err != nil {
		t.Fatal(err)
	}
	if get(t, row, "/value/name").Str() != "--fast" {
		t.Errorf("%s", row)
	}
	// match on something that is not a list is refused.
	if _, err := SelectIn(dir, Selection{ID: id, Pointer: "/language", Offset: 1}, budget(4096)); err == nil ||
		!strings.Contains(err.Error(), "read a list") {
		t.Errorf("%v", err)
	}
}

func TestResultRefusesABadIDAMissingOneAndAnEditedOne(t *testing.T) {
	dir := scratch(t)
	b := budget(DefaultBudgetBytes)
	fail := func(sel Selection) string {
		_, err := SelectIn(dir, sel, b)
		if err == nil {
			t.Fatalf("%+v was accepted", sel)
		}
		return err.Error()
	}
	// Not hex: nothing outside the folder can be named.
	if msg := fail(Selection{ID: "../../etc/passwd"}); !strings.HasPrefix(msg, "`id` must be") {
		t.Error(msg)
	}
	if msg := fail(Selection{ID: strings.Repeat("a", 64)}); !strings.HasPrefix(msg, "no kept result") {
		t.Error(msg)
	}
	id := kept(t, dir, ledger(3))
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(`{"edited":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if msg := fail(Selection{ID: id}); !strings.Contains(msg, "was changed") {
		t.Error(msg)
	}
	id = kept(t, dir, ledger(4))
	if msg := fail(Selection{ID: id, Pointer: "obligations"}); !strings.Contains(msg, "must be empty or start with `/`") {
		t.Error(msg)
	}
}

func TestResultSaysWhereAPointerStopsMatching(t *testing.T) {
	dir := scratch(t)
	id := kept(t, dir, ledger(3))
	_, err := SelectIn(dir, Selection{ID: id, Pointer: "/obligations/99"}, budget(DefaultBudgetBytes))
	if err == nil || !strings.Contains(err.Error(), "/obligations is a list of 5 items") {
		t.Errorf("%v", err)
	}
	_, err = SelectIn(dir, Selection{ID: id, Pointer: "/nothing"}, budget(DefaultBudgetBytes))
	if err == nil || !strings.Contains(err.Error(), "the top has the keys schema") {
		t.Errorf("%v", err)
	}
}

func TestAKeptResultExpiresAfterSevenDays(t *testing.T) {
	dir := scratch(t)
	old := filepath.Join(dir, strings.Repeat("b", 64)+".json")
	if err := os.WriteFile(old, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-KeepFor - time.Minute)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	// An old stray temporary file goes too, a fresh one stays.
	stray := filepath.Join(dir, "x.tmp")
	fresh := filepath.Join(dir, "y.tmp")
	for _, p := range []string{stray, fresh} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(stray, day, day); err != nil {
		t.Fatal(err)
	}
	// Reading an expired result: it is gone, even before the next one is kept.
	_, err := SelectIn(dir, Selection{ID: strings.Repeat("b", 64)}, budget(DefaultBudgetBytes))
	if err == nil || !strings.HasPrefix(err.Error(), "no kept result") {
		t.Errorf("an expired result was read: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the expired result is still there: %v", err)
	}
	// Keeping one prunes what expired and keeps the one just kept.
	other := filepath.Join(dir, strings.Repeat("c", 64)+".json")
	if err := os.WriteFile(other, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(other, past, past); err != nil {
		t.Fatal(err)
	}
	id := kept(t, dir, ledger(1))
	for path, want := range map[string]bool{other: false, stray: false, fresh: true, filepath.Join(dir, id+".json"): true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: exists=%v, want %v", filepath.Base(path), err == nil, want)
		}
	}
	// Reading a result renews it.
	recent := time.Now().Add(-KeepFor + time.Hour)
	path := filepath.Join(dir, id+".json")
	if err := os.Chtimes(path, recent, recent); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectIn(dir, Selection{ID: id}, budget(DefaultBudgetBytes)); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); time.Since(info.ModTime()) > time.Minute {
		t.Errorf("not renewed: %s", info.ModTime())
	}
}

func TestALinkPlantedAtTheNameIsReplacedNotFollowed(t *testing.T) {
	dir := scratch(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := ledger(2).String()
	if err := os.Symlink(outside, filepath.Join(dir, sha256Hex([]byte(text))+".json")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	r, err := RetainIn(dir, text)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(outside); string(data) != "keep me" {
		t.Errorf("the link was followed: %s", data)
	}
	if info, err := os.Lstat(r.Path); err != nil || !info.Mode().IsRegular() {
		t.Errorf("%v %v", info, err)
	}
	if data, _ := os.ReadFile(r.Path); string(data) != text {
		t.Error("the kept result is not the text")
	}
}

func TestTheResultsFolderIsPrivateAndNeverALink(t *testing.T) {
	dir := scratch(t)
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 && runtime.GOOS != "windows" {
		t.Errorf("mode %v", info.Mode())
	}
	link := dir + ".link"
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := privateDir(link); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Errorf("%v", err)
	}
}

func TestResultsDirIsInTheUserCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "cache"))
	dir, err := ResultsDir()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dir, home) || !strings.HasSuffix(dir, filepath.Join("go-anything", "results")) {
		t.Errorf("%s", dir)
	}
}
