package card

import "testing"

// The reference's `the_card_says_not_switched_for_a_unit_enable_cannot_switch`.
func TestParityTheCardSaysNotSwitchedForAUnitEnableCannotSwitch(t *testing.T) {
	stateOf := func(enabled *bool) *Card {
		c := sample()
		c.Enabled = enabled
		return c
	}
	// C, Ruby, PHP, Swift and the others `enable` does not switch are not "switched off": that
	// reads as if they could be turned on.
	none := stateOf(nil)
	has(t, none.SVG(), "not switched by enable")
	lacks(t, none.SVG(), "switched off", "switched on")
	has(t, none.Markdown(), "| Switched on | not switched by `enable` |")
	on, off := true, false
	has(t, stateOf(&on).SVG(), ">switched on<")
	has(t, stateOf(&off).SVG(), ">switched off<")
}

// The reference's `reviewers_see_the_end_state_intended_differences_and_kept_exports` (the
// intended differences and kept exports alone: TestReviewersSeeIntendedDifferencesAndKeptExports).
func TestParityReviewersSeeTheEndStateIntendedDifferencesAndKeptExports(t *testing.T) {
	md := sample().Markdown()
	has(t, md, "| End state | not chosen |")
	lacks(t, md, "### Intended differences", "### Kept in Python")
	c := sample()
	c.EndState = "replace"
	c.Intended = []Intended{{Function: "dedupe", Args: `["a|b"]`, Reason: "keeps the first spelling, as the docs say"}}
	c.Kept = []Kept{{Name: "load", File: "app.py", Line: 12, Reason: "reads files"}}
	md = c.Markdown()
	has(t, md,
		"| End state | replace: delete the original once callers use the Go |",
		"### Intended differences\n\nFrom `known-diffs.jsonl`: the port is meant to differ on these inputs.\n\n| Function | Input | Reason |\n| --- | --- | --- |\n| `dedupe` | `[\"a\\|b\"]` | keeps the first spelling, as the docs say |\n",
		"### Kept in Python\n\n| Export | Where | Reason |\n| --- | --- | --- |\n| `load` | `app.py:12` | reads files |\n")
	for state, want := range map[string]string{
		"bindings": "| End state | bindings: the bindings stay as public API: version and document them |",
		"scaffold": "| End state | scaffold: delete the bindings at cut-over |",
	} {
		c.EndState = state
		has(t, c.Markdown(), want)
	}
}

// The reference's `a_card_with_nothing_timed_claims_no_speed`. Go's report does not time the port
// itself (it reads `bench`'s result), so an empty timing reads "not measured" where the
// reference reads "nothing to compare"; the promise, no speed claimed, is the same.
func TestParityACardWithNothingTimedClaimsNoSpeed(t *testing.T) {
	c := sample()
	c.Bench = nil
	svg := c.SVG()
	has(t, svg, notMeasuredText)
	lacks(t, svg, "faster", "slower")
	lacks(t, c.Markdown(), "geometric mean")
}
