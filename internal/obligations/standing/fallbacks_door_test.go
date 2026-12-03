package standing

// The tests of rust-anything's src/obligations/standing/fallbacks/snippet_tests.rs: the lines the
// front door's journal writer writes, read back by the strict reader. The writer is the Go one
// in fallbacks_door.go.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// roundTrip are the arguments of a line written then read back.
func roundTrip(t *testing.T, args []string) []string {
	t.Helper()
	line := journalCLILine(args, nil, false, 0)
	r := readJournalText(line, "j", AppCLI)
	if len(r.faults) > 0 || len(r.entries) != 1 {
		t.Fatalf("%s: %v", line, r.faults)
	}
	id := r.entries[0].entry.Identity
	if id.Kind != IdentityCLI || id.Lossy || id.Stdin != nil {
		t.Fatalf("%s: %+v", line, id)
	}
	return id.Args
}

func TestFallbacksTheArgumentsComeBackAsTheyWentIn(t *testing.T) {
	for _, args := range [][]string{
		{},
		{""},
		{"", ""},
		{"build", "--out", "d"},
		{"say \"hi\""},
		{"back\\slash", "\\\"", "\\\\n"},
		{"line\nbreak", "tab\there", "cr\rlf"},
		{"nul\x00byte", "\x01\x1f", "del\x7f"},
		{"é à ñ", "日本語", "emoji \U0001f600", "  "},
		{"{\"v\":1}", "[1,2]", "a,b"},
	} {
		if got := roundTrip(t, args); !reflect.DeepEqual(got, args) {
			t.Errorf("%q came back as %q", args, got)
		}
	}
}

func TestFallbacksTheLineHasTheShapeTheSpecGives(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{journalCLILine([]string{"build", "--out"}, nil, false, 3), `{"v":1,"kind":"cli","args":["build","--out"],"status":3}`},
		{journalCLILine(nil, nil, false, 0), `{"v":1,"kind":"cli","args":[],"status":0}`},
		{journalHTTPLine("GET", "/a?b=1", nil, u16p(200)), `{"v":1,"kind":"http","method":"GET","path":"/a?b=1","status":200}`},
		{journalHTTPLine("GET", "/a", nil, nil), `{"v":1,"kind":"http","method":"GET","path":"/a"}`},
	} {
		if c.got != c.want {
			t.Errorf("%s\nwant %s", c.got, c.want)
		}
	}
}

func TestFallbacksAStdinIsALengthAndADigestNeverItsContent(t *testing.T) {
	secret := []byte("password=hunter2\n")
	line := journalCLILine([]string{"fmt"}, secret, true, 0)
	if strings.Contains(line, "hunter2") {
		t.Fatal(line)
	}
	r := readJournalText(line, "j", AppCLI)
	if len(r.faults) > 0 {
		t.Fatal(r.faults)
	}
	d := r.entries[0].entry.Identity.Stdin
	if d == nil || d.Bytes != uint64(len(secret)) || d.FNV != evidence.FNV16(string(secret)) {
		t.Fatalf("%+v", d)
	}
	// An empty stdin is a stdin: length 0 and the fingerprint of nothing.
	if empty := journalCLILine([]string{"fmt"}, nil, true, 0); !strings.Contains(empty, `"stdin_bytes":0`) {
		t.Fatal(empty)
	}
}

func TestFallbacksABodyIsALengthAndADigestAndNoHeaderIsWritten(t *testing.T) {
	body := []byte(`{"token":"s3cret"}`)
	line := journalHTTPLine("POST", "/users", body, u16p(201))
	if strings.Contains(line, "s3cret") || strings.Contains(line, "token") {
		t.Fatal(line)
	}
	r := readJournalText(line, "j", AppHTTP)
	if len(r.faults) > 0 {
		t.Fatal(r.faults)
	}
	e := r.entries[0].entry
	if e.Identity.Method != "POST" || e.Identity.Path != "/users" {
		t.Fatalf("%+v", e)
	}
	if e.Identity.Body == nil || e.Identity.Body.FNV != evidence.FNV16(string(body)) {
		t.Fatalf("%+v", e.Identity.Body)
	}
	if e.Status == nil || *e.Status != 201 {
		t.Fatal(e.Status)
	}
}

