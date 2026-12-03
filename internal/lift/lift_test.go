package lift

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// lift.rs's own tests of the parts that do not need the front door, for Go sources.

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// appWith is go/app with one glue file and the given requires.
func appWith(t *testing.T, glue, requires string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "go", "app")
	write(t, filepath.Join(dir, "go.mod"), "module app\n\ngo 1.25\n"+requires)
	write(t, filepath.Join(dir, "glue.go"), glue)
	return dir
}

func TestBlankedKeepsLinesAndDropsCommentsAndStrings(t *testing.T) {
	src := "a := \"x // y\" // gone\n/* one\ntwo */ b := 'x'\nc := `raw\n// kept`\nd := \"q\\\"r\"\n"
	if got, want := withoutComments(src), "a := \"x // y\" \n\n b := 'x'\nc := `raw\n// kept`\nd := \"q\\\"r\"\n"; got != want {
		t.Errorf("withoutComments:\n%q\n%q", got, want)
	}
	if got, want := codeOnly(src), "a := \"\" \n\n b := 'x'\nc := \n\"\"\nd := \"\"\n"; got != want {
		t.Errorf("codeOnly:\n%q\n%q", got, want)
	}
	if got := codeOnly("r := '\"'; s := \"after\"\n"); got != "r := '\"'; s := \"\"\n" {
		t.Errorf("a quote in a rune opened a string: %q", got)
	}
}

func TestAGlueThatRunsTheOriginalIsNotPure(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "tcli.py"), "")
	run := []string{"python3", "tcli.py"}
	for _, c := range []struct{ glue, what string }{
		{"package app\nimport \"os/exec\"\nfunc f() { exec.Command(\"python3\", \"x\").Run() }\n", "starts `python3`"},
		{"package app\nimport \"os/exec\"\nfunc f(p string) { exec.Command(p).Run() }\n", "not a string literal"},
		{"package app\nimport run \"os/exec\"\nfunc f() {\n\trun.Command(\n\t\t\"node\",\n\t)\n}\n", "starts `node`"},
		{"package app\nimport \"os/exec\"\nfunc f() { exec.CommandContext(ctx, \"tcli\") }\n", "starts `tcli`"},
		{"package app\nimport \"os/exec\"\nvar _ = exec.ErrNotFound\n", "not a string literal"},
		{"package app\nimport \"syscall\"\nfunc f() { syscall.Exec(\"/bin/sh\", nil, nil) }\n", "starts `/bin/sh`"},
		{"package app\nfunc f() string { return \"" + repo + "/data\" }\n", "builds a path into the repository"},
		{"package app\nimport \"os\"\nfunc f() string { return os.Getenv(\"GO_ANYTHING_REPO\") }\n", "builds a path into the repository"},
		{"package app\nfunc f() string { return \"tcli.py\" }\n", "names the original's entry point"},
	} {
		failures, _ := newEscapeScan(repo, run).scan([]string{appWith(t, c.glue, "")})
		if !slices.ContainsFunc(failures, func(f string) bool { return strings.Contains(f, c.what) }) {
			t.Errorf("%s: %v", c.glue, failures)
		}
	}
	// An embedded interpreter is refused through go.mod alone.
	failures, _ := newEscapeScan("/nowhere/repo", run).scan([]string{appWith(t, "package app\n", "require (\n\tgithub.com/dop251/goja v0.0.0 // indirect\n)\n")})
	if !slices.ContainsFunc(failures, func(f string) bool { return strings.Contains(f, "github.com/dop251/goja") }) {
		t.Errorf("%v", failures)
	}
	items := NoOriginal(repo, run, []string{appWith(t, "package app\nimport \"os/exec\"\nfunc f() { exec.Command(\"python3\") }\n", "")})
	if len(items) != 1 || items[0].Mark != Fail || items[0].Name != "no original" || !strings.HasPrefix(items[0].Detail, "app/glue.go:3: ") {
		t.Errorf("%+v", items)
	}
}

func TestACommentOrAnUnrelatedToolIsNotAnEscape(t *testing.T) {
	run := []string{"python3", "tcli.py"}
	glue := "package app\n\nimport (\n\t\"os/exec\"\n\t\"github.com/spf13/cobra\"\n)\n\n" +
		"// the old glue called exec.Command(\"python3\") on tcli.py\n/* tcli.py */\n" +
		"func f() { _ = exec.Command(\"git\", \"status\").Run() }\n" +
		"func g() string { return \"http://example.test//not-a-comment\" }\n" +
		"var root = &cobra.Command{Use: \"python3\"}\n"
	dir := appWith(t, glue, "require github.com/spf13/cobra v1.8.0\n")
	write(t, filepath.Join(dir, "glue_test.go"), "package app\nimport \"os/exec\"\nfunc t() { exec.Command(\"python3\") }\n")
	failures, warnings := newEscapeScan("/nowhere/repo", run).scan([]string{dir})
	if len(failures) > 0 {
		t.Fatalf("%v", failures)
	}
	// A program that is not the original's is shown, not refused: the hidden replay decides.
	if len(warnings) != 1 || !strings.Contains(warnings[0], "`git`") {
		t.Fatalf("%v", warnings)
	}
	if items := NoOriginal("/nowhere/repo", run, []string{appWith(t, "package app\n", "")}); len(items) != 1 || items[0].Mark != Pass {
		t.Fatalf("%+v", items)
	}
}

