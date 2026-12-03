package card

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/mismatch"
)

func tru() *bool { b := true; return &b }

func sample() *Card {
	return &Card{
		Schema: Schema, At: "2026-11-28T10:00:00Z", Port: "0123456789abcdef", Module: "fuzzy-go", Unit: "app.py",
		Language: "Python", LangID: "python", Funcs: []string{"dedupe"}, Cases: 412, Matched: 412,
		Comparison: "comparison: exact", Measured: true, Speedup: 31.4,
		Bench:   []BenchRow{{Fn: "dedupe", Cases: 412, OriginalNS: 9_120_000, GoNS: 290_000, Speedup: 31.4}},
		Enabled: tru(), Machine: "Apple M4, 10 cores, macOS",
	}
}

func mustBeXML(t *testing.T, doc string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(doc))
	for {
		if _, err := dec.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("not well-formed XML: %v\n%s", err, doc)
		}
	}
}

func has(t *testing.T, doc string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(doc, w) {
			t.Errorf("%q missing:\n%s", w, doc)
		}
	}
}

func lacks(t *testing.T, doc string, nots ...string) {
	t.Helper()
	for _, w := range nots {
		if strings.Contains(doc, w) {
			t.Errorf("%q present:\n%s", w, doc)
		}
	}
}

func TestTableSpeedNamesASlowdownBelowParity(t *testing.T) {
	if got := tableSpeed(2); got != "2.0x" {
		t.Error(got)
	}
	if got := tableSpeed(0.5); got != "2.0x slower" {
		t.Error(got)
	}
}

func TestEscEncodesSVGSpecialCharactersOnce(t *testing.T) {
	if got := esc(`&<>"`); got != "&amp;&lt;&gt;&quot;" {
		t.Error(got)
	}
	if got := esc("&lt;"); got != "&amp;lt;" {
		t.Error(got)
	}
}

