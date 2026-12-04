// The `new RegExp(pattern, "u")` options of no-unused-vars (varsIgnorePattern, ...): `test` and
// `toString` (V8's EscapeRegExpSource), for the patterns whose match can be decided exactly
// with Go's regexp. A pattern is parsed with regexpp and translated to RE2 syntax; anything
// whose meaning RE2 does not share (lookarounds, backreferences, property escapes, modifiers)
// bails, as does a pattern V8 would reject. Without backreferences and lookarounds the
// language is regular, so whether a match exists does not depend on the engine.

package scoperules

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"eslintgo/ast"
	"eslintgo/regexpp"
	"eslintgo/rule"
)

// jsRegExp is a RegExp built with the u flag.
type jsRegExp struct {
	source string
	re     *regexp.Regexp
}

// newJSRegExpU is `new RegExp(source, "u")`.
func newJSRegExpU(source string) *jsRegExp {
	pattern, err := regexpp.NewParser(regexpp.Options{}).ParsePattern(source, 0, -1, regexpp.PatternFlags{Unicode: true})
	if err != nil {
		rule.Bail("RegExp %q: %v", source, err)
	}
	// Unanchored, as RegExp#test searches; `^` and `$` become \A and \z where they appear.
	var b strings.Builder
	translateRegExpNode(&b, pattern)
	re, cerr := regexp.Compile(b.String())
	if cerr != nil {
		rule.Bail("RegExp %q: RE2 cannot compile %q: %v", source, b.String(), cerr)
	}
	return &jsRegExp{source: source, re: re}
}

// test is RegExp#test (no g or y flag, so lastIndex plays no part).
func (r *jsRegExp) test(s string) bool {
	if !utf8.ValidString(s) {
		rule.Bail("RegExp test on a string with lone surrogates")
	}
	return r.re.MatchString(s)
}

// String is RegExp#toString: "/" + EscapeRegExpSource(source) + "/u".
func (r *jsRegExp) String() string {
	return "/" + escapeRegExpSource(r.source) + "/u"
}

func isLineTerminatorUnit(u uint16) bool {
	return u == '\n' || u == '\r' || u == 0x2028 || u == 0x2029
}

// escapeRegExpSource is V8's EscapeRegExpSource: `/` outside a class and line terminators are
// escaped; an empty source is "(?:)".
func escapeRegExpSource(source string) string {
	if source == "" {
		return "(?:)"
	}
	src := ast.UTF16(source)
	var out []uint16
	inClass := false
	for s := 0; s < len(src); {
		c := src[s]
		switch {
		case c == '\\':
			if s+1 < len(src) && isLineTerminatorUnit(src[s+1]) {
				// This '\' is dropped since the next character itself is escaped.
				s++
				continue
			}
			out = append(out, c)
			s++
			if s == len(src) {
				continue
			}
		case c == '/' && !inClass:
			out = append(out, '\\')
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '\n':
			out = append(out, ast.UTF16(`\n`)...)
			s++
			continue
		case c == '\r':
			out = append(out, ast.UTF16(`\r`)...)
			s++
			continue
		case c == 0x2028:
			out = append(out, ast.UTF16(` `)...)
			s++
			continue
		case c == 0x2029:
			out = append(out, ast.UTF16(` `)...)
			s++
			continue
		}
		out = append(out, src[s])
		s++
	}
	return string(ast.WTF8(nil, out))
}

type cpRange struct{ lo, hi int }

// jsSpaceRanges is \s: WhiteSpace and LineTerminator.
var jsSpaceRanges = []cpRange{{0x9, 0xd}, {0x20, 0x20}, {0xa0, 0xa0}, {0x1680, 0x1680}, {0x2000, 0x200a},
	{0x2028, 0x2029}, {0x202f, 0x202f}, {0x205f, 0x205f}, {0x3000, 0x3000}, {0xfeff, 0xfeff}}

var (
	jsDigitRanges = []cpRange{{'0', '9'}}
	// \w with the u flag and without i: ASCII word characters.
	jsWordRanges = []cpRange{{'0', '9'}, {'A', 'Z'}, {'_', '_'}, {'a', 'z'}}
	// `.` without the s flag: everything but line terminators.
	jsDotRanges = complementRanges([]cpRange{{'\n', '\n'}, {'\r', '\r'}, {0x2028, 0x2029}})
)