func TestFallbacksTheDigestIsTheOneStandingUses(t *testing.T) {
	for _, b := range [][]byte{
		{}, []byte("a"), []byte("foobar"), {0, 0, 0}, []byte("é\n"), {0xff, 0xfe, 0x80}, []byte(strings.Repeat("\x07", 5000)),
	} {
		if journalFNV(b) != evidence.FNV16(string(b)) {
			t.Errorf("%q", b)
		}
	}
}

func TestFallbacksALineLongerThanTheBoundBecomesASkippedLineTheReaderCounts(t *testing.T) {
	big := strings.Repeat("x", 70*1024)
	line := journalCLILine([]string{big}, nil, false, 0)
	if len(line) >= 100 || !strings.HasPrefix(line, `{"v":1,"kind":"skipped","bytes":`) {
		t.Fatal(line)
	}
	r := readJournalText(line, "j", AppCLI)
	if len(r.faults) > 0 || len(r.entries) != 1 || r.skipped != 1 || !r.entries[0].entry.IsUnreadable() {
		t.Fatalf("%+v", r)
	}
	// A line of the allowed size goes through.
	fits := strings.Repeat("x", 60*1024)
	line = journalCLILine([]string{fits}, nil, false, 0)
	if len(line) <= 60*1024 || len(readJournalText(line, "j", AppCLI).entries) != 1 {
		t.Fatal(len(line))
	}
	// A path that does not start with `/` (the `*` form) is not an entry.
	if line := journalHTTPLine("OPTIONS", "*", nil, u16p(200)); !strings.Contains(line, `"skipped"`) {
		t.Fatal(line)
	}
}

func TestFallbacksAnArgumentThatIsNotUTF8IsMarkedLossy(t *testing.T) {
	line := journalCLILine([]string{"a", "b\xffc"}, nil, false, 0)
	r := readJournalText(line, "j", AppCLI)
	if len(r.faults) > 0 {
		t.Fatalf("%s: %v", line, r.faults)
	}
	id := r.entries[0].entry.Identity
	if !id.Lossy || id.Args[0] != "a" || !strings.HasPrefix(id.Args[1], "b") || !strings.HasSuffix(id.Args[1], "c") {
		t.Fatalf("%s: %+v", line, id)
	}
}

func TestFallbacksTheVariableTheWriterReadsIsTheOneTheCommandsSet(t *testing.T) {
	// rust-anything compares the writer's ENV with `app::JOURNAL_ENV`; the Go writer has no
	// variable of its own yet, so the name the front door will read is app.JournalEnv.
	if app.JournalEnv != "GO_ANYTHING_FALLBACK_JOURNAL" {
		t.Fatal(app.JournalEnv)
	}
}

// accepted is the number of entries the reader reads from line without a fault, or the faults.
func accepted(line string, kind AppKind) (int, string) {
	r := readJournalText(line, "j", kind)
	if len(r.faults) > 0 {
		return -1, strings.Join(r.faults, "; ")
	}
	return len(r.entries), ""
}

