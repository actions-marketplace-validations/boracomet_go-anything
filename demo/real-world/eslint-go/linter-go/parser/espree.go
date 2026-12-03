// Package parser is espree 11.2.0 (on acorn 8.19.0 with acorn-jsx 5.3.2) in Go: it parses
// JavaScript into the ESTree Program ESLint gets from espree, with range, loc, tokens and
// comments.
//
// This file ports espree.cjs: options.js (normalizeEcmaVersion, normalizeSourceType,
// normalizeOptions), token-translator.js (TokenTranslator, convertTemplatePart),
// convertAcornCommentToEsprimaComment and the Espree parser class (parse, the template element
// range fix, the state it keeps).
package parser

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"eslintgo/ast"
)

// LatestEcmaVersion is espree's latest supported ecmaVersion (2026).
const LatestEcmaVersion = 17

// Options are the parser options ESLint gives espree.
type Options struct {
	// EcmaVersion: 3, 5, 6..17 or 2015..2026; 0 means espree's default, 5. Use
	// LatestEcmaVersion for "latest".
	EcmaVersion int
	// SourceType: "script" (the default when empty), "module" or "commonjs".
	SourceType string
	// ecmaFeatures.
	JSX           bool
	GlobalReturn  bool
	ImpliedStrict bool
	// AllowReserved is only allowed with EcmaVersion 3.
	AllowReserved bool
}

// ParseError is espree's syntax error: index (UTF-16 offset), lineNumber (from 1), column (from
// 1) and acorn's message without its position suffix.
type ParseError struct {
	Index      int
	LineNumber int
	Column     int
	Message    string
}

func (e *ParseError) Error() string { return e.Message }

var supportedVersions = []int{3, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}

func normalizeEcmaVersion(v int) (int, error) {
	if v == 0 {
		v = 5
	}
	if v >= 2015 {
		v -= 2009
	}
	for _, s := range supportedVersions {
		if s == v {
			return v, nil
		}
	}
	return 0, errors.New("Invalid ecmaVersion.")
}

func normalizeOptions(o Options) (acornOptions, error) {
	ecmaVersion, err := normalizeEcmaVersion(o.EcmaVersion)
	if err != nil {
		return acornOptions{}, err
	}
	sourceType := o.SourceType
	if sourceType == "" {
		sourceType = "script"
	}
	if sourceType != "script" && sourceType != "module" && sourceType != "commonjs" {
		return acornOptions{}, errors.New("Invalid sourceType.")
	}
	if ecmaVersion != 3 && o.AllowReserved {
		return acornOptions{}, errors.New("`allowReserved` is only supported when ecmaVersion is 3")
	}
	allowReserved := reservedFalse
	if ecmaVersion == 3 {
		allowReserved = reservedNever
		if o.AllowReserved {
			allowReserved = reservedTrue
		}
	}
	if sourceType == "module" && ecmaVersion < 6 {
		return acornOptions{}, errors.New("sourceType 'module' is not supported when ecmaVersion < 2015. Consider adding `{ ecmaVersion: 2015 }` to the parser options.")
	}
	return acornOptions{
		ecmaVersion:                ecmaVersion,
		sourceType:                 sourceType,
		allowReserved:              allowReserved,
		allowReturnOutsideFunction: sourceType == "commonjs" || o.GlobalReturn,
		allowHashBang:              ecmaVersion >= 14,
	}, nil
}

type espreeState struct {
	originalSourceType string
	tokens             []*ast.Token
	comments           []*ast.Token
	impliedStrict      bool
	ecmaVersion        int
	jsxAttrValueToken  bool
	templateElements   []*ast.Node

	// TokenTranslator state.
	templateTokens []acornToken
	curlyBrace     *acornToken

	forAwait map[*ast.Node]bool
}

// acornToken is acorn's Token as onToken gets it.
type acornToken struct {
	typ      *tokenType
	value    string
	start    int
	end      int
	startLoc ast.Position
	endLoc   ast.Position
	regex    *regexValue
}

// Parse parses text as espree.parse(text, options) does with ESLint's options (range, loc,
// tokens, comment): it returns the Program with Parent set, Tokens and Comments. A syntax
// error is a *ParseError; invalid options give a plain error.
func Parse(text string, opts Options) (*ast.Node, error) {
	prog, _, err := parse(text, opts)
	return prog, err
}

