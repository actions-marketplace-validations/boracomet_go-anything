package doctor

// The tests of rust-anything's src/doctor.rs (`#[cfg(test)]`) and tests/doctor.rs that
// doctor_test.go does not carry. The reference's agent setup, MCP server, Android, PHP, Ruby, Java
// and Swift rows belong to later milestones and have no test here; see
// docs/parity/_audit-rules-doctor.md.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The reference's `versions_are_read_from_every_banner`: the banners of the programs doctor and
// the harness read, including the ones of the later milestones' languages.
func TestVersionsAreReadFromEveryBanner(t *testing.T) {
	for _, c := range []struct {
		text string
		want Version
	}{
		{"v24.1.0", Version{24, 1, 0}},
		{"Python 3.12.1", Version{3, 12, 1}},
		{"go version go1.22.3 darwin/arm64", Version{1, 22, 3}},
		{"ruby 2.6.10p210 (2022-04-12 revision 67958) [universal.arm64e-darwin26]", Version{2, 6, 10}},
		{`openjdk version "21.0.8" 2025-07-15`, Version{21, 0, 8}},
		{"javac 17", Version{17, 0, 0}},
		{"PHP 8.3.4 (cli) (built: Mar 12 2024)", Version{8, 3, 4}},
		{"PowerShell 7.7.0", Version{7, 7, 0}},
		{"swift-driver version: 1.168.6 Apple Swift version 6.4.2 (swiftlang-6.4.2.1.9)", Version{6, 4, 2}},
		{"cargo 1.97.0 (abcdef 2026-01-01)", Version{1, 97, 0}},
		{"8.0.100", Version{8, 0, 100}},
		// A part that does not fit 32 bits is not a number: a major then is no version at all, a
		// minor counts as 0 (the reference parses u32).
		{"1.99999999999.3", Version{1, 0, 3}},
	} {
		if got, ok := ParseVersion(c.text); !ok || got != c.want {
			t.Errorf("ParseVersion(%q) = %v, %v; want %v", c.text, got, ok, c.want)
		}
	}
	if _, ok := ParseVersion("no digits"); ok {
		t.Error("a banner with no digits has a version")
	}
	if _, ok := ParseVersion("99999999999.1.1"); ok {
		t.Error("a major that does not fit 32 bits has a version")
	}
	for text, want := range map[string]Version{
		`java version "1.8.0_281"`: {8, 0, 0},
		`openjdk version "17.0.2"`: {17, 0, 2},
		"javac 1.8.0_292":          {8, 0, 0},
		`openjdk version "21.0.8"`: {21, 0, 8},
		`java version "1.7"`:       {7, 0, 0},
	} {
		if got, ok := ParseJavaVersion(text); !ok || got != want {
			t.Errorf("ParseJavaVersion(%q) = %v, %v; want %v", text, got, ok, want)
		}
	}
}

// The reference's `runtimes_are_graded_against_their_minimum`.
func TestRuntimesAreGradedAgainstTheirMinimum(t *testing.T) {
	min := Version{3, 0, 0}
	for _, c := range []struct {
		ran     bool
		version Version
		found   bool
		want    Status
	}{
		{false, Version{}, false, Missing},
		{true, Version{2, 6, 10}, true, Outdated},
		{true, Version{3, 0, 0}, true, OK},
		{true, Version{3, 4, 1}, true, OK},
		{true, Version{}, false, OK}, // a banner with no number is not graded down
	} {
		if got := grade(c.ran, c.version, c.found, min); got != c.want {
			t.Errorf("grade(%+v) = %s, want %s", c, got, c.want)
		}
	}
	if got := grade(true, Version{1, 0, 0}, true, Version{}); got != OK {
		t.Errorf("no minimum: %s", got)
	}
	if !(Version{22, 6, 0}).Less(Version{22, 7, 0}) || (Version{22, 6, 0}).Less(Version{22, 5, 9}) {
		t.Error("Less does not order 22.6.0 after 22.5.9")
	}
}

// The status names are the ones the reference's JSON has, `foreign` included (its agent checks
// report it).
func TestStatusesAreWrittenAsTheReferenceWritesThem(t *testing.T) {
	for status, want := range map[Status]string{OK: `"ok"`, Missing: `"missing"`, Outdated: `"outdated"`, Foreign: `"foreign"`} {
		data, err := json.Marshal(status)
		if err != nil || string(data) != want {
			t.Errorf("%v marshals to %s, %v; want %s", status, data, err, want)
		}
	}
}