func TestFallbacksEveryLineTheWriterCanProduceAtItsBoundsIsReadByTheReader(t *testing.T) {
	// Exit codes: both bounds of a byte.
	for _, status := range []uint8{0, 1, 127, 255} {
		line := journalCLILine([]string{"a"}, nil, false, status)
		if n, why := accepted(line, AppCLI); n != 1 {
			t.Errorf("%s: %s", line, why)
		}
	}
	// HTTP statuses: those between the bounds are written and read, the others as no answer.
	for _, status := range []uint16{0, 99, 100, 101, 200, 599, 600, 998, 999, 1000, 65535} {
		line := journalHTTPLine("GET", "/a", nil, u16p(status))
		if n, why := accepted(line, AppHTTP); n != 1 {
			t.Errorf("%d: %s: %s", status, line, why)
			continue
		}
		got := readJournalText(line, "j", AppHTTP).entries[0].entry.Status
		inside := status >= httpStatusMin && status <= httpStatusMax
		if inside != (got != nil) || (got != nil && *got != status) {
			t.Errorf("%d: %s", status, line)
		}
	}
	// A path without `/`, a body, an empty stdin.
	for _, path := range []string{"*", "", "a", "http://x/"} {
		line := journalHTTPLine("OPTIONS", path, nil, u16p(200))
		if n, why := accepted(line, AppHTTP); n != 1 {
			t.Errorf("%q: %s: %s", path, line, why)
		}
	}
	if n, why := accepted(journalHTTPLine("POST", "/b", []byte("body"), nil), AppHTTP); n != 1 {
		t.Error(why)
	}
	if n, why := accepted(journalCLILine(nil, nil, true, 0), AppCLI); n != 1 {
		t.Error(why)
	}
}

func TestFallbacksALineOfExactlyTheBoundIsWrittenAndReadAndOneByteMoreIsSkipped(t *testing.T) {
	base := len(journalCLILine([]string{""}, nil, false, 0))
	line := journalCLILine([]string{strings.Repeat("x", journalMaxLine-base)}, nil, false, 0)
	if len(line) != journalMaxLine {
		t.Fatal(len(line))
	}
	if n, why := accepted(line, AppCLI); n != 1 {
		t.Fatal(why)
	}
	line = journalCLILine([]string{strings.Repeat("x", journalMaxLine-base+1)}, nil, false, 0)
	if !strings.Contains(line, `"kind":"skipped"`) {
		t.Fatal(line)
	}
	if n, why := accepted(line, AppCLI); n != 1 {
		t.Fatal(why)
	}
	// The same for a request.
	base = len(journalHTTPLine("GET", "/", nil, u16p(200)))
	path := "/" + strings.Repeat("y", journalMaxLine-base)
	if n := len(journalHTTPLine("GET", path, nil, u16p(200))); n != journalMaxLine {
		t.Fatal(n)
	}
	if line := journalHTTPLine("GET", path+"y", nil, u16p(200)); !strings.Contains(line, `"kind":"skipped"`) {
		t.Fatal(line)
	}
}

func TestFallbacksTheReaderRefusesALineLongerThanTheBoundTheWriterKeepsTo(t *testing.T) {
	// A well-formed line but one byte too long: no front door writes one.
	base := len(journalCLILine([]string{""}, nil, false, 0))
	over := strings.Repeat("x", journalMaxLine-base+1)
	line := fmt.Sprintf(`{"v":1,"kind":"cli","args":["%s"],"status":0}`, over)
	if len(line) != journalMaxLine+1 {
		t.Fatal(len(line))
	}
	if _, why := accepted(line, AppCLI); !strings.Contains(why, "longer than a front door writes") {
		t.Fatal(why)
	}
	fits := strings.Repeat("x", journalMaxLine-base)
	line = fmt.Sprintf(`{"v":1,"kind":"cli","args":["%s"],"status":0}`, fits)
	if n, why := accepted(line, AppCLI); len(line) != journalMaxLine || n != 1 {
		t.Fatal(len(line), why)
	}
}

func TestFallbacksTheReaderRefusesTheStatusesTheWriterNeverWrites(t *testing.T) {
	for _, status := range []int{256, 1000, 65535} {
		line := fmt.Sprintf(`{"v":1,"kind":"cli","args":[],"status":%d}`, status)
		if n, _ := accepted(line, AppCLI); n != -1 {
			t.Error(line)
		}
	}
	for _, status := range []int{0, 99, 1000} {
		line := fmt.Sprintf(`{"v":1,"kind":"http","method":"GET","path":"/","status":%d}`, status)
		if n, _ := accepted(line, AppHTTP); n != -1 {
			t.Error(line)
		}
	}
}

