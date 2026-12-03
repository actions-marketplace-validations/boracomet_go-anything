package lift

// rust-anything's lift.rs and front_door.rs tests of the lift: the lock it shares with wire,
// the modules a unit requires from a folder, the scan of the lifted app, the blanking of Go
// source, the commit journal, and what blocks the lift from the obligations.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/frontdoor"
	// The TypeScript obligations, which the go-anything binary registers from internal/cli.
	_ "github.com/boracomet/go-anything/internal/obligations/ts"
)

func pdoorRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestParityALiftWaitsForARunningWire(t *testing.T) {
	repo := pdoorRepo(t)
	unlock, err := frontdoor.Lock(repo)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_, _ = Lift(Options{Repo: repo})
		close(done)
	}()
	blocked := true
	select {
	case <-done:
		blocked = false
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	<-done
	if !blocked {
		t.Fatal("the lift did not wait")
	}
}

// TestParityPathDependenciesAreFoundTransitivelyUnderGo: the replace directives that point to a
// folder under go/, followed from module to module; a folder outside go/ and a module version
// are not.
func TestParityPathDependenciesAreFoundTransitivelyUnderGo(t *testing.T) {
	root := pdoorRepo(t)
	goDir := filepath.Join(root, "go")
	mod := func(name, replaces string) {
		write(t, filepath.Join(goDir, name, "go.mod"), "module "+name+"\n\ngo 1.25\n\n"+replaces)
	}
	if err := os.MkdirAll(filepath.Join(root, "outside"), 0o755); err != nil {
		t.Fatal(err)
	}
	mod("unit-go", "replace shared => ../shared\n\nreplace (\n\tother => ../../outside // not under go/\n\tgithub.com/x/y => github.com/x/z v1.2.3\n)\n")
	mod("shared", "replace leaf => ./../leaf\n")
	mod("leaf", "")
	found := pathDependencies([]string{filepath.Join(goDir, "unit-go")}, goDir)
	if want := []string{filepath.Join(goDir, "leaf"), filepath.Join(goDir, "shared")}; !slices.Equal(found, want) {
		t.Fatalf("%v", found)
	}
}

func TestParityAGlueThatCallsTheFrontDoorsOriginalIsNotPure(t *testing.T) {
	run := []string{"python3", "tcli.py"}
	for _, glue := range []string{
		"package app\n\nimport \"tcli/original\"\n\nfunc f() int { return original.Run(nil) }\n",
		"package app\n\nimport fallback \"tcli/original\"\n\nfunc f() int {\n\treturn fallback.RunWithStdin(nil, nil)\n}\n",
	} {
		failures, _ := newEscapeScan("/nowhere/repo", run).scan([]string{appWith(t, glue, "")})
		if !slices.ContainsFunc(failures, func(f string) bool {
			return strings.Contains(f, "still calls `") && strings.Contains(f, ": answer the case in Go")
		}) {
			t.Errorf("%s: %v", glue, failures)
		}
	}
}

func TestParityAMentionOfTheOriginalInACommentOrAStringIsNotACall(t *testing.T) {
	glue := "package app\n\n// the old glue called original.Run\n/* original.Run */\n" +
		"const help = \"see original.Run\"\n\nvar original = struct{ Run int }{}\n\nfunc f() int { return original.Run }\n"
	failures, warnings := newEscapeScan("/nowhere/repo", []string{"python3", "tcli.py"}).scan([]string{appWith(t, glue, "")})
	if len(failures) > 0 || len(warnings) > 0 {
		t.Fatalf("%v %v", failures, warnings)
	}
}

// TestParityAQuoteRuneLiteralOrARawStringDoesNotHideCode is
// `a_quote_char_literal_or_a_raw_string_does_not_hide_code`, in Go's lexical forms: rune
// literals, interpreted strings with escapes, raw strings in backquotes.
func TestParityAQuoteRuneLiteralOrARawStringDoesNotHideCode(t *testing.T) {
	for _, src := range []string{
		"func f() rune { return '\"' } // calls original.Run\nfunc g() {}\n",
		"func f() rune { return '\\'' } // calls original.Run\n",
		"func f() string { return `C:\\` } // calls original.Run\n",
		"func f() string { return \"say \\\"hi\\\"\" } // calls original.Run\n",
		"func f() string { return `a \" b` } // calls original.Run\n",
	} {
		if out := withoutComments(src); strings.Contains(out, "original.") {
			t.Errorf("%q: %q", src, out)
		}
	}
	for _, src := range []string{
		"func f() rune { return '\\'' }; func g() { original.Run() }\n",
		"func f() rune { return '\\u0022' }; func g() { original.Run() }\n",
		"func f() string { return `// not a comment` }; func g() { original.Run() }\n",
		"func f() rune { return 'é' }; func g() { original.Run() }\n",
		"func f() string { return \"/* not a comment\" }; func g() { original.Run() }\n",
	} {
		if !strings.Contains(withoutComments(src), "original.Run") || !strings.Contains(codeOnly(src), "original.Run") {
			t.Errorf("%q: %q", src, withoutComments(src))
		}
	}
	for _, src := range []string{
		"const help = `Example: \" // original.Run`\n",
		"const help = \"see original.Run\"\n",
	} {
		if strings.Contains(codeOnly(src), "original.") || !strings.Contains(withoutComments(src), "original.Run") {
			t.Errorf("%q: %q", src, codeOnly(src))
		}
	}
	src := "const a = `a\nb`\nfunc g() { original.Run() }\n"
	out := codeOnly(src)
	if lines := strings.Split(out, "\n"); len(lines) != len(strings.Split(src, "\n")) || !strings.Contains(lines[2], "original.Run") {
		t.Errorf("%q", out)
	}
}

