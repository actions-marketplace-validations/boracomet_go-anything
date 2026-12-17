package harness

import (
	"fmt"

	"github.com/boracomet/go-anything/internal/core"
)

// ExplainLines is `bench --explain` (rust-anything's `explain_lines`, adapted): one line per
// row saying what the numbers allow to conclude and what to do. The Go bench times the
// port as its callers call it, crossing included, and does not time the port alone, so unlike
// upstream it cannot split the crossing from the work; it says so instead of guessing.
func ExplainLines(rows []core.BenchRow, lang core.Lang) []string {
	var lines []string
	for _, r := range rows {
		switch {
		case r.Failing:
			lines = append(lines, fmt.Sprintf("%s: left out, its recorded cases do not all match (its time is the cost of failing).", r.Fn))
		case lang == core.LangC:
			lines = append(lines, fmt.Sprintf("%s: no crossing in C; the Go port takes %.0f ns per call against the original's %.0f ns (%s).",
				r.Fn, r.GoNs, r.OriginalNs, SpeedPhrase(r.Speedup)))
		case r.Speedup >= 1.1:
			lines = append(lines, fmt.Sprintf("%s: faster through the bridge (%s): %.0f ns per call against the original's %.0f ns, crossing included. Ship it.",
				r.Fn, SpeedPhrase(r.Speedup), r.GoNs, r.OriginalNs))
		case r.Speedup < 0.9:
			lines = append(lines, fmt.Sprintf("%s: %s through the bridge: %.0f ns per call against the original's %.0f ns. The port alone is not timed, so the crossing and the work cannot be told apart here: "+
				"if the original's call is a few hundred ns, the crossing dominates, so batch the loop that calls it (`bridge --batch %s:<param>`) or port its callers too; "+
				"if it is longer, profile the port (`go test -bench` in the module, `profile --pprof`).",
				r.Fn, SpeedPhrase(r.Speedup), r.GoNs, r.OriginalNs, r.Fn))
		default:
			lines = append(lines, fmt.Sprintf("%s: a tie through the bridge (%s): %.0f ns per call against the original's %.0f ns. Nothing to gain for speed unless a bigger unit is ported with it.",
				r.Fn, SpeedPhrase(r.Speedup), r.GoNs, r.OriginalNs))
		}
	}
	return lines
}
