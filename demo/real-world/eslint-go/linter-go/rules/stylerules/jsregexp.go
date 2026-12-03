// `new RegExp(pattern, "u").test(string)` for the rule options that take a pattern
// (dot-notation allowPattern, object-shorthand methodsIgnorePattern, default-case
// commentPattern). The pattern is parsed with regexpp and translated to Go's regexp where
// the two agree (characters, classes, \d \w \s, ^ $ \b, groups, quantifiers); anything else
// (lookarounds, backreferences, property escapes, modifiers, case folding) bails.

package stylerules

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"eslintgo/regexpp"
	"eslintgo/rule"
)

// jsRegExp is a compiled `new RegExp(pattern, "u")`.
type jsRegExp struct{ re *regexp.Regexp }

// newJSRegExpU compiles `new RegExp(pattern, "u")`, bailing where the translation is not
// exact (and on a pattern JavaScript rejects: ESLint would crash).
func newJSRegExpU(pattern string) *jsRegExp {
	p := regexpp.NewParser(regexpp.Options{})
	pat, err := p.ParsePattern(pattern, 0, -1, regexpp.PatternFlags{Unicode: true})
	if err != nil {
		rule.Bail("invalid RegExp option %q", pattern)
	}
	var b strings.Builder
	translateRegExp(&b, pat)
	re, err := regexp.Compile(b.String())
	if err != nil {
		rule.Bail("RegExp option %q not translatable: %v", pattern, err)
	}
	return &jsRegExp{re: re}
}

// test is RegExp#test (no g or y flag, so no lastIndex).
func (r *jsRegExp) test(s string) bool {
	if !utf8.ValidString(s) {
		rule.Bail("RegExp test on a string with lone surrogates")
	}
	return r.re.MatchString(s)
}

const jsSpaceClass = `\t\n\x{0B}\f\r \x{A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}`

func translateAlternatives(b *strings.Builder, alts []*regexpp.Node) {
	for i, a := range alts {
		if i > 0 {
			b.WriteByte('|')
		}
		for _, e := range a.Elements {
			translateRegExp(b, e)
		}
	}
}

func codePoint(n *regexpp.Node) rune {
	v := n.Value
	if v >= 0xD800 && v <= 0xDFFF {
		rule.Bail("RegExp option with a lone surrogate")
	}
	return rune(v)
}

func translateRegExp(b *strings.Builder, n *regexpp.Node) {
	switch n.Type {
	case regexpp.TypePattern:
		b.WriteString("(?:")
		translateAlternatives(b, n.Alternatives)
		b.WriteString(")")
	case regexpp.TypeGroup:
		if n.Modifiers != nil {
			rule.Bail("RegExp option with modifiers")
		}
		b.WriteString("(?:")
		translateAlternatives(b, n.Alternatives)
		b.WriteString(")")
	case regexpp.TypeCapturingGroup:
		if len(n.References) > 0 {
			rule.Bail("RegExp option with a backreference")
		}
		b.WriteString("(?:")
		translateAlternatives(b, n.Alternatives)
		b.WriteString(")")
	case regexpp.TypeCharacter:
		b.WriteString(regexp.QuoteMeta(string(codePoint(n))))
	case regexpp.TypeCharacterSet:
		b.WriteString(characterSet(n, false))
	case regexpp.TypeCharacterClass:
		if n.UnicodeSets {
			rule.Bail("RegExp option with v-mode class")
		}
		b.WriteByte('[')
		if n.Negate {
			b.WriteByte('^')
		}
		if len(n.Elements) == 0 {
			// [] matches nothing, [^] anything.
			if n.Negate {
				b.WriteString(`\x{0}-\x{10FFFF}]`)
			} else {
				b.WriteString(`^\x{0}-\x{10FFFF}]`)
			}
			return
		}
		for _, e := range n.Elements {
			switch e.Type {
			case regexpp.TypeCharacter:
				fmt.Fprintf(b, `\x{%X}`, codePoint(e))
			case regexpp.TypeCharacterClassRange:
				fmt.Fprintf(b, `\x{%X}-\x{%X}`, codePoint(e.MinChar), codePoint(e.MaxChar))
			case regexpp.TypeCharacterSet:
				b.WriteString(characterSet(e, true))
			default:
				rule.Bail("RegExp option class element %s", e.Type)
			}
		}
		b.WriteByte(']')
	case regexpp.TypeAssertion:
		switch n.Kind {
		case "start":
			b.WriteByte('^')
		case "end":
			b.WriteByte('$')
		case "word":
			if n.Negate {
				b.WriteString(`\B`)
			} else {
				b.WriteString(`\b`)
			}
		default:
			rule.Bail("RegExp option with a %s assertion", n.Kind)
		}
	case regexpp.TypeQuantifier:
		if n.Min > 1000 || (n.Max > 1000 && n.Max < 1e300) {
			rule.Bail("RegExp option with a large quantifier")
		}
		b.WriteString("(?:")
		translateRegExp(b, n.Element)
		b.WriteString(")")
		switch {
		case n.Min == 0 && n.Max > 1e300:
			b.WriteByte('*')
		case n.Min == 1 && n.Max > 1e300:
			b.WriteByte('+')
		case n.Max > 1e300:
			fmt.Fprintf(b, "{%d,}", int(n.Min))
		case n.Min == n.Max:
			fmt.Fprintf(b, "{%d}", int(n.Min))
		default:
			fmt.Fprintf(b, "{%d,%d}", int(n.Min), int(n.Max))
		}
		if !n.Greedy {
			b.WriteByte('?')
		}
	default:
		rule.Bail("RegExp option with %s", n.Type)
	}
}

// characterSet translates \d \w \s and `.` (inClass: inside [...]).
func characterSet(n *regexpp.Node, inClass bool) string {
	var set string
	switch n.Kind {
	case "any":
		if inClass {
			rule.Bail("RegExp option: any in class")
		}
		return `[^\n\r\x{2028}\x{2029}]`
	case "digit":
		set = `0-9`
	case "word":
		set = `0-9A-Za-z_`
	case "space":
		set = jsSpaceClass
	default:
		rule.Bail("RegExp option with a %s escape", n.Kind)
	}
	if inClass {
		if n.Negate {
			switch n.Kind {
			case "digit":
				return `\D`
			case "word":
				return `\W`
			}
			rule.Bail("RegExp option with \\S in a class")
		}
		return set
	}
	if n.Negate {
		return "[^" + set + "]"
	}
	return "[" + set + "]"
}
