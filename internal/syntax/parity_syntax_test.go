package syntax

import "testing"

// The comment prefixes rust-anything's `Lang::comment_prefixes` gives each language: C, Go,
// Java, TS/JS and the other `//` languages share one list.
var (
	slashPrefixes = []string{"//", "/*", "* ", "*/"}
	rubyPrefixes  = []string{"#", "=begin"}
)

// rust-anything src/lang/syntax.rs `a_line_starting_with_a_dereference_is_code`.
func TestParityALineStartingWithADereferenceIsCode(t *testing.T) {
	c := "/*\n * Doubles it.\n *\n */\nvoid twice(int *p) {\n  *p *= 2;\n}\n"
	if n := CodeLines(c, slashPrefixes); n != 3 {
		t.Errorf("got %d, want 3", n)
	}
}

// rust-anything src/lang/syntax.rs `a_block_comment_without_leading_stars_is_not_code` (the
// reference counts a Go source file; the same prefixes count every `/* */` language).
func TestParityABlockCommentWithoutLeadingStarsIsNotCode(t *testing.T) {
	src := "/*\nPackage calc adds numbers.\nIt has one function.\n*/\npackage calc\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"
	if n := CodeLines(src, slashPrefixes); n != 4 {
		t.Errorf("got %d, want 4", n)
	}
}

// rust-anything src/lang/syntax.rs `code_after_the_end_of_a_block_comment_still_counts`.
func TestParityCodeAfterTheEndOfABlockCommentStillCounts(t *testing.T) {
	for text, want := range map[string]int{
		// Closing line with code; a one-line block with code; two blocks and then code.
		"/*\nnotes\n*/ int a = 1;\n":          1,
		"/* note */ int a = 1;\n":             1,
		"/* a */ /* b */ int a = 1;\n":        1,
		"/* a */ /* b\nmore\n*/ int a = 1;\n": 1,
		// Nothing but comments.
		"/* a */\n/*\nb\n*/\n// c\n": 0,
	} {
		if n := CodeLines(text, slashPrefixes); n != want {
			t.Errorf("%q: got %d, want %d", text, n, want)
		}
	}
}

// rust-anything src/lang/syntax.rs `a_block_comment_opens_only_at_the_start_of_a_line`.
func TestParityABlockCommentOpensOnlyAtTheStartOfALine(t *testing.T) {
	// A `/*` in a string or after code opens nothing: the lines below stay code.
	if n := CodeLines("s := \"/*\"\nx := 1\ny := 2\n", slashPrefixes); n != 3 {
		t.Errorf("a /* in a string: got %d, want 3", n)
	}
	if n := CodeLines("x := 1 /* note\ny := 2\n", slashPrefixes); n != 2 {
		t.Errorf("a /* after code: got %d, want 2", n)
	}
}

// rust-anything src/lang/syntax.rs `the_star_style_block_comment_is_still_not_code`.
func TestParityTheStarStyleBlockCommentIsStillNotCode(t *testing.T) {
	if n := CodeLines("/**\n * Adds.\n *\n */\nint add() {}\n", slashPrefixes); n != 1 {
		t.Errorf("got %d, want 1", n)
	}
}

// rust-anything src/lang/syntax.rs `ruby_begin_end_block_comment_is_not_code`.
func TestParityRubyBeginEndBlockCommentIsNotCode(t *testing.T) {
	rb := "=begin\nCalc helpers.\nAdds two numbers.\n=end\ndef add(a, b)\n  a + b\nend\n"
	if n := CodeLines(rb, rubyPrefixes); n != 3 {
		t.Errorf("got %d, want 3", n)
	}
	// Trailing text after =begin/=end closes and reopens cleanly; # lines stay excluded.
	withNotes := "=begin module docs\n# nested\n=end end of docs\n# outer\nx = 1\n"
	if n := CodeLines(withNotes, rubyPrefixes); n != 1 {
		t.Errorf("with notes: got %d, want 1", n)
	}
	// Ruby only opens =begin at column 0 followed by whitespace or the end of the line:
	// indented text or identifier-glued words do not open a block.
	nonBlock := "s = <<~TXT\n  =begin\n  keep\n  =end\nTXT\n=begin_not_comment = 1\nx = 2\n"
	if n := CodeLines(nonBlock, rubyPrefixes); n != 7 {
		t.Errorf("not a block: got %d, want 7", n)
	}
}