func normalizeRanges(rs []cpRange) []cpRange {
	rs = append([]cpRange(nil), rs...)
	sort.Slice(rs, func(i, j int) bool { return rs[i].lo < rs[j].lo })
	var out []cpRange
	for _, r := range rs {
		if n := len(out); n > 0 && r.lo <= out[n-1].hi+1 {
			if r.hi > out[n-1].hi {
				out[n-1].hi = r.hi
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func complementRanges(rs []cpRange) []cpRange {
	rs = normalizeRanges(rs)
	var out []cpRange
	next := 0
	for _, r := range rs {
		if r.lo > next {
			out = append(out, cpRange{next, r.lo - 1})
		}
		next = r.hi + 1
	}
	if next <= 0x10ffff {
		out = append(out, cpRange{next, 0x10ffff})
	}
	return out
}

// writeClass writes a set of code points as an RE2 class; an empty set matches nothing.
func writeClass(b *strings.Builder, rs []cpRange) {
	rs = normalizeRanges(rs)
	if len(rs) == 0 {
		b.WriteString(`[^\x00-\x{10FFFF}]`)
		return
	}
	b.WriteByte('[')
	for _, r := range rs {
		fmt.Fprintf(b, `\x{%X}`, r.lo)
		if r.hi != r.lo {
			fmt.Fprintf(b, `-\x{%X}`, r.hi)
		}
	}
	b.WriteByte(']')
}

func characterSetRanges(n *regexpp.Node) []cpRange {
	var rs []cpRange
	switch n.Kind {
	case "any":
		return jsDotRanges
	case "digit":
		rs = jsDigitRanges
	case "space":
		rs = jsSpaceRanges
	case "word":
		rs = jsWordRanges
	default:
		rule.Bail("RegExp character set %s", n.Kind)
	}
	if n.Negate {
		return complementRanges(rs)
	}
	return rs
}

func checkCodePoint(cp int) int {
	if cp >= 0xd800 && cp <= 0xdfff {
		rule.Bail("RegExp with a lone surrogate")
	}
	return cp
}

func translateRegExpNode(b *strings.Builder, n *regexpp.Node) {
	switch n.Type {
	case regexpp.TypePattern, regexpp.TypeGroup, regexpp.TypeCapturingGroup:
		if n.Modifiers != nil {
			rule.Bail("RegExp modifiers")
		}
		b.WriteString("(?:")
		for i, alt := range n.Alternatives {
			if i > 0 {
				b.WriteByte('|')
			}
			translateRegExpNode(b, alt)
		}
		b.WriteByte(')')
	case regexpp.TypeAlternative:
		for _, e := range n.Elements {
			translateRegExpNode(b, e)
		}
	case regexpp.TypeCharacter:
		writeClass(b, []cpRange{{checkCodePoint(n.Value), n.Value}})
	case regexpp.TypeCharacterSet:
		writeClass(b, characterSetRanges(n))
	case regexpp.TypeCharacterClass:
		if n.UnicodeSets {
			rule.Bail("RegExp v-mode class")
		}
		var rs []cpRange
		for _, e := range n.Elements {
			switch e.Type {
			case regexpp.TypeCharacter:
				rs = append(rs, cpRange{checkCodePoint(e.Value), e.Value})
			case regexpp.TypeCharacterClassRange:
				rs = append(rs, cpRange{checkCodePoint(e.MinChar.Value), checkCodePoint(e.MaxChar.Value)})
			case regexpp.TypeCharacterSet:
				rs = append(rs, characterSetRanges(e)...)
			default:
				rule.Bail("RegExp class element %s", e.Type)
			}
		}
		if n.Negate {
			rs = complementRanges(rs)
		}
		writeClass(b, rs)
	case regexpp.TypeAssertion:
		switch n.Kind {
		case "start":
			b.WriteString(`\A`)
		case "end":
			b.WriteString(`\z`)
		case "word":
			if n.Negate {
				b.WriteString(`\B`)
			} else {
				b.WriteString(`\b`)
			}
		default:
			rule.Bail("RegExp %s assertion", n.Kind)
		}
	case regexpp.TypeQuantifier:
		if n.Min > 1000 || (!math.IsInf(n.Max, 1) && n.Max > 1000) {
			rule.Bail("RegExp quantifier over 1000")
		}
		b.WriteString("(?:")
		translateRegExpNode(b, n.Element)
		b.WriteByte(')')
		switch {
		case math.IsInf(n.Max, 1):
			fmt.Fprintf(b, "{%d,}", int(n.Min))
		default:
			fmt.Fprintf(b, "{%d,%d}", int(n.Min), int(n.Max))
		}
	default:
		rule.Bail("RegExp %s", n.Type)
	}
}
