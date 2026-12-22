package gate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// Runner runs a program in a folder and returns what it printed, standard output first and
// standard error after it. A program that ran and failed returns its output and an
// *exec.ExitError; one that could not start returns a different error.
type Runner interface {
	Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error)
	// Has reports whether the program is on PATH.
	Has(name string) bool
}

// ExecRunner runs real programs.
type ExecRunner struct{}

// toolTimeout is how long one of the toolchain's programs may run.
const toolTimeout = 10 * time.Minute

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.Bytes(), err
}

// Has implements Runner.
func (ExecRunner) Has(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// spawnFix is the recovery guidance when a tool did not start at all.
func spawnFix(program string, err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return ""
	}
	return fmt.Sprintf("install `%s`, or run `%s doctor` for how", program, core.Name)
}

// gofmtBinary finds gofmt: on PATH, or next to the go command.
func gofmtBinary(r Runner) string {
	if r.Has("gofmt") {
		return "gofmt"
	}
	if out, err := r.Run(context.Background(), ".", nil, "go", "env", "GOROOT"); err == nil {
		p := filepath.Join(strings.TrimSpace(string(out)), "bin", "gofmt")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "gofmt"
}

// toolChecks are the checks the Go toolchain makes: gofmt, go vet, staticcheck when installed,
// go test, and the two that only warn: go.sum and govulncheck. notes collects what did not run.
func toolChecks(ctx context.Context, r Runner, moduleDir string, notes *[]string, add func(Check)) {
	toolChecksOf(ctx, r, moduleDir, toolScope{files: []string{"."}, packages: []string{"./..."}}, notes, add)
}

// toolScope is what the tools are pointed at in the module's folder: the files or folders gofmt
// reads, and the packages the go command does.
type toolScope struct{ files, packages []string }

func toolChecksOf(ctx context.Context, r Runner, moduleDir string, scope toolScope, notes *[]string, add func(Check)) {
	run := func(name string, args ...string) (string, error) {
		out, err := r.Run(ctx, moduleDir, nil, name, args...)
		return string(out), err
	}

	// gofmt -l: a file that is not formatted is listed.
	gofmt := gofmtBinary(r)
	var out string
	var err error
	if len(scope.files) > 0 { // without a file gofmt reads standard input
		out, err = run(gofmt, append([]string{"-l"}, scope.files...)...)
	}
	switch {
	case err != nil && !isExit(err):
		add(Check{Name: "gofmt", Status: Fail, Detail: err.Error(), Fix: spawnFix("gofmt", err)})
	case err != nil:
		add(Check{Name: "gofmt", Status: Fail, Detail: lastLines(out, 15), Fix: "gofmt -w " + moduleDir})
	case strings.TrimSpace(out) != "":
		add(Check{Name: "gofmt", Status: Fail, Detail: "not formatted:\n" + lastLines(out, 15), Fix: "gofmt -w " + moduleDir})
	default:
		add(pass("gofmt", "formatted"))
	}

	// go vet, and staticcheck as a check of its own when it is installed.
	out, err = run("go", append([]string{"vet"}, scope.packages...)...)
	switch {
	case err == nil:
		add(pass("go vet", "no findings"))
	default:
		add(Check{Name: "go vet", Status: Fail, Detail: vetDetail(out, err), Fix: "go vet ./... in " + moduleDir + ", then fix each finding"})
	}
	if r.Has("staticcheck") {
		// Every check staticcheck runs by default (and whatever the module's staticcheck.conf says),
		// except ST1005, "error strings should not be capitalized". The bridge's convention is that
		// a port returns an error whose text is "Class: message", and a plain JavaScript Error has
		// the class `Error`: `errors.New("Error: boom")` is a correct port, and ST1005 would fail
		// it (it lets `RangeError: ...` through, but not a class that is one capitalized word).
		// The convention is the tool's, so the tool does not fail a port for following it.
		out, err = run("staticcheck", append([]string{"-checks", "inherit,-ST1005"}, scope.packages...)...)
		if err == nil {
			add(pass("staticcheck", "no findings"))
		} else {
			add(Check{Name: "staticcheck", Status: Fail, Detail: vetDetail(out, err), Fix: "staticcheck ./... in " + moduleDir + ", then fix each finding"})
		}
	} else {
		*notes = append(*notes, "staticcheck is not installed, so it did not run (`go install honnef.co/go/tools/cmd/staticcheck@latest`)")
	}

	out, err = run("go", append([]string{"test"}, scope.packages...)...)
	if err == nil {
		add(pass("go test", "passed"))
	} else {
		add(Check{Name: "go test", Status: Fail, Detail: vetDetail(out, err), Fix: "go test ./... in " + moduleDir})
	}

	add(goSumCheck(ctx, r, moduleDir))
	if r.Has("govulncheck") {
		out, err = run("govulncheck", scope.packages...)
		if err == nil {
			add(pass("govulncheck", "no known vulnerabilities"))
		} else {
			add(warn("govulncheck", "warning: govulncheck reports findings\n"+lastLines(out, 15)))
		}
	}
}

func isExit(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit)
}

// vetDetail is what to show of a failed tool: its last lines, or why it did not start.
func vetDetail(out string, err error) string {
	if !isExit(err) {
		return err.Error()
	}
	if strings.TrimSpace(out) == "" {
		return err.Error()
	}
	return lastLines(out, 15)
}

// goSumCheck warns about a module with dependencies and no go.sum, or one whose go.sum is out of
// date with go.mod. It never fails: the build writes the file, and the warning says to keep it.
func goSumCheck(ctx context.Context, r Runner, moduleDir string) Check {
	mod, err := os.ReadFile(filepath.Join(moduleDir, "go.mod"))
	if err != nil {
		return warn("go.sum", "warning: no go.mod in the module")
	}
	if !strings.Contains(string(mod), "require") {
		return pass("go.sum", "no dependencies, so no go.sum is needed")
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "go.sum")); err != nil {
		return warn("go.sum", "warning: no go.sum yet; keep the one the build writes, so builds are reproducible")
	}
	// Offline and read-only: a go.sum that lacks an entry go.mod needs fails here instead of
	// being fetched and rewritten.
	out, err := r.Run(ctx, moduleDir, []string{"GOPROXY=off", "GOFLAGS=-mod=readonly"}, "go", "list", "-m", "all")
	if err != nil && isExit(err) && (strings.Contains(string(out), "go.sum") || strings.Contains(string(out), "go.mod")) {
		return warn("go.sum", "warning: go.sum is out of date with go.mod; keep the refreshed one the build writes\n"+lastLines(string(out), 5))
	}
	return pass("go.sum", "go.sum matches go.mod")
}
