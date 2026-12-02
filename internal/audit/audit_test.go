package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

func TestUTCIsISO8601ToTheSecond(t *testing.T) {
	for _, c := range []struct {
		secs int64
		want string
	}{
		{0, "1970-01-01T00:00:00Z"},
		{951_782_400, "2000-02-29T00:00:00Z"},
		{1_700_000_000, "2023-11-14T22:13:20Z"},
		{4_107_542_399, "2100-02-28T23:59:59Z"},
	} {
		if got := UTC(time.Unix(c.secs, 0)); got != c.want {
			t.Errorf("UTC(%d) = %s, want %s", c.secs, got, c.want)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAppendOnlyAppendsAndNeverRewrites(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, File)
	first := Entry{Command: "gate", Change: "gate", Version: "1.0.0", Notes: []string{"one"}}
	second := Entry{Command: "gate", Change: "gate", Version: "1.0.1"}
	if err := Append(repo, first); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, file)
	if err := Append(repo, second); err != nil {
		t.Fatal(err)
	}
	after := readFile(t, file)
	if !strings.HasPrefix(after, before) {
		t.Fatalf("the first line changed:\n%s\n%s", before, after)
	}
	if n := strings.Count(after, "\n"); n != 2 {
		t.Fatalf("want two lines, got %d:\n%s", n, after)
	}
}

func TestATornLastLineIsClosedBeforeTheNextEntryAndReadSkipsIt(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, File)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"time":"x","command":"ga`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Append(repo, Entry{Command: "gate", Change: "gate", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Entries) != 1 || log.Unreadable != 1 {
		t.Fatalf("entries %d unreadable %d, want 1 and 1", len(log.Entries), log.Unreadable)
	}
	if !strings.Contains(Text(log), "1 line in") {
		t.Errorf("the text does not say a line was skipped:\n%s", Text(log))
	}
}

func TestReadOfARepositoryWithoutALogWritesNothing(t *testing.T) {
	repo := t.TempDir()
	log, err := Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Entries) != 0 {
		t.Fatalf("entries: %v", log.Entries)
	}
	if _, err := os.Stat(filepath.Join(repo, "go")); !os.IsNotExist(err) {
		t.Fatalf("reading created %s", filepath.Join(repo, "go"))
	}
	if text := Text(log); !strings.Contains(text, "No changes logged yet") {
		t.Errorf("text: %q", text)
	}
	if _, err := Read(filepath.Join(repo, "missing")); err == nil {
		t.Error("a missing folder is an error")
	}
}

// An entry holds no user name, email address or absolute path: it is committed with the port.
func TestAnEntryHoldsNoAbsolutePath(t *testing.T) {
	repo := t.TempDir()
	mod := filepath.Join(repo, "go", "unit-go")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Root: "../..", Unit: "unit.py", Language: core.LangPython, Kind: core.BridgeCShared, ModuleName: "unit-go"}
	if err := m.Write(mod); err != nil {
		t.Fatal(err)
	}
	root, base, ok := ModuleEntry(mod)
	if !ok {
		t.Fatal("ModuleEntry did not read the manifest")
	}
	base.Command, base.Change = "gate", "gate"
	if err := Record(root, "9.9.9", base); err != nil {
		t.Fatal(err)
	}
	text := readFile(t, filepath.Join(repo, File))
	if strings.Contains(text, repo) || strings.Contains(text, "/Users") || strings.Contains(text, "@") {
		t.Errorf("the entry holds a path or an address:\n%s", text)
	}
	for _, want := range []string{`"module":"unit-go"`, `"module_dir":"go/unit-go"`, `"unit":"unit.py"`, `"version":"9.9.9"`, `"time":"`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	// Reading through the module folder finds the original's repository.
	log, err := Read(mod)
	if err != nil || len(log.Entries) != 1 {
		t.Fatalf("Read(mod): %v %v", log, err)
	}
}

func TestSummaryAndText(t *testing.T) {
	passed := Entry{Change: "gate", Gate: &GateResult{Passed: true, ChecksPassed: 20, Checks: 20}, Cases: &Count{Matched: 8, Total: 8}}
	if got := Summary(passed); got != "gate passed, 20/20 checks, 8/8 cases" {
		t.Errorf("passed: %q", got)
	}
	failed := Entry{Change: "gate", Gate: &GateResult{ChecksPassed: 18, Checks: 20, Failed: []string{"literals", "build"}}}
	if got := Summary(failed); got != "gate FAILED (literals, build), 18/20 checks" {
		t.Errorf("failed: %q", got)
	}
	if got := Summary(Entry{Change: "on", Files: []string{"a.py"}, Forced: true}); got != "switched on, FORCED, never diffed" {
		t.Errorf("forced: %q", got)
	}
	if got := Summary(Entry{Change: "off"}); got != "switched off (it was not on)" {
		t.Errorf("off: %q", got)
	}
	log := &Log{File: "go/audit.jsonl", Entries: []Entry{{
		Time: "2026-01-02T03:04:05Z", Command: "gate", Change: "gate", ModuleDir: "go/u-go", Version: "1.2.3",
		Commit: "0123456789abcdef0123456789abcdef01234567", Gate: &GateResult{Passed: true, ChecksPassed: 1, Checks: 1},
		Notes: []string{"escape hatches in the code: 1 of `// INFALLIBLE:`"},
	}}}
	text := Text(log)
	for _, want := range []string{"2026-01-02T03:04:05Z  gate  go/u-go  gate passed", "note: escape hatches", "go-anything 1.2.3, commit 0123456789ab"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestLastSwitchSkipsGates(t *testing.T) {
	entries := []Entry{
		{Change: "on", ModuleDir: "go/a-go"},
		{Change: "gate", ModuleDir: "go/a-go"},
	}
	if e := LastSwitch(entries, "go/a-go", "a-go"); e == nil || e.Change != "on" {
		t.Errorf("last switch: %v", e)
	}
	if e := LastSwitch(entries, "go/b-go", "b-go"); e != nil {
		t.Errorf("another module: %v", e)
	}
}
