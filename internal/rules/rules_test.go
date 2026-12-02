package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// writeFile makes the rules file of repo with the given text, creating its folder.
func writeFile(t *testing.T, repo, text string) {
	t.Helper()
	file := filepath.Join(repo, filepath.FromSlash(core.RulesFile))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, repo string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(core.RulesFile)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRulesFileIsGoRulesMd(t *testing.T) {
	// The reference keeps its rules in rust/RULES.md; the port keeps them in go/RULES.md.
	if core.RulesFile != "go/RULES.md" {
		t.Errorf("core.RulesFile = %q", core.RulesFile)
	}
}

func TestParseBulletsAndAnythingElseIsKeptAsWritten(t *testing.T) {
	text := "# Port rules\n\nSome text.\n\n- keep trailing spaces\n  - nested still counts\n-\n"
	got := Parse(text)
	want := []string{"keep trailing spaces", "nested still counts"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse = %q, want %q", got, want)
	}
}

func TestParseReadsAWrappedRuleWhole(t *testing.T) {
	text := "# Port rules\n\n- Dates are printed in UTC, never in the\n  local time zone.\n" +
		"Not indented, so not part of it.\n* Keep the trailing newline.\n- keep  key order\n"
	got := Parse(text)
	want := []string{
		"Dates are printed in UTC, never in the local time zone.",
		"Keep the trailing newline.",
		"keep key order",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Parse = %q, want %q", got, want)
	}
}

func TestAddAppendsAndCollapsesWhitespace(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "# Port rules\n\nSome text.\n\n- keep trailing spaces\n-\n")
	out, err := Add(repo, []string{"one  more\nrule"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Added, []string{"one more rule"}) {
		t.Errorf("Added = %q", out.Added)
	}
	text := readFile(t, repo)
	if got := text[:len("# Port rules\n\nSome text.")]; got != "# Port rules\n\nSome text." {
		t.Errorf("text before the rules changed: %q", text)
	}
	if want := "-\n- one more rule\n"; text[len(text)-len(want):] != want {
		t.Errorf("file ends %q, want it to end %q", text, want)
	}
}

func TestAddSkipsARuleTheFileAlreadyHolds(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "# Port rules\n\n- keep key order\n")
	out, err := Add(repo, []string{"keep key order", "keep key order", "new rule"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Added, []string{"new rule"}) {
		t.Errorf("Added = %q", out.Added)
	}
	if !reflect.DeepEqual(out.Skipped, []string{"keep key order", "keep key order"}) {
		t.Errorf("Skipped = %q", out.Skipped)
	}
	if !reflect.DeepEqual(out.Rules, []string{"keep key order", "new rule"}) {
		t.Errorf("Rules = %q", out.Rules)
	}
}

func TestAddCreatesTheFileWithItsHeader(t *testing.T) {
	repo := t.TempDir()
	out, err := Add(repo, []string{"keep it"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(repo, "go", "RULES.md"); out.File != want {
		t.Errorf("File = %q, want %q", out.File, want)
	}
	text := readFile(t, repo)
	if text[:len("# Port rules\n")] != "# Port rules\n" || text[len(text)-len("- keep it\n"):] != "- keep it\n" {
		t.Errorf("new file = %q", text)
	}
}

func TestReadingWritesNothing(t *testing.T) {
	repo := t.TempDir()
	rules, err := Load(repo)
	if err != nil || len(rules) != 0 {
		t.Fatalf("Load = %q, %v", rules, err)
	}
	out, err := Add(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Rules) != 0 {
		t.Errorf("Rules = %q", out.Rules)
	}
	if _, err := os.Stat(filepath.Join(repo, "go")); !os.IsNotExist(err) {
		t.Errorf("reading created a folder: %v", err)
	}
}

func TestAddRefusesEmptyRulesAndMissingFolders(t *testing.T) {
	repo := t.TempDir()
	if _, err := Add(repo, []string{"  "}); err == nil {
		t.Error("an empty rule was accepted")
	}
	if _, err := Add(filepath.Join(repo, "missing"), []string{"x"}); err == nil {
		t.Error("a missing folder was accepted")
	}
}

func TestPortModuleStandsForItsRepository(t *testing.T) {
	repo := t.TempDir()
	module := filepath.Join(repo, "go", "textkit-go")
	if err := os.MkdirAll(module, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Root: "../..", Unit: "src/textkit/", Language: core.LangPython,
		Kind: core.BridgeCShared, ModuleName: "textkit-go"}
	if err := m.Write(module); err != nil {
		t.Fatal(err)
	}
	if got := RepoOf(module); filepath.Clean(got) != filepath.Clean(repo) {
		t.Errorf("RepoOf(module) = %q, want %q", got, repo)
	}
	if _, err := Add(module, []string{"keep it"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "RULES.md")); err != nil {
		t.Errorf("the rules file is not in the repository: %v", err)
	}
}

func TestRulesAddedAtOnceAreAllKept(t *testing.T) {
	for run := 0; run < 50; run++ {
		repo := t.TempDir()
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for _, rule := range []string{"rule one", "rule two"} {
			wg.Add(1)
			go func(rule string) {
				defer wg.Done()
				<-start
				_, err := Add(repo, []string{rule})
				errs <- err
			}(rule)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("run %d: %v", run, err)
			}
		}
		rules, err := Load(repo)
		if err != nil {
			t.Fatal(err)
		}
		if len(rules) != 2 {
			t.Fatalf("run %d: %s", run, fmt.Sprint(rules))
		}
	}
}
