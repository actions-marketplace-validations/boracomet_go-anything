// Package card renders a unit's result as Markdown and an SVG card, for a pull request or a
// README: rust-anything's `card.rs`. It draws; `internal/report` measures. Every number on the
// card comes from a run made for the report.
//
// The card keeps the reference's layout (a title row, two panels for the original and the port,
// the headline result below) with one difference: the mascot's place at the left of the title is
// left empty, and nothing is drawn there.
package card

import (
	"fmt"
	"math"
	"strings"

	"github.com/boracomet/go-anything/internal/mismatch"
)

// Schema is the `schema` field of report.json.
const Schema = "go-anything/report@1"

// BenchRow is one function's timing, as `bench` writes it (`.go-anything/bench.json`): the
// time per call on both sides, the call across the bridge included.
type BenchRow struct {
	Fn    string `json:"fn"`
	Cases int    `json:"cases"`
	// OriginalNS and GoNS are nanoseconds per call.
	OriginalNS float64 `json:"original_ns"`
	GoNS       float64 `json:"go_ns"`
	// Speedup is OriginalNS / GoNS: above 1 means Go is faster, bridge included.
	Speedup float64 `json:"speedup"`
	// Failing marks a function with recorded cases that do not match (or that the port lacks),
	// so its time is not the port's and the timing leaves it out.
	Failing bool `json:"failing,omitempty"`
}

// Intended is one known-diffs.jsonl entry, as reviewers read it.
type Intended struct {
	Function string `json:"function"`
	// Args is the recorded arguments as JSON, or the class of inputs an entry with `when` covers.
	Args   string `json:"args"`
	Reason string `json:"reason"`
}

