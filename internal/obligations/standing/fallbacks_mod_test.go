package standing

// The unit tests of rust-anything's src/obligations/standing/fallbacks/mod.rs.

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

func outsideJudged(e Entry) *JudgedFallback {
	return &JudgedFallback{Judged: Judged{ID: e.ID(), Class: Class{Kind: Outside, Why: "test"}}, Entry: e}
}

func cliJudged(args []string, lossy bool, stdin *Measure, status uint16) *JudgedFallback {
	return outsideJudged(Entry{Identity: Identity{Kind: IdentityCLI, Args: args, Lossy: lossy, Stdin: stdin}, Status: u16p(status)})
}

func httpJudged(method, path string, body *Measure) *JudgedFallback {
	return outsideJudged(Entry{Identity: Identity{Kind: IdentityHTTP, Method: method, Path: path, Body: body}, Status: u16p(200)})
}

// readInputLines reads an `--inputs` file the way `app record --inputs` does: one app.Input
// per line, unknown keys refused.
func readInputLines(t *testing.T, path string) []app.Input {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []app.Input
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var in app.Input
		dec := json.NewDecoder(strings.NewReader(sc.Text()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			t.Fatalf("%s: %v", sc.Text(), err)
		}
		out = append(out, in)
	}
	return out
}

func TestFallbacksTheCLILinesAreReadBackByAppRecordWithTheirNamesAndArguments(t *testing.T) {
	a := cliJudged([]string{"build", "--out", "d"}, false, nil, 0)
	b := cliJudged([]string{"say \"hi\"", "é\\"}, false, nil, 0)
	text, out := inputsFor([]*JudgedFallback{a, b})
	if out.Written != 2 || len(out.ByHand) != 0 || len(out.NotWritten) != 0 {
		t.Fatalf("%+v", out)
	}
	path := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	back := readInputLines(t, path)
	if len(back) != 2 {
		t.Fatal(text)
	}
	if back[0].Name == nil || *back[0].Name != a.CaseName() || !reflect.DeepEqual(back[0].Args, []string{"build", "--out", "d"}) {
		t.Fatalf("%+v", back[0])
	}
	if back[1].Name == nil || *back[1].Name != b.CaseName() || !reflect.DeepEqual(back[1].Args, []string{"say \"hi\"", "é\\"}) {
		t.Fatalf("%+v", back[1])
	}
	for _, in := range back {
		if in.Stdin != nil {
			t.Fatal("a stdin was invented")
		}
	}
	if !strings.HasPrefix(a.CaseName(), "fallback-") || len(a.CaseName()) != len("fallback-")+16 {
		t.Fatal(a.CaseName())
	}
}

func TestFallbacksAStdinThatTheJournalOnlyMeasuredIsListedToBeAddedByHand(t *testing.T) {
	with := cliJudged([]string{"fmt"}, false, &Measure{Bytes: 12, FNV: "af63dc4c8601ec8c"}, 0)
	empty := cliJudged([]string{"fmt", "-"}, false, &Measure{Bytes: 0, FNV: "cbf29ce484222325"}, 0)
	text, out := inputsFor([]*JudgedFallback{with, empty})
	if out.Written != 2 {
		t.Fatal(text)
	}
	// An empty stdin has nothing to add; a 12-byte stdin does.
	if len(out.ByHand) != 1 || out.ByHand[0].ID != with.ID || out.ByHand[0].Todo != "add its stdin (12 bytes) by hand" {
		t.Fatalf("%+v", out.ByHand)
	}
}

func TestFallbacksALossyEntryIsNotWrittenAndSaysWhy(t *testing.T) {
	lossy := cliJudged([]string{"b�c"}, true, nil, 0)
	fine := cliJudged([]string{"ok"}, false, nil, 0)
	text, out := inputsFor([]*JudgedFallback{lossy, fine})
	if out.Written != 1 || strings.ContainsRune(text, '�') {
		t.Fatal(text)
	}
	if len(out.NotWritten) != 1 || out.NotWritten[0].ID != lossy.ID || !strings.Contains(out.NotWritten[0].Why, "not UTF-8") {
		t.Fatalf("%+v", out.NotWritten)
	}
}

