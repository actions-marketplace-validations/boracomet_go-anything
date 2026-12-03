package cparules

import "testing"

func TestCompileJSRegExp(t *testing.T) {
	cases := []struct {
		pattern, input string
		want           bool
	}{
		{`break[\s\w]+omitted`, "break   was omitted", true},
		{`no break:\s?\w+`, "no break:reason", true},
		{`no break:\s?\w+`, "no break: ", false},
		{`a.b`, "a\nb", false},
		{`a.b`, "aéb", true},
		{`^x\s$`, "x　", true},
		{`[a-]z`, "-z", true},
	}
	for _, c := range cases {
		re, err := compileJSRegExp(c.pattern)
		if err != nil {
			t.Fatalf("%s: %v", c.pattern, err)
		}
		if got, _ := re.test(c.input); got != c.want {
			t.Errorf("%s on %q: got %v", c.pattern, c.input, got)
		}
	}
	for _, bad := range []string{`(?=a)`, `\p{L}`, `a{,2}`, `\1`, `\b`} {
		if _, err := compileJSRegExp(bad); err == nil {
			t.Errorf("%s: expected unsupported", bad)
		}
	}
}
