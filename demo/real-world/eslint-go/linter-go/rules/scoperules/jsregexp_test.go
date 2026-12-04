package scoperules

import (
	"errors"
	"testing"

	"eslintgo/rule"
)

func TestJSRegExp(t *testing.T) {
	cases := []struct {
		pattern, s string
		want       bool
	}{
		{"^_", "_a", true}, {"^_", "a_", false}, {"[iI]gnored", "xIgnored", true},
		{"^(?:ignore|_)$", "ignore", true}, {"^(?:ignore|_)$", "ignored", false},
		{"[^a]", "a", false}, {"[^]", "a", true}, {"[]", "a", false}, {"\\s", "　", true},
		{"\\S+", " ", false}, {"a.b", "a b", false}, {"a.b", "aéb", true}, {"\\bfoo", "a foo", true},
		{"^\\w+$", "é", false}, {"x{2,3}", "xx", true}, {"[a\\d]", "5", true},
	}
	for _, c := range cases {
		r := newJSRegExpU(c.pattern)
		if got := r.test(c.s); got != c.want {
			t.Errorf("/%s/u.test(%q) = %v, want %v (%s)", c.pattern, c.s, got, c.want, r.re)
		}
	}
	for src, want := range map[string]string{"": "/(?:)/u", "a/b": "/a\\/b/u", "[/]": "/[/]/u", "\\/": "/\\//u", "a\nb": "/a\\nb/u", "\\\n": "/\\n/u"} {
		if got := (&jsRegExp{source: src}).String(); got != want {
			t.Errorf("toString(%q) = %q, want %q", src, got, want)
		}
	}
	for _, p := range []string{"(?=a)", "(a)\\1", "\\p{L}", "(", "(?i:a)"} {
		func() {
			defer func() {
				var u *rule.Unsupported
				if e, ok := recover().(error); !ok || !errors.As(e, &u) {
					t.Errorf("%q: expected a bail", p)
				}
			}()
			newJSRegExpU(p)
		}()
	}
}
