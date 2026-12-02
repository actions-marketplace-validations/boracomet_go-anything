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
abort 'inputs: ' + a['inputs'].keys.inspect unless a['inputs'].keys == ['modules', 'version']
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
