// A conservative translation of a JavaScript regular expression (with the `u` flag) into Go's
// regexp syntax, for the user-written patterns rules accept as options (no-fallthrough's
// commentPattern). Only constructs whose meaning is the same in both engines once translated
// are accepted; anything else makes the rule bail, so ESLint runs the file.

package cparules

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// jsSpaceClass is the content of a class equal to JavaScript's \s.
const jsSpaceClass = `\t\n\x{0B}\f\r \x{A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}`

// jsRegExp is a compiled translation.
type jsRegExp struct{ re *regexp.Regexp }

// test is RegExp#test on a string (the string must be valid UTF-8: a lone surrogate counts
// as one unit in JavaScript, and its WTF-8 bytes as three runes in Go).
func (r *jsRegExp) test(s string) (bool, bool) {
	if !utf8.ValidString(s) {
		return false, false
	}
	return r.re.MatchString(s), true
}

// compileJSRegExp translates pattern (flags "u"); ok is false for anything not handled.
func compileJSRegExp(pattern string) (*jsRegExp, error) {
	var b strings.Builder
	rs := []rune(pattern)
	depth := 0
	canQuantify := false
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch c {
		case '\\':
			if i+1 >= len(rs) {
				return nil, fmt.Errorf("trailing backslash")
			}
			i++
			e, err := translateEscape(rs[i], false)
			if err != nil {
				return nil, err
			}
			b.WriteString(e)
			canQuantify = true
		case '.':
			b.WriteString(`[^\n\r\x{2028}\x{2029}]`)
			canQuantify = true
		case '[':
			j := i + 1
			b.WriteByte('[')
			if j < len(rs) && rs[j] == '^' {
				b.WriteByte('^')
				j++
			}
			n := 0
			for ; j < len(rs) && rs[j] != ']'; j++ {
				d := rs[j]
				switch {
				case d == '\\':
					if j+1 >= len(rs) {
						return nil, fmt.Errorf("trailing backslash")
					}
					j++
					e, err := translateEscape(rs[j], true)
					if err != nil {
						return nil, err
					}
					b.WriteString(e)
				case d == '-' && n > 0 && j+1 < len(rs) && rs[j+1] != ']':
					b.WriteByte('-')
				case d == '-':
					b.WriteString(`\-`)
				case d == '[':
					b.WriteString(`\[`)
				default:
					b.WriteString(quoteRune(d))
				}
				n++
			}
			if j >= len(rs) || n == 0 {
				return nil, fmt.Errorf("unsupported class")
			}
			b.WriteByte(']')
			i = j
			canQuantify = true
		case '(':
			if i+2 < len(rs) && rs[i+1] == '?' {
				if rs[i+2] != ':' {
					return nil, fmt.Errorf("unsupported group")
				}
				b.WriteString("(?:")
				i += 2
			} else {
				b.WriteString("(?:")
			}
			depth++
			canQuantify = false
		case ')':
			if depth == 0 {
				return nil, fmt.Errorf("unbalanced")
			}
			depth--
			b.WriteByte(')')
			canQuantify = true
		case '|':
			b.WriteByte('|')
			canQuantify = false
		case '^', '$':
			b.WriteRune(c)
			canQuantify = false
		case '*', '+', '?':
			if !canQuantify {
				return nil, fmt.Errorf("nothing to repeat")
			}
			b.WriteRune(c)
			if i+1 < len(rs) && rs[i+1] == '?' {
				b.WriteByte('?')
				i++
			}
			canQuantify = false
		case '{':
			j := i + 1
			for j < len(rs) && (rs[j] >= '0' && rs[j] <= '9' || rs[j] == ',') {
				j++
			}
			if !canQuantify || j >= len(rs) || rs[j] != '}' || j == i+1 || rs[i+1] == ',' {
				return nil, fmt.Errorf("unsupported brace")
			}
			b.WriteString(string(rs[i : j+1]))
			i = j
			if i+1 < len(rs) && rs[i+1] == '?' {
				b.WriteByte('?')
				i++
			}
			canQuantify = false
		case '}', ']':
			return nil, fmt.Errorf("lone %c", c)
		default:
			b.WriteString(quoteRune(c))
			canQuantify = true
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("unbalanced")
	}
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, err
	}
	return &jsRegExp{re: re}, nil
}

func quoteRune(c rune) string {
	if c < 0x20 || c == 0x7F || c >= 0xD800 && c <= 0xDFFF {
		return fmt.Sprintf(`\x{%X}`, c)
	}
	return regexp.QuoteMeta(string(c))
}

// translateEscape translates `\c` (inside a class when inClass).
func translateEscape(c rune, inClass bool) (string, error) {
	wrap := func(s string) string {
		if inClass {
			return s
		}
		return "[" + s + "]"
	}
	switch c {
	case 's':
		return wrap(jsSpaceClass), nil
	case 'S':
		if inClass {
			return "", fmt.Errorf(`\S in a class`)
		}
		return "[^" + jsSpaceClass + "]", nil
	case 'd':
		return wrap("0-9"), nil
	case 'D':
		if inClass {
			return "", fmt.Errorf(`\D in a class`)
		}
		return "[^0-9]", nil
	case 'w':
		return wrap("A-Za-z0-9_"), nil
	case 'W':
		if inClass {
			return "", fmt.Errorf(`\W in a class`)
		}
		return "[^A-Za-z0-9_]", nil
	case 't':
		return `\t`, nil
	case 'n':
		return `\n`, nil
	case 'r':
		return `\r`, nil
	case 'f':
		return `\f`, nil
	case 'v':
		return `\x{0B}`, nil
	}
	if strings.ContainsRune(`^$\.*+?()[]{}|/`, c) || (inClass && c == '-') {
		return regexp.QuoteMeta(string(c)), nil
	}
	return "", fmt.Errorf(`unsupported escape \%c`, c)
}
