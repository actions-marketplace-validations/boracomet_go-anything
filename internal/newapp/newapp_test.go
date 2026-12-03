package newapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// rust-anything's tests/spec.rs and spec.rs's own test, with Go apps built by the real toolchain.

func need(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds real apps")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const greeter = `package main

import (
	"fmt"
	"os"
)

func main() {
	name := ""
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	if name == "" {
		fmt.Fprintln(os.Stderr, "usage: greet <name>")
		os.Exit(2)
	}
	fmt.Printf("Hello, %s!\n", name)
}
`

func standing(t *testing.T, o *CheckOutcome, name string) (Standing, bool) {
	t.Helper()
	for _, c := range o.Cases {
		if c.Name == name {
			return c.Standing, c.Passed
		}
	}
	t.Fatalf("no case %s in %+v", name, o.Cases)
	return "", false
}

func check(t *testing.T, dir string) *CheckOutcome {
	t.Helper()
	o, err := Check(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func approve(t *testing.T, dir string, cases ...string) *ApproveOutcome {
	t.Helper()
	o, err := Approve(dir, cases)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestANewAppIsDoneOnlyWhenEveryApprovedCasePassesUnchanged(t *testing.T) {
	need(t)
	dir := filepath.Join(t.TempDir(), "greet")
	if _, err := New(dir, ""); err != nil {
		t.Fatal(err)
	}

	first := check(t, dir)
	if first.Done || first.Approved.Total != 0 {
		t.Fatalf("a draft is not proof: %s", Text(first))
	}
	if s, p := standing(t, first, "hello"); s != StandingDraft || p {
		t.Fatalf("%s %v", s, p)
	}

	approve(t, dir)
	stub := check(t, dir)
	if stub.Done || stub.Approved != (Count{0, 1}) || stub.Next == nil {
		t.Fatalf("%s", Text(stub))
	}
	if !strings.Contains(*stub.Next, "hello") {
		t.Fatalf("%s", *stub.Next)
	}

	write(t, filepath.Join(dir, "main.go"), greeter)
	written := check(t, dir)
	if !written.Done || written.Approved != (Count{1, 1}) {
		t.Fatalf("%s", Text(written))
	}

	write(t, filepath.Join(dir, Cases, "hello.stdout"), "Hi, world!\n")
	edited := check(t, dir)
	if s, p := standing(t, edited, "hello"); edited.Done || s != StandingChanged || p || !strings.Contains(*edited.Next, "changed") {
		t.Fatalf("%s", Text(edited))
	}

	write(t, filepath.Join(dir, Cases, "hello.stdout"), "Hello, world!\n")
	write(t, filepath.Join(dir, Cases, "no-name.toml"), "bin.name = \"greet\"\nargs = []\nstatus.code = 2\nfs.sandbox = true\n")
	write(t, filepath.Join(dir, Cases, "no-name.stderr"), "usage: greet <name>\n")
	drafted := check(t, dir)
	if s, p := standing(t, drafted, "no-name"); drafted.Done || s != StandingDraft || !p {
		t.Fatalf("a passing draft still waits for the user: %s", Text(drafted))
	}

	approve(t, dir, "no-name")
	if o := check(t, dir); !o.Done {
		t.Fatalf("%s", Text(o))
	}

	specMD := filepath.Join(dir, Spec)
	text, _ := os.ReadFile(specMD)
	write(t, specMD, string(text)+"\n- [ ] Should a name with spaces be quoted?\n")
	asked := check(t, dir)
	if asked.Done || !slices.Equal(asked.OpenQuestions, []string{"Should a name with spaces be quoted?"}) {
		t.Fatalf("%s", Text(asked))
	}
	write(t, specMD, string(text)+"\n- [x] Should a name with spaces be quoted? No.\n")
	if o := check(t, dir); !o.Done {
		t.Fatalf("%s", Text(o))
	}

	os.Remove(filepath.Join(dir, Cases, "no-name.toml"))
	os.Remove(filepath.Join(dir, Cases, "no-name.stderr"))
	removed := check(t, dir)
	if removed.Done || !slices.Equal(removed.Removed, []string{"no-name"}) {
		t.Fatalf("an approved case cannot be deleted away: %s", Text(removed))
	}

	// A placeholder and a vet finding fail the checks.
	write(t, filepath.Join(dir, Cases, "no-name.toml"), "bin.name = \"greet\"\nargs = []\nstatus.code = 2\nfs.sandbox = true\n")
	write(t, filepath.Join(dir, Cases, "no-name.stderr"), "usage: greet <name>\n")
	write(t, filepath.Join(dir, "later.go"), "package main\n\nfunc later() { panic(\"TODO\") }\n")
	placeholder := check(t, dir)
	if placeholder.Done || !strings.Contains(*placeholder.Next, "later.go:3") {
		t.Fatalf("%s", Text(placeholder))
	}
}

func TestANameGoWouldRefuseIsRefusedBeforeAnyFileIsWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "2fast")
	if _, err := New(dir, ""); err == nil {
		t.Fatal("2fast was taken")
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		t.Fatal("go.mod was written")
	}
	if _, err := New(dir, "tool"); err == nil || !strings.Contains(err.Error(), "reserves") {
		t.Fatalf("tool is a package pattern of the go command: %v", err)
	}
	if _, err := New(dir, "fast"); err != nil {
		t.Fatal(err)
	}
}

func TestNewNeverWritesOverFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "x"), "")
	if _, err := New(dir, "x"); err == nil {
		t.Fatal("new wrote into a folder with files")
	}
}

func TestAnEditedInputFolderNamedByFsBaseNeedsANewApproval(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	if _, err := New(dir, "demo"); err != nil {
		t.Fatal(err)
	}
	cases := filepath.Join(dir, Cases)
	write(t, filepath.Join(cases, "shared", "input.txt"), "one\ntwo\nthree\n")
	write(t, filepath.Join(cases, "count.toml"), "bin.name = \"demo\"\nargs = [\"input.txt\"]\nfs.base = \"shared\"\nfs.sandbox = true\n")
	write(t, filepath.Join(cases, "count.stdout"), "3\n")
	first := approve(t, dir)
	same := approve(t, dir, "count")
	write(t, filepath.Join(cases, "shared", "input.txt"), "a different input\n")
	again := approve(t, dir, "count")
	if !slices.ContainsFunc(first.Approved, func(s Shown) bool { return s.Name == "count" }) {
		t.Fatalf("%+v", first)
	}
	if !slices.Equal(same.Unchanged, []string{"count"}) {
		t.Fatalf("%+v", same)
	}
	if !slices.ContainsFunc(again.Approved, func(s Shown) bool { return s.Name == "count" }) {
		t.Fatalf("the input changed, so the approval is new: %+v", again)
	}
}

func TestATrendStallsAfterThreeChangesThatGainNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	var tr *Trend
	for i, v := range []string{"a", "b", "b", "c", "d", "e"} {
		passed := 1
		if i == 0 {
			passed = 2
		}
		tr = track(path, v, passed, 5)
	}
	// a:2, b:1 (rerun replaces), c:1, d:1, e:1: the last three gained nothing over the best before.
	if !slices.Equal(tr.Passed, []int{2, 1, 1, 1, 1}) || !tr.Stalled {
		t.Fatalf("%+v", tr)
	}
	if tr = track(path, "f", 3, 5); tr.Stalled {
		t.Fatalf("%+v", tr)
	}
}