func TestAValueThatRoundsUpToTheNextUnitPrintsInThatUnit(t *testing.T) {
	for in, want := range map[float64]string{
		999.6: "1.0 µs", 999_999: "1.0 ms", 999_999_999: "1.00 s",
		999: "999 ns", 999_000: "999.0 µs", 999_000_000: "999.0 ms",
		500: "500 ns", 1_500_000: "1.5 ms",
	} {
		if got := ns(in); got != want {
			t.Errorf("ns(%v) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[float64]string{9.96: "10x", 9.94: "9.9x", 31.4: "31x"} {
		if got := times(in); got != want {
			t.Errorf("times(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestFallbackPercentDistinguishesRoundedLimitsFromExactLimits(t *testing.T) {
	c := sample()
	c.Cases = 10_000
	for fallback, want := range map[int]string{0: "0.0%", 10_000: "100.0%", 1: "<0.1%", 9_999: ">99.9%"} {
		c.FallbackCases = fallback
		if got := c.fallbackPercent(); got != want {
			t.Errorf("%d: %q, want %q", fallback, got, want)
		}
	}
	c.Cases, c.FallbackCases = 4, 1
	if got := c.fallbackPercent(); got != "25.0%" {
		t.Error(got)
	}
}

func TestTheCardShowsWhatWasMeasured(t *testing.T) {
	svg := sample().SVG()
	if !strings.HasPrefix(svg, "<svg") {
		t.Fatal(svg)
	}
	mustBeXML(t, svg)
	has(t, svg, "fuzzy-go", "9.1 ms", "290.0 µs", "all 412 recorded cases", "31x faster", "switched on", "0.0% of cases", "Apple M4, 10 cores")
	md := sample().Markdown()
	has(t, md, "| Recorded cases matched | 412 / 412 |", "| `dedupe` | 412 | 9.1 ms | 290.0 µs | 31x |", "## `fuzzy-go` in Go")
}

func TestThereIsNoMascotOnTheCard(t *testing.T) {
	svg := sample().SVG()
	// The place at the left of the title is empty: no nested <svg>, no path or image there.
	if strings.Count(svg, "<svg") != 1 {
		t.Errorf("one <svg> expected:\n%s", svg)
	}
	lacks(t, svg, "<path", "<image", "<circle", "rust", "Rust", "erkamyaman")
}

func TestAOneCaseReportReadsSingular(t *testing.T) {
	c := sample()
	c.Cases, c.Matched, c.FallbackCases = 1, 1, 1
	md := c.Markdown()
	has(t, md, "| Fallback to the original | 100.0% (1 of 1 recorded case) |")
	lacks(t, md, "1 recorded cases")
	svg := c.SVG()
	has(t, svg, "Same result as the original on all 1 recorded case:", "1 of 1 recorded case match")
	lacks(t, svg, "1 recorded cases")
	has(t, sample().SVG(), "all 412 recorded cases")
	has(t, sample().Markdown(), "(0 of 412 recorded cases)")
}

func TestAFallbackRateNeverRoundsToNoneOrAll(t *testing.T) {
	c := sample()
	c.Cases, c.FallbackCases = 2001, 1
	has(t, c.SVG(), "Fallback to the original: &lt;0.1% of cases")
	has(t, c.Markdown(), "| Fallback to the original | <0.1% (1 of 2001 recorded cases) |")
	c.Cases, c.FallbackCases = 2000, 1999
	has(t, c.SVG(), "Fallback to the original: &gt;99.9% of cases")
	has(t, c.Markdown(), "| Fallback to the original | >99.9% (1999 of 2000 recorded cases) |")
	c.FallbackCases = 0
	has(t, c.SVG(), "Fallback to the original: 0.0% of cases")
	c.FallbackCases = 2000
	has(t, c.SVG(), "Fallback to the original: 100.0% of cases")
	c.FallbackCases = 1
	has(t, c.SVG(), "Fallback to the original: 0.1% of cases")
}

func TestACardWhoseFunctionsAllFailClaimsNoSpeed(t *testing.T) {
	c := sample()
	c.Bench[0].Failing = true
	c.Speedup = 1
	svg := c.SVG()
	has(t, svg, `<tspan font-weight="700" fill="#00829f">nothing to compare</tspan>`, `recorded cases match, nothing to compare"`, `width="0" height="14"`)
	lacks(t, svg, "faster", "slower")
	has(t, c.Markdown(), "| Speedup, call included | nothing to compare |", "| `dedupe` | 412 | 9.1 ms | 290.0 µs | left out: cases do not match |")
}

func TestNoBenchResultSaysNotMeasuredAndClaimsNoSpeed(t *testing.T) {
	c := sample()
	c.Measured, c.Bench, c.Speedup = false, nil, 0
	svg := c.SVG()
	mustBeXML(t, svg)
	has(t, svg, `fill="#00829f">not measured</tspan>`, "recorded cases match, not measured", `width="0" height="14"`)
	lacks(t, svg, "faster", "slower", "nothing to compare")
	md := c.Markdown()
	has(t, md, "| Speedup, call included | not measured |", "no speed is claimed")
	lacks(t, md, "geometric mean", "| Function |")
}

func TestASlowerPortSaysSlowerInTheLabelAndTablesToo(t *testing.T) {
	c := sample()
	c.Speedup = 0.04
	c.Bench[0] = BenchRow{Fn: "dedupe", Cases: 412, OriginalNS: 290_000, GoNS: 9_120_000, Speedup: 0.04}
	svg := c.SVG()
	has(t, svg, `aria-label="fuzzy-go: 412 of 412 recorded cases match, 25x slower"`, `<tspan font-weight="700" fill="#00829f">25x slower</tspan>`)
	lacks(t, svg, "0.0x")
	has(t, c.Markdown(), "| Speedup, call included | 25x slower (geometric mean) |", "| `dedupe` | 412 | 290.0 µs | 9.1 ms | 25x slower |")
}

func TestTextFromTheProjectIsEscaped(t *testing.T) {
	c := sample()
	c.Unit = "src/<a&b>.ts"
	c.Matched = 400
	svg := c.SVG()
	mustBeXML(t, svg)
	has(t, svg, "src/&lt;a&amp;b&gt;.ts", "400 of 412 recorded cases match")
}

func TestRemainingDifferencesAreListedWhileCasesDiffer(t *testing.T) {
	c := sample()
	if strings.Contains(c.Markdown(), "Remaining differences") {
		t.Fatal("listed with nothing left")
	}
	c.Matched = 400
	path := "$[]"
	c.Differences = []mismatch.Group{{ID: "a1b2c3d4", Fn: "dedupe", Channel: "return", Path: &path, Kind: "value", Cases: 12}}
	has(t, c.Markdown(), "### Remaining differences", "| 12 | `a1b2c3d4` | `dedupe: return $[] (value)` |")
	c.Matched = c.Cases
	lacks(t, c.Markdown(), "Remaining differences")
}

func TestCasesAcceptedAsKnownDifferencesAreNeverCalledTheSameResult(t *testing.T) {
	c := sample()
	c.Accepted = 12
	c.Comparison = "comparison loosened: 12 known differences in known-diffs.jsonl"
	c.Notes = []string{"12 of 412 cases are accepted as known differences"}
	svg := c.SVG()
	lacks(t, svg, "Same result")
	has(t, svg, "400 of 412 recorded cases match, 12 accepted as known differences", "comparison loosened: 12 known differences")
	has(t, c.Markdown(), "| Recorded cases matched | 400 / 412 exactly, 12 accepted as known differences |", "| Comparison | loosened: 12 known differences", "Note: 12 of 412 cases are accepted")
	c.Accepted = 1
	has(t, c.SVG(), "1 accepted as known difference:")
}

func TestALoosenedComparisonIsOnTheCardEvenWhenEveryCaseMatches(t *testing.T) {
	c := sample()
	c.Comparison = "comparison loosened: float tolerance 0.5"
	has(t, c.Markdown(), "| Comparison | loosened: float tolerance 0.5 |")
	has(t, c.SVG(), "comparison loosened: float tolerance 0.5")
	has(t, sample().Markdown(), "| Comparison | exact |")
}

func TestReviewersSeeIntendedDifferencesAndKeptExports(t *testing.T) {
	md := sample().Markdown()
	lacks(t, md, "### Intended differences", "### Kept in Python")
	c := sample()
	c.Intended = []Intended{{Function: "dedupe", Args: `["a|b"]`, Reason: "keeps the first spelling, as the docs say"}}
	c.Kept = []Kept{{Name: "load", File: "app.py", Line: 12, Reason: "reads files"}}
	md = c.Markdown()
	has(t, md,
		"### Intended differences\n\nFrom `known-diffs.jsonl`: the port is meant to differ on these inputs.\n\n| Function | Input | Reason |\n| --- | --- | --- |\n| `dedupe` | `[\"a\\|b\"]` | keeps the first spelling, as the docs say |\n",
		"### Kept in Python\n\n| Export | Where | Reason |\n| --- | --- | --- |\n| `load` | `app.py:12` | reads files |\n")
}

func TestTheSwitchStateIsOnOffOrNotSwitchedByEnable(t *testing.T) {
	c := sample()
	has(t, c.SVG(), ">switched on<")
	f := false
	c.Enabled = &f
	has(t, c.SVG(), ">switched off<")
	has(t, c.Markdown(), "| Switched on | off |")
	c.Enabled = nil
	lacks(t, c.SVG(), "switched on", "switched off")
	has(t, c.Markdown(), "| Switched on | not switched by `enable` |")
}

func TestGeomean(t *testing.T) {
	rows := []BenchRow{{Speedup: 4}, {Speedup: 1}, {Speedup: 100, Failing: true}}
	if g := Geomean(rows); g < 1.99 || g > 2.01 {
		t.Errorf("geomean of 4 and 1 (the failing one left out) is 2, got %v", g)
	}
	if Geomean(nil) != 1 {
		t.Error("no rows is 1")
	}
}
