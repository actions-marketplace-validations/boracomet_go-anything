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

// gatedModule is a ported Python unit recorded here, with this machine's Python: gate asks the
// original its recorded inputs again, so a recording made with another version of it (the demos')
// passes only where the two versions answer alike.
func gatedModule(t *testing.T, exe string) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	repo := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("pyproject.toml", "[project]\nname = \"slug\"\nversion = \"0.1.0\"\n")
	put("slug.py", "def slug(text: str) -> str:\n    return \"/p/\" + text.replace(\" \", \"-\")\n")
	run(t, repo, nil, exe, "bridge", ".", "slug.py", "--name", "slug-go", "--out", "go/slug-go")
	run(t, repo, nil, exe, "record", "go/slug-go", "--cases", "40")
	put("go/slug-go/port/port.go", "package port\n\nimport \"strings\"\n\nfunc Slug(text string) (string, error) {\n"+
		"\treturn \"/p/\" + strings.ReplaceAll(text, \" \", \"-\"), nil\n}\n")
	return filepath.Join(repo, "go", "slug-go")
}

// The gate step runs with this tree's go-anything on a module that passes: an empty list is
// refused, every module is gated in its own group even after one fails, and the step fails when
// any module fails.
func TestActionGateStep(t *testing.T) {
	step := actionStep(t, "Gate every module")
	bin := t.TempDir()
	run(t, "", nil, "go", "build", "-o", filepath.Join(bin, "go-anything"), filepath.Join("..", "..", "cmd", "go-anything"))
	module := gatedModule(t, filepath.Join(bin, "go-anything"))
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