// pdoorJournalFixture is a front door and a unit, each with its checked copy in stage/, and the
// pending commit that copies them.
func pdoorJournalFixture(t *testing.T) (repo, unit string, j *commitJournal) {
	t.Helper()
	repo = pdoorRepo(t)
	appDir := frontdoor.AppDirOf(repo)
	unit = filepath.Join(repo, core.GoDir, "words-go")
	stage := filepath.Join(repo, "stage")
	stageApp, stageUnit := filepath.Join(stage, "app"), filepath.Join(stage, "words-go")
	state := func(lifted bool) string {
		s, _ := json.Marshal(frontdoor.State{Schema: "go-anything/front-door@1", Name: "t", Commands: []string{}, Units: []frontdoor.WiredUnit{}, Lifted: lifted, Module: "t", Binary: "t"})
		return string(s) + "\n"
	}
	write(t, filepath.Join(appDir, frontdoor.StateFile), state(false))
	write(t, filepath.Join(stageApp, frontdoor.StateFile), state(true))
	write(t, filepath.Join(appDir, "original", "original.go"), "package original\n")
	write(t, filepath.Join(stageApp, "main.go"), "package main\n\nfunc main() {}\n")
	write(t, filepath.Join(unit, "index.cjs"), "binding")
	write(t, filepath.Join(unit, "port", "port.go"), "package port\n")
	write(t, filepath.Join(stageUnit, "port", "port.go"), "package port\n")
	j = &commitJournal{Stage: stage, Syncs: [][2]string{{stageApp, appDir}, {stageUnit, unit}}, Removed: []string{}}
	if err := j.save(repo); err != nil {
		t.Fatal(err)
	}
	return repo, unit, j
}

func TestParityACommitStoppedPartWayIsFinishedByTheNextLift(t *testing.T) {
	repo, unit, j := pdoorJournalFixture(t)
	appDir := frontdoor.AppDirOf(repo)
	aside := filepath.Join(repo, "unit-aside")
	if err := os.Rename(unit, aside); err != nil {
		t.Fatal(err)
	}
	write(t, unit, "not a folder")
	first := j.apply(repo)
	os.Remove(unit)
	if err := os.Rename(aside, unit); err != nil {
		t.Fatal(err)
	}
	if first == nil {
		t.Fatal("the copy into a file went through")
	}
	if s, err := frontdoor.LoadState(repo); err != nil || !s.Lifted {
		t.Fatalf("go/app was copied: %+v %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "original", "original.go")); err == nil {
		t.Fatal("the fallback is still in go/app")
	}
	pending, err := loadCommit(repo)
	if err != nil || pending == nil {
		t.Fatalf("the commit is still pending: %v", err)
	}
	if !slices.Equal(pending.Syncs, j.Syncs) || pending.Copied {
		t.Fatalf("%+v", pending)
	}
	if err := pending.apply(repo); err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(appDir, "original", "original.go"), filepath.Join(unit, "index.cjs")}; !slices.Equal(pending.Removed, want) {
		t.Errorf("removed %v", pending.Removed)
	}
	if again, _ := loadCommit(repo); again == nil || !again.Copied {
		t.Fatalf("%+v", again)
	}
	finishCommit(repo)
	if again, _ := loadCommit(repo); again != nil {
		t.Fatal("the journal is still there")
	}
	if _, err := os.Stat(filepath.Join(repo, "stage")); err == nil {
		t.Error("the checked copy goes once the commit is done")
	}
}

