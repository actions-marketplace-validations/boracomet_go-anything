// Package doctor checks the tools a port needs on this machine, and says the command that fixes
// each problem: `go-anything doctor`.
//
// This is the M1 subset of rust-anything's src/doctor.rs. It checks the Go toolchain, gofmt, a
// working C compiler for cgo, python3 and node (for running the original), and reports staticcheck
// and govulncheck as optional. The agent setup and the MCP server come with later milestones.
//
// Language runtimes are optional: each matters only for the languages being ported. Go, gofmt and
// cgo are required, because every port module is built with cgo.
package doctor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/boracomet/go-anything/internal/core"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Status is the state of one check.
type Status string

const (
	OK       Status = "ok"
	Missing  Status = "missing"
	Outdated Status = "outdated"
	// Foreign is for something named go-anything that is there but is not ours: an agent's MCP
	// entry or skill (M3). No M1 check reports it; it is here because the report's status set is
	// part of `doctor --json`.
	Foreign Status = "foreign"
)

// Check is one line of the report.
type Check struct {
	Name     string `json:"name"`
	Status   Status `json:"status"`
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix"` // the command or commands that fix it, one per line; "" when ok
}

// MarshalJSON writes `"fix": null` when there is no fix, as rust-anything does: every check has
// the key, and it is a string exactly when the check is not ok.
func (c Check) MarshalJSON() ([]byte, error) {
	out := struct {
		Name     string  `json:"name"`
		Status   Status  `json:"status"`
		Required bool    `json:"required"`
		Detail   string  `json:"detail"`
		Fix      *string `json:"fix"`
	}{c.Name, c.Status, c.Required, c.Detail, nil}
	if c.Fix != "" {
		out.Fix = &c.Fix
	}
	// `&&` in a fix stays as written, as in the reference (and as `doctor` prints it as text).
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// Report is what `doctor` prints.
type Report struct {
	Checks []Check `json:"checks"`
}

// MarshalJSON adds the top-level `ok`, the same answer as the exit status (upstream #1262).
func (r Report) MarshalJSON() ([]byte, error) {
	checks := r.Checks
	if checks == nil {
		checks = []Check{}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		Checks []Check `json:"checks"`
		OK     bool    `json:"ok"`
	}{checks, r.OK()}); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// failedRequired names the required checks that are not ok, and says whether any is there but
// outdated or not ours (then "not in place", since installing what you have would not help).
func (r Report) failedRequired() (names []string, present bool) {
	for _, c := range r.Checks {
		if c.Required && c.Status != OK {
			names = append(names, c.Name)
			if c.Status == Outdated || c.Status == Foreign {
				present = true
			}
		}
	}
	return names, present
}

// OK reports whether every required check passed. Optional checks never fail a report.
func (r Report) OK() bool {
	for _, c := range r.Checks {
		if c.Required && c.Status != OK {
			return false
		}
	}
	return true
}

// Version is a major.minor.patch version. A missing minor or patch counts as 0.
type Version struct{ Major, Minor, Patch int }

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Less reports whether v is an older version than w.
func (v Version) Less(w Version) bool {
	if v.Major != w.Major {
		return v.Major < w.Major
	}
	if v.Minor != w.Minor {
		return v.Minor < w.Minor
	}
	return v.Patch < w.Patch
}

// ParseVersion reads the first `N[.N[.N]]` in a version banner: `go version go1.25.0 darwin/arm64`,
// `v24.1.0`, `Python 3.13.1`, `ruby 2.6.10p210`, `openjdk version "21.0.2"`. A Swift banner reads
// from `Swift version`, after the driver's own version. It reports false when the text holds no
// number.
func ParseVersion(text string) (Version, bool) {
	if i := strings.Index(text, "Swift version "); i >= 0 {
		text = text[i:]
	}
	start := strings.IndexFunc(text, isDigit)
	if start < 0 {
		return Version{}, false
	}
	rest := text[start:]
	end := 0
	for end < len(rest) && (isDigit(rune(rest[end])) || rest[end] == '.') {
		end++
	}
	parts := strings.Split(rest[:end], ".")
	// A part that does not fit 32 bits does not read as a number, as with the reference's u32.
	major64, err := strconv.ParseUint(parts[0], 10, 32)
	major := int(major64)
	if err != nil {
		return Version{}, false
	}
	// As in rust-anything: a minor or patch that does not read as a number counts as 0.
	number := func(i int) int {
		if i >= len(parts) {
			return 0
		}
		n, err := strconv.ParseUint(parts[i], 10, 32)
		if err != nil {
			return 0
		}
		return int(n)
	}
	return Version{Major: major, Minor: number(1), Patch: number(2)}, true
}

// ParseJavaVersion is ParseVersion for Java, reading the old `1.8.0` scheme as 8.
func ParseJavaVersion(text string) (Version, bool) {
	v, ok := ParseVersion(text)
	if ok && v.Major == 1 {
		v = Version{Major: v.Minor, Minor: v.Patch}
	}
	return v, ok
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// grade gives a runtime's status from whether it ran, its version and the oldest version that works.
func grade(ran bool, version Version, found bool, minimum Version) Status {
	switch {
	case !ran:
		return Missing
	case found && version.Less(minimum):
		return Outdated
	default:
		return OK
	}
}

// Run checks this machine through r. goos is the platform the fixes are written for
// (runtime.GOOS in the command; tests pass another to check the other fixes).
func Run(r Runner, goos string) Report {
	return Report{Checks: append([]Check{
		goCheck(r, goos),
		gofmtCheck(r, goos),
		cgoCheck(r, goos),
	}, append(languageChecks(r, goos),
		append(androidChecks(r),
			optionalTool(r, "staticcheck", "honnef.co/go/tools/cmd/staticcheck@latest"),
			optionalTool(r, "govulncheck", "golang.org/x/vuln/cmd/govulncheck@latest"),
			agentCLI(r, "claude CLI", "claude", "npm install -g @anthropic-ai/claude-code"),
			agentCLI(r, "codex CLI", "codex", "npm install -g @openai/codex"))...)...)}
}

// languageChecks check the runtime of every registered language, in the order of their names.
func languageChecks(r Runner, goos string) []Check {
	var out []Check
	for _, l := range Tools.Languages() {
		spec, _ := Tools.Lookup(l)
		out = append(out, runtimeCheck(r, goos, *spec))
	}
	return out
}

// Tools are the runtimes a language needs to record and diff its originals (python3, node),
// each registered from an init function in the language's own file (python.go, ts.go). A
// language's runtime is optional: it matters only when that language is ported.
var Tools = core.NewRegistry[*runtimeSpec](core.StepDoctor, nil)

// registerTool registers a language's runtime and makes it one doctor knows how to install.
func registerTool(l core.Lang, spec *runtimeSpec) {
	Tools.Register(l, spec)
	runtimes = append(runtimes, spec)
}

// Host runs Run on this machine. In a repository with a Laravel Go front door (go/app requires
// go.laravel.com) it adds an information row with the pinned and latest release, never a failure.
func Host() Report {
	report := Run(ExecRunner{}, runtime.GOOS)
	if wd, err := os.Getwd(); err == nil {
		if check, ok := LaravelGoCheck(wd, nil); ok {
			report.Checks = append(report.Checks, check)
		}
	}
	return report
}

// platformIndex picks the fix for a platform: macOS, Windows, anything else.
func platformIndex(goos string) int {
	switch goos {
	case "darwin":
		return 0
	case "windows":
		return 1
	default:
		return 2
	}
}

// runtimeSpec describes a program the check runs and grades.
type runtimeSpec struct {
	name     string
	program  func(goos string) string
	args     []string
	minimum  Version
	required bool
	// fix is the command per platform (macOS, Windows, elsewhere) when the program is missing;
	// upgrade is the same when it is too old, and falls back to fix when it is empty.
	fix     [3]string
	upgrade [3]string
}

func fixed(name string) func(string) string {
	return func(string) string { return name }
}

var goRuntime = runtimeSpec{
	name:     "go",
	program:  fixed("go"),
	args:     []string{"version"},
	minimum:  Version{1, 25, 0},
	required: true,
	fix: [3]string{
		"brew install go",
		"winget install GoLang.Go",
		"install Go 1.25 or newer from https://go.dev/dl/ (distribution packages are often older)",
	},
	upgrade: [3]string{
		"brew upgrade go",
		"winget upgrade GoLang.Go",
		"install Go 1.25 or newer from https://go.dev/dl/",
	},
}

// ccRuntime is the C compiler cgo needs. It is not graded by version: cgoCheck proves it by
// building a program, and takes its fix from here. Windows has no command given: the fix says
// what to install (no Windows machine was available to check an install command against).
var ccRuntime = runtimeSpec{
	name:    "cc",
	program: fixed("cc"),
	args:    []string{"--version"},
	fix: [3]string{
		"xcode-select --install",
		"a C compiler on PATH: MinGW-w64 gcc, or the Visual Studio Build Tools with the C++ workload",
		"sudo apt install build-essential",
	},
}

// runtimes are the programs doctor knows how to install, by name.
var runtimes = []*runtimeSpec{&goRuntime, &ccRuntime}

func findRuntime(match func(*runtimeSpec) bool) *runtimeSpec {
	for _, r := range runtimes {
		if match(r) {
			return r
		}
	}
	return nil
}

// InstallCommand is the command `doctor` gives on this platform to install or update a runtime,
// by its name (`go`, `python3`, `node`, `cc`), the commands one per line. It is "" for a name
// doctor does not know. Other areas quote it when a program they run is old or missing.
func InstallCommand(name string) string {
	return installCommand(name, runtime.GOOS)
}

func installCommand(name, goos string) string {
	r := findRuntime(func(r *runtimeSpec) bool { return r.name == name })
	if r == nil {
		return ""
	}
	return fixFor(*r, Outdated, goos)
}

// MissingCommand is the command `doctor` gives on this platform when a program is missing,
// matched by the runtime's name or by its executable (`python` on Windows, `python3` elsewhere,
// an `.exe` suffix ignored). It is "" for a program doctor does not know.
func MissingCommand(program string) string {
	return missingCommand(program, runtime.GOOS)
}

func missingCommand(program, goos string) string {
	lookup := strings.TrimSuffix(program, ".exe")
	r := findRuntime(func(r *runtimeSpec) bool {
		exe := r.program(goos)
		return exe == program || exe == lookup || r.name == lookup || (lookup == "python" && r.name == "python3")
	})
	if r == nil {
		return ""
	}
	return fixFor(*r, Missing, goos)
}

// Minimum is the oldest version of a runtime `doctor` accepts, by its name; false for one it does
// not know or does not grade.
func Minimum(name string) (Version, bool) {
	r := findRuntime(func(r *runtimeSpec) bool { return r.name == name })
	if r == nil || r.minimum == (Version{}) {
		return Version{}, false
	}
	return r.minimum, true
}

// runtimeCheck runs a program's version banner and grades it against its minimum.
func runtimeCheck(r Runner, goos string, spec runtimeSpec) Check {
	program := spec.program(goos)
	banner, err := r.Run("", nil, program, spec.args...)
	ran := err == nil
	line := bannerLine(banner)
	version, found := ParseVersion(line)
	status := grade(ran, version, found, spec.minimum)
	check := Check{Name: spec.name, Status: status, Required: spec.required}
	switch {
	case !ran:
		check.Detail = fmt.Sprintf("`%s` not found or did not run", program)
	case status == Outdated:
		check.Detail = fmt.Sprintf("%s; go-anything needs %d.%d+", line, spec.minimum.Major, spec.minimum.Minor)
	default:
		check.Detail = line
	}
	if status != OK {
		check.Fix = fixFor(spec, status, goos)
	}
	return check
}

// goCheck is the Go toolchain, the first required check.
func goCheck(r Runner, goos string) Check {
	return runtimeCheck(r, goos, goRuntime)
}

func fixFor(spec runtimeSpec, status Status, goos string) string {
	if status == Outdated && spec.upgrade[platformIndex(goos)] != "" {
		return spec.upgrade[platformIndex(goos)]
	}
	return spec.fix[platformIndex(goos)]
}

// gofmtCheck looks for gofmt on PATH: it ships with Go, but the PATH may lack its folder.
func gofmtCheck(r Runner, goos string) Check {
	path, err := r.LookPath("gofmt")
	if err != nil {
		fix := "export PATH=\"$(go env GOROOT)/bin:$PATH\""
		if goos == "windows" {
			fix = "winget install GoLang.Go   (gofmt ships with Go; open a new terminal afterwards)"
		}
		return Check{Name: "gofmt", Status: Missing, Required: true,
			Detail: "gofmt not found on PATH", Fix: fix}
	}
	return Check{Name: "gofmt", Status: OK, Required: true, Detail: path}
}

// cgoProgram is the one-line cgo program the check builds and runs.
const cgoProgram = `package main

/*
static int one(void) { return 1; }
*/
import "C"

import "os"

func main() {
	if C.one() != 1 {
		os.Exit(1)
	}
}
`

// cgoCheck proves a C compiler works for cgo: CGO_ENABLED must be 1, and a one-line cgo program
// must build and run. Every port module is built with cgo, so this is required.
func cgoCheck(r Runner, goos string) Check {
	check := Check{Name: "cgo", Required: true}
	compiler := fixFor(ccRuntime, Missing, goos)
	enabled, err := r.Run("", nil, "go", "env", "CGO_ENABLED")
	if err != nil {
		check.Status = Missing
		check.Detail = "`go env CGO_ENABLED` failed: " + err.Error()
		check.Fix = "install Go first (see go above)"
		return check
	}
	if value := firstLine(enabled); value != "1" {
		check.Status = Missing
		check.Detail = "CGO_ENABLED is " + value + ", so cgo is off"
		check.Fix = "go env -w CGO_ENABLED=1"
		return check
	}
	dir, err := os.MkdirTemp("", "go-anything-cgo-")
	if err != nil {
		check.Status = Missing
		check.Detail = "cannot make a temporary folder: " + err.Error()
		return check
	}
	defer os.RemoveAll(dir)
	name := "cgo-check"
	if goos == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(cgoProgram), 0o644); err != nil {
		check.Status = Missing
		check.Detail = "cannot write the cgo test program: " + err.Error()
		return check
	}
	if _, err := r.Run(dir, []string{"CGO_ENABLED=1"}, "go", "build", "-o", name, "main.go"); err != nil {
		check.Status = Missing
		check.Detail = "a one-line cgo program did not build: " + err.Error()
		check.Fix = compiler
		return check
	}
	if _, err := r.Run(dir, nil, filepath.Join(dir, name)); err != nil {
		check.Status = Missing
		check.Detail = "the cgo test program built but did not run: " + err.Error()
		check.Fix = compiler
		return check
	}
	check.Status = OK
	check.Detail = "CGO_ENABLED=1, a one-line cgo program builds and runs"
	if cc, err := r.Run("", nil, "go", "env", "CC"); err == nil && firstLine(cc) != "" {
		check.Detail += " (CC " + firstLine(cc) + ")"
	}
	return check
}

// optionalTool reports a tool that is not required: staticcheck, govulncheck.
func optionalTool(r Runner, name, module string) Check {
	check := Check{Name: name, Required: false}
	path, err := r.LookPath(name)
	if err != nil {
		check.Status = Missing
		check.Detail = "not found on PATH"
		check.Fix = "go install " + module + "\n(its binary goes to $(go env GOPATH)/bin: put that folder on PATH)"
		return check
	}
	check.Status = OK
	check.Detail = path
	return check
}

// agentCLI is a coding agent's command line, optional: `go --agent claude` starts it, so without
// it the agent's settings folder alone is not enough.
func agentCLI(r Runner, name, program, install string) Check {
	check := Check{Name: name, Required: false}
	path, err := r.LookPath(program)
	if err != nil {
		check.Status = Missing
		check.Detail = "`" + program + "` not found on PATH: `go --agent " + program + "` cannot start it"
		check.Fix = install
		return check
	}
	check.Status = OK
	check.Detail = path
	return check
}

// bannerLine is the first line of a version banner that is not the JVM's note about an options
// variable: with JAVA_TOOL_OPTIONS, _JAVA_OPTIONS or JDK_JAVA_OPTIONS set, every JVM tool (javac,
// kotlinc, java) prints "Picked up JAVA_TOOL_OPTIONS: ..." first, and behind a proxy
// (-Dhttps.proxyHost=127.0.0.1) the first number of that line would be read as version 127.
func bannerLine(text string) string {
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.TrimPrefix(line, "NOTE: "), "Picked up ") {
			continue
		}
		return line
	}
	return ""
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