func parse(text string, opts Options) (prog *ast.Node, p *parser, err error) {
	ao, err := normalizeOptions(opts)
	if err != nil {
		return nil, nil, err
	}
	p = newParser(ao, text, opts.JSX)
	originalSourceType := opts.SourceType
	if originalSourceType == "" {
		originalSourceType = ao.sourceType
	}
	p.state = espreeState{
		originalSourceType: originalSourceType,
		tokens:             []*ast.Token{},
		comments:           []*ast.Token{},
		impliedStrict:      opts.ImpliedStrict && ao.ecmaVersion >= 5,
		ecmaVersion:        ao.ecmaVersion,
	}
	defer func() {
		if r := recover(); r != nil {
			prog = nil
			if pe, ok := r.(parseError); ok {
				err = pe.err
				return
			}
			err = fmt.Errorf("parser: internal error: %v", r)
		}
	}()
	p.init(false)
	prog = p.parseProgram()
	return prog, p, nil
}

func (p *parser) parseProgram() *ast.Node {
	node := p.startNode()
	p.nextToken()
	prog := p.parseTopLevel(node)

	prog.SourceType = p.state.originalSourceType
	prog.Comments = p.state.comments
	prog.Tokens = p.state.tokens

	for _, te := range p.state.templateElements {
		endOffset := 2
		if te.Tail {
			endOffset = 1
		}
		te.Range[0]--
		te.Range[1] += endOffset
		te.Loc.Start.Column--
		te.Loc.End.Column += endOffset
	}
	ast.SetParents(prog)
	return prog
}

func (p *parser) setForAwait(node *ast.Node, v bool) {
	if p.state.forAwait == nil {
		p.state.forAwait = map[*ast.Node]bool{}
	}
	p.state.forAwait[node] = v
	node.Await = v
}

// regexValueNull says whether `new RegExp(pattern, flags)` throws in Node 26, which makes
// espree's Literal value null. Node 26 (V8 14.6) supports every flag acorn accepts (dgimsuyv),
// and every pattern acorn's validator accepts but one: the Script value Hrkt /
// Katakana_Or_Hiragana in \p{...} (checked against V8 with every property name and value in
// acorn's tables).
func regexValueNull(rv *regexValue) bool { return rv.valueNull }

// ## Comments

func (p *parser) onComment(block bool, textStart, textEnd, start, end int, startLoc, endLoc ast.Position) {
	typ := "Line"
	if block {
		typ = "Block"
	} else if p.matchAt(start, "#!") {
		typ = "Hashbang"
	}
	p.state.comments = append(p.state.comments, &ast.Token{
		Type:  typ,
		Value: p.slice(textStart, textEnd),
		Range: [2]int{start, end},
		Loc:   ast.SourceLocation{Start: startLoc, End: endLoc},
	})
}

// ## Tokens

// onToken is acorn's onToken(new Token(this)) with espree's TokenTranslator.onToken.
func (p *parser) onToken() {
	tok := acornToken{typ: p.typ, value: p.value, start: p.start, end: p.end, startLoc: p.startLoc, endLoc: p.endLoc}
	if p.typ == ttRegexp {
		tok.regex = p.regex
	}
	st := &p.state

	if tok.typ == ttEOF {
		if st.curlyBrace != nil {
			st.tokens = append(st.tokens, p.translate(*st.curlyBrace))
		}
		return
	}
	if tok.typ == ttBackQuote {
		if st.curlyBrace != nil {
			st.tokens = append(st.tokens, p.translate(*st.curlyBrace))
			st.curlyBrace = nil
		}
		st.templateTokens = append(st.templateTokens, tok)
		if len(st.templateTokens) > 1 {
			p.translateTemplateTokens()
		}
		return
	}
	if tok.typ == ttDollarBraceL {
		st.templateTokens = append(st.templateTokens, tok)
		p.translateTemplateTokens()
		return
	}
	if tok.typ == ttBraceR {
		if st.curlyBrace != nil {
			st.tokens = append(st.tokens, p.translate(*st.curlyBrace))
		}
		c := tok
		st.curlyBrace = &c
		return
	}
	if tok.typ == ttTemplate || tok.typ == ttInvalidTemplate {
		if st.curlyBrace != nil {
			st.templateTokens = append(st.templateTokens, *st.curlyBrace)
			st.curlyBrace = nil
		}
		st.templateTokens = append(st.templateTokens, tok)
		return
	}
	if st.curlyBrace != nil {
		st.tokens = append(st.tokens, p.translate(*st.curlyBrace))
		st.curlyBrace = nil
	}
	st.tokens = append(st.tokens, p.translate(tok))
}

