package boundaries

import (
	"slices"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/syntax"
)

// boundaries.rs `python_code_points_give_the_characters_around_them` (the scan's half).
func TestAConstantComparedWithOrdIsACodePoint(t *testing.T) {
	source := `def width(wc, n=0):
    ucs = ord(wc) if wc else 0
    if ucs and ucs < 32:
        return -1
    if 0x7F <= ucs < 0xA0:
        return -1
    if ord(wc[0]) == 0x300:
        return 0
    if ord(wc) > 0x110000:
        return 8
    if len(wc) > 4:
        return 9
    if n < 50:
        return 2
    return 1


def other(ucs):
    return ucs < 64
`
	got := keysOf(scanOne(t, core.LangPython, syntax.Python, source, "width", "wc", "n"))
	// No character has the code point 0x110000: nothing to try.
	want := []string{"the code point of wc = 32", "the code point of wc = 127", "the code point of wc = 160", "the length of wc = 4", "n = 50", "a code point = 768"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got := keysOf(scanOne(t, core.LangPython, syntax.Python, source, "other", "ucs")); !slices.Equal(got, []string{"ucs = 64"}) {
		t.Errorf("a name another function assigns from ord(): %q", got)
	}
	// ord() is Python's: a function of that name in another language is a call like any other.
	js := "export function f(c: string): boolean { return ord(c) < 32 }\n"
	if f := scanOne(t, core.LangTS, syntax.TypeScript, js, "f", "c"); len(f.Constants) > 0 && f.Constants[0].CodePoint {
		t.Errorf("%+v", f.Constants)
	}
}

// boundaries.rs `a_code_point_name_is_read_in_its_own_scope_from_the_call_itself`.
func TestACodePointNameIsReadInItsOwnScopeFromTheCallItself(t *testing.T) {
	source := `def total(s, c):
    total = sum(ord(x) for x in s)
    if total > 100:
        return 1
    def helper(x):
        n = ord(x)
        return n
    n = s.count(c)
    if n < 70:
        return 2
    class Table:
        k = ord("a")
    k = len(s)
    p = (ord(c))
    if k < 90:
        return 3
    return p == 0x41
`
	for _, c := range scanOne(t, core.LangPython, syntax.Python, source, "total", "s", "c").Constants {
		if want := c.Number.RatString() == "65"; c.CodePoint != want {
			t.Errorf("%s: code point %v, want %v", c.Key(), c.CodePoint, want)
		}
	}
}

func TestACodePointIsHitByItsCharacterOnly(t *testing.T) {
	c := scanOne(t, core.LangPython, syntax.Python, "def f(c):\n    return ord(c) < 32\n", "f", "c").Constants[0]
	for text, want := range map[string]bool{" ": true, "!": false, "": false, "a b": false} {
		if c.HitBy(jsonv.StringValue(text)) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
	if c.HitBy(jsonv.IntValue(32)) {
		t.Error("the number itself is no character")
	}
}