func TestParityAMissingStagedModuleStopsTheCommitBeforeAFileGoes(t *testing.T) {
	repo, unit, j := pdoorJournalFixture(t)
	if err := os.RemoveAll(filepath.Join(repo, "stage", "words-go")); err != nil {
		t.Fatal(err)
	}
	err := j.apply(repo)
	if err == nil || !strings.Contains(err.Error(), "words-go") {
		t.Fatalf("%v", err)
	}
	for _, kept := range []string{filepath.Join(unit, "index.cjs"), filepath.Join(frontdoor.AppDirOf(repo), "original", "original.go")} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("a live file was removed: %s", kept)
		}
	}
}

func TestParityARetriedCommitBuildsWhatIsThereWithoutCopyingAgain(t *testing.T) {
	repo, _, j := pdoorJournalFixture(t)
	if err := j.apply(repo); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(frontdoor.AppDirOf(repo), "main.go")
	write(t, main, "package main\n\nfunc main() {} // fixed by hand\n")
	pending, err := loadCommit(repo)
	if err != nil || pending == nil {
		t.Fatal(err)
	}
	if err := pending.apply(repo); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(main); string(got) != "package main\n\nfunc main() {} // fixed by hand\n" {
		t.Errorf("%q", got)
	}
}

func TestParityALiftTheAuditLogMissedStaysPending(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil || testing.Short() {
		t.Skip("builds with go")
	}
	repo := pdoorRepo(t)
	appDir := frontdoor.AppDirOf(repo)
	write(t, filepath.Join(appDir, "go.mod"), "module t\n\ngo 1.25\n")
	write(t, filepath.Join(appDir, "main.go"), "package main\n\nfunc main() {}\n")
	write(t, filepath.Join(appDir, frontdoor.StateFile), `{"schema":"go-anything/front-door@1","name":"t","commands":[],"units":[],"lifted":true,"module":"t","binary":"t"}`+"\n")
	// The audit log cannot be written: a folder is in its place.
	if err := os.MkdirAll(filepath.Join(repo, filepath.FromSlash(core.AuditFile)), 0o755); err != nil {
		t.Fatal(err)
	}
	j := &commitJournal{Stage: filepath.Join(repo, "stage"), Syncs: [][2]string{}, Removed: []string{}, Copied: true}
	if err := j.save(repo); err != nil {
		t.Fatal(err)
	}
	out, err := Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Lifted {
		t.Fatalf("%+v", out)
	}
	if pending, _ := loadCommit(repo); pending == nil {
		t.Fatal("the journal went with no audit entry")
	}
}

func TestParityACommitWhoseCopyIsGoneSaysHowToRecover(t *testing.T) {
	repo := pdoorRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, core.GoDir), 0o755); err != nil {
		t.Fatal(err)
	}
	j := &commitJournal{Stage: filepath.Join(repo, "no-such-stage"), Syncs: [][2]string{}, Removed: []string{}}
	if err := j.save(repo); err != nil {
		t.Fatal(err)
	}
	pending, err := loadCommit(repo)
	if err != nil || pending == nil {
		t.Fatal(err)
	}
	err = pending.apply(repo)
	if err == nil || !strings.Contains(err.Error(), "no-such-stage") || !strings.Contains(err.Error(), CommitFile) {
		t.Fatalf("%v", err)
	}
}

// TestParityWhatBlocksIsOneLinePerGroupAndAnUnreadFileIsABlockerNotSilence: the obligations of
// the obligations fixture ts-cli.
func TestParityWhatBlocksIsOneLinePerGroupAndAnUnreadFileIsABlockerNotSilence(t *testing.T) {
	fixture := func() string {
		repo := pdoorRepo(t)
		if err := app.CopyTree(filepath.Join("..", "..", "testdata", "fixtures", "obligations", "ts-cli"), repo); err != nil {
			t.Fatal(err)
		}
		return repo
	}
	// A readable repository: what nobody waived blocks.
	lines := obligationBlockers(fixture(), "my-repo")
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "no recorded case exercises") }) ||
		slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "could not be checked") }) {
		t.Fatalf("%q", lines)
	}
	for _, c := range []struct{ file, start, has string }{
		{"go/obligations-decisions.toml", "the obligations could not be checked: invalid go/obligations-decisions.toml", ""},
		{"go/obligations-bindings.toml", "the obligations could not be checked: invalid go/obligations-bindings.toml", ""},
		{"go/app-cases/c1.toml", "the obligations could not be checked: ", "go/app-cases/c1.toml"},
	} {
		repo := fixture()
		write(t, filepath.Join(repo, filepath.FromSlash(c.file)), "this is [not toml\n")
		lines := obligationBlockers(repo, "my-repo")
		if len(lines) != 1 || !strings.HasPrefix(lines[0], c.start) || !strings.Contains(lines[0], c.has) {
			t.Errorf("%s: %q", c.file, lines)
		}
	}
}
