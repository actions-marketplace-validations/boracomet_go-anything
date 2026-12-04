// `new RegExp(pattern, "u").test(string)` for the patterns rule options give (no-param-reassign's
// ignorePropertyModificationsForRegex), on regexpp's AST: a backtracking matcher for a subset
// of the syntax. Anything outside the subset (backreferences, lookarounds, property escapes,
// v-mode class expressions) or a pattern that does not parse bails, so ESLint runs the file.

package globalrules

import (
	"unicode/utf8"

	"eslintgo/jsval"
	"eslintgo/regexpp"
	"eslintgo/rule"
)

// jsRegExpU is a compiled pattern with the u flag.
type jsRegExpU struct{ pattern *regexpp.Node }

// compileRegExpU is `new RegExp(pattern, "u")`; it bails on a pattern that does not parse (the
// constructor throws a SyntaxError) and on syntax the matcher does not cover.
func compileRegExpU(pattern string) *jsRegExpU {
	p, err := regexpp.NewParser(regexpp.Options{}).ParsePattern(pattern, 0, -1, regexpp.PatternFlags{Unicode: true})
	if err != nil {
		rule.Bail("new RegExp(%q, \"u\") throws or is not reproduced: %v", pattern, err)
	}
	checkRegExpSubset(p)
	return &jsRegExpU{pattern: p}
}

func checkRegExpSubset(n *regexpp.Node) {
	if n == nil {
		return
	}
	switch n.Type {
	case regexpp.TypePattern, regexpp.TypeCapturingGroup:
		for _, a := range n.Alternatives {
			checkRegExpSubset(a)
		}
	case regexpp.TypeGroup:
		if n.Modifiers != nil {
			rule.Bail("regexp modifiers")
		}
		for _, a := range n.Alternatives {
			checkRegExpSubset(a)
		}
	case regexpp.TypeAlternative:
		for _, e := range n.Elements {
			checkRegExpSubset(e)
		}
	case regexpp.TypeQuantifier:
		checkRegExpSubset(n.Element)
	case regexpp.TypeCharacter:
	case regexpp.TypeCharacterSet:
		if n.Kind == "property" {
			rule.Bail("regexp property escape")
		}
	case regexpp.TypeCharacterClass:
		if n.UnicodeSets {
			rule.Bail("regexp v-mode class")
		}
		for _, e := range n.Elements {
			switch e.Type {
			case regexpp.TypeCharacter, regexpp.TypeCharacterClassRange:
			case regexpp.TypeCharacterSet:
				if e.Kind == "property" {
					rule.Bail("regexp property escape")
				}
			default:
				rule.Bail("regexp class element %s", e.Type)
			}
		}
	case regexpp.TypeAssertion:
		if n.Kind != "start" && n.Kind != "end" && n.Kind != "word" {
			rule.Bail("regexp %s assertion", n.Kind)
		}
	default:
		rule.Bail("regexp %s", n.Type)
	}
}

// test is RegExp.prototype.test(s) with lastIndex 0 (the regexp is not global).
func (re *jsRegExpU) test(s string) bool {
	var in []rune
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size <= 1 {
			rule.Bail("regexp test of a string with a lone surrogate")
		}
		in = append(in, r)
		i += size
	}
	m := &reMatcher{in: in, steps: 0}
	for start := 0; start <= len(in); start++ {
		if m.alts(re.pattern.Alternatives, start, func(int) bool { return true }) {
			return true
		}
	}
	return false
}

type reMatcher struct {
	in    []rune
	steps int
}

func (m *reMatcher) tick() {
	m.steps++
	if m.steps > 1_000_000 {
		rule.Bail("regexp matching takes too long")
	}
}

func (m *reMatcher) alts(alts []*regexpp.Node, pos int, k func(int) bool) bool {
	for _, a := range alts {
		if m.seq(a.Elements, pos, k) {
			return true
		}
	}
	return false
}

func (m *reMatcher) seq(elems []*regexpp.Node, pos int, k func(int) bool) bool {
	if len(elems) == 0 {
		return k(pos)
	}
	return m.node(elems[0], pos, func(p int) bool { return m.seq(elems[1:], p, k) })
}

func (m *reMatcher) node(n *regexpp.Node, pos int, k func(int) bool) bool {
	m.tick()
	switch n.Type {
	case regexpp.TypeGroup, regexpp.TypeCapturingGroup:
		return m.alts(n.Alternatives, pos, k)
	case regexpp.TypeQuantifier:
		return m.repeat(n, pos, 0, k)
	case regexpp.TypeAssertion:
		ok := false
		switch n.Kind {
		case "start":
			ok = pos == 0
		case "end":
			ok = pos == len(m.in)
		case "word":
			a := pos > 0 && isRegExpWordChar(m.in[pos-1])
			b := pos < len(m.in) && isRegExpWordChar(m.in[pos])
			ok = (a != b) != n.Negate
		}
		return ok && k(pos)
	default:
		if pos < len(m.in) && m.char(n, m.in[pos]) {
			return k(pos + 1)
		}
		return false
	}
}

// repeat matches the quantifier's element count or more times; an iteration that matches
// the empty string once min is reached fails (RepeatMatcher's step 2.b).
func (m *reMatcher) repeat(q *regexpp.Node, pos int, count float64, k func(int) bool) bool {
	more := func() bool {
		if count >= q.Max {
			return false
		}
		return m.node(q.Element, pos, func(p int) bool {
			if p == pos && count >= q.Min {
				return false
			}
			return m.repeat(q, p, count+1, k)
		})
	}
	if count < q.Min {
		return more()
	}
	if q.Greedy {
		return more() || k(pos)
	}
	return k(pos) || more()
}

func (m *reMatcher) char(n *regexpp.Node, c rune) bool {
	switch n.Type {
	case regexpp.TypeCharacter:
		return rune(n.Value) == c
	case regexpp.TypeCharacterClassRange:
		return c >= rune(n.MinChar.Value) && c <= rune(n.MaxChar.Value)
	case regexpp.TypeCharacterSet:
		var ok bool
		switch n.Kind {
		case "any":
			return c != '\n' && c != '\r' && c != 0x2028 && c != 0x2029
		case "digit":
			ok = c >= '0' && c <= '9'
		case "space":
			ok = jsval.IsJSSpace(c)
		case "word":
			ok = isRegExpWordChar(c)
		}
		return ok != n.Negate
	case regexpp.TypeCharacterClass:
		in := false
		for _, e := range n.Elements {
			if m.char(e, c) {
				in = true
				break
			}
		}
		return in != n.Negate
	}
	rule.Bail("regexp %s", n.Type)
	return false
}

func isRegExpWordChar(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}
