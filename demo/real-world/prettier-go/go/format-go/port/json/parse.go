// Ports Prettier 3.10.1's src/language-json/parse/json.js (parseJson, assertJsonNode) and the
// part of @babel/parser 8.1.0 (lib/index.js: skipSpace, skipBlockComment, skipLineComment,
// readString/readStringContents/readEscapedChar, readNumber, readRadixNumber,
// readTemplateToken, parseExpression, parseObjectLike, parseArrayLike) that a JSON value needs.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// @babel/parser is MIT licensed, Copyright (C) 2012-2014 by various contributors
// (LICENSE-babel-parser).
//
// The parser accepts only what Babel parses into the node types assertJsonNode allows, with
// the same node shapes and locations. Anything else (every Babel syntax error, every node
// assertJsonNode refuses, and some valid input this port does not cover: octal escapes,
// legacy octal numbers, numeric separators, non-ASCII or escaped identifiers) is unsupported.
package json

import (
	"strconv"
	"strings"

	"format_go/port/options"
)

// Comment is a Babel CommentBlock / CommentLine with Prettier's attachment fields.
type Comment struct {
	Block      bool
	Value      string
	Start, End int // in runes of the text
	Leading    bool
	Trailing   bool
	Printed    bool
}

// Node is a Babel AST node of the JSON subset.
type Node struct {
	Type       string
	Start, End int

	Properties []*Node // ObjectExpression
	Elements   []*Node // ArrayExpression (nil is a hole)
	Key, Value *Node   // ObjectProperty
	Argument   *Node   // UnaryExpression
	Operator   string  // UnaryExpression
	Raw        string  // StringLiteral, NumericLiteral (extra.raw); TemplateLiteral (quasi raw)
	Str        string  // StringLiteral value; TemplateLiteral cooked
	BadStr     bool    // Str has a lone surrogate (replaced by U+FFFD)
	Name       string  // Identifier
	Bool       bool    // BooleanLiteral
	Comments   []*Comment
}

type parser struct {
	src      []rune
	pos      int
	comments []*Comment
	lone     bool // the string being read has a lone surrogate escape
}

// flushLone ends a pending high surrogate escape that has no low half: the cooked value then
// is not valid UTF-16, which StringLiteral.BadStr records (U+FFFD stands in for it).
func (p *parser) flushLone(b *strings.Builder, pending *rune) {
	if *pending != 0 {
		p.lone = true
		b.WriteRune(0xfffd)
		*pending = 0
	}
}

const eofRune = -1

func (p *parser) at(i int) rune {
	if i < 0 || i >= len(p.src) {
		return eofRune
	}
	return p.src[i]
}

