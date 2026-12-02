package cli

import (
	"bytes"
	"strings"
	"testing"
)

// runRoot runs the command line with args and returns what it printed.
func runRoot(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestRulesCommandAddsAndLists(t *testing.T) {
	repo := t.TempDir()
	out, err := runRoot(t, "rules", repo, "--add", "keep key order")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "has 1 rule.") {
		t.Errorf("add output = %q", out)
	}
	out, err = runRoot(t, "rules", repo, "--add", "keep key order")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Already a rule: keep key order") {
		t.Errorf("duplicate output = %q", out)
	}
	out, err = runRoot(t, "rules", repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "- keep key order") {
		t.Errorf("list output = %q", out)
	}
}

func TestRulesCommandHintsWhenEmpty(t *testing.T) {
	repo := t.TempDir()
	out, err := runRoot(t, "rules", repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "No port rules yet in ") || !strings.Contains(out, "--add") {
		t.Errorf("hint = %q", out)
	}
}

func TestRulesCommandRefusesAMissingFolder(t *testing.T) {
	if _, err := runRoot(t, "rules", t.TempDir()+"/missing", "--add", "x"); err == nil {
		t.Error("a missing folder was accepted")
	}
}

func TestMiscRootArgQuotesWhatNeedsIt(t *testing.T) {
	if got := miscRootArg("."); got != "" {
		t.Errorf("'.' -> %q", got)
	}
	if got := miscRootArg("repo"); got != " repo" {
		t.Errorf("repo -> %q", got)
	}
	if got := miscRootArg("my repo"); !strings.Contains(got, "my repo") || !strings.HasPrefix(got, " ") {
		t.Errorf("my repo -> %q", got)
	}
}
