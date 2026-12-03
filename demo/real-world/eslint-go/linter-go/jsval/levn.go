// Ports levn 0.4.1 (lib/parse-string.js, lib/cast.js) for the types ESLint parses with it:
// "Object" (--rule, --parser-options, /* eslint */ comments), "[String]" (--global),
// "Array" (--fix-type), "Int" (--max-warnings), "String", "Boolean", and type-check 0.4.0's
// checks for them.

package jsval

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ErrLevn is a levn parse or cast error (the JavaScript throws).
var ErrLevn = errors.New("levn: cannot parse")

// errLevnUnsupported is a value levn would turn into something this port does not hold
// (a Date or RegExp).
var ErrLevnUnsupported = errors.New("levn: unsupported value")

// levnTokenRegex is parse-string.js's tokenRegex, anchored for the sticky match of split.
var levnTokenRegex = regexp.MustCompile(`^(?:("(?:\\"|[^"])*")|('(?:\\'|[^'])*')|(/(?:\\/|[^/])*/[a-zA-Z]*)|(#.*#)|([\[\]\(\)}{:,])|([^\s\[\]\(\)}{:,](?:\s*[^\s\[\]\(\)}{:,]+)*)|\s*)`)

// levnTokens is `reject(not$, string.split(tokenRegex))`: String#split with a regex (the
// pieces between matches and the captured groups), without the empty and undefined ones.
func levnTokens(s string) []string {
	var out []string
	p, q := 0, 0
	for q < len(s) {
		loc := levnTokenRegex.FindStringSubmatchIndex(s[q:])
		if loc == nil {
			_, n := utf8.DecodeRuneInString(s[q:])
			q += n
			continue
		}
		e := q + loc[1]
		if e == p {
			_, n := utf8.DecodeRuneInString(s[q:])
			q += n
			continue
		}
		out = append(out, s[p:q])
		for g := 1; g < len(loc)/2; g++ {
			if loc[2*g] >= 0 {
				out = append(out, s[q+loc[2*g]:q+loc[2*g+1]])
			}
		}
		p = e
		q = p
	}
	out = append(out, s[p:])
	var res []string
	for _, t := range out {
		if t != "" {
			res = append(res, t)
		}
	}
	return res
}

type levnParser struct {
	tokens []string
}

func (p *levnParser) peek() string {
	if len(p.tokens) == 0 {
		return "\x00none"
	}
	return p.tokens[0]
}

func (p *levnParser) shift() string {
	t := p.tokens[0]
	p.tokens = p.tokens[1:]
	return t
}

func (p *levnParser) consumeOp(op string) error {
	if len(p.tokens) > 0 && p.tokens[0] == op {
		p.shift()
		return nil
	}
	return ErrLevn
}

func (p *levnParser) maybeConsumeOp(op string) {
	if len(p.tokens) > 0 && p.tokens[0] == op {
		p.shift()
	}
}

// levnNode is a parsed levn value before casting: a string, a list ([]levnNode with
// tuple flag) or fields.
type levnList struct {
	items []any
	tuple bool
}

type levnFields struct {
	keys []string
	vals map[string]any
}