func (p *parser) translateTemplateTokens() {
	st := &p.state
	first := st.templateTokens[0]
	last := st.templateTokens[len(st.templateTokens)-1]
	st.tokens = append(st.tokens, &ast.Token{
		Type:  "Template",
		Value: p.slice(first.start, last.end),
		Range: [2]int{first.start, last.end},
		Loc:   ast.SourceLocation{Start: first.startLoc, End: last.endLoc},
	})
	st.templateTokens = nil
}

func (p *parser) newToken() *ast.Token {
	if len(p.tokenSlab) == 0 {
		p.tokenSlab = make([]ast.Token, 256)
	}
	t := &p.tokenSlab[0]
	p.tokenSlab = p.tokenSlab[1:]
	return t
}

func (p *parser) translate(tok acornToken) *ast.Token {
	t := p.newToken()
	*t = ast.Token{Value: tok.value, Range: [2]int{tok.start, tok.end}, Loc: ast.SourceLocation{Start: tok.startLoc, End: tok.endLoc}}
	typ := tok.typ
	switch {
	case typ == ttName:
		t.Type = "Identifier"
		if tok.value == "static" {
			t.Type = "Keyword"
		}
		if p.state.ecmaVersion > 5 && (tok.value == "yield" || tok.value == "let") {
			t.Type = "Keyword"
		}
	case typ == ttPrivateID:
		t.Type = "PrivateIdentifier"
	case typ == ttSemi || typ == ttComma || typ == ttParenL || typ == ttParenR || typ == ttBraceL || typ == ttBraceR ||
		typ == ttDot || typ == ttBracketL || typ == ttColon || typ == ttQuestion || typ == ttBracketR || typ == ttEllipsis ||
		typ == ttArrow || typ == ttJsxTagStart || typ == ttIncDec || typ == ttStarstar || typ == ttJsxTagEnd || typ == ttPrefix ||
		typ == ttQuestionDot || typ.binop != 0 && typ.keyword == "" || typ.isAssign:
		t.Type = "Punctuator"
		t.Value = p.slice(tok.start, tok.end)
	case typ == ttJsxName:
		t.Type = "JSXIdentifier"
	case typ == ttJsxText:
		t.Type = "JSXText"
	case typ.keyword != "":
		switch typ.keyword {
		case "true", "false":
			t.Type = "Boolean"
		case "null":
			t.Type = "Null"
		default:
			t.Type = "Keyword"
		}
	case typ == ttNum:
		t.Type = "Numeric"
		t.Value = p.slice(tok.start, tok.end)
	case typ == ttString:
		if p.state.jsxAttrValueToken {
			p.state.jsxAttrValueToken = false
			t.Type = "JSXText"
		} else {
			t.Type = "String"
		}
		t.Value = p.slice(tok.start, tok.end)
	case typ == ttRegexp:
		t.Type = "RegularExpression"
		t.Regex = &ast.Regex{Pattern: tok.regex.pattern, Flags: tok.regex.flags}
		t.Value = "/" + tok.regex.pattern + "/" + tok.regex.flags
	default:
		// espree leaves acorn's type object in place; no token reaches here.
		t.Type = typ.label
	}
	return t
}

// ## Numbers

// numberToString is JavaScript's Number#toString() (radix 10).
func numberToString(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	if f < 0 {
		return "-" + numberToString(-f)
	}
	// Shortest digits and exponent: f = 0.d1d2...dk * 10^n.
	s := strconv.FormatFloat(f, 'e', -1, 64)
	mant, expStr, _ := strings.Cut(s, "e")
	digits := strings.Replace(mant, ".", "", 1)
	e, _ := strconv.Atoi(expStr)
	n := e + 1
	k := len(digits)
	switch {
	case k <= n && n <= 21:
		return digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return "0." + strings.Repeat("0", -n) + digits
	}
	sign := "+"
	if n-1 < 0 {
		sign = "-"
	}
	ex := n - 1
	if ex < 0 {
		ex = -ex
	}
	if k == 1 {
		return digits + "e" + sign + strconv.Itoa(ex)
	}
	return digits[:1] + "." + digits[1:] + "e" + sign + strconv.Itoa(ex)
}