func TestFallbacksTheHTTPLinesAreReadBackWithAMethodAndAPathAndABodyIsByHand(t *testing.T) {
	get := httpJudged("GET", "/users?id=1", nil)
	post := httpJudged("POST", "/users", &Measure{Bytes: 17, FNV: "0123456789abcdef"})
	text, out := inputsFor([]*JudgedFallback{get, post})
	if out.Written != 2 {
		t.Fatal(text)
	}
	if len(out.ByHand) != 1 || out.ByHand[0].ID != post.ID || out.ByHand[0].Todo != "add its body (17 bytes) by hand" {
		t.Fatalf("%+v", out.ByHand)
	}
	// go-anything has no `app record --inputs` reader for requests yet: each line is read as the
	// reference's reader reads it, a name, a method and a path, and nothing else.
	var back []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		back = append(back, m)
	}
	if len(back) != 2 {
		t.Fatal(text)
	}
	if back[0]["name"] != get.CaseName() || back[0]["method"] != "GET" || back[0]["path"] != "/users?id=1" {
		t.Fatalf("%v", back[0])
	}
	if back[1]["method"] != "POST" || back[1]["path"] != "/users" {
		t.Fatalf("%v", back[1])
	}
	for _, m := range back {
		if len(m) != 3 {
			t.Fatalf("no body, no header: %v", m)
		}
	}
}

func TestFallbacksNothingIsWrittenWhenThereIsNothingToWrite(t *testing.T) {
	text, out := inputsFor(nil)
	if text != "" || out.Written != 0 {
		t.Fatal(text)
	}
}

// fallbacksStateJSON is the front door state the fallbacks read: the kind is enough.
func fallbacksStateJSON(kind string) string {
	return `{"schema":"t","name":"t","commands":[],"kind":"` + kind + `"}`
}

