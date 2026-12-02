package audit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// commitIn makes a git repository with one commit, so entries can carry it; "" when git is not
// installed. The commit is made as `someone`, whose name and address must never reach the log.
func commitIn(t *testing.T, repo string) string {
	t.Helper()
	git := func(args ...string) (string, bool) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=someone", "-c", "user.email=someone@example.com"}, args...)...)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err == nil
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "start"}} {
		if _, ok := git(args...); !ok {
			return ""
		}
	}
	head, _ := git("rev-parse", "HEAD")
	return head
}

// What the reference's `enable_and_disable_append_one_entry_each_and_never_rewrite_the_log` pins
// about the entries `enable` and `disable` write, against the audit package (the commands are the
// Switching area's): the fields and their names, what is left out when empty, the time to the
// second in UTC, the version, the repository's commit, earlier lines kept as written, and no user
// name, email address or absolute path.
func TestSwitchEntriesHaveTheReferencesFieldsAndNoPersonalData(t *testing.T) {
	repo := t.TempDir()
	module := filepath.Join(repo, "go", "util-go")
	if err := os.MkdirAll(module, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Root: "../..", Unit: "packages/a/src/util.ts", Language: core.LangTS, Kind: core.BridgeCShared, ModuleName: "util-go"}
	if err := m.Write(module); err != nil {
		t.Fatal(err)
	}
	head := commitIn(t, repo)
	if _, err := os.Stat(filepath.Join(repo, File)); !os.IsNotExist(err) {
		t.Fatalf("the log exists before any entry: %v", err)
	}
	record := func(change func(*Entry)) {
		t.Helper()
		root, e, ok := ModuleEntry(module)
		if !ok {
			t.Fatal("not a port module")
		}
		change(&e)
		if err := Record(root, "9.9.9", e); err != nil {
			t.Fatal(err)
		}
	}
	record(func(e *Entry) {
		e.Command, e.Change, e.Forced = "enable", "on", true
		e.Functions = []string{"rangeOf", "words", "count"}
		e.Files = []string{"packages/a/src/util.ts"}
	})
	first, err := os.ReadFile(filepath.Join(repo, File))
	if err != nil {
		t.Fatal(err)
	}
	record(func(e *Entry) {
		e.Command, e.Change = "disable", "off"
		e.Functions = []string{"rangeOf", "words", "count"}
		e.Files = []string{"packages/a/src/util.ts"}
	})
	record(func(e *Entry) { e.Command, e.Change = "disable", "off" }) // nothing was on
	record(func(e *Entry) {
		e.Command, e.Change, e.Forced, e.Selection = "enable", "on", true, "only"
		e.Functions = []string{"count"}
		e.Files = []string{"packages/a/src/util.ts"}
	})
	raw, err := os.ReadFile(filepath.Join(repo, File))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), string(first)) {
		t.Error("an earlier line was rewritten")
	}
	var lines []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		lines = append(lines, m)
	}
	if len(lines) != 4 {
		t.Fatalf("%d lines, want 4:\n%s", len(lines), raw)
	}
	on := lines[0]
	for key, want := range map[string]any{
		"command": "enable", "change": "on", "forced": true, "unit": "packages/a/src/util.ts",
		"module": "util-go", "module_dir": "go/util-go", "version": "9.9.9",
		"functions": []any{"rangeOf", "words", "count"}, "files": []any{"packages/a/src/util.ts"},
	} {
		if !reflect.DeepEqual(on[key], want) {
			t.Errorf("first entry %s = %v, want %v", key, on[key], want)
		}
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`).MatchString(on["time"].(string)) {
		t.Errorf("time = %v", on["time"])
	}
	if head != "" && on["commit"] != head {
		t.Errorf("commit = %v, want %s", on["commit"], head)
	}
	if _, has := lines[1]["forced"]; has {
		t.Errorf("a disable is not forced: %v", lines[1])
	}
	if _, has := lines[2]["files"]; has {
		t.Errorf("a disable with nothing on changes no file: %v", lines[2])
	}
	if lines[3]["selection"] != "only" || lines[3]["forced"] != true || !reflect.DeepEqual(lines[3]["functions"], []any{"count"}) {
		t.Errorf("fourth entry = %v", lines[3])
	}
	if strings.Contains(string(raw), "someone") || strings.Contains(string(raw), repo) {
		t.Errorf("the log holds a user name, an address or an absolute path:\n%s", raw)
	}
}
