package gate

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strings"
)

// StateDir holds what gate keeps between runs, relative to the port module. It is not meant to
// be committed: a fresh clone has no baseline, so every known difference counts as new.
const StateDir = ".go-anything"

const (
	baselineFile = StateDir + "/tests.json"
	lastGateFile = StateDir + "/last-gate.json"
)

// Baseline is what the last passing gate saw: tests and assertions may not be removed since,
// nor the recording shrunk, nor known differences added without being read.
type Baseline struct {
	Tests   int `json:"tests"`
	Asserts int `json:"asserts"`
	Ignored int `json:"ignored"`
	// KnownDiffs is the number of entries of known-diffs.jsonl; nil in a baseline saved before
	// they were counted.
	KnownDiffs *int `json:"known_diffs,omitempty"`
	// KnownDiffEntries are the fingerprints (SHA-256 of the compact JSON) of those entries, so an
	// entry replaced by another counts as added even when the file does not grow (upstream #1773);
	// nil in a baseline saved before, which falls back to the count.
	KnownDiffEntries []string `json:"known_diff_entries,omitempty"`
	// RecordedCases is the number of cases at the last passing gate: a recording may not shrink.
	RecordedCases *int `json:"recorded_cases,omitempty"`
	// KnownDiffsAccepted is how many known differences someone accepted by name
	// (`--accept-known-diffs`), so a recording that is mostly known differences passes again
	// until it grows.
	KnownDiffsAccepted *int `json:"known_diffs_accepted,omitempty"`
	// DroppedAccepted is how many dropped cases the last passing gate accepted
	// (`--accept-dropped`), so `map` trusts the recording that gate passed on.
	DroppedAccepted *uint64 `json:"dropped_accepted,omitempty"`
	// KnownFailures are the entries of known-failures.txt (`<function> <case>`) the last passing
	// gate counted, empty when it counted none; nil in a baseline saved before. An entry that is
	// not here was added since and needs `--accept-known-failures`.
	KnownFailures []string `json:"known_failures"`
}

func readBaseline(moduleDir string) *Baseline {
	data, err := os.ReadFile(filepath.Join(moduleDir, baselineFile))
	if err != nil {
		return nil
	}
	var b Baseline
	if json.Unmarshal(data, &b) != nil {
		return nil
	}
	return &b
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Assertion calls of the Go testing package: what a test does to fail.
var failCalls = map[string]bool{"Error": true, "Errorf": true, "Fatal": true, "Fatalf": true, "Fail": true, "FailNow": true}
var skipCalls = map[string]bool{"Skip": true, "Skipf": true, "SkipNow": true}

// countTests counts the tests, assertions and skipped tests of the module's `_test.go` files:
// a `func TestX` or `FuzzX`, a `t.Run` subtest, a call that fails the test (`t.Errorf`, `t.Fatal`,
// `assert.X`, `require.X`) and a `t.Skip`. Fewer tests or assertions, or more skips, fail the
// next gate: weakening the tests is not a way to pass.
func countTests(files []*goFile) (tests, asserts, ignored int) {
	for _, f := range files {
		if !f.Test || f.AST == nil {
			continue
		}
		for _, d := range f.AST.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && isTestFunc(fd) {
				tests++
			}
		}
		eachTestCall(f, func(kind string, _ *ast.CallExpr) {
			switch kind {
			case "run":
				tests++
			case "assert":
				asserts++
			case "skip":
				ignored++
			}
		})
	}
	return
}

// isTestFunc: a function that is a test by its name.
func isTestFunc(fd *ast.FuncDecl) bool {
	return fd.Recv == nil && (strings.HasPrefix(fd.Name.Name, "Test") || strings.HasPrefix(fd.Name.Name, "Fuzz"))
}

// eachTestCall visits the calls of a test file that count: a subtest ("run"), a call that fails
// the test ("assert") and one that skips it ("skip").
func eachTestCall(f *goFile, visit func(kind string, call *ast.CallExpr)) {
	ast.Inspect(f.AST, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		recv, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		switch {
		case sel.Sel.Name == "Run":
			visit("run", call)
		case failCalls[sel.Sel.Name]:
			visit("assert", call)
		case skipCalls[sel.Sel.Name]:
			visit("skip", call)
		case recv.Name == "assert" || recv.Name == "require":
			visit("assert", call)
		}
		return true
	})
}

// testsCheck fails when tests or assertions were removed, or tests skipped, since the last
// passing gate.
func testsCheck(files []*goFile, base *Baseline) Check {
	tests, asserts, ignored := countTests(files)
	counts := fmt.Sprintf("%s, %s", count(tests, "test"), count(asserts, "assertion"))
	if base == nil {
		return pass("tests", counts+"; saved as the baseline once gate passes")
	}
	var worse []string
	if tests < base.Tests {
		worse = append(worse, fmt.Sprintf("tests %d -> %d", base.Tests, tests))
	}
	if asserts < base.Asserts {
		worse = append(worse, fmt.Sprintf("assertions %d -> %d", base.Asserts, asserts))
	}
	if ignored > base.Ignored {
		worse = append(worse, fmt.Sprintf("skipped %d -> %d", base.Ignored, ignored))
	}
	if len(worse) == 0 {
		return pass("tests", counts+", none removed since the last passing gate")
	}
	return Check{Name: "tests", Status: Fail,
		Detail: strings.Join(worse, ", ") + " since the last passing gate",
		Fix:    "restore the removed tests or assertions; if the change is intended, delete " + baselineFile + " and run gate again with --accept-missing-baseline \"<reason>\""}
}
