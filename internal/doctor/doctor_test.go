package doctor

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeMachine answers the programs doctor runs. A call is keyed by the program's base name and
// its arguments; a key with no answer did not run, as a missing program does not.
type fakeMachine struct {
	answers map[string]answer
	paths   map[string]string // LookPath answers; a missing name is not on PATH
	calls   []call
}

type answer struct {
	out string
	err error
}

type call struct {
	dir     string
	env     []string
	program string
	args    []string
}

func key(program string, args ...string) string {
	return strings.Join(append([]string{filepath.Base(program)}, args...), " ")
}

func (m *fakeMachine) Run(dir string, env []string, program string, args ...string) (string, error) {
	m.calls = append(m.calls, call{dir: dir, env: env, program: program, args: args})
	if a, ok := m.answers[key(program, args...)]; ok {
		return a.out, a.err
	}
	return "", errors.New("not found")
}

func (m *fakeMachine) LookPath(program string) (string, error) {
	if p, ok := m.paths[program]; ok {
		return p, nil
	}
	return "", errors.New("not found")
}

// fakeAndroid stands in an installed NDK and SDK for the Android rows.
func fakeAndroid(t *testing.T) {
	ndk, tools := findNDK, findSDKTools
	findNDK = func() (string, error) { return "/sdk/ndk/28.0.1", nil }
	findSDKTools = func() (string, string, error) {
		return "/sdk/build-tools/35.0.0/d8", "/sdk/platforms/android-35/android.jar", nil
	}
	t.Cleanup(func() { findNDK, findSDKTools = ndk, tools })
}

// healthy is a machine with everything in place, the optional tools included.
func healthy() *fakeMachine {
	m := &fakeMachine{
		answers: map[string]answer{
			"go version":                    {out: "go version go1.27.4 darwin/arm64"},
			"go env CGO_ENABLED":            {out: "1"},
			"go env CC":                     {out: "clang"},
			"go build -o cgo-check main.go": {},
			"cgo-check":                     {},
			"python3 --version":             {out: "Python 3.14.7"},
			"node --version":                {out: "v26.8.1"},
			"adb version":                   {out: "Android Debug Bridge version 1.0.41"},
		},
		paths: map[string]string{
			"gofmt":       "/usr/local/go/bin/gofmt",
			"staticcheck": "/Users/me/go/bin/staticcheck",
			"govulncheck": "/Users/me/go/bin/govulncheck",
			"claude":      "/usr/local/bin/claude",
			"codex":       "/usr/local/bin/codex",
			"adb":         "/sdk/platform-tools/adb",
		},
	}
	// Every other registered language's runtime answers with its minimum version, on every
	// platform, so the machine stays healthy as languages register theirs.
	for _, l := range Tools.Languages() {
		spec, _ := Tools.Lookup(l)
		args := " " + strings.Join(spec.args, " ")
		if _, ok := m.answers[spec.program("darwin")+args]; ok {
			continue
		}
		for _, goos := range []string{"darwin", "linux", "windows"} {
			m.answers[spec.program(goos)+args] = answer{out: spec.name + " " + spec.minimum.String()}
		}
	}
	return m
}

// runtimeNames are the names of the registered languages' runtimes, in the order doctor checks them.
func runtimeNames() []string {
	var out []string
	for _, l := range Tools.Languages() {
		spec, _ := Tools.Lookup(l)
		out = append(out, spec.name)
	}
	return out
}

// check finds one check of a report by name.
func check(t *testing.T, r Report, name string) Check {
	t.Helper()
	for _, c := range r.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %s check in %+v", name, r.Checks)
	return Check{}
}

func TestParseVersion(t *testing.T) {
	cases := []struct {
		text string
		want Version
		ok   bool
	}{
		{"go version go1.27.4 darwin/arm64", Version{1, 27, 4}, true},
		{"go version go1.25rc1 linux/amd64", Version{1, 25, 0}, true},
		{"v26.8.1", Version{26, 8, 1}, true},
		{"Python 3.14.7", Version{3, 14, 7}, true},
		{"Python 3", Version{3, 0, 0}, true},
		{"no number here", Version{}, false},
	}
	for _, c := range cases {
		got, ok := ParseVersion(c.text)
		if ok != c.ok || got != c.want {
			t.Errorf("ParseVersion(%q) = %v, %v; want %v, %v", c.text, got, ok, c.want, c.ok)
		}
	}
}

