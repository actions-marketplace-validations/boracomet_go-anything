package ts

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/modules"
)

// rust-anything src/ts/deps.rs `knows_common_packages`. The table names Go modules here: the
// reference's `json5` crate is a good fit, the Go table's `hujson` a partial one, so the json5
// row is checked for being known, and `jiti` (no counterpart in either) for its fit.
func TestParityKnowsCommonPackages(t *testing.T) {
	p := &Plugin{}
	if m, ok := p.Lookup("json5"); !ok || m.Go == "" || m.Fit == modules.None {
		t.Errorf("json5: %+v %v", m, ok)
	}
	if m, ok := p.Lookup("jiti"); !ok || m.Fit != modules.None {
		t.Errorf("jiti: %+v %v", m, ok)
	}
	if m, ok := p.Lookup("left-pad-but-new"); ok {
		t.Errorf("an unknown package was guessed: %+v", m)
	}
}

// The TS line of rust-anything src/lang/effects.rs `environment_clock_and_state_are_found`: an
// environment read with a parameter passed is still a reason, and says so.
func TestParityEnvironmentIsFound(t *testing.T) {
	if why := reasonText([]string{"x"}, "function f(x){ return process.env.HOME + x }"); !strings.Contains(why, "environment") {
		t.Errorf("%q", why)
	}
}

// The `/* */` cases of rust-anything src/lang/syntax.rs, counted by the TS/JS plugin's own
// counter (`loc`, which `analyze`, `map` and `gate` share): TS/JS has the reference's default
// prefixes, the ones its tests use for C, Go and Java.
func TestParityTSCountsBlockCommentsLikeTheReference(t *testing.T) {
	for text, want := range map[string]int{
		// a_line_starting_with_a_dereference_is_code
		"/*\n * Doubles it.\n *\n */\nfunction twice(p) {\n  *p\n}\n": 3,
		// a_block_comment_without_leading_stars_is_not_code
		"/*\nAdds numbers.\nIt has one function.\n*/\nexport function add(a, b) {\n\treturn a + b\n}\n": 3,
		// code_after_the_end_of_a_block_comment_still_counts
		"/*\nnotes\n*/ let a = 1;\n":          1,
		"/* note */ let a = 1;\n":             1,
		"/* a */ /* b */ let a = 1;\n":        1,
		"/* a */ /* b\nmore\n*/ let a = 1;\n": 1,
		"/* a */\n/*\nb\n*/\n// c\n":          0,
		// a_block_comment_opens_only_at_the_start_of_a_line
		"const s = \"/*\"\nx = 1\ny = 2\n": 3,
		"x = 1 /* note\ny = 2\n":           2,
		// the_star_style_block_comment_is_still_not_code
		"/**\n * Adds.\n *\n */\nfunction add() {}\n": 1,
	} {
		if n := loc(text); n != want {
			t.Errorf("%q: got %d, want %d", text, n, want)
		}
	}
}