// What journalAppendTo does with a path: it opens only a regular file, and creates with mode
// 0600.

func TestFallbacksANewJournalIsCreatedWithMode0600AndLinesAreAppended(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes are unix")
	}
	path := filepath.Join(t.TempDir(), "j.jsonl")
	journalAppendTo(path, "one")
	journalAppendTo(path, "two")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "one\ntwo\n" {
		t.Fatal(string(got), err)
	}
	st, _ := os.Stat(path)
	if mode := st.Mode().Perm(); mode != 0o600 {
		t.Fatalf("%o", mode)
	}
}

func TestFallbacksAJournalThatIsFullTakesNoMoreLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j.jsonl")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", int(journalMaxFile))), 0o600); err != nil {
		t.Fatal(err)
	}
	journalAppendTo(path, "late")
	if st, _ := os.Stat(path); st.Size() != journalMaxFile {
		t.Fatal("a full journal is left as it is")
	}
}

func TestFallbacksANamedPipeIsNeverOpened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe")
	if err := exec.Command("mkfifo", path).Run(); err != nil {
		t.Skip("no mkfifo")
	}
	// Without a reader, opening the pipe for writing would block: the call must return.
	done := make(chan struct{})
	go func() {
		journalAppendTo(path, "line")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("journalAppendTo blocked on a named pipe")
	}
	if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("the pipe was replaced")
	}
}

func TestFallbacksAFolderAndALinkToAFolderAreLeftAlone(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	journalAppendTo(sub, "line")
	if names, _ := os.ReadDir(sub); len(names) != 0 {
		t.Fatal(names)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Skip("no symlinks")
	}
	journalAppendTo(link, "line")
	if names, _ := os.ReadDir(sub); len(names) != 0 {
		t.Fatal(names)
	}
}

func TestFallbacksASkippedLineCarriesTheDigestOfWhatWasNotWrittenAndTheReaderTellsThemApart(t *testing.T) {
	// A request without a leading `/`: what is not written is the path, whose fingerprint is
	// recomputed here without going through the writer.
	line := journalHTTPLine("OPTIONS", "*", nil, u16p(200))
	if want := fmt.Sprintf(`{"v":1,"kind":"skipped","bytes":1,"fnv":"%s"}`, evidence.FNV16("*")); line != want {
		t.Fatalf("%s\nwant %s", line, want)
	}
	// Two paths of the same size: two entries; the same one twice: a single one.
	a := journalHTTPLine("GET", "a", nil, nil)
	b := journalHTTPLine("GET", "b", nil, nil)
	if a == b {
		t.Fatal(a)
	}
	r := readJournalText(a+"\n"+b+"\n"+a+"\n", "j", AppHTTP)
	if len(r.faults) > 0 || len(r.entries) != 3 {
		t.Fatal(r.faults)
	}
	var ids []string
	for _, e := range r.entries {
		ids = append(ids, e.entry.ID())
	}
	sort.Strings(ids)
	uniq := map[string]bool{}
	for _, id := range ids {
		uniq[id] = true
	}
	if len(uniq) != 2 {
		t.Fatal(ids)
	}
	// Two lines too long, of the same size and different contents.
	base := len(journalCLILine([]string{""}, nil, false, 0))
	n := journalMaxLine - base + 1
	x := journalCLILine([]string{strings.Repeat("x", n)}, nil, false, 0)
	y := journalCLILine([]string{strings.Repeat("y", n)}, nil, false, 0)
	if x == y {
		t.Fatal("the digest tells the two apart")
	}
	r = readJournalText(x+"\n"+y+"\n", "j", AppCLI)
	if r.entries[0].entry.ID() == r.entries[1].entry.ID() {
		t.Fatal("one id for two lines")
	}
}