func TestGrade(t *testing.T) {
	min := Version{1, 25, 0}
	if got := grade(false, Version{}, false, min); got != Missing {
		t.Errorf("did not run: %s", got)
	}
	if got := grade(true, Version{1, 24, 9}, true, min); got != Outdated {
		t.Errorf("1.24.9 against 1.25.0: %s", got)
	}
	if got := grade(true, Version{1, 25, 0}, true, min); got != OK {
		t.Errorf("1.25.0 against 1.25.0: %s", got)
	}
	if got := grade(true, Version{}, false, min); got != OK {
		t.Errorf("a banner with no version is not graded down: %s", got)
	}
}

func TestHealthyMachinePasses(t *testing.T) {
	fakeAndroid(t)
	r := Run(healthy(), "darwin")
	if !r.OK() {
		t.Fatalf("report not OK:\n%s", Text(r))
	}
	for _, c := range r.Checks {
		if c.Status != OK {
			t.Errorf("%s: %s, want ok", c.Name, c.Status)
		}
		if c.Fix != "" {
			t.Errorf("%s has a fix though it is ok: %q", c.Name, c.Fix)
		}
	}
	if want := append(append([]string{"go", "gofmt", "cgo"}, runtimeNames()...), "Android NDK", "Android adb", "Android build-tools", "staticcheck", "govulncheck", "claude CLI", "codex CLI"); !reflect.DeepEqual(names(r), want) {
		t.Errorf("checks = %v, want %v", names(r), want)
	}
}

func names(r Report) []string {
	var out []string
	for _, c := range r.Checks {
		out = append(out, c.Name)
	}
	return out
}

func TestMissingGoIsRequiredAndFixedPerPlatform(t *testing.T) {
	m := healthy()
	delete(m.answers, "go version")
	r := Run(m, "darwin")
	goCheck := check(t, r, "go")
	if goCheck.Status != Missing || !goCheck.Required || goCheck.Fix != "brew install go" {
		t.Errorf("go on macOS = %+v", goCheck)
	}
	if r.OK() {
		t.Error("a report without Go passed")
	}
	if fix := check(t, Run(m, "windows"), "go").Fix; fix != "winget install GoLang.Go" {
		t.Errorf("go fix on Windows = %q", fix)
	}
}

func TestOldGoIsOutdatedAndNamesTheMinimum(t *testing.T) {
	m := healthy()
	m.answers["go version"] = answer{out: "go version go1.24.9 linux/amd64"}
	goCheck := check(t, Run(m, "darwin"), "go")
	if goCheck.Status != Outdated || !goCheck.Required {
		t.Fatalf("go 1.24.9 = %+v", goCheck)
	}
	if !strings.Contains(goCheck.Detail, "needs 1.25+") {
		t.Errorf("detail = %q", goCheck.Detail)
	}
	if goCheck.Fix != "brew upgrade go" {
		t.Errorf("fix = %q", goCheck.Fix)
	}
}

func TestMissingGofmtFails(t *testing.T) {
	m := healthy()
	delete(m.paths, "gofmt")
	r := Run(m, "darwin")
	c := check(t, r, "gofmt")
	if c.Status != Missing || !c.Required || !strings.Contains(c.Fix, "GOROOT") {
		t.Errorf("gofmt = %+v", c)
	}
	if r.OK() {
		t.Error("a report without gofmt passed")
	}
}

func TestCgoOffIsMissingWithItsFix(t *testing.T) {
	m := healthy()
	m.answers["go env CGO_ENABLED"] = answer{out: "0"}
	c := check(t, Run(m, "darwin"), "cgo")
	if c.Status != Missing || !c.Required || c.Fix != "go env -w CGO_ENABLED=1" {
		t.Errorf("cgo = %+v", c)
	}
	for _, call := range m.calls {
		if call.program == "go" && len(call.args) > 0 && call.args[0] == "build" {
			t.Errorf("doctor built a cgo program with cgo off: %+v", call)
		}
	}
}

