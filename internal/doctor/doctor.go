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
	"fmt"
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
)

// Check is one line of the report.
type Check struct {
	Name     string `json:"name"`
	Status   Status `json:"status"`
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix,omitempty"` // the command or commands that fix it, one per line
}

// Report is what `doctor` prints.
type Report struct {
	Checks []Check `json:"checks"`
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
// `v24.1.0`, `Python 3.13.1`. It reports false when the text holds no number.
func ParseVersion(text string) (Version, bool) {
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
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return Version{}, false
	}
	// As in rust-anything: a minor or patch that does not read as a number counts as 0.
	number := func(i int) int {
		if i >= len(parts) {
			return 0
		}
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return 0
		}
		return n
	}
	return Version{Major: major, Minor: number(1), Patch: number(2)}, true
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
	return Report{Checks: []Check{
		goCheck(r, goos),
		gofmtCheck(r, goos),
		cgoCheck(r, goos),
		runtimeCheck(r, goos, pythonRuntime),
		runtimeCheck(r, goos, nodeRuntime),
		optionalTool(r, "staticcheck", "honnef.co/go/tools/cmd/staticcheck@latest"),
		optionalTool(r, "govulncheck", "golang.org/x/vuln/cmd/govulncheck@latest"),
	}}
}

// Host runs Run on this machine.
func Host() Report { return Run(ExecRunner{}, runtime.GOOS) }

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

var pythonRuntime = runtimeSpec{
	name: "python3",
	program: func(goos string) string {
		if goos == "windows" {
			return "python"
		}
		return "python3"
	},
	args:    []string{"--version"},
	minimum: Version{3, 9, 0},
	fix: [3]string{
		"brew install python@3.13 && export PATH=\"$(brew --prefix python@3.13)/libexec/bin:$PATH\"",
		"winget install Python.Python.3.13",
		"sudo apt install python3",
	},
}

var nodeRuntime = runtimeSpec{
	name:    "node",
	program: fixed("node"),
	args:    []string{"--version"},
	minimum: Version{22, 6, 0},
	fix: [3]string{
		"brew install node@24 && export PATH=\"$(brew --prefix node@24)/bin:$PATH\"",
		"winget install OpenJS.NodeJS",
		"fnm install 24 && fnm default 24",
	},
}

// runtimeCheck runs a program's version banner and grades it against its minimum.
func runtimeCheck(r Runner, goos string, spec runtimeSpec) Check {
	program := spec.program(goos)
	banner, err := r.Run("", nil, program, spec.args...)
	ran := err == nil
	line := firstLine(banner)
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
	compiler := "a C compiler on PATH: Xcode Command Line Tools (`xcode-select --install`) on macOS, gcc or clang on Linux"
	if goos == "windows" {
		compiler = "a C compiler on PATH: MinGW-w64 gcc, or the Visual Studio Build Tools with the C++ workload"
	}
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
			for i, line := range strings.Split(c.Fix, "\n") {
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
		out.WriteString("\nSomething required is missing: go, gofmt or cgo. Run the fix commands above.\n")
	}
	return out.String()
}