func isNewLine(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

// babelWhitespace is @babel/parser's isWhitespace.
func babelWhitespace(r rune) bool {
	switch r {
	case 0x9, 0xb, 0xc, 0x20, 0xa0, 0x1680, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func isASCIIIdentStart(r rune) bool {
	return r == '$' || r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isASCIIIdentChar(r rune) bool { return isASCIIIdentStart(r) || (r >= '0' && r <= '9') }

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// skipSpace is Tokenizer#skipSpace (without the Annex B HTML comments: `-->` and `<!--`
// are never accepted by this parser, so they end up unsupported).
func (p *parser) skipSpace() error {
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		switch {
		case ch == ' ' || ch == 0xa0 || ch == '\t' || isNewLine(ch) || babelWhitespace(ch):
			p.pos++
		case ch == '/' && p.at(p.pos+1) == '*':
			start := p.pos
			end := -1
			for i := start + 2; i+1 < len(p.src); i++ {
				if p.src[i] == '*' && p.src[i+1] == '/' {
					end = i
					break
				}
			}
			if end < 0 {
				return options.Unsupported("json: unterminated comment")
			}
			p.pos = end + 2
			p.comments = append(p.comments, &Comment{Block: true, Value: string(p.src[start+2 : end]), Start: start, End: end + 2})
		case ch == '/' && p.at(p.pos+1) == '/':
			start := p.pos
			p.pos += 2
			for p.pos < len(p.src) && !isNewLine(p.src[p.pos]) {
				p.pos++
			}
			p.comments = append(p.comments, &Comment{Value: string(p.src[start+2 : p.pos]), Start: start, End: p.pos})
		default:
			return nil
		}
	}
	return nil
}

// afterToken refuses what Babel reads as part of the token just read (an identifier start
// after a number) or what this port cannot classify (non-ASCII that is not whitespace).
func (p *parser) checkTokenEnd() error {
	r := p.at(p.pos)
	if r == eofRune {
		return nil
	}
	if isASCIIIdentChar(r) || r == '\\' {
		return options.Unsupported("json: identifier directly after a token")
	}
	if r >= 0x80 && !babelWhitespace(r) && !isNewLine(r) {
		return options.Unsupported("json: non-ASCII character after a token")
	}
	return nil
}

func unsupported(what string) error { return options.Unsupported("json: %s", what) }

// parseJSON is parseJson(text, {allowComments, allowEmpty}).
func parseJSON(text []rune, allowComments, allowEmpty bool) (*Node, []*Comment, error) {
	p := &parser{src: text}
	if err := p.skipSpace(); err != nil {
		return nil, nil, err
	}
	var root *Node
	if p.pos >= len(p.src) {
		// ParseExpressionEmptyInput: only `jsonc` accepts it (parseEmptyJson).
		if !allowEmpty || len(p.comments) == 0 {
			return nil, nil, unsupported("empty input")
		}
	} else {
		n, err := p.parseValue()
		if err != nil {
			return nil, nil, err
		}
		if err := p.skipSpace(); err != nil {
			return nil, nil, err
		}
		if p.pos < len(p.src) {
			return nil, nil, unsupported("unexpected token after the value")
		}
		root = n
	}
	if !allowComments && len(p.comments) > 0 {
		return nil, nil, unsupported("comment is not allowed in JSON")
	}
	return root, p.comments, nil
}

func (p *parser) parseValue() (*Node, error) {
	if err := p.skipSpace(); err != nil {
		return nil, err
	}
	ch := p.at(p.pos)
	switch {
	case ch == '{':
		return p.parseObject()
	case ch == '[':
		return p.parseArray()
	case ch == '"' || ch == '\'':
		return p.parseString()
	case isDigit(ch) || (ch == '.' && isDigit(p.at(p.pos+1))):
		return p.parseNumber()
	case ch == '`':
		return p.parseTemplate()
	case ch == '-' || ch == '+':
		start := p.pos
		if p.at(p.pos+1) == ch || p.at(p.pos+1) == '=' {
			return nil, unsupported("update or assignment operator")
		}
		p.pos++
		if err := p.skipSpace(); err != nil {
			return nil, err
		}
		c := p.at(p.pos)
		var arg *Node
		var err error
		switch {
		case isDigit(c) || (c == '.' && isDigit(p.at(p.pos+1))):
			arg, err = p.parseNumber()
		case isASCIIIdentStart(c):
			arg, err = p.parseWord()
			if err == nil && !(arg.Type == "Identifier" && (arg.Name == "Infinity" || arg.Name == "NaN")) {
				err = unsupported("operator before " + arg.Type)
			}
		default:
			err = unsupported("unary operator argument")
		}
		if err != nil {
			return nil, err
		}
		return &Node{Type: "UnaryExpression", Operator: string(ch), Argument: arg, Start: start, End: arg.End}, nil
	case isASCIIIdentStart(ch):
		n, err := p.parseWord()
		if err != nil {
			return nil, err
		}
		if n.Type == "Identifier" && n.Name != "Infinity" && n.Name != "NaN" && n.Name != "undefined" {
			return nil, unsupported("identifier " + n.Name)
		}
		return n, nil
	}
	return nil, unsupported("unexpected token")
}

func (p *parser) readWord() (string, int, error) {
	start := p.pos
	for p.pos < len(p.src) && isASCIIIdentChar(p.src[p.pos]) {
		p.pos++
	}
	if err := p.checkTokenEnd(); err != nil {
		return "", 0, err
	}
	return string(p.src[start:p.pos]), start, nil
}

func (p *parser) parseWord() (*Node, error) {
	w, start, err := p.readWord()
	if err != nil {
		return nil, err
	}
	n := &Node{Start: start, End: p.pos}
	switch w {
	case "true", "false":
		n.Type, n.Bool = "BooleanLiteral", w == "true"
	case "null":
		n.Type = "NullLiteral"
	default:
		n.Type, n.Name = "Identifier", w
	}
	return n, nil
}

func (p *parser) parseObject() (*Node, error) {
	n := &Node{Type: "ObjectExpression", Start: p.pos}
	p.pos++
	protoSeen := false
	for {
		if err := p.skipSpace(); err != nil {
			return nil, err
		}
		if p.at(p.pos) == '}' {
			p.pos++
			n.End = p.pos
			return n, nil
		}
		var key *Node
		var err error
		ch := p.at(p.pos)
		switch {
		case ch == '"' || ch == '\'':
			key, err = p.parseString()
		case isDigit(ch) || (ch == '.' && isDigit(p.at(p.pos+1))):
			key, err = p.parseNumber()
		case isASCIIIdentStart(ch):
			var w string
			var start int
			w, start, err = p.readWord()
			key = &Node{Type: "Identifier", Name: w, Start: start, End: p.pos}
		default:
			err = unsupported("property key")
		}
		if err != nil {
			return nil, err
		}
		if (key.Type == "Identifier" && key.Name == "__proto__") || (key.Type == "StringLiteral" && key.Str == "__proto__") {
			if protoSeen {
				return nil, unsupported("redefinition of __proto__")
			}
			protoSeen = true
		}
		if err := p.skipSpace(); err != nil {
			return nil, err
		}
		if p.at(p.pos) != ':' {
			return nil, unsupported("property without a value")
		}
		p.pos++
		value, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		n.Properties = append(n.Properties, &Node{Type: "ObjectProperty", Key: key, Value: value, Start: key.Start, End: value.End})
		if err := p.skipSpace(); err != nil {
			return nil, err
		}
		switch p.at(p.pos) {
		case ',':
			p.pos++
		case '}':
		default:
			return nil, unsupported("expected , or }")
		}
	}
}

func (p *parser) parseArray() (*Node, error) {
	n := &Node{Type: "ArrayExpression", Start: p.pos}
	p.pos++
	for {
		if err := p.skipSpace(); err != nil {
			return nil, err
		}
		switch p.at(p.pos) {
		case ']':
			p.pos++
			n.End = p.pos
			return n, nil
		case ',':
			p.pos++
			n.Elements = append(n.Elements, nil)
			continue
		}
		el, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		n.Elements = append(n.Elements, el)
		if err := p.skipSpace(); err != nil {
			return nil, err
		}
		switch p.at(p.pos) {
		case ',':
			p.pos++
		case ']':
		default:
			return nil, unsupported("expected , or ]")
		}
	}
}

func isHex(r rune) bool {
	return isDigit(r) || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

// readEscape is readEscapedChar for the escapes this port covers; p.pos is on the backslash.
// It appends the cooked value to b (a high surrogate is kept in *pending until its low half).
func (p *parser) readEscape(b *strings.Builder, pending *rune) error {
	p.pos++
	ch := p.at(p.pos)
	p.pos++
	flush := func() error {
		p.flushLone(b, pending)
		return nil
	}
	writeCode := func(code rune) error {
		if code >= 0xdc00 && code <= 0xdfff {
			if *pending == 0 {
				p.lone = true
				b.WriteRune(0xfffd)
				return nil
			}
			b.WriteRune(0x10000 + ((*pending - 0xd800) << 10) + (code - 0xdc00))
			*pending = 0
			return nil
		}
		if err := flush(); err != nil {
			return err
		}
		if code >= 0xd800 && code <= 0xdbff {
			*pending = code
			return nil
		}
		b.WriteRune(code)
		return nil
	}
	switch ch {
	case eofRune:
		return unsupported("unterminated string")
	case 'x':
		if !isHex(p.at(p.pos)) || !isHex(p.at(p.pos+1)) {
			return unsupported("invalid escape")
		}
		v, _ := strconv.ParseUint(string(p.src[p.pos:p.pos+2]), 16, 32)
		p.pos += 2
		return writeCode(rune(v))
	case 'u':
		if p.at(p.pos) == '{' {
			i := p.pos + 1
			for isHex(p.at(i)) {
				i++
			}
			if i == p.pos+1 || p.at(i) != '}' {
				return unsupported("invalid escape")
			}
			v, err := strconv.ParseUint(string(p.src[p.pos+1:i]), 16, 32)
			if err != nil || v > 0x10ffff {
				return unsupported("invalid code point")
			}
			p.pos = i + 1
			return writeCode(rune(v))
		}
		for i := 0; i < 4; i++ {
			if !isHex(p.at(p.pos + i)) {
				return unsupported("invalid escape")
			}
		}
		v, _ := strconv.ParseUint(string(p.src[p.pos:p.pos+4]), 16, 32)
		p.pos += 4
		return writeCode(rune(v))
	}
	if err := flush(); err != nil {
		return err
	}
	switch ch {
	case 'n':
		b.WriteByte('\n')
	case 'r':
		b.WriteByte('\r')
	case 't':
		b.WriteByte('\t')
	case 'b':
		b.WriteByte('\b')
	case 'v':
		b.WriteByte('\v')
	case 'f':
		b.WriteByte('\f')
	case '\r':
		if p.at(p.pos) == '\n' {
			p.pos++
		}
	case '\n', 0x2028, 0x2029:
	case '8', '9':
		return unsupported("\\8 or \\9 escape")
	case '0':
		if isDigit(p.at(p.pos)) {
			return unsupported("octal escape")
		}
		b.WriteByte(0)
	default:
		if ch >= '1' && ch <= '7' {
			return unsupported("octal escape")
		}
		b.WriteRune(ch)
	}
	return nil
}

func (p *parser) parseString() (*Node, error) {
	start := p.pos
	quote := p.src[p.pos]
	p.pos++
	var b strings.Builder
	var pending rune
	p.lone = false
	for {
		ch := p.at(p.pos)
		switch {
		case ch == eofRune || ch == '\n' || ch == '\r':
			return nil, unsupported("unterminated string")
		case ch == quote:
			p.flushLone(&b, &pending)
			p.pos++
			return &Node{Type: "StringLiteral", Start: start, End: p.pos, Raw: string(p.src[start:p.pos]), Str: b.String(), BadStr: p.lone}, nil
		case ch == '\\':
			if err := p.readEscape(&b, &pending); err != nil {
				return nil, err
			}
		default:
			p.flushLone(&b, &pending)
			b.WriteRune(ch)
			p.pos++
		}
	}
}

func (p *parser) parseTemplate() (*Node, error) {
	start := p.pos
	p.pos++
	var b strings.Builder
	var pending rune
	p.lone = false
	for {
		ch := p.at(p.pos)
		switch {
		case ch == eofRune:
			return nil, unsupported("unterminated template")
		case ch == '\r':
			return nil, unsupported("carriage return in template")
		case ch == '$' && p.at(p.pos+1) == '{':
			return nil, unsupported("template literal with expression")
		case ch == '`':
			if pending != 0 || p.lone {
				return nil, unsupported("lone surrogate escape")
			}
			p.pos++
			return &Node{Type: "TemplateLiteral", Start: start, End: p.pos, Raw: string(p.src[start+1 : p.pos-1]), Str: b.String()}, nil
		case ch == '\\':
			if err := p.readEscape(&b, &pending); err != nil {
				return nil, err
			}
		default:
			if pending != 0 {
				return nil, unsupported("lone surrogate escape")
			}
			b.WriteRune(ch)
			p.pos++
		}
	}
}

// parseNumber is readNumber / readRadixNumber for the forms this port covers.
func (p *parser) parseNumber() (*Node, error) {
	start := p.pos
	ch := p.at(p.pos)
	if ch == '0' {
		radix := 0
		switch p.at(p.pos + 1) {
		case 'x', 'X':
			radix = 16
		case 'o', 'O':
			radix = 8
		case 'b', 'B':
			radix = 2
		}
		if radix != 0 {
			p.pos += 2
			ds := p.pos
			for {
				r := p.at(p.pos)
				ok := false
				switch radix {
				case 16:
					ok = isHex(r)
				case 8:
					ok = r >= '0' && r <= '7'
				case 2:
					ok = r == '0' || r == '1'
				}
				if !ok {
					if r == '_' && p.pos > ds && p.at(p.pos-1) != '_' {
						next := p.at(p.pos + 1)
						if (radix == 16 && isHex(next)) || (radix == 8 && next >= '0' && next <= '7') || (radix == 2 && (next == '0' || next == '1')) {
							p.pos++
							continue
						}
					}
					break
				}
				p.pos++
			}
			if p.pos == ds || isDigit(p.at(p.pos)) {
				return nil, unsupported("invalid digit")
			}
			if err := p.checkTokenEnd(); err != nil {
				return nil, err
			}
			return &Node{Type: "NumericLiteral", Start: start, End: p.pos, Raw: string(p.src[start:p.pos])}, nil
		}
	}
	digits := func() {
		for {
			r := p.at(p.pos)
			if isDigit(r) {
				p.pos++
				continue
			}
			if r == '_' && isDigit(p.at(p.pos-1)) && isDigit(p.at(p.pos+1)) {
				p.pos++
				continue
			}
			return
		}
	}
	if p.at(p.pos) != '.' {
		digits()
	}
	isOctal := false
	if p.pos-start >= 2 && p.src[start] == '0' {
		// Legacy octal (or 08/09) literal, sloppy mode.
		integer := string(p.src[start:p.pos])
		if strings.Contains(integer, "_") {
			return nil, unsupported("numeric separator after a leading zero")
		}
		isOctal = !strings.ContainsAny(integer, "89")
	}
	if r := p.at(p.pos); isOctal && (r == '.' || r == 'e' || r == 'E' || r == 'n') {
		return nil, unsupported("legacy octal followed by . or e")
	}
	if p.at(p.pos) == '.' {
		p.pos++
		digits()
	}
	if r := p.at(p.pos); r == 'e' || r == 'E' {
		p.pos++
		if r := p.at(p.pos); r == '+' || r == '-' {
			p.pos++
		}
		ds := p.pos
		digits()
		if ds == p.pos {
			return nil, unsupported("missing exponent")
		}
	}
	if err := p.checkTokenEnd(); err != nil {
		return nil, err
	}
	if p.at(p.pos) == '.' {
		// `1.5.toString` and the like: a member expression.
		return nil, unsupported("dot after number")
	}
	return &Node{Type: "NumericLiteral", Start: start, End: p.pos, Raw: string(p.src[start:p.pos])}, nil
}