func TestCgoProgramIsBuiltWithCgoAndRun(t *testing.T) {
	m := healthy()
	if c := check(t, Run(m, "darwin"), "cgo"); c.Status != OK {
		t.Fatalf("cgo = %+v", c)
	}
	var built, ran bool
	for _, call := range m.calls {
		if call.program == "go" && len(call.args) > 0 && call.args[0] == "build" {
			built = true
			if !reflect.DeepEqual(call.env, []string{"CGO_ENABLED=1"}) {
				t.Errorf("build env = %q", call.env)
			}
			if call.dir == "" {
				t.Error("the cgo program was built in the current folder")
			}
		}
		if filepath.Base(call.program) == "cgo-check" {
			ran = true
			if call.dir == "" {
				t.Error("the cgo program ran from the current folder")
			}
		}
	}
	if !built || !ran {
		t.Errorf("built = %v, ran = %v", built, ran)
	}
}

func TestCgoWithoutACompilerIsMissingWithTheCompilerFix(t *testing.T) {
	m := healthy()
	m.answers["go build -o cgo-check main.go"] = answer{err: errors.New("gcc: command not found")}
	c := check(t, Run(m, "darwin"), "cgo")
	if c.Status != Missing || !c.Required {
		t.Fatalf("cgo = %+v", c)
	}
	if !strings.Contains(c.Detail, "did not build") || !strings.Contains(c.Fix, "xcode-select") {
		t.Errorf("cgo = %+v", c)
	}
	if strings.Contains(Run(m, "windows").Checks[2].Fix, "xcode-select") {
		t.Error("the macOS fix was given on Windows")
	}
}

func TestOptionalToolsNeverFailTheReport(t *testing.T) {
	m := healthy()
	delete(m.answers, "python3 --version")
	delete(m.answers, "node --version")
	delete(m.paths, "staticcheck")
	delete(m.paths, "govulncheck")
	r := Run(m, "darwin")
	if !r.OK() {
		t.Fatalf("optional tools failed the report:\n%s", Text(r))
	}
	for _, name := range []string{"python3", "node", "staticcheck", "govulncheck"} {
		c := check(t, r, name)
		if c.Required || c.Status != Missing || c.Fix == "" {
			t.Errorf("%s = %+v", name, c)
		}
	}
	if !strings.Contains(check(t, r, "staticcheck").Fix, "go install honnef.co/go/tools/cmd/staticcheck@latest") {
		t.Errorf("staticcheck fix = %q", check(t, r, "staticcheck").Fix)
	}
	if !strings.Contains(Text(r), "staticcheck") || !strings.Contains(Text(r), "(optional)") {
		t.Errorf("text does not mark the optional tools:\n%s", Text(r))
	}
}

func TestPythonIsCalledPythonOnWindows(t *testing.T) {
	m := healthy()
	m.answers["python --version"] = answer{out: "Python 3.13.0"}
	delete(m.answers, "python3 --version")
	c := check(t, Run(m, "windows"), "python3")
	if c.Status != OK {
		t.Errorf("python3 on Windows = %+v", c)
	}
}

func TestTextLinesUpTheFixes(t *testing.T) {
	m := healthy()
	m.answers["go env CGO_ENABLED"] = answer{out: "0"}
	text := Text(Run(m, "darwin"))
	if !strings.Contains(text, "fix: go env -w CGO_ENABLED=1") {
		t.Errorf("no fix line in:\n%s", text)
	}
	if !strings.HasSuffix(text, "Run the fix commands above.\n") {
		t.Errorf("the summary does not say what to do:\n%s", text)
	}
}

func TestMultiLineFixesAreEachPrinted(t *testing.T) {
	m := healthy()
	delete(m.paths, "staticcheck")
	text := Text(Run(m, "darwin"))
	if !strings.Contains(text, "GOPATH") || !strings.Contains(text, "fix:") {
		t.Errorf("the second line of the fix is missing:\n%s", text)
	}
}

