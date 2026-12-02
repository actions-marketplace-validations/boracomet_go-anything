package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// Preflight is what `enable` checks before it edits a source file: the checks of `gate` that need
// no build and that a port can be made to pass by cheating, not by porting
// (rust-anything's `gate::enable_preflight`). Problems stop a switch; with `--force` they are
// printed and logged instead.
type Preflight struct {
	Problems []string
	Notes    []string
}

// EnablePreflight runs the checks that need no build on the port module at moduleDir. whole says
// every export is going on, so every export needs a recorded case; with `--partial` or `--only`
// the functions without one stay in the original.
func EnablePreflight(moduleDir string, whole bool, deps Deps) (*Preflight, error) {
	deps = deps.filled()
	abs, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	moduleDir = abs
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	pre := &Preflight{}
	var cases []core.Case
	if _, err := os.Stat(filepath.Join(moduleDir, core.CasesFile)); err == nil {
		cases, _ = core.ReadCases(moduleDir)
		v := verifyRecording(moduleDir, m, deps.Original, whole, nil)
		pre.Problems = append(pre.Problems, v.Problems...)
		pre.Notes = append(pre.Notes, v.Notes...)
		if base := readBaseline(moduleDir); base != nil && base.RecordedCases != nil && v.Cases < *base.RecordedCases {
			pre.Problems = append(pre.Problems, fmt.Sprintf("the recording shrank: %d cases at the last passing gate, %d now: run `%s gate %s` (with --accept-smaller-recording if that is meant)",
				*base.RecordedCases, v.Cases, core.Name, moduleDir))
		}
	}
	expected, _ := codegen.GeneratedGoFiles(m)
	files := loadGoFiles(moduleDir, expected)
	sources, _ := deps.Original.SourceFiles(m, moduleDir)
	var original strings.Builder
	for _, p := range sources {
		if data, err := os.ReadFile(p); err == nil {
			original.Write(data)
			original.WriteByte('\n')
		}
	}
	raised, _ := deps.Original.RaiseSites(m, moduleDir)
	for _, c := range []Check{
		literalsCheck(files, cases, original.String()),
		runtimeCheck(moduleDir, m, files, cases),
		panicsCheck(moduleDir, files, failingExports(m, raised, cases)),
	} {
		if !c.Passed() {
			pre.Problems = append(pre.Problems, c.Name+": "+c.Detail)
		}
	}
	if n := markerCounts(files); n.literals+n.infallible > 0 {
		pre.Notes = append(pre.Notes, fmt.Sprintf("escape hatches in the code: %d of `// %s`, %d of `// %s`", n.literals, RecordedLiteralMarker, n.infallible, InfallibleMarker))
	}
	return pre, nil
}

// KnownDiffsProblem is why the cases a diff accepted through known-diffs.jsonl stop a switch-on:
// more than a tenth of the recorded cases, or not accepted by name at a gate yet. "" when nothing
// does.
func KnownDiffsProblem(moduleDir string, accepted, total int) string {
	c := acceptedDiffsCheck(moduleDir, accepted, total, readBaseline(moduleDir), Options{})
	if c == nil || c.Passed() {
		return ""
	}
	return c.Detail
}

// RecordedCasesAtLastGate is the number of recorded cases the last passing gate saw, for the
// commands that refuse a recording that shrank since. ok is false without a baseline.
func RecordedCasesAtLastGate(moduleDir string) (n int, ok bool) {
	b := readBaseline(moduleDir)
	if b == nil || b.RecordedCases == nil {
		return 0, false
	}
	return *b.RecordedCases, true
}