func TestAReadOfASystemPathIsNotAnAsset(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "app")
	write(t, filepath.Join(src, "main.go"), "package main\nimport \"os\"\nfunc main() {\n\tos.ReadFile(\"/proc/self/status\")\n\tos.ReadFile(\"/etc/hostname\")\n\tos.ReadFile(\"templates/page.html\")\n}\n")
	items := AssetItems(base, []string{src})
	// Only the file next to the app is an asset: the host's files are not shipped.
	if len(items) != 1 || items[0].Mark != Warn || !strings.Contains(items[0].Detail, "templates/page.html") {
		t.Fatalf("%+v", items)
	}
}

func TestAnAssetFolderNeedsAnEmbed(t *testing.T) {
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "static"), 0o755)
	src := filepath.Join(base, "app")
	write(t, filepath.Join(src, "main.go"), "package main\nfunc main() {}\n")
	if items := AssetItems(base, []string{src}); len(items) != 1 || !strings.Contains(items[0].Detail, "`static/`") {
		t.Fatalf("%+v", items)
	}
	write(t, filepath.Join(src, "embed.go"), "package main\nimport \"embed\"\n//go:embed static\nvar static embed.FS\n")
	if items := AssetItems(base, []string{src}); len(items) != 1 || items[0].Mark != Pass {
		t.Fatalf("%+v", items)
	}
}

func TestTargetsComeFromTheDecisions(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil || testing.Short() {
		t.Skip("builds with go")
	}
	repo := t.TempDir()
	app := filepath.Join(repo, "go", "app")
	write(t, filepath.Join(app, "go.mod"), "module app\n\ngo 1.25\n")
	write(t, filepath.Join(app, "main.go"), "package main\nfunc main() {}\n")
	if items := TargetItems(repo, app); len(items) != 1 || items[0].Mark != Skip || !strings.Contains(items[0].Detail, "no go/DECISIONS.md") {
		t.Fatalf("%+v", items)
	}
	host := runtime.GOOS + "/" + runtime.GOARCH
	write(t, filepath.Join(repo, "go", "DECISIONS.md"), "Ship for "+host+", linux/riscv64 and plan9/arm64.\n")
	items := TargetItems(repo, app)
	marks := map[string]Mark{}
	for _, i := range items {
		marks[i.Name] = i.Mark
	}
	if marks["target "+host] != Pass || marks["target linux/riscv64"] != Pass || marks["target plan9/arm64"] != Skip || len(items) != 3 {
		t.Fatalf("%+v", items)
	}
	// A target the code does not build for fails, with go's message.
	write(t, filepath.Join(app, "main.go"), "//go:build !riscv64\n\npackage main\nfunc main() {}\n")
	write(t, filepath.Join(app, "other.go"), "//go:build riscv64\n\npackage main\nvar x int = \"s\"\nfunc main() {}\n")
	for _, i := range TargetItems(repo, app) {
		if i.Name == "target linux/riscv64" && (i.Mark != Fail || !strings.Contains(i.Detail, "other.go")) {
			t.Fatalf("%+v", i)
		}
	}
}

func TestTheOriginalIsMovedAwayAndAlwaysPutBack(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "tcli.py"), "print(1)")
	write(t, filepath.Join(repo, "lib", "a.js"), "")
	os.MkdirAll(filepath.Join(repo, "go", "app"), 0o755)
	h, err := Hide(repo, []string{"node", "lib/a.js", "tcli.py", "--flag", "go/app"})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Names(); !slices.Equal(got, []string{"lib", "tcli.py"}) {
		t.Fatalf("%v", got)
	}
	for _, gone := range []string{"tcli.py", "lib"} {
		if _, err := os.Stat(filepath.Join(repo, gone)); err == nil {
			t.Errorf("%s is still there", gone)
		}
	}
	if st, err := os.Stat(filepath.Join(repo, "go", "app")); err != nil || !st.IsDir() {
		t.Error("go/app was hidden")
	}
	h.Restore()
	for _, back := range []string{"tcli.py", "lib/a.js"} {
		if _, err := os.Stat(filepath.Join(repo, back)); err != nil {
			t.Errorf("%s is not back", back)
		}
	}
}

func TestAStoppedLiftIsRefusedByTheNextAndTwoLiftsDoNotReplayTogether(t *testing.T) {
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	write(t, filepath.Join(repo, "src", "cli.js"), "console.log(1)")
	run := []string{"node", "src/cli.js"}
	first, err := Hide(repo, run)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Hide(repo, run)
	refused := RefuseLeftover(repo)
	if err == nil || !strings.Contains(err.Error(), "src"+HiddenSuffix) || !strings.Contains(err.Error(), "left over") {
		t.Fatalf("%v", err)
	}
	if refused == nil || refused.Error() != err.Error() {
		t.Fatalf("%v", refused)
	}
	first.Restore()
	if _, err := os.Stat(filepath.Join(repo, "src", "cli.js")); err != nil {
		t.Fatal("src/cli.js is not back")
	}
	if RefuseLeftover(repo) != nil {
		t.Fatal("still refused after the restore")
	}
}

func TestTheLiftWaitsForTheFrontDoor(t *testing.T) {
	if err := Lift(t.TempDir()); err != ErrNeedsFrontDoor {
		t.Fatal(err)
	}
}
