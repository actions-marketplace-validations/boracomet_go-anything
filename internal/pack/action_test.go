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
	summary := filepath.Join(t.TempDir(), "summary.md")
	gate := func(modules string) (string, error) {
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", script) // how GitHub runs `shell: bash`
		cmd.Dir = filepath.Dir(module)
		cmd.Env = append(os.Environ(), "MODULES="+modules, "GITHUB_STEP_SUMMARY="+summary, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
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
	page, err := os.ReadFile(summary)
	if err != nil || !strings.Contains(string(page), "### Go port `") || !strings.Contains(string(page), "**Gate passed.**") {
		t.Errorf("the job summary: %v\n%s", err, page)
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

// actionWith runs the gate step with a go-anything that prints help for `gate --help` and
// otherwise runs body.
func actionWith(t *testing.T, help, body string) func(env ...string) (string, error) {
	t.Helper()
	step := actionStep(t, "Gate every module")
	dir := t.TempDir()
	files := map[string]string{
		"step.sh":         step,
		"bin/go-anything": "#!/bin/sh\nif [ \"$2\" = --help ]; then echo '" + help + "'; exit 0; fi\n" + body + "\n",
	}
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return func(env ...string) (string, error) {
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", filepath.Join(dir, "step.sh"))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
}

// The gate gets the job summary as its --summary-file; a pinned older go-anything, which has no
// such option, is run without it, and so is a runner that names no summary.
func TestActionWritesTheJobSummaryWhereTheVersionCan(t *testing.T) {
	const echo = `echo "args:$*"`
	summary := filepath.Join(t.TempDir(), "summary.md")
	for _, c := range []struct{ name, help, env, want string }{
		{"this version", "--json  --summary-file string", summary, "args:gate --summary-file " + summary + " -- go/a-go"},
		{"an older version", "--json  --junit string", summary, "args:gate -- go/a-go"},
		{"no summary", "--json  --summary-file string", "", "args:gate -- go/a-go"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := actionWith(t, c.help, echo)("MODULES=go/a-go", "GITHUB_STEP_SUMMARY="+c.env)
			if err != nil || !strings.Contains(out, c.want+"\n") {
				t.Errorf("want %q: %v\n%s", c.want, err, out)
			}
			if note := strings.Contains(out, "so the job summary stays empty"); note != (c.name == "an older version") {
				t.Errorf("the note about the summary: %v\n%s", note, out)
			}
		})
	}
}

// Text of the port reaches the log: the runner takes no command from it, and the port's tests do
// not see the files a step hands the runner variables through.
func TestActionKeepsThePortAwayFromTheRunner(t *testing.T) {
	out, err := actionWith(t, "--summary-file", `echo "::set-output name=x::y"; echo "env:[$GITHUB_ENV$GITHUB_PATH$GITHUB_OUTPUT$GITHUB_STATE$GITHUB_STEP_SUMMARY]"; exit 1`)(
		"MODULES=go/a-go go/b-go", "GITHUB_ENV=e", "GITHUB_PATH=p", "GITHUB_OUTPUT=o", "GITHUB_STATE=s", "GITHUB_STEP_SUMMARY=m")
	if err == nil {
		t.Errorf("both modules failed and the step passed:\n%s", out)
	}
	if strings.Count(out, "env:[]") != 2 {
		t.Errorf("the gate sees the runner's files:\n%s", out)
	}
	stopped := ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "::stop-commands::"):
			stopped = strings.TrimPrefix(line, "::stop-commands::")
			if len(stopped) != 32 {
				t.Errorf("the word that resumes commands is %q", stopped)
			}
		case line == "::"+stopped+"::":
			stopped = ""
		case strings.HasPrefix(line, "::set-output") && stopped == "":
			t.Errorf("the runner reads a command the port printed:\n%s", out)
		}
	}
	if stopped != "" || strings.Count(out, "::endgroup::") != 2 {
		t.Errorf("commands are not read again after the gate:\n%s", out)
	}
}
