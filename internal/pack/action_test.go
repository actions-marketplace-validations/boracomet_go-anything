package pack

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// actionStep is the shell of one step of action.yml, read with Ruby's YAML parser.
func actionStep(t *testing.T, name string) string {
	t.Helper()
	need(t, "ruby", "bash")
	script := `require 'yaml'
a = YAML.safe_load(File.read(ARGV[0]), aliases: false)
abort 'inputs: ' + a['inputs'].keys.inspect unless a['inputs'].keys == ['modules', 'base', 'accept-trust-changes', 'version']
abort 'not composite' unless a['runs']['using'] == 'composite'
step = a['runs']['steps'].find { |s| s['name'] == ARGV[1] } or abort 'no such step'
puts step['run']`
	return run(t, "", nil, "ruby", "-e", script, filepath.Join("..", "..", "action.yml"), name)
}

func TestActionInstallsWithGoInstall(t *testing.T) {
	step := actionStep(t, "Install go-anything")
	if !strings.Contains(step, `go install "github.com/boracomet/go-anything/cmd/go-anything@$VERSION"`) {
		t.Errorf("the install step is:\n%s", step)
	}
	text, err := os.ReadFile(filepath.Join("..", "..", "action.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "uses: actions/setup-go@") {
		t.Error("the action does not set Go up before go install")
	}
	for _, word := range []string{"npm", "crate", "erkamyaman", "rustanything", "rust-anything"} {
		if strings.Contains(strings.ToLower(string(text)), word) {
			t.Errorf("action.yml names %q", word)
		}
	}
}

// The gate step runs with this tree's go-anything on the Python demo's module: an empty list is
// refused, every module is gated in its own group even after one fails, and the step fails when
// any module fails.
func TestActionGateStep(t *testing.T) {
	step := actionStep(t, "Gate every module")
	module := fresh(t, "py-textkit")
	bin := t.TempDir()
	run(t, "", nil, "go", "build", "-o", filepath.Join(bin, "go-anything"), filepath.Join("..", "..", "cmd", "go-anything"))
	script := filepath.Join(t.TempDir(), "step.sh")
	if err := os.WriteFile(script, []byte(step), 0o755); err != nil {
		t.Fatal(err)
	}
	gate := func(modules string) (string, error) {
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", script) // how GitHub runs `shell: bash`
		cmd.Dir = filepath.Dir(module)
		cmd.Env = append(os.Environ(), "MODULES="+modules, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	if out, err := gate(" \n "); err == nil || !strings.Contains(out, "::error::the modules input is empty") {
		t.Errorf("an empty list: %v\n%s", err, out)
	}
	good := filepath.Base(module)
	out, err := gate(good)
	if err != nil || !strings.Contains(out, "::group::go-anything gate "+good) || !strings.Contains(out, "Gate passed.") || !strings.Contains(out, "::endgroup::") {
		t.Errorf("a passing module: %v\n%s", err, out)
	}
	out, err = gate("missing-go\n" + good)
	if err == nil || !strings.Contains(out, "::group::go-anything gate missing-go") ||
		!strings.Contains(out, "::group::go-anything gate "+good) || !strings.Contains(out, "Gate passed.") {
		t.Errorf("a failing module before a passing one: %v\n%s", err, out)
	}
}

// The base input: gate gets it as --base with one --accept-trust-changes per digest, a commit a
// shallow checkout lacks is fetched first, and something that reads as an option is refused.
func TestActionGateStepComparesWithTheBase(t *testing.T) {
	step := actionStep(t, "Gate every module")
	need(t, "git")
	bin, origin := t.TempDir(), t.TempDir()
	// Stands in for go-anything: it prints what it was given.
	if err := os.WriteFile(filepath.Join(bin, "go-anything"), []byte("#!/bin/sh\necho \"args: $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		return strings.TrimSpace(run(t, dir, nil, "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...))
	}
	git(origin, "init", "-q", "-b", "main")
	git(origin, "config", "uploadpack.allowAnySHA1InWant", "true")
	git(origin, "commit", "-q", "--allow-empty", "-m", "one")
	first := git(origin, "rev-parse", "HEAD")
	git(origin, "commit", "-q", "--allow-empty", "-m", "two")
	clone := filepath.Join(t.TempDir(), "clone")
	git("", "clone", "-q", "--depth=1", "file://"+origin, clone)

	gate := func(base, accept string) (string, error) {
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step)
		cmd.Dir = clone
		cmd.Env = append(os.Environ(), "MODULES=go/a-go", "BASE="+base, "ACCEPT="+accept, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := gate("", "abc"); err != nil || !strings.Contains(out, "args: gate -- go/a-go\n") {
		t.Errorf("no base: %v\n%s", err, out)
	}
	if out, err := gate(first, "aa\nbb"); err != nil || !strings.Contains(out, "args: gate --base "+first+" --accept-trust-changes aa --accept-trust-changes bb -- go/a-go\n") {
		t.Errorf("a base to fetch: %v\n%s", err, out)
	}
	if got := git(clone, "cat-file", "-t", first); got != "commit" {
		t.Errorf("the base was not fetched: %s", got)
	}
	if out, err := gate("--upload-pack=x", ""); err == nil || !strings.Contains(out, "::error::the base input must be") || strings.Contains(out, "args:") {
		t.Errorf("an option as the base: %v\n%s", err, out)
	}
	if out, _ := gate("no-such-branch", ""); !strings.Contains(out, "::warning::could not fetch") || !strings.Contains(out, "--base no-such-branch") {
		t.Errorf("a base nobody has: %s", out)
	}
}
