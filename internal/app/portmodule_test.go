//go:build unix

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyAFullReplayThatPassedSavesItsBuild(t *testing.T) {
	repo := t.TempDir()
	put := func(rel, text string) {
		t.Helper()
		path := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("go/go.mod", "module example.com/greet\n\ngo 1.24\n")
	put("app.sh", "echo \"$1\"\n")
	put("go/app-cases/hello.toml", "args = [\"hello\"]\nstdout = \"hello\\n\"\n")
	put("go/app-cases/bye.toml", "args = [\"bye\"]\nstdout = \"bye\\n\"\n")
	module := filepath.Join(repo, "go")
	replay := func(opts ReplayOptions) string {
		t.Helper()
		opts.Repo = repo
		out, err := Replay(opts)
		if err != nil {
			t.Fatal(err)
		}
		return SavePassingBuild(opts, out)
	}
	if saved := replay(ReplayOptions{Build: "/bin/sh app.sh", Case: "hello"}); saved != "" || ReadPassingBuild(module) != nil {
		t.Errorf("a replay of one case saved %q", saved)
	}
	put("go/app-cases/bye.toml", "args = [\"bye\"]\nstdout = \"goodbye\\n\"\n")
	if saved := replay(ReplayOptions{Build: "/bin/sh app.sh"}); saved != "" {
		t.Errorf("a replay that failed saved %q", saved)
	}
	put("go/app-cases/bye.toml", "args = [\"bye\"]\nstdout = \"bye\\n\"\n")
	// Given as words, it is saved as the line --build takes.
	if saved := replay(ReplayOptions{Command: []string{"/bin/sh", "./app.sh"}}); saved != filepath.Join(module, PassingBuild) {
		t.Errorf("saved at %q", saved)
	}
	got := ReadPassingBuild(module)
	if got == nil || got.Build != "/bin/sh ./app.sh" || got.Passed != 2 || got.Total != 2 || got.At == "" {
		t.Errorf("saved %+v", got)
	}
	// With a front door the app is not a port written by hand.
	put("go/app/go-anything.json", "{}")
	if saved := replay(ReplayOptions{Build: "/bin/sh app.sh"}); saved != "" || PortModule(repo) != "" {
		t.Errorf("a front door saved %q", saved)
	}
}
