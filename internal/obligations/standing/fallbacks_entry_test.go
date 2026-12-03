package standing

// The unit tests of rust-anything's src/obligations/standing/fallbacks/entry.rs.

import (
	"fmt"
	"strings"
	"testing"
)

func u16p(n uint16) *uint16 { return &n }

func readCLI(text string) journalRead { return readJournalText(text, "j", AppCLI) }

func TestFallbacksAGoodLineOfEachKindIsRead(t *testing.T) {
	r := readCLI("{\"v\":1,\"kind\":\"cli\",\"args\":[\"a\",\"\"],\"status\":0}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[],\"stdin_bytes\":3,\"stdin_fnv\":\"af63dc4c8601ec8c\",\"status\":2}\n" +
		"{\"v\":1,\"kind\":\"skipped\",\"bytes\":70000,\"fnv\":\"af63dc4c8601ec8c\"}\n")
	if len(r.faults) > 0 {
		t.Fatal(r.faults)
	}
	if len(r.entries) != 3 || r.skipped != 1 {
		t.Fatalf("%d entries, %d skipped", len(r.entries), r.skipped)
	}
	h := readJournalText("{\"v\":1,\"kind\":\"http\",\"method\":\"GET\",\"path\":\"/a?b=1\",\"status\":200}\n"+
		"{\"v\":1,\"kind\":\"http\",\"method\":\"POST\",\"path\":\"/\",\"body_bytes\":2,\"body_fnv\":\"af63dc4c8601ec8c\"}\n", "j", AppHTTP)
	if len(h.faults) > 0 {
		t.Fatal(h.faults)
	}
	if h.entries[1].entry.Status != nil {
		t.Fatal("no answer: no status")
	}
}

func TestFallbacksEveryFaultIsListedWithItsFileAndLine(t *testing.T) {
	r := readCLI("{\"v\":2,\"kind\":\"cli\",\"args\":[],\"status\":0}\n" +
		"not json\n" +
		"{\"v\":1,\"kind\":\"other\"}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[1],\"status\":0,\"extra\":1}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[],\"status\":300}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[],\"stdin_bytes\":1,\"status\":0}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[],\"stdin_bytes\":1,\"stdin_fnv\":\"AF63DC4C8601EC8C\",\"status\":0}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[],\"args\":[],\"status\":0}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[],\"lossy\":false,\"status\":0}\n" +
		"{\"v\":1,\"kind\":\"cli\",\"args\":[]}\n" +
		"{\"v\":1,\"kind\":\"http\",\"method\":\"GET\",\"path\":\"/\"}\n" +
		"{\"v\":1,\"kind\":\"skipped\"}\n")
	if len(r.entries) != 0 {
		t.Fatal("nothing is read from a bad file")
	}
	text := strings.Join(r.faults, "\n")
	for _, c := range []struct {
		line int
		what string
	}{
		{1, "this reader knows version 1"},
		{2, "not a JSON object"},
		{3, "expected cli, http or skipped"},
		{4, "`args` holds something that is not a string"},
		{4, "unknown key `extra`"},
		{5, "`status` must be an exit code"},
		{6, "written together or not at all"},
		{7, "16 lowercase hexadecimal digits"},
		{8, "written twice"},
		{9, "`lossy` is written only as `true`"},
		{10, "`status` is missing"},
		{11, "but this is a CLI application"},
		{12, "a `skipped` line needs `bytes` and `fnv`"},
	} {
		found := false
		for _, f := range r.faults {
			if strings.HasPrefix(f, fmt.Sprintf("j:%d: ", c.line)) && strings.Contains(f, c.what) {
				found = true
			}
		}
		if !found {
			t.Errorf("line %d does not say %q:\n%s", c.line, c.what, text)
		}
	}
}

