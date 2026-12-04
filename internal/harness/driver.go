package harness

import (
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// Driver is how `record`, `diff`, `bench` and everything else that runs calls reach a source
// language's runtime: a small script, written into the port module's work folder, that runs
// the inputs on the original or through the port's wrapper and writes what each call did to
// file descriptor 3 (docs/wire.md, "The drivers"). A language registers one from an init
// function in its own file (python.go, ts.go).
type Driver interface {
	// Script is the driver's file name in the work folder and its source, with the language's
	// pinned clock (pin.DriverCode) in place of the line that marks it.
	Script() (file string, source []byte)
	// Command is the program and the arguments that run the script for r.
	Command(r Run) (name string, args []string)
	// Env is what the language's runtime needs set to run reproducibly (hash seeds, no
	// bytecode files, UTF-8, no warnings on standard error).
	Env() []string
	// ErrorsAgree is whether the port threw what the original threw: expected is the recorded
	// {"error", "error_type"}, actual the port's. A Go panic never gets here (it never agrees).
	ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool
}

// Run is one driver process to start.
type Run struct {
	// Mode is "original", "port" or "bench".
	Mode      string
	Script    string // the driver's path
	Inputs    string // the inputs file: {"sources", "cases"} (docs/wire.md)
	ModuleDir string
	Manifest  *core.Manifest
	// RuntimeArgs go to the runtime before the script (`--node-arg`).
	RuntimeArgs []string
	// Before go before the script: a wrapper the run is measured under (Python's coverage).
	Before []string
	// StripOnly: node strips the original's types and does not transform them (a coverage run).
	StripOnly bool
	// MinMs is bench's least time per side, in milliseconds.
	MinMs string
}

// Coverer is a Driver that also measures which lines of the original the recorded cases run
// (core.Harness's Coverage). A language without it reports no coverage.
type Coverer interface {
	// CoverageRun prepares a measured run whose reports go to dir: what to add to the driver
	// processes. work is the port module's work folder, files the source files to measure.
	CoverageRun(work, dir string, files []string) (extras, error)
	// CoverageReport reads the reports the runs wrote into dir; root is the original's
	// repository as the runtime saw it.
	CoverageReport(dir, root string, files []string) *core.Coverage
}

// Drivers are the registered languages' Driver parts.
var Drivers = core.NewRegistry[Driver](core.StepDriver, func(l core.Lang, have []core.Lang) string {
	return "source language " + l.DisplayName() + ": record, diff and bench run " + core.ShortList(have) + "; there is no driver for " + l.DisplayName() + " yet"
})

// runtimeEnv is what every driver process runs with: what each registered runtime asks for, so
// an original that starts another language's runtime sees it set too.
func runtimeEnv() []string {
	var env []string
	for _, l := range Drivers.Languages() {
		d, _ := Drivers.Lookup(l)
		env = append(env, d.Env()...)
	}
	return env
}

// errorsAgreeFor is the language's ErrorsAgree with the rule every language shares first: a Go
// panic never agrees with a recorded error.
func errorsAgreeFor(lang core.Lang, expected, actual jsonv.Value, o mismatch.Options) bool {
	if mismatch.ErrorClass(actual) == "GoPanic" {
		return false
	}
	d, ok := Drivers.Lookup(lang)
	return ok && d.ErrorsAgree(expected, actual, o)
}