func (p *levnParser) consumeList(open, close string, hasDelimiters bool) (any, error) {
	if hasDelimiters {
		if err := p.consumeOp(open); err != nil {
			return nil, err
		}
	}
	result := &levnList{tuple: open == "("}
	untilTest := ","
	if hasDelimiters {
		untilTest += close
	}
	for len(p.tokens) > 0 && hasDelimiters && p.tokens[0] != close {
		e, err := p.consumeElement(untilTest)
		if err != nil {
			return nil, err
		}
		result.items = append(result.items, e)
		p.maybeConsumeOp(",")
	}
	if hasDelimiters {
		if err := p.consumeOp(close); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (p *levnParser) consumeFields(hasDelimiters bool) (any, error) {
	if hasDelimiters {
		if err := p.consumeOp("{"); err != nil {
			return nil, err
		}
	}
	result := &levnFields{vals: map[string]any{}}
	untilTest := ","
	if hasDelimiters {
		untilTest += "}"
	}
	for len(p.tokens) > 0 && (!hasDelimiters || p.tokens[0] != "}") {
		key := p.consumeValue(":")
		if err := p.consumeOp(":"); err != nil {
			return nil, err
		}
		v, err := p.consumeElement(untilTest)
		if err != nil {
			return nil, err
		}
		if _, ok := result.vals[key]; !ok {
			result.keys = append(result.keys, key)
		}
		result.vals[key] = v
		p.maybeConsumeOp(",")
	}
	if hasDelimiters {
		if err := p.consumeOp("}"); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (p *levnParser) consumeValue(untilTest string) string {
	var out strings.Builder
	for len(p.tokens) > 0 && !strings.Contains(untilTest, p.tokens[0]) {
		out.WriteString(p.shift())
	}
	return out.String()
}

func (p *levnParser) consumeElement(untilTest string) (any, error) {
	switch p.peek() {
	case "[":
		return p.consumeList("[", "]", true)
	case "(":
		return p.consumeList("(", ")", true)
	case "{":
		return p.consumeFields(true)
	}
	return p.consumeValue(untilTest), nil
}

// LevnParse is levn.parse(type, string) for type "Object", "Array", "[String]", "String",
// "Boolean" or "Int".
func LevnParse(typ string, s string) (any, error) {
	if typ == "String" {
		return s, nil
	}
	p := &levnParser{tokens: levnTokens(s)}
	orig := append([]string(nil), p.tokens...)
	var node any
	var err error
	switch typ {
	case "Object", "Array", "[String]":
		isArray := typ != "Object"
		if isArray {
			node, err = p.consumeList("[", "]", p.peek() == "[")
		} else {
			node, err = p.consumeFields(p.peek() == "{")
		}
		if err != nil {
			return nil, err
		}
		if len(p.tokens) > 0 {
			var wrapped []string
			if isArray {
				wrapped = append(append([]string{"["}, orig...), "]")
			} else {
				wrapped = append(append([]string{"("}, orig...), ")")
			}
			p2 := &levnParser{tokens: wrapped}
			node, err = p2.consumeElement("")
			if err != nil {
				return nil, err
			}
		}
	default:
		node, err = p.consumeElement("")
		if err != nil {
			return nil, err
		}
	}
	if isFalsyNode(node) {
		return nil, ErrLevn
	}
	switch typ {
	case "Object":
		f, ok := node.(*levnFields)
		if !ok {
			return nil, ErrLevn
		}
		return castFieldsAny(f)
	case "Array":
		l, ok := node.(*levnList)
		if !ok || l.tuple {
			return nil, ErrLevn
		}
		out := make([]any, len(l.items))
		for i, it := range l.items {
			v, err := castAny(it)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case "[String]":
		l, ok := node.(*levnList)
		if !ok || l.tuple {
			return nil, ErrLevn
		}
		out := make([]any, len(l.items))
		for i, it := range l.items {
			str, ok := it.(string)
			if !ok {
				return nil, ErrLevn
			}
			out[i] = castString(str)
		}
		return out, nil
	case "Boolean":
		switch node {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, ErrLevn
	case "Int":
		str, ok := node.(string)
		if !ok {
			return nil, ErrLevn
		}
		f := StringToNumber(str)
		if math.IsNaN(f) || f != math.Trunc(f) {
			return nil, ErrLevn
		}
		return f, nil
	}
	return nil, ErrLevn
}

// isFalsyNode is `!node` on parse-string's result: an empty string.
func isFalsyNode(n any) bool {
	s, ok := n.(string)
	return ok && s == ""
}

// castString is cast.js's String type: quotes removed and escapes resolved.
func castString(it string) string {
	if len(it) >= 2 && it[0] == '\'' && it[len(it)-1] == '\'' {
		return unescapeLevn(it[1:len(it)-1], '\'')
	}
	if len(it) >= 2 && it[0] == '"' && it[len(it)-1] == '"' {
		return unescapeLevn(it[1:len(it)-1], '"')
	}
	return it
}

// unescapeLevn is `value.replace(/\\([^u]|u[0-9a-fA-F]{4})/g, ...)`.
func unescapeLevn(v string, quote byte) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\\' || i+1 >= len(v) {
			b.WriteByte(v[i])
			continue
		}
		e := v[i+1]
		if e == 'u' {
			if i+6 <= len(v) && isHex4(v[i+2:i+6]) {
				var r rune
				for _, c := range v[i+2 : i+6] {
					r = r*16 + rune(digitVal(c))
				}
				b.Write(appendWTF8(nil, r))
				i += 5
				continue
			}
			b.WriteByte(v[i])
			continue
		}
		// [^u] matches one character (a whole code point is fine for ASCII escapes)
		_, n := utf8.DecodeRuneInString(v[i+1:])
		esc := v[i+1 : i+1+n]
		switch {
		case e == quote:
			b.WriteByte(quote)
		case e == '\\':
			b.WriteByte('\\')
		case e == 'b':
			b.WriteByte('\b')
		case e == 'f':
			b.WriteByte('\f')
		case e == 'n':
			b.WriteByte('\n')
		case e == 'r':
			b.WriteByte('\r')
		case e == 't':
			b.WriteByte('\t')
		default:
			b.WriteString(esc)
		}
		i += n
	}
	return b.String()
}

func isHex4(s string) bool {
	for _, c := range s {
		if digitVal(c) < 0 || digitVal(c) > 15 {
			return false
		}
	}
	return len(s) == 4
}

func castFieldsAny(f *levnFields) (any, error) {
	o := NewObject()
	for _, k := range f.keys {
		v, err := castAny(f.vals[k])
		if err != nil {
			return nil, err
		}
		o.Set(castString(k), v)
	}
	return o, nil
}

// castAny is cast.js's '*' type.
func castAny(node any) (any, error) {
	switch x := node.(type) {
	case *levnList:
		// typeCast(value, {type: 'Array'}): castArray of '*' (tuples are arrays too)
		out := make([]any, len(x.items))
		for i, it := range x.items {
			v, err := castAny(it)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case *levnFields:
		return castFieldsAny(x)
	case string:
		switch x {
		case "undefined":
			return Undefined, nil
		case "null":
			return nil, nil
		case "NaN":
			return math.NaN(), nil
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		if f := StringToNumber(x); !math.IsNaN(f) {
			return f, nil
		}
		// Date (explicit): only #...#
		if len(x) >= 2 && x[0] == '#' && x[len(x)-1] == '#' {
			return nil, ErrLevnUnsupported
		}
		// RegExp (explicit): /.../flags
		if regexp.MustCompile(`^/([\s\S]*)/([gimy]*)$`).MatchString(x) {
			return nil, ErrLevnUnsupported
		}
		return castString(x), nil
	}
	return nil, ErrLevn
}