func TestFallbacksALineOfTheOtherKindIsAFaultAndSoIsAnyLineInALibrary(t *testing.T) {
	line := "{\"v\":1,\"kind\":\"http\",\"method\":\"GET\",\"path\":\"/\"}\n"
	if f := strings.Join(readJournalText(line, "j", AppCLI).faults, ""); !strings.Contains(f, "this is a CLI application") {
		t.Error(f)
	}
	if f := strings.Join(readJournalText(line, "j", AppLibrary).faults, ""); !strings.Contains(f, "a library has no front door") {
		t.Error(f)
	}
	cli := "{\"v\":1,\"kind\":\"cli\",\"args\":[],\"status\":0}\n"
	if f := strings.Join(readJournalText(cli, "j", AppHTTP).faults, ""); !strings.Contains(f, "this is an HTTP application") {
		t.Error(f)
	}
}

func TestFallbacksAnHTTPPathMustStartWithASlashAndABodyHasALength(t *testing.T) {
	r := readJournalText("{\"v\":1,\"kind\":\"http\",\"method\":\"GET\",\"path\":\"a\"}\n"+
		"{\"v\":1,\"kind\":\"http\",\"method\":\"G T\",\"path\":\"/\"}\n"+
		"{\"v\":1,\"kind\":\"http\",\"method\":\"GET\",\"path\":\"/\",\"body_bytes\":0,\"body_fnv\":\"cbf29ce484222325\"}\n", "j", AppHTTP)
	text := strings.Join(r.faults, "\n")
	for _, want := range []string{
		"j:1: `path` must be a string that starts with /",
		"j:2: `method` must be a word",
		"j:3: `body_bytes` is 0",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q not in\n%s", want, text)
		}
	}
}

func TestFallbacksAnIdentityDoesNotDependOnTheStatusAndAServedAnswerWinsTheMerge(t *testing.T) {
	entry := func(status uint16) Entry {
		return Entry{Identity: Identity{Kind: IdentityCLI, Args: []string{"a"}}, Status: u16p(status)}
	}
	a, b := entry(0), entry(1)
	if a.ID() != b.ID() {
		t.Fatal("the status changed the id")
	}
	merged := mergeEntries([]Entry{entry(2), entry(0), entry(1)})
	if len(merged) != 1 || *merged[0].Status != 0 {
		t.Fatalf("served once is served: %+v", merged)
	}
	merged = mergeEntries([]Entry{entry(3), entry(1)})
	if *merged[0].Status != 1 || merged[0].Served() {
		t.Fatalf("refused every time: the least: %+v", merged)
	}
}

func TestFallbacksTheStoredLineReadsBackAsTheSameEntry(t *testing.T) {
	entries := []Entry{
		{Identity: Identity{Kind: IdentityCLI, Args: []string{"a \"q\"", "\\", "é\n"}, Lossy: true, Stdin: &Measure{Bytes: 4, FNV: "af63dc4c8601ec8c"}}, Status: u16p(0)},
		{Identity: Identity{Kind: IdentityHTTP, Method: "PUT", Path: "/x?y=%20", Body: &Measure{Bytes: 9, FNV: "cbf29ce484222325"}}},
	}
	for _, entry := range entries {
		app := AppHTTP
		if entry.KindName() == "cli" {
			app = AppCLI
		}
		line := entry.StoredLine()
		r := readJournalText(line, "j", app)
		if len(r.faults) > 0 {
			t.Fatalf("%s: %v", line, r.faults)
		}
		got := r.entries[0].entry
		if compareIdentity(&got.Identity, &entry.Identity) != 0 || fbLessStatus(got.Status, entry.Status) || fbLessStatus(entry.Status, got.Status) {
			t.Fatalf("%s: read back as %+v", line, got)
		}
	}
}

func TestFallbacksTheIDIsTheFNVOfACanonicalForm(t *testing.T) {
	entry := Entry{Identity: Identity{Kind: IdentityCLI, Args: []string{"a"}}, Status: u16p(0)}
	if want := "fallback:cli#" + journalFNV([]byte(`[["a"],false,null,null]`)); entry.ID() != want {
		t.Fatalf("%s, want %s", entry.ID(), want)
	}
	if len(entry.Digest()) != 16 {
		t.Fatal(entry.Digest())
	}
}
