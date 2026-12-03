package analyze_test

// The Go counterparts of rust-anything's tests/report.rs: what the plan (`analyze`'s Markdown)
// says about units you cannot start with. Test-only: written by the parity slice of
// internal/report, which owns the card, not this package.

import (
	"strings"
	"testing"
)

// The reference's `a_parse_error_names_a_status_that_exists_and_an_empty_start_here_explains_itself`,
// on its fixture `broken-source` (written here: one file that does not parse, one that exports
// only a constant).
func TestParityAParseErrorNamesAStatusThatExistsAndAnEmptyStartHereExplainsItself(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json":  `{"name":"broken-source","version":"1.0.0"}` + "\n",
		"src/broken.ts": "export function f( { return\n",
		"src/ok.ts":     "export const answer = 42;\n",
	})
	md := run(t, root).Markdown("broken-source")
	if !strings.Contains(md, "marked caution") || strings.Contains(md, "marked partial") {
		t.Errorf("the parse-error note should name a real status:\n%s", md)
	}
	if !strings.Contains(md, "No unit exports anything a bridge can carry") || strings.Contains(md, "See the blocked units") {
		t.Errorf("an empty start here should say why:\n%s", md)
	}
}

// The reference's `an_empty_start_here_with_only_kept_units_says_so`.
func TestParityAnEmptyStartHereWithOnlyKeptUnitsSaysSo(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json":   `{"name":"ui","dependencies":{"react":"18.0.0"}}`,
		"src/Button.tsx": "export function Button() { return <button>hi</button>; }\n",
	})
	md := run(t, root).Markdown("ui")
	if !strings.Contains(md, "every unit stays in the source language") || strings.Contains(md, "No unit exports anything") {
		t.Errorf("%s", md)
	}
}

// The reference's `a_one_line_unit_prints_one_line_not_one_lines`.
func TestParityAOneLineUnitPrintsOneLineNotOneLines(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json": `{"name":"one","version":"1.0.0"}` + "\n",
		"src/math.ts":  "export function add(a, b) { return a + b }\n",
	})
	md := run(t, root).Markdown("oneline")
	for _, want := range []string{"1 source file (1 line)", "1 line in 1 file"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q missing:\n%s", want, md)
		}
	}
	if strings.Contains(md, "1 lines") {
		t.Errorf("%s", md)
	}
}

// The reference's `the_risk_guide_is_left_out_when_no_unit_has_a_risk`.
func TestParityTheRiskGuideIsLeftOutWhenNoUnitHasARisk(t *testing.T) {
	root := scratch(t, map[string]string{
		"package.json": `{"name":"tiny","version":"1.0.0"}` + "\n",
		"src/yes.ts":   "export function yes(): boolean { return true }\n",
	})
	r := run(t, root)
	for _, u := range r.Units {
		if len(u.Risks) != 0 {
			t.Fatalf("%s has risks: %v", u.ID, u.Risks)
		}
	}
	if md := r.Markdown("tiny"); strings.Contains(md, "## Risk guide") {
		t.Errorf("%s", md)
	}
	// A unit with a risk still gets the guide, with that risk under it.
	root = scratch(t, map[string]string{
		"package.json": `{"name":"tiny","version":"1.0.0"}` + "\n",
		"src/yes.ts":   "export function read(s: string): unknown { return JSON.parse(s) }\n",
	})
	md := run(t, root).Markdown("tiny")
	_, guide, ok := strings.Cut(md, "## Risk guide\n")
	if !ok || !strings.HasPrefix(strings.TrimLeft(guide, " \n"), "- **") {
		t.Errorf("%s", md)
	}
}