// The reference's `only_required_problems_fail_the_report`.
func TestOnlyRequiredProblemsFailTheReport(t *testing.T) {
	check := func(status Status, required bool) Check { return Check{Name: "x", Status: status, Required: required} }
	if r := (Report{Checks: []Check{check(OK, true), check(Missing, false)}}); !r.OK() {
		t.Error("an optional problem failed the report")
	}
	for _, status := range []Status{Missing, Outdated, Foreign} {
		if (Report{Checks: []Check{check(status, true)}}).OK() {
			t.Errorf("a required %s check did not fail the report", status)
		}
	}
	if !(Report{}).OK() {
		t.Error("an empty report fails")
	}
}

// The JSON of a check has `fix` as a string when there is a fix and `null` when there is none: the
// key is always there (the reference's `fix: Option<String>` has no skip).
func TestACheckWritesFixAsNullWhenThereIsNone(t *testing.T) {
	ok, err := json.Marshal(Check{Name: "go", Status: OK, Required: true, Detail: "go1.25"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"go","status":"ok","required":true,"detail":"go1.25","fix":null}`; string(ok) != want {
		t.Errorf("ok check = %s\nwant %s", ok, want)
	}
	bad, err := json.Marshal(Check{Name: "node", Status: Missing, Detail: "none", Fix: "fnm install 24"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"node","status":"missing","required":false,"detail":"none","fix":"fnm install 24"}`; string(bad) != want {
		t.Errorf("missing check = %s\nwant %s", bad, want)
	}
}

// The reference's `install_command_is_doctor_fix_for_a_runtime`: what other areas quote when a
// program they run is old or missing is exactly the fix doctor prints.
func TestInstallCommandIsDoctorsFixForARuntime(t *testing.T) {
	if got, want := installCommand("node", "darwin"), fixFor(nodeRuntime, Outdated, "darwin"); got != want || got == "" {
		t.Errorf("node: %q, want %q", got, want)
	}
	if InstallCommand("cobol") != "" || MissingCommand("cobol") != "" {
		t.Error("a program doctor does not know has a command")
	}
	if min, ok := Minimum("node"); !ok || min != nodeRuntime.minimum || min != (Version{22, 6, 0}) {
		t.Errorf("Minimum(node) = %v, %v", min, ok)
	}
	if _, ok := Minimum("cobol"); ok {
		t.Error("Minimum of an unknown runtime")
	}
	if _, ok := Minimum("cc"); ok {
		t.Error("cc is not graded by version")
	}
	// A missing Go is installed, an old one upgraded: the two differ.
	if missing, outdated := missingCommand("go", "darwin"), installCommand("go", "darwin"); missing != "brew install go" || outdated != "brew upgrade go" {
		t.Errorf("go on macOS: missing %q, outdated %q", missing, outdated)
	}
	// The program is found by the name of its runtime or by its executable, on the platform's own spelling.
	for _, c := range []struct{ program, goos, want string }{
		{"python3", "linux", "sudo apt install python3"},
		{"python", "windows", "winget install Python.Python.3.13"},
		{"python", "linux", "sudo apt install python3"},
		{"python.exe", "windows", "winget install Python.Python.3.13"},
		{"node.exe", "windows", "winget install OpenJS.NodeJS"},
		{"cc", "darwin", "xcode-select --install"},
		{"cc", "linux", "sudo apt install build-essential"},
	} {
		if got := missingCommand(c.program, c.goos); got != c.want {
			t.Errorf("missingCommand(%q, %q) = %q, want %q", c.program, c.goos, got, c.want)
		}
	}
	if got := missingCommand("go", "linux"); !strings.Contains(got, "https://go.dev/dl/") {
		t.Errorf("go on Linux: %q", got)
	}
}

// The reference's `macos_fixes_for_versioned_formulas_put_the_command_on_path`: python@3.13 links
// only `python3.13` and node@24 is keg-only, so installing them leaves the command doctor looks for
// missing unless the fix also puts it on PATH.
func TestMacOSFixesForVersionedFormulasPutTheCommandOnPath(t *testing.T) {
	for _, c := range []struct {
		spec    runtimeSpec
		formula string
		bin     string
	}{
		{nodeRuntime, "node@24", "/bin"},
		{pythonRuntime, "python@3.13", "/libexec/bin"},
	} {
		command := c.spec.fix[0]
		if !strings.HasPrefix(command, "brew install "+c.formula+" && export PATH=") {
			t.Errorf("%s: %s", c.spec.name, command)
		}
		if !strings.Contains(command, "$(brew --prefix "+c.formula+")"+c.bin+":$PATH") {
			t.Errorf("%s: %s", c.spec.name, command)
		}
	}
	// An unversioned formula is linked by Homebrew and needs no export.
	if goRuntime.fix[0] != "brew install go" {
		t.Errorf("go on macOS: %q", goRuntime.fix[0])
	}
}

// The reference's `fixes_follow_the_platform`, for the C compiler: a command per platform.
func TestTheCCompilerFixFollowsThePlatform(t *testing.T) {
	cc := func(goos string) string { return fixFor(ccRuntime, Missing, goos) }
	if got := cc("darwin"); got != "xcode-select --install" {
		t.Errorf("macOS: %q", got)
	}
	if got := cc("linux"); got != "sudo apt install build-essential" {
		t.Errorf("Linux: %q", got)
	}
	if got := cc("windows"); got == "" || strings.Contains(got, "xcode-select") || strings.Contains(got, "apt") {
		t.Errorf("Windows: %q", got)
	}
	// The cgo check gives the same fix, and a machine that has the compiler gives none.
	m := healthy()
	m.answers["go build -o cgo-check main.go"] = answer{err: os.ErrNotExist}
	for _, goos := range []string{"darwin", "linux", "windows"} {
		if got := check(t, Run(m, goos), "cgo").Fix; got != cc(goos) {
			t.Errorf("cgo fix on %s = %q, want %q", goos, got, cc(goos))
		}
	}
}

// The reference's `windows_fixes_need_no_unix_shell`: a fix printed for Windows is not piped into `sh`.
func TestWindowsFixesNeedNoUnixShell(t *testing.T) {
	for _, r := range runtimes {
		for _, status := range []Status{Missing, Outdated} {
			if fix := fixFor(*r, status, "windows"); fix == "" || strings.Contains(fix, "| sh") {
				t.Errorf("%s (%s): %q", r.name, status, fix)
			}
		}
	}
}

// The reference's `fixes_of_several_lines_line_up`: the second line of a fix starts under the first.
func TestFixesOfSeveralLinesLineUp(t *testing.T) {
	out := Text(Report{Checks: []Check{{Name: "go", Status: Missing, Required: true, Detail: "not found", Fix: "first\nsecond"}}})
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(strings.TrimLeft(lines[1], " "), "fix: first") {
		t.Fatalf("no fix line:\n%s", out)
	}
	if a, b := strings.Index(lines[1], "first"), strings.Index(lines[2], "second"); a < 0 || a != b {
		t.Errorf("first at %d, second at %d:\n%s", a, b, out)
	}
	// A fix that ends in a newline has no empty last line.
	out = Text(Report{Checks: []Check{{Name: "go", Status: Missing, Required: true, Detail: "x", Fix: "only\n"}}})
	if strings.Count(out, "fix:") != 1 || strings.Contains(out, "      \n") {
		t.Errorf("text:\n%s", out)
	}
}

// What the reference's `php_requires_the_ffi_extension_and_stays_optional` says about a runtime
// that is old: it is `outdated`, its detail names the minimum, it has a fix, and it stays optional.
func TestAnOldOptionalRuntimeIsOutdatedAndStaysOptional(t *testing.T) {
	m := healthy()
	m.answers["python3 --version"] = answer{out: "Python 3.7.9"}
	m.answers["node --version"] = answer{out: "v20.11.0"}
	r := Run(m, "linux")
	for name, want := range map[string]string{"python3": "needs 3.9+", "node": "needs 22.6+"} {
		c := check(t, r, name)
		if c.Status != Outdated || c.Required || !strings.Contains(c.Detail, want) || c.Fix == "" {
			t.Errorf("%s = %+v", name, c)
		}
	}
	if !r.OK() {
		t.Errorf("an old optional runtime failed the report:\n%s", Text(r))
	}
	if !strings.Contains(Text(r), "needs 3.9+ (optional)") {
		t.Errorf("text does not mark it optional:\n%s", Text(r))
	}
}

// The reference's `install_md_names_the_runtime_minimums_doctor_checks`: docs/install.md must not
// promise an older version than doctor accepts, or leave a checked one out.
func TestInstallMdNamesTheRuntimeMinimumsDoctorChecks(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "install.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Join(strings.Fields(string(data)), " ")
	for _, r := range runtimes {
		if r.minimum == (Version{}) {
			continue
		}
		known := map[string]bool{"go": true}
		for _, n := range runtimeNames() {
			known[n] = true
		}
		if !known[r.name] {
			t.Errorf("add %s to this test and to docs/install.md", r.name)
		}
	}
	checked := []struct{ name, label string }{{"go", "Go"}}
	for _, n := range runtimeNames() {
		checked = append(checked, struct{ name, label string }{n, "`doctor` expects"})
	}
	for _, c := range checked {
		min, ok := Minimum(c.name)
		if !ok {
			t.Fatalf("no minimum for %s", c.name)
		}
		version := formatMinimum(min)
		want := c.label + " " + version + " or newer"
		if c.name == "go" {
			want = "**Go " + version + " or newer, required.**"
		}
		if !strings.Contains(doc, want) {
			t.Errorf("docs/install.md should say %q, as doctor does", want)
		}
	}
	for _, name := range []string{"staticcheck", "govulncheck", "gofmt"} {
		if !strings.Contains(doc, name) {
			t.Errorf("docs/install.md should name %s", name)
		}
	}
}

// formatMinimum writes a minimum as the docs do: `22.6`, or `3.9`; a zero minor leaves `3`.
func formatMinimum(v Version) string {
	if v.Minor == 0 {
		return strconv.Itoa(v.Major)
	}
	return strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor)
}

