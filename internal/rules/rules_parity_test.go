package rules

// The tests of rust-anything's src/rules.rs (`#[cfg(test)]`, from line 170) and tests/rules.rs
// that rules_test.go does not carry.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The reference's `a_rule_written_by_hand_is_read_whole`, whole: the hand-written rule is read
// as one, and adding the same rule spelled with different spacing is skipped, not appended.
func TestAHandWrittenRuleIsReadWholeAndAddSkipsIt(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "# Port rules\n\n- Dates are printed in UTC, never in the\n  local time zone.\n"+
		"Not indented, so not part of it.\n* Keep the trailing newline.\n- keep  key order\n")
	got, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Dates are printed in UTC, never in the local time zone.",
		"Keep the trailing newline.",
		"keep key order",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %q, want %q", got, want)
	}
	out, err := Add(repo, []string{"keep key order"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Skipped, []string{"keep key order"}) || len(out.Added) != 0 {
		t.Errorf("skipped %q, added %q", out.Skipped, out.Added)
	}
}

// The reference's `rules_are_bullets_and_anything_else_is_kept_as_written`, through Load on the
// file as the reference does: the text before the bullets and the empty `-` line survive an add.
func TestLoadReadsBulletsAndAnAddKeepsTheRestOfTheFile(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "# Port rules\n\nSome text.\n\n- keep trailing spaces\n  - nested still counts\n-\n")
	got, err := Load(repo)
	if err != nil || !reflect.DeepEqual(got, []string{"keep trailing spaces", "nested still counts"}) {
		t.Fatalf("Load = %q, %v", got, err)
	}
	out, err := Add(repo, []string{"one  more\nrule"})
	if err != nil {
		t.Fatal(err)
	}
	text := readFile(t, repo)
	if !reflect.DeepEqual(out.Added, []string{"one more rule"}) ||
		!strings.HasPrefix(text, "# Port rules\n\nSome text.") || !strings.HasSuffix(text, "-\n- one more rule\n") {
		t.Errorf("added %q, file:\n%s", out.Added, text)
	}
}

// The reference's `no_rules_no_section`.
func TestNoRulesNoSection(t *testing.T) {
	repo := t.TempDir()
	if got := Section(repo); got != "" {
		t.Errorf("Section of a repository without rules = %q", got)
	}
	out, err := Add(repo, nil)
	if err != nil || len(out.Rules) != 0 {
		t.Fatalf("Add(nil) = %+v, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "go")); !os.IsNotExist(err) {
		t.Errorf("reading wrote %s", filepath.Join(repo, "go"))
	}
	if _, err := Add(repo, []string{"  "}); err == nil {
		t.Error("a rule of only spaces was accepted")
	}
}

// The part of the reference's `a_crate_folder_adds_to_its_repository_and_task_md_carries_the_rules`
// that is about the rules: Section is what an agent prompt carries, and says where the rules come from.
func TestSectionCarriesTheRulesAsBullets(t *testing.T) {
	repo := t.TempDir()
	if _, err := Add(repo, []string{"Tabs count as one column.", "Dates print in UTC."}); err != nil {
		t.Fatal(err)
	}
	want := "## Project rules\n\nFrom `go/RULES.md`: behavior the port must keep exactly, learned from " +
		"corrections. Follow every one.\n\n- Tabs count as one column.\n- Dates print in UTC.\n"
	if got := Section(repo); got != want {
		t.Errorf("Section =\n%q\nwant\n%q", got, want)
	}
}

// The reference's `a_crate_folder_adds_to_its_repository_...`: a port module's folder adds to its
// original's repository, never to a rules file of its own, and the module and the repository
// read the same rules.
func TestAPortModuleAddsToItsRepositoryAndReadsItsRules(t *testing.T) {
	repo := t.TempDir()
	module := filepath.Join(repo, "go", "util-go")
	if err := os.MkdirAll(module, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Root: "../..", Unit: "util.ts", Language: core.LangTS,
		Kind: core.BridgeCShared, ModuleName: "util-go"}
	if err := m.Write(module); err != nil {
		t.Fatal(err)
	}
	if got := Section(module); got != "" {
		t.Errorf("a section before any rule: %q", got)
	}
	if _, err := Add(module, []string{"Tabs count as one column."}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(repo, "go", "RULES.md")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the repository has no rules file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(module, "go", "RULES.md")); !os.IsNotExist(err) {
		t.Errorf("the module folder got a rules file of its own: %v", err)
	}
	want := []string{"Tabs count as one column."}
	for _, dir := range []string{module, repo} {
		if got, err := Load(dir); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Load(%s) = %q, %v", dir, got, err)
		}
	}
	if Section(module) != Section(repo) || Section(repo) == "" {
		t.Errorf("the module and the repository carry different sections:\n%q\n%q", Section(module), Section(repo))
	}
}

// The reference's `a_missing_folder_is_named_and_nothing_is_created`, for the package.
func TestAMissingFolderIsNamedAndNothingIsCreated(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-repo")
	for _, add := range [][]string{nil, {"keep NaN as null"}} {
		_, err := Add(missing, add)
		if err == nil || !strings.Contains(err.Error(), "no folder "+missing) {
			t.Errorf("Add(%q): %v", add, err)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Errorf("a missing root was created (%v)", err)
		}
	}
}

// The reference's `rules_are_added_once_and_listed`, for the package: the same rule twice in one
// call is added once and skipped once, and the file is made with its header.
func TestARuleGivenTwiceIsAddedOnce(t *testing.T) {
	repo := t.TempDir()
	rule := "Dates print in the user's local time zone."
	out, err := Add(repo, []string{rule, rule})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Added, []string{rule}) || !reflect.DeepEqual(out.Skipped, []string{rule}) {
		t.Errorf("added %q, skipped %q", out.Added, out.Skipped)
	}
	text := readFile(t, repo)
	if !strings.HasPrefix(text, "# Port rules\n") || strings.Count(text, "- Dates print") != 1 {
		t.Errorf("file:\n%s", text)
	}
	// The header is one paragraph, as in the reference, and names this tool and its command.
	if !strings.Contains(text, "\n\nBehavior the port must keep exactly, learned from corrections. Every agent prompt go-anything writes includes these rules. Edit them by hand, or add one with `go-anything rules --add`.\n\n- ") {
		t.Errorf("header:\n%s", text)
	}
}

// The reference prints `[]` for a list that is empty (serde), and leaves `skipped` out. A
// consumer of `rules --json` must never meet `null`.
func TestOutcomeJSONHasListsNotNull(t *testing.T) {
	repo := t.TempDir()
	out, err := Add(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"file":` + mustJSON(t, out.File) + `,"rules":[],"added":[]}`; string(data) != want {
		t.Errorf("empty outcome = %s\nwant %s", data, want)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
