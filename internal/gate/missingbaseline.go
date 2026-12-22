package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// BaselineFile is where a passing gate saves what the next one compares with, in the port module.
const BaselineFile = baselineFile

// missingBaselineName is the check that fails when the baseline was there and is gone.
const missingBaselineName = "tests baseline"

// BaselineLost reports whether the tests baseline of the module is gone although a gate in this
// same folder had it. `.go-anything/` is not committed, so a missing baseline proves nothing by
// itself: a fresh clone and a CI checkout have none, whatever the committed audit log says of
// earlier passes. `.go-anything/last-gate.json` is written beside the baseline and is not committed
// either, so where it says the last gate here had a baseline, the baseline was deleted and never
// "not made yet" (rust-anything's `last_gate_passed_here`).
func BaselineLost(moduleDir string) bool {
	return readBaseline(moduleDir) == nil && lastGateHadBaseline(moduleDir)
}

// lastGateHadBaseline: the last gate in this folder passed (so it saved the baseline), compared
// with one, or failed because it was gone, so that a gate keeps saying so until the file is
// restored or its loss accepted.
func lastGateHadBaseline(moduleDir string) bool {
	data, err := os.ReadFile(filepath.Join(moduleDir, filepath.FromSlash(lastGateFile)))
	if err != nil {
		return false
	}
	var last struct {
		Passed        bool     `json:"passed"`
		Result        string   `json:"result"`
		Failed        []string `json:"failed"`
		TestsBaseline bool     `json:"tests_baseline"`
	}
	if json.Unmarshal(data, &last) != nil {
		return false
	}
	// `tests` fails only against a baseline: deleting the file after that failure is the way
	// around it this check is for.
	return last.Passed || last.TestsBaseline || strings.HasPrefix(last.Result, "passed with ") ||
		contains(last.Failed, missingBaselineName) || contains(last.Failed, "tests")
}

// missingBaseline says what a missing tests baseline means: a failed check where it was lost
// (unless `--accept-missing-baseline` gives the reason, which becomes a note and so goes into the
// audit log), a note where only the audit log knows of an earlier pass, and nothing with `--base`,
// which compares the tests with the commit's instead. log is the folder the audit log is read from.
func missingBaseline(moduleDir, log, module string, base *Baseline, opts Options, notes *[]string) *Check {
	if base != nil {
		return nil
	}
	if !lastGateHadBaseline(moduleDir) {
		if opts.Base == "" && passedBefore(log, module) {
			*notes = append(*notes, "the tests baseline is missing although this module passed gate before: tests or assertions removed since then are not noticed (`--base <ref>` compares them with a commit)")
		}
		return nil
	}
	state := "is missing"
	if _, err := os.Stat(filepath.Join(moduleDir, filepath.FromSlash(baselineFile))); err == nil {
		state = "cannot be read"
	}
	if reason := oneLine(opts.AcceptMissingBaseline); reason != "" {
		*notes = append(*notes, fmt.Sprintf("%s %s although the last gate here had it: accepted with --accept-missing-baseline: %s", baselineFile, state, reason))
		return nil
	}
	return &Check{Name: missingBaselineName, Status: Fail,
		Detail: fmt.Sprintf("%s %s although the last gate here had it: tests or assertions removed since then would not be noticed", baselineFile, state),
		Fix: fmt.Sprintf("restore %s; if you know why it is gone, `%s gate %s --accept-missing-baseline \"<reason>\"` (the reason goes into the audit log)",
			baselineFile, core.Name, moduleDir)}
}

// CheckMissingBaselineReason refuses an empty reason for `--accept-missing-baseline`.
func CheckMissingBaselineReason(reason string) error {
	if oneLine(reason) == "" {
		return errors.New("--accept-missing-baseline needs a reason: why the tests baseline is gone")
	}
	return nil
}

// oneLine is text on one line: a reason someone typed cannot write lines of its own into the
// verdict.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
