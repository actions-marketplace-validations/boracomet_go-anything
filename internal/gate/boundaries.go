package gate

import (
	"fmt"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/boundaries"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// boundariesCheck: every constant the original compares a parameter with (`cents >= 7350`) is hit
// exactly by a recorded case. Without one, a port that writes `>` for `>=` passes `diff`.
//
// It fails only a recording whose `record` knew these constants and did not try them (`--cases
// 0`). It warns for a recording made before `record` tried them, or by a version that found
// fewer, and for a constant `record` tried without getting a case (the original hangs there).
func boundariesCheck(moduleDir string, m *core.Manifest, root string, cases []core.Case) Check {
	const name = "boundaries"
	found := recording.FindBoundaries(m, root)
	missed, total := found.Untested(m, cases)
	if total == 0 {
		return pass(name, "the original compares no parameter with a constant")
	}
	if len(missed) == 0 {
		return pass(name, fmt.Sprintf("a recorded case hits %s the original compares a parameter with", hitAll(total)))
	}
	var note *recording.BoundaryNote
	if from, err := recording.ReadRecordedFrom(moduleDir); err == nil {
		note = from.Boundaries
	}
	status := Warn
	var lines []string
	for _, u := range missed {
		if u.Direct && note != nil && note.Scan == boundaries.Version && !slices.Contains(note.LeftOut, u.Key) {
			status = Fail
		}
		lines = append(lines, u.String())
	}
	const shown = 20
	if n := len(lines) - shown; n > 0 {
		lines = append(lines[:shown], fmt.Sprintf("and %d more", n))
	}
	fix := fmt.Sprintf("`%s record %s` again (it tries each constant and its neighbours), or give a call with each value in --inputs", core.Name, moduleDir)
	detail := fmt.Sprintf("%d of %s the original compares a parameter with: no recorded case hits it, so a `>` ported for a `>=` there goes unseen in the recording:\n%s",
		len(missed), count(total, "constant"), strings.Join(lines, "\n"))
	if status == Warn {
		// The report prints a fix for a failed check only.
		detail += "\n" + fix
	}
	return Check{Name: name, Status: status, Detail: detail, Fix: fix}
}

func hitAll(n int) string {
	if n == 1 {
		return "the 1 constant"
	}
	return fmt.Sprintf("each of the %d constants", n)
}