func writeRel(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appRoot(t *testing.T, kind string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeRel(t, root, AppDir+"/"+StateFile, fallbacksStateJSON(kind))
	return root
}

func TestFallbacksNoStoredFileIsNoEntryAndAStoredFileIsReadAsTheKindOfTheApp(t *testing.T) {
	root := appRoot(t, "cli")
	got, err := storedFallbacks(root)
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	writeRel(t, root, FallbacksFile, "{\"v\":1,\"kind\":\"cli\",\"args\":[\"x\"],\"status\":3}\n")
	got, err = storedFallbacks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || *got[0].Status != 3 {
		t.Fatalf("%+v", got)
	}
}

func TestFallbacksAStoredFileThatCannotBeReadIsAnErrorThatListsItsFaults(t *testing.T) {
	root := appRoot(t, "cli")
	writeRel(t, root, FallbacksFile, "{\"v\":1,\"kind\":\"cli\",\"args\":[\"x\"],\"status\":3}\n"+
		"{\"v\":2,\"kind\":\"cli\",\"args\":[],\"status\":0}\n"+
		"not json\n"+
		"{\"v\":1,\"kind\":\"http\",\"method\":\"GET\",\"path\":\"/a\",\"status\":200}\n"+
		"{\"v\":1,\"kind\":\"nope\",\"bytes\":1}\n")
	_, err := storedFallbacks(root)
	if err == nil {
		t.Fatal("no error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "invalid go/obligations-fallbacks.jsonl") {
		t.Fatal(msg)
	}
	for _, line := range []string{"2", "3", "4", "5"} {
		if !strings.Contains(msg, FallbacksFile+":"+line) {
			t.Errorf("line %s: %s", line, msg)
		}
	}
	if strings.Contains(msg, FallbacksFile+":1:") {
		t.Error(msg)
	}
}

func TestFallbacksAStoredFileHoldsSkippedAndTruncatedLinesForACLIAndForAnHTTPApp(t *testing.T) {
	text := "{\"v\":1,\"kind\":\"skipped\",\"bytes\":70000,\"fnv\":\"af63dc4c8601ec8c\"}\n" +
		"{\"v\":1,\"kind\":\"truncated\",\"bytes\":1048600,\"fnv\":\"af63dc4c8601ec8c\"}\n"
	for _, kind := range []string{"cli", "http"} {
		root := appRoot(t, kind)
		writeRel(t, root, FallbacksFile, text)
		got, err := storedFallbacks(root)
		if err != nil {
			t.Fatal(kind, err)
		}
		if len(got) != 2 || !got[0].IsUnreadable() || !got[1].IsUnreadable() {
			t.Fatalf("%s: %+v", kind, got)
		}
	}
}

func TestFallbacksAJournalDoesNotAcceptATruncatedLineWhichOnlyTheStoredFileHolds(t *testing.T) {
	line := "{\"v\":1,\"kind\":\"truncated\",\"bytes\":9,\"fnv\":\"af63dc4c8601ec8c\"}\n"
	if len(readJournalText(line, "j", AppCLI).faults) == 0 {
		t.Error("a journal took a truncated line")
	}
	if f := readStoredText(line, "s", AppCLI).faults; len(f) > 0 {
		t.Error(f)
	}
}

func TestFallbacksTwoIdentitiesThatShareAnIDAreAFaultAndTheSameOneTwiceIsNot(t *testing.T) {
	a := &Identity{Kind: IdentitySkipped, Bytes: 1, FNV: "af63dc4c8601ec8c"}
	b := &Identity{Kind: IdentitySkipped, Bytes: 2, FNV: "af63dc4c8601ec8c"}
	if same := fbIDCollisions([]string{"x", "x"}, []*Identity{a, a}); len(same) != 0 {
		t.Fatal(same)
	}
	other := fbIDCollisions([]string{"x", "x"}, []*Identity{a, b})
	if len(other) != 1 || !strings.Contains(other[0], "two different entries have the id x") {
		t.Fatal(other)
	}
	if apart := fbIDCollisions([]string{"x", "y"}, []*Identity{a, b}); len(apart) != 0 {
		t.Fatal(apart)
	}
}

func TestFallbacksTwoEntriesThatShareAnIDAreRefusedWhenTheStoredFileIsReadAndWhenItIsComposed(t *testing.T) {
	// A fingerprint collision cannot be built: the id comes from a function that puts everything
	// under the same one.
	same := func(*Entry) string { return "fallback:cli#0000000000000000" }
	text := "{\"v\":1,\"kind\":\"cli\",\"args\":[\"a\"],\"status\":0}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[\"b\"],\"status\":0}\n"
	_, err := storedFromText(text, AppCLI, same)
	if err == nil || !strings.Contains(err.Error(), "invalid go/obligations-fallbacks.jsonl") ||
		!strings.Contains(err.Error(), "two different entries have the id fallback:cli#0000000000000000") {
		t.Fatal(err)
	}
	entries, err := storedFromText(text, AppCLI, (*Entry).ID)
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	_, err = composeStored(entries, AppCLI, same)
	if err == nil || !strings.Contains(err.Error(), "ids that two entries share") || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatal(err)
	}
	composed, err := composeStored(entries, AppCLI, (*Entry).ID)
	if err != nil || !strings.Contains(composed, `"a"`) {
		t.Fatal(composed, err)
	}
}

func TestFallbacksTheInputsFileIsCreatedNeverReplacedAndItsFolderIsNeverMade(t *testing.T) {
	dir := t.TempDir()
	fresh := filepath.Join(dir, "inputs.jsonl")
	if err := createNewFile(fresh, "a\n"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(fresh); string(got) != "a\n" {
		t.Fatal(string(got))
	}
	err := createNewFile(fresh, "b\n")
	if err == nil || !strings.Contains(err.Error(), "already exists: remove it or name another file") {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(fresh); string(got) != "a\n" {
		t.Fatal(string(got))
	}
	lost := filepath.Join(dir, "absent", "inputs.jsonl")
	err = createNewFile(lost, "c\n")
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "absent")); err == nil {
		t.Fatal("a folder was made")
	}
	err = createNewFile(dir, "d\n")
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
}

func TestFallbacksASkippedOrTruncatedEntryIsNotWrittenToTheInputsAndSaysWhy(t *testing.T) {
	j := outsideJudged(Entry{Identity: Identity{Kind: IdentitySkipped, Bytes: 70000, FNV: "af63dc4c8601ec8c"}})
	text, out := inputsFor([]*JudgedFallback{j})
	if text != "" || out.Written != 0 || len(out.NotWritten) != 1 || !strings.Contains(out.NotWritten[0].Why, "size") {
		t.Fatalf("%q %+v", text, out)
	}
}

func TestFallbacksAStoredFileNextToNoFrontDoorStateIsAnErrorNotAnEmptyList(t *testing.T) {
	root := t.TempDir()
	writeRel(t, root, FallbacksFile, "{\"v\":1,\"kind\":\"cli\",\"args\":[\"x\"],\"status\":3}\n")
	_, err := storedFallbacks(root)
	if err == nil || !(strings.Contains(err.Error(), "front-door") || strings.Contains(err.Error(), "does not exist")) {
		t.Fatal(err)
	}
}

func TestFallbacksAJournalThatIsNotARegularFileOrIsTooBigIsRefused(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := readJournalFile(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatal(err)
	}
	if _, _, err := readJournalFile(filepath.Join(dir, "absent.jsonl")); err == nil || !strings.Contains(err.Error(), "absent.jsonl") {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin.jsonl")
	if err := os.WriteFile(bin, []byte{0xff, 0xfe}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readJournalFile(bin); err == nil || !strings.Contains(err.Error(), "not UTF-8") {
		t.Fatal(err)
	}
	ok := filepath.Join(dir, "ok.jsonl")
	if err := os.WriteFile(ok, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, reached, err := readJournalFile(ok)
	if err != nil || text != "x\n" || reached {
		t.Fatal(text, reached, err)
	}
}