func TestFixesFollowThePlatform(t *testing.T) {
	m := &fakeMachine{answers: map[string]answer{}, paths: map[string]string{}}
	darwin := Run(m, "darwin")
	linux := Run(m, "linux")
	if check(t, darwin, "python3").Fix == check(t, linux, "python3").Fix {
		t.Error("the python3 fix is the same on macOS and Linux")
	}
	if got := check(t, linux, "python3").Fix; got != "sudo apt install python3" {
		t.Errorf("python3 on Linux = %q", got)
	}
	if got := check(t, linux, "go").Fix; !strings.Contains(got, "https://go.dev/dl/") {
		t.Errorf("go on Linux = %q", got)
	}
}

// rust-anything's `adb_is_a_row_of_its_own_and_never_required`.
func TestADBIsARowOfItsOwnAndNeverRequired(t *testing.T) {
	c := androidADB(ExecRunner{})
	if c.Name != "Android adb" || c.Required {
		t.Fatalf("%+v", c)
	}
	if c.Status != OK && !strings.Contains(c.Fix, "platform-tools") {
		t.Fatalf("a missing adb names the package that installs it: %q", c.Fix)
	}
}

// rust-anything's `missing_build_tools_name_the_sdkmanager_fix`.
func TestMissingBuildToolsNameTheSdkmanagerFix(t *testing.T) {
	c := buildToolsCheck("", "", errors.New("no d8 in the SDK's build-tools"))
	if c.Name != "Android build-tools" || c.Required || c.Status != Missing || !strings.Contains(c.Detail, "no d8") {
		t.Fatalf("%+v", c)
	}
	if c.Fix != `sdkmanager "build-tools;35.0.0" "platforms;android-35"` {
		t.Fatalf("fix command must be directly executable in Bash: %q", c.Fix)
	}
}

// With JAVA_TOOL_OPTIONS set, a JVM tool prints "Picked up JAVA_TOOL_OPTIONS: ..." before its
// banner; behind a proxy its first number (127) is not the tool's version.
func TestAJVMOptionsNoteIsNotTheVersion(t *testing.T) {
	for _, banner := range []string{
		"Picked up JAVA_TOOL_OPTIONS: -Dhttps.proxyHost=127.0.0.1\ninfo: kotlinc-jvm 1.8.0 (JRE 21)",
		"Picked up _JAVA_OPTIONS: -Dhttp.proxyPort=8080\nNOTE: Picked up JDK_JAVA_OPTIONS: -Xmx99g\ninfo: kotlinc-jvm 1.8.0 (JRE 21)",
	} {
		m := healthy()
		m.answers["kotlinc -version"] = answer{out: banner}
		c := runtimeCheck(m, "darwin", kotlinRuntime)
		if c.Status != Outdated || !strings.HasPrefix(c.Detail, "info: kotlinc-jvm 1.8.0") {
			t.Errorf("%q: %v %q", banner, c.Status, c.Detail)
		}
	}
	if got := bannerLine("Picked up JAVA_TOOL_OPTIONS: -Dx=1\n"); got != "" {
		t.Errorf("a banner of only the note: %q", got)
	}
}

// 5.3.2: `doctor` has optional rows for the claude and codex command lines, with their install
// commands, since an agent's settings folder alone does not let `go --agent claude` start it.
func TestParity62PostDoctorChecksTheAgentCommandLines(t *testing.T) {
	fakeAndroid(t)
	m := healthy()
	delete(m.paths, "claude")
	r := Run(m, "darwin")
	c := check(t, r, "claude CLI")
	if c.Status != Missing || c.Required || !strings.Contains(c.Fix, "npm install -g @anthropic-ai/claude-code") {
		t.Errorf("claude CLI: %+v", c)
	}
	if !r.OK() {
		t.Errorf("a missing optional CLI fails the report:\n%s", Text(r))
	}
	if c := check(t, r, "codex CLI"); c.Status != OK {
		t.Errorf("codex CLI: %+v", c)
	}
}
