package equiv

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/measuretest"
)

// The port of the Python demo is changed in a way no recorded input shows (a wrong answer for
// texts over 77 bytes), in a second file, and compared with itself as it was committed.
func TestAPortSplitOverFilesIsComparedWithACommit(t *testing.T) {
	measuretest.Need(t, "go", "git", "python3")
	repo := measuretest.CopyDemo(t, "py-textkit")
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-qm", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	module := filepath.Join(repo, "go", "textkit-go")
	port := filepath.Join(module, "port", "port.go")
	old, err := os.ReadFile(port)
	if err != nil {
		t.Fatal(err)
	}
	const at = "	words := split(s)\n	out := make([]string, len(words))\n"
	if !strings.Contains(string(old), at) {
		t.Fatal("the demo's port changed: plant the difference elsewhere")
	}
	planted := strings.Replace(string(old), at, "	if len(s) > 77 {\n		return fast(s), nil\n	}\n"+at, 1)
	if err := os.WriteFile(port, []byte(planted), 0o644); err != nil {
		t.Fatal(err)
	}
	second := "package port\n\nimport \"textkit_go/goany\"\n\nfunc fast(string) goany.Value { return goany.Null() }\n"
	if err := os.WriteFile(filepath.Join(module, "port", "fast.go"), []byte(second), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := Run(context.Background(), Options{ModuleDir: module, Reference: Reference{Base: "HEAD"}, Cases: 5, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Passed || rep.Differ == 0 || len(rep.Mismatches) != 1 || rep.Mismatches[0].Fn != "title_case" {
		t.Fatalf("the planted difference: %s", Text(rep))
	}
	args, _ := rep.Mismatches[0].Input.Get("args")
	if s := args.Items()[0].Str(); len(s) != 78 {
		t.Errorf("the smallest text that differs has 78 bytes, not %d", len(s))
	}
	if now, _ := os.ReadFile(port); string(now) != planted {
		t.Error("the module was changed")
	}

	same := filepath.Join(t.TempDir(), "port.go")
	if err := os.WriteFile(same, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(port, old, 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err = Run(context.Background(), Options{ModuleDir: module, Reference: Reference{File: same}, Cases: 5, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed || rep.Replaces != "port/port.go" {
		t.Errorf("a port and its own text: %s", Text(rep))
	}

	for _, c := range []struct{ ref, says string }{{"no-such-branch", "this clone has no commit"}, {"-x", "--base needs a commit"}, {"", "--base needs a commit"}} {
		if _, err := Run(context.Background(), Options{ModuleDir: module, Reference: Reference{Base: c.ref}, Cases: 5}); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("--base %q: %v", c.ref, err)
		}
	}
}
