//go:build unix

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// lines of the report: the verdict of one check.
func verdictOf(out, check string) string {
	for _, line := range strings.Split(out, "\n") {
		if word, rest, _ := strings.Cut(strings.TrimSpace(line), " "); strings.HasPrefix(strings.TrimSpace(rest), check) {
			return word
		}
	}
	return ""
}

func TestGateBaseFailsAWeakenedBranchUntilItsListIsAccepted(t *testing.T) {
	repo := copyFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "base")
	base := git(t, repo, "rev-parse", "HEAD")
	gate := func(args ...string) string {
		t.Helper()
		out, _, _ := run(t, append([]string{"gate", mod, "--held-out-cases", "0", "--base", base}, args...)...)
		return out
	}
	if out := gate(); verdictOf(out, "trust changes") != "pass" {
		t.Fatalf("nothing changed:\n%s", out)
	}
	cases := filepath.Join(mod, "cases.jsonl")
	data, err := os.ReadFile(cases)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.SplitAfter(strings.TrimSuffix(string(data), "\n"), "\n")
	if err := os.WriteFile(cases, []byte(strings.Join(rows[:len(rows)-1], "")), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "commit", "-qam", "one case less")
	out := gate()
	if verdictOf(out, "trust changes") != "FAIL" || !strings.Contains(out, "no longer recorded") {
		t.Fatalf("a removed case:\n%s", out)
	}
	digest := regexp.MustCompile(`SHA-256 of this list: ([0-9a-f]{64})`).FindStringSubmatch(out)
	if digest == nil {
		t.Fatalf("no digest:\n%s", out)
	}
	if out := gate("--accept-trust-changes", digest[1]); verdictOf(out, "trust changes") != "pass" {
		t.Errorf("accepted:\n%s", out)
	}
	if out := gate("--accept-trust-changes", strings.Repeat("0", 64)); verdictOf(out, "trust changes") != "FAIL" {
		t.Errorf("accepted by another digest:\n%s", out)
	}

	// A hook's environment names the repository git was started in; the module's is the one read.
	other := t.TempDir()
	git(t, other, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	if out := gate(); !strings.Contains(out, "no longer recorded") {
		t.Errorf("with GIT_DIR of another repository:\n%s", out)
	}
}

func TestGateReviewOptionsThatMakeNoSense(t *testing.T) {
	mod := t.TempDir()
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--accept-trust-changes", strings.Repeat("a", 64)}, "needs --base"},
		{[]string{"--base", "HEAD", "--accept-trust-changes", "abc123"}, "64 hex digits"},
		{[]string{"--base", ""}, "--base needs"},
		{[]string{"--accept-missing-baseline", "  "}, "--accept-missing-baseline"},
		{[]string{"--history", "--base", "HEAD"}, "--base"},
		{[]string{"--history", "--build", "./app"}, "--build"},
	} {
		if _, err, status := run(t, append([]string{"gate", mod}, tt.args...)...); status != 1 || !strings.Contains(err, tt.want) {
			t.Errorf("%v: status %d, %s", tt.args, status, err)
		}
	}
	if _, err, status := run(t, "gate", "--junit-from", "x.json", "--accept-missing-baseline", "why"); status != 1 || !strings.Contains(err, "--accept-missing-baseline") {
		t.Errorf("--junit-from: status %d, %s", status, err)
	}
}

// `app replay` keeps the build of a full pass, and gate replays it.
func TestAppReplaySavesTheBuildGateUses(t *testing.T) {
	repo := t.TempDir()
	for rel, text := range map[string]string{
		"app.sh":                  "echo \"$1\"\n",
		"go/app-cases/hello.toml": "args = [\"hello\"]\nstdout = \"hello\\n\"\n",
		"go/go.mod":               "module example.com/echo\n\ngo 1.24\n",
		"go/echo.go":              "// Package echo is the port.\npackage echo\n\n// Echo is the app.\nfunc Echo(s string) string { return s }\n",
		"go/echo_test.go":         "package echo\n\nimport \"testing\"\n\nfunc TestEcho(t *testing.T) {\n\tif Echo(\"a\") != \"a\" {\n\t\tt.Error(\"no echo\")\n\t}\n}\n",
	} {
		path := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, stderr, status := run(t, "app", "replay", repo, "--build", "/bin/sh app.sh", "--case", "hello"); status != 0 || strings.Contains(stderr, "Saved this build") {
		t.Errorf("one case: status %d, %s", status, stderr)
	}
	if out, _, status := run(t, "gate", repo); status != 1 || !strings.Contains(out, "no build to replay") {
		t.Errorf("no build yet: status %d\n%s", status, out)
	}
	if _, stderr, status := run(t, "app", "replay", repo, "--build", "/bin/sh app.sh"); status != 0 || !strings.Contains(stderr, "Saved this build for `go-anything gate`") {
		t.Errorf("a full pass: status %d, %s", status, stderr)
	}
	if out, _, status := run(t, "gate", repo); status != 0 || !strings.Contains(out, "saved from the full replay") {
		t.Errorf("gate: status %d\n%s", status, out)
	}
	if out, _, status := run(t, "gate", repo, "--build", "/bin/echo no"); status != 1 || verdictOf(out, "app replay") != "FAIL" {
		t.Errorf("a build that differs: status %d\n%s", status, out)
	}
}
