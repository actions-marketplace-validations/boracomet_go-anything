package shadow_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/shadow"
)

// The Ruby shadow on the Shellwords demo: required after the original, it returns the original's
// answers and errors, counts the calls, and reports a port that answers differently.
func TestRubyShadowComparesAndReturnsTheOriginal(t *testing.T) {
	for _, tool := range []string{"ruby", "go"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs ruby and go")
		}
	}
	src := filepath.Join("..", "..", "demo", "ruby-shellwords")
	repo := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == ".go-anything" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "go", "shellwords-go")
	if _, err := build.Build(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	out, err := shadow.Shadow(dir, "")
	if err != nil || !strings.HasSuffix(out.Path, "shellwords_shadow.rb") {
		t.Fatalf("%v %+v", err, out)
	}
	script := filepath.Join(t.TempDir(), "run.rb")
	os.WriteFile(script, []byte(`require_relative ARGV[0] + "/shellwords"
require ARGV[1]
p Shellwords.shellsplit("a 'b c' d")
p Shellwords.shelljoin(["x y", "it's"])
begin
  Shellwords.shellsplit("bad \"quote")
rescue ArgumentError => e
  puts e.message
end
puts "#{GoAnythingShadow.calls} #{GoAnythingShadow.mismatches}"
`), 0o644)
	run := func(env ...string) string {
		cmd := exec.Command("ruby", "-E", "UTF-8:UTF-8", script, repo, out.Path)
		cmd.Env = append(os.Environ(), env...)
		got, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(got)
	}
	answers := "[\"a\", \"b c\", \"d\"]\n\"x\\\\ y it\\\\'s\"\nUnmatched quote at 4: ...\"\n"
	if got := run(); got != answers+"5 0\n" {
		t.Fatalf("correct port:\n%s", got)
	}
	if got := run("GO_ANYTHING_MODE=old"); got != answers+"0 0\n" {
		t.Fatalf("old:\n%s", got)
	}
	port := filepath.Join(dir, "port", "port.go")
	data, _ := os.ReadFile(port)
	os.WriteFile(port, []byte(strings.Replace(string(data), `strings.Join(parts, " ")`, `strings.Join(parts, ",")`, 1)), 0o644)
	if _, err := build.Build(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	if got := run(); got != answers+"5 1\n" {
		t.Fatalf("a wrong port in shadow mode:\n%s", got)
	}
}