// Kept is an export that stays in the original, with the reason.
type Kept struct {
	Name   string `json:"name"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Card is everything the report says.
type Card struct {
	Schema string `json:"schema"`
	// At is when the report ran, UTC.
	At string `json:"at"`
	// Port is a short hash of the port's code, so a saved card says which port it measured.
	Port     string   `json:"port"`
	Module   string   `json:"module"`
	Unit     string   `json:"unit"`
	Language string   `json:"language"`
	LangID   string   `json:"language_id"`
	Funcs    []string `json:"functions"`
	Cases    int      `json:"cases"`
	// Matched counts the cases that match the original, the ones known-diffs.jsonl accepts
	// included; Accepted those the port answers differently and a person accepted as intended.
	Matched  int `json:"matched"`
	Accepted int `json:"accepted"`
	// Comparison is what the cases were compared under: `comparison: exact`, or what loosened it.
	Comparison string   `json:"comparison"`
	Notes      []string `json:"notes,omitempty"`
	// Measured is false when no `bench` result exists: the card says "not measured" and claims
	// no speed.
	Measured bool `json:"measured"`
	// Speedup is the geometric mean of OriginalNS / GoNS over the functions that were timed.
	Speedup float64    `json:"speedup"`
	Bench   []BenchRow `json:"bench"`
	// FallbackCases counts recorded cases whose function the port does not provide, so the
	// original answers.
	FallbackCases int `json:"fallback_cases"`
	// Enabled is whether the original calls the port now; nil for a unit `enable` cannot switch
	// (the card says "not switched by enable", never "switched off", which would read as if it
	// could be turned on).
	Enabled *bool `json:"enabled"`
	// EndState is what the unit's bindings are for once the port is done (`replace`,
	// `bindings` or `scaffold`, as rust-anything's `bridge --end-state` records it); empty when
	// none was chosen.
	EndState string `json:"end_state,omitempty"`
	// Differences are the distinct differences left, most cases first (at most five).
	Differences  []mismatch.Group `json:"differences,omitempty"`
	Intended     []Intended       `json:"intended,omitempty"`
	Kept         []Kept           `json:"kept,omitempty"`
	Machine      string           `json:"machine"`
	MarkdownPath string           `json:"markdown"`
	SVGPath      string           `json:"svg"`
}

// Count is "1 line", "2 lines".
func Count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func (c *Card) timed() []BenchRow {
	var out []BenchRow
	for _, b := range c.Bench {
		if !b.Failing {
			out = append(out, b)
		}
	}
	return out
}

// notMeasured: no bench result exists at all.
func (c *Card) notMeasured() bool { return !c.Measured || len(c.Bench) == 0 }

// nothingTimed: every benched function was left out of the timing because its cases do not match,
// so there is no speed to claim.
func (c *Card) nothingTimed() bool { return len(c.timed()) == 0 }

func (c *Card) noSpeed() bool { return c.notMeasured() || c.nothingTimed() }

// exact counts the cases that match with no accepted difference among them.
func (c *Card) exact() int { return c.Matched - min(c.Accepted, c.Matched) }

// FallbackRate is the share of recorded cases the original answers.
func (c *Card) FallbackRate() float64 {
	if c.Cases == 0 {
		return 0
	}
	return float64(c.FallbackCases) / float64(c.Cases)
}

// Geomean is the geometric mean of the speedups of the functions that were timed; 1 for none.
func Geomean(rows []BenchRow) float64 {
	var sum float64
	n := 0
	for _, r := range rows {
		if r.Failing {
			continue
		}
		sum += math.Log(math.Max(r.Speedup, 1e-9))
		n++
	}
	if n == 0 {
		return 1
	}
	return math.Exp(sum / float64(n))
}

func times(x float64) string {
	// The boundary is where the one-decimal form would read `10.0x`: print the whole number it
	// already shows instead of a decimal that adds nothing.
	if x >= 9.95 {
		return fmt.Sprintf("%.0fx", x)
	}
	return fmt.Sprintf("%.1fx", x)
}

const (
	nothingToCompare = "nothing to compare"
	notMeasuredText  = "not measured"
)

// speedPhrase is "Nx faster" at or above parity, "Nx slower" below it.
func speedPhrase(speedup float64) string {
	if speedup >= 1 {
		return times(speedup) + " faster"
	}
	return times(1/math.Max(speedup, 1e-9)) + " slower"
}

// tableSpeed keeps the bare `Nx` for a faster port; below parity it names the slowdown so a
// speedup like 0.04 can never print as `0.0x`.
func tableSpeed(speedup float64) string {
	if speedup >= 1 {
		return times(speedup)
	}
	return speedPhrase(speedup)
}

// ns writes a time in the unit it reads best in. Each threshold is the value at which the unit
// below it would print as `1000` of that unit, rounded: `999_999 ns` is `1000.0 µs`, so it
// belongs in `ms`.
func ns(v float64) string {
	switch {
	case v >= 999_950_000:
		return fmt.Sprintf("%.2f s", v/1e9)
	case v >= 999_950:
		return fmt.Sprintf("%.1f ms", v/1e6)
	case v >= 999.5:
		return fmt.Sprintf("%.1f µs", v/1e3)
	}
	return fmt.Sprintf("%.0f ns", v)
}

// fallbackPercent: only none or all of the cases print as `0.0%` or `100.0%`; a share that rounds
// to either reads `<0.1%` or `>99.9%`.
func (c *Card) fallbackPercent() string {
	share := fmt.Sprintf("%.1f", 100*c.FallbackRate())
	switch {
	case c.FallbackCases > 0 && share == "0.0":
		return "<0.1%"
	case c.FallbackCases < c.Cases && share == "100.0":
		return ">99.9%"
	}
	return share + "%"
}

// afterCutOver is what is left to do once the port matches, per end state, for people reading a
// report (rust-anything's `EndState::after_cut_over`).
var afterCutOver = map[string]string{
	"replace":  "delete the original once callers use the Go",
	"bindings": "the bindings stay as public API: version and document them",
	"scaffold": "delete the bindings at cut-over",
}

func (c *Card) endState() string {
	if c.EndState == "" {
		return "not chosen"
	}
	if after, ok := afterCutOver[c.EndState]; ok {
		return c.EndState + ": " + after
	}
	return c.EndState
}

func (c *Card) state() string {
	switch {
	case c.Enabled == nil:
		return "not switched by `enable`"
	case *c.Enabled:
		return "on"
	}
	return "off"
}

// cell is text safe inside a Markdown table cell, in or out of backticks.
func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "`", "'"), "|", `\|`)
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func (c *Card) speedCell() string {
	switch {
	case c.notMeasured():
		return notMeasuredText
	case c.nothingTimed():
		return nothingToCompare
	}
	return tableSpeed(c.Speedup) + " (geometric mean)"
}

// Markdown is REPORT.md.
func (c *Card) Markdown() string {
	var b strings.Builder
	comparison := strings.TrimPrefix(strings.TrimPrefix(c.Comparison, "comparison: "), "comparison ")
	matched := fmt.Sprintf("%d / %d", c.Matched, c.Cases)
	if c.Accepted > 0 {
		matched = fmt.Sprintf("%d / %d exactly, %d accepted as known differences", c.exact(), c.Cases, c.Accepted)
	}
	fmt.Fprintf(&b, "## `%s` in Go\n\n![%s report card](card.svg)\n\n| | |\n| --- | --- |\n", c.Module, c.Module)
	fmt.Fprintf(&b, "| Unit | `%s` (%s) |\n", c.Unit, c.Language)
	fmt.Fprintf(&b, "| Comparison | %s |\n", comparison)
	fmt.Fprintf(&b, "| Recorded cases matched | %s |\n", matched)
	fmt.Fprintf(&b, "| Speedup, call included | %s |\n", c.speedCell())
	fmt.Fprintf(&b, "| Fallback to the original | %s (%d of %s) |\n", c.fallbackPercent(), c.FallbackCases, Count(c.Cases, "recorded case"))
	fmt.Fprintf(&b, "| Switched on | %s |\n", c.state())
	fmt.Fprintf(&b, "| End state | %s |\n", c.endState())
	fmt.Fprintf(&b, "| Machine | %s |\n\n", c.Machine)
	for _, n := range c.Notes {
		fmt.Fprintf(&b, "Note: %s\n\n", cell(n))
	}
	if len(c.Bench) > 0 {
		b.WriteString("| Function | Cases | Original per call | Go per call | Speedup |\n| --- | ---: | ---: | ---: | ---: |\n")
		for _, r := range c.Bench {
			speed := tableSpeed(r.Speedup)
			if r.Failing {
				speed = "left out: cases do not match"
			}
			fmt.Fprintf(&b, "| `%s` | %d | %s | %s | %s |\n", r.Fn, r.Cases, ns(r.OriginalNS), ns(r.GoNS), speed)
		}
		b.WriteString("\n")
	}
	if c.Matched < c.Cases && len(c.Differences) > 0 {
		b.WriteString("### Remaining differences\n\n| Cases | Id | Difference |\n| ---: | --- | --- |\n")
		for _, g := range c.Differences {
			fmt.Fprintf(&b, "| %d | `%s` | `%s` |\n", g.Cases, g.ID, cell(g.Label()))
		}
		b.WriteString("\n")
	}
	if len(c.Intended) > 0 {
		b.WriteString("### Intended differences\n\nFrom `known-diffs.jsonl`: the port is meant to differ on these inputs.\n\n| Function | Input | Reason |\n| --- | --- | --- |\n")
		for _, i := range c.Intended {
			fmt.Fprintf(&b, "| `%s` | `%s` | %s |\n", i.Function, cell(i.Args), cell(i.Reason))
		}
		b.WriteString("\n")
	}
	if len(c.Kept) > 0 {
		fmt.Fprintf(&b, "### Kept in %s\n\n| Export | Where | Reason |\n| --- | --- | --- |\n", c.Language)
		for _, k := range c.Kept {
			fmt.Fprintf(&b, "| `%s` | `%s:%d` | %s |\n", k.Name, k.File, k.Line, cell(k.Reason))
		}
		b.WriteString("\n")
	}
	measured := "`bench` was not run (no `.go-anything/bench.json`), so no speed is claimed."
	if !c.notMeasured() {
		measured = "`bench` times them on both sides as callers call them."
	}
	fmt.Fprintf(&b, "Measured with `go-anything report` on %s: `diff` replays every recorded case, %s Reproduce: `go-anything diff` and `go-anything bench` in the module folder.\n", c.Machine, measured)
	return b.String()
}

// SVG is card.svg: a light card, an outlined panel for the original, a tinted one for Go, the
// headline result below. The place at the left of the title, where rust-anything draws its
// mascot, is empty.
func (c *Card) SVG() string {
	const w, h = 1200, 600
	const font = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Helvetica, Arial, sans-serif"
	const mono = "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace"
	const accent = "#00829f"
	timed := c.timed()
	var orig, port float64
	for _, r := range timed {
		orig += r.OriginalNS
		port += r.GoNS
	}
	top := math.Max(math.Max(orig, port), 1)
	noSpeed := c.noSpeed()
	bar := func(v float64) float64 {
		if noSpeed {
			return 0
		}
		return math.Max(5, 470*v/top)
	}
	timing := func(v float64) string {
		if noSpeed {
			return "–"
		}
		return ns(v)
	}
	speed := speedPhrase(c.Speedup)
	switch {
	case c.notMeasured():
		speed = notMeasuredText
	case c.nothingTimed():
		speed = nothingToCompare
	}
	all := c.Matched == c.Cases && c.Cases > 0 && c.Accepted == 0
	// A module recorded from one input has one case, so every count here reads singular for one.
	var headline string
	switch {
	case all:
		headline = "Same result as the original on all " + Count(c.Cases, "recorded case")
	case c.Accepted > 0:
		noun := "differences"
		if c.Accepted == 1 {
			noun = "difference"
		}
		headline = fmt.Sprintf("%d of %s match, %d accepted as known %s", c.exact(), Count(c.Cases, "recorded case"), c.Accepted, noun)
	default:
		headline = fmt.Sprintf("%d of %s match the original", c.Matched, Count(c.Cases, "recorded case"))
	}
	perCall := "per call, all functions"
	switch {
	case len(timed) == 1:
		perCall = "per call"
	case len(timed) < len(c.Bench):
		perCall = "per call, matching functions"
	}
	if c.notMeasured() {
		perCall = "per call"
	}
	// A unit `enable` cannot switch is not "switched off": that would say it could be turned on.
	// REPORT.md says the same words.
	state := "not switched by enable"
	if c.Enabled != nil {
		state = "switched off"
		if *c.Enabled {
			state = "switched on"
		}
	}
	titleSize := 34
	if len([]rune(c.Module)) > 22 {
		titleSize = 24
	}
	loosened := ""
	if c.Comparison != "comparison: exact" {
		loosened = c.Comparison
	}
	label := fmt.Sprintf("%s: %d of %s match", c.Module, c.exact(), Count(c.Cases, "recorded case"))
	if c.Accepted > 0 {
		label += fmt.Sprintf(", %d accepted as known differences", c.Accepted)
	}
	label += ", " + speed
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%[1]d" height="%[2]d" viewBox="0 0 %[1]d %[2]d" role="img" aria-label="%[3]s">
<rect width="%[1]d" height="%[2]d" fill="#ffffff"/>
<g font-family="%[4]s">
<text x="140" y="94" font-size="34" font-weight="700" fill="#1a1a1a">go-anything</text>
<text x="380" y="94" font-size="%[5]d" font-weight="700" fill="#1a1a1a">%[6]s, ported to <tspan fill="%[7]s">Go</tspan></text>
<text x="64" y="140" font-size="18" fill="#666666">%[8]s (%[9]s) · %[10]s</text>
<rect x="64" y="172" width="520" height="230" rx="20" fill="#ffffff" stroke="#e5e5e5" stroke-width="3"/>
<text x="96" y="218" font-size="26" font-weight="700" fill="#1a1a1a">Original</text>
<text x="552" y="218" font-size="17" fill="#666666" text-anchor="end">%[11]s</text>
<text x="96" y="318" font-family="%[12]s" font-size="64" font-weight="700" fill="#1a1a1a">%[13]s</text>
<rect x="96" y="360" width="%[14]d" height="14" rx="7" fill="#9e9e9e"/>
<rect x="616" y="172" width="520" height="230" rx="20" fill="#eefafd" stroke="#9bd6e5" stroke-width="3"/>
<text x="648" y="218" font-size="26" font-weight="700" fill="#1a1a1a">Go port</text>
<text x="1104" y="218" font-size="17" fill="#666666" text-anchor="end">%[15]s</text>
<text x="648" y="318" font-family="%[12]s" font-size="64" font-weight="700" fill="%[7]s">%[16]s</text>
<rect x="648" y="360" width="%[17]d" height="14" rx="7" fill="%[7]s"/>
<text x="600" y="460" font-size="28" fill="#1a1a1a" text-anchor="middle">%[18]s: <tspan font-weight="700" fill="%[7]s">%[19]s</tspan></text>
<text x="600" y="500" font-size="18" fill="#777777" text-anchor="middle">Fallback to the original: %[20]s of cases · call included · %[21]s</text>
<text x="600" y="528" font-size="16" fill="#b45309" text-anchor="middle">%[22]s</text>
<text x="600" y="556" font-size="17" fill="#888888" text-anchor="middle">github.com/boracomet/go-anything</text>
</g>
</svg>
`, w, h, esc(label), font, titleSize, esc(c.Module), accent, esc(c.Unit), esc(c.Language), esc(strings.Join(c.Funcs, ", ")),
		perCall, mono, esc(timing(orig)), int(math.Round(bar(orig))), state, esc(timing(port)), int(math.Round(bar(port))),
		esc(headline), esc(speed), esc(c.fallbackPercent()), esc(c.Machine), esc(loosened))
}