// The reference's `doctor_reports_whether_php_has_the_ffi_extension` runs the real binary with
// scripts standing in for the programs on PATH. This is the same with the real runner: a script
// for each program doctor probes, nothing else on PATH. It shows the real runner reads a banner,
// an old optional runtime does not fail the report, a missing required tool does, and the
// text marks the optional ones.
func TestTheRealRunnerAgainstScriptsOnPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in programs are shell scripts")
	}
	bin := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// `go build -o NAME` writes a program that exits 0, so the cgo check builds and runs it.
	write("go", `case "$1" in
version) echo "go version go1.25.0 linux/amd64";;
env) case "$2" in CGO_ENABLED) echo 1;; CC) echo cc;; esac;;
build) printf '#!/bin/sh\nexit 0\n' > "$3"; /bin/chmod +x "$3";;
esac
`)
	write("gofmt", "exit 0\n")
	write("python3", "echo 'Python 3.7.9'\n")
	write("node", "echo 'v22.6.0'\n")
	t.Setenv("PATH", bin)

	r := Run(ExecRunner{}, runtime.GOOS)
	if !r.OK() {
		t.Fatalf("an old optional runtime failed the report:\n%s", Text(r))
	}
	byName := map[string]Check{}
	for _, c := range r.Checks {
		byName[c.Name] = c
	}
	for name, status := range map[string]Status{"go": OK, "gofmt": OK, "cgo": OK, "python3": Outdated, "node": OK, "staticcheck": Missing, "govulncheck": Missing} {
		if byName[name].Status != status {
			t.Errorf("%s = %+v, want %s", name, byName[name], status)
		}
	}
	if !strings.Contains(byName["python3"].Detail, "Python 3.7.9; go-anything needs 3.9+") || byName["python3"].Fix == "" {
		t.Errorf("python3 = %+v", byName["python3"])
	}
	if text := Text(r); !strings.Contains(text, "needs 3.9+ (optional)") {
		t.Errorf("text:\n%s", text)
	}

	// Without Go on PATH the report fails, and cgo says to install Go first.
	if err := os.Remove(filepath.Join(bin, "go")); err != nil {
		t.Fatal(err)
	}
	r = Run(ExecRunner{}, runtime.GOOS)
	if r.OK() {
		t.Fatalf("a report without Go passed:\n%s", Text(r))
	}
	got := map[string]Check{}
	for _, c := range r.Checks {
		got[c.Name] = c
	}
	if got["go"].Status != Missing || got["cgo"].Status != Missing || !reflect.DeepEqual(got["cgo"].Fix, "install Go first (see go above)") {
		t.Errorf("go = %+v, cgo = %+v", got["go"], got["cgo"])
	}
}