// Text renders a report for a person: one line per check, its fix lined up under it.
func Text(r Report) string {
	var out strings.Builder
	width := 0
	for _, c := range r.Checks {
		width = max(width, len(c.Name))
	}
	for _, c := range r.Checks {
		optional := ""
		if !c.Required && c.Status != OK {
			optional = " (optional)"
		}
		fmt.Fprintf(&out, "%-9s %-*s  %s%s\n", c.Status, width, c.Name, c.Detail, optional)
		if c.Fix != "" {
			// Further lines of a fix line up under the first.
			for i, line := range strings.Split(strings.TrimSuffix(c.Fix, "\n"), "\n") {
				label := ""
				if i == 0 {
					label = "fix:"
				}
				fmt.Fprintf(&out, "%-9s %-*s  %-4s %s\n", "", width, "", label, line)
			}
		}
	}
	if r.OK() {
		out.WriteString("\nEverything required is in place. python3 and node matter only for the languages you port; staticcheck and govulncheck are extra checks.\n")
	} else {
		names, present := r.failedRequired()
		verb := "missing"
		if present {
			verb = "not in place"
		}
		fmt.Fprintf(&out, "\nSomething required is %s: %s. Run the fix commands above.\n", verb, strings.Join(names, ", "))
	}
	return out.String()
}
