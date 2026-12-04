// Ports acorn 8.19.0 (acorn/dist/acorn.js): tokenize.js (next, nextToken, readToken, skipSpace,
// the comment skippers, the operator readers, readRegexp, readInt, readNumber, readString,
// the template readers, readEscapedChar, readWord1, readWord) and tokencontext.js
// (braceIsBlock, updateContext and the per-type updateContext functions), with acorn-jsx
// 5.3.2's readToken and updateContext overrides.

package parser

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"eslintgo/ast"
)

// invalidTemplateEscape is the panic value of acorn's INVALID_TEMPLATE_ESCAPE_ERROR.
type invalidTemplateEscape struct{}

// next moves to the next token (acorn's next, with espree's onToken).
func (p *parser) next(ignoreEscapeSequenceInKeyword bool) {
	if !ignoreEscapeSequenceInKeyword && p.typ.keyword != "" && p.containsEsc {
		p.raiseRecoverable(p.start, "Escape sequence in keyword "+p.typ.keyword)
	}
	p.onToken()

	p.lastTokEnd = p.end
	p.lastTokStart = p.start
	p.lastTokEndLoc = p.endLoc
	p.lastTokStartLoc = p.startLoc
	p.nextToken()
}

func (p *parser) curContext() *tokContext {
	return p.context[len(p.context)-1]
}

func (p *parser) nextToken() {
	cur := p.curContext()
	if cur == nil || !cur.preserveSpace {
		p.skipSpace()
	}
	p.start = p.pos
	p.startLoc = p.curPosition()
	if p.pos >= len(p.input) {
		p.finishToken(ttEOF)
		return
	}
	if cur.override {
		p.tryReadTemplateToken()
		return
	}
	p.readToken(p.fullCharCodeAtPos())
}

func (p *parser) readToken(code int) {
	if p.jsx {
		context := p.curContext()
		if context == ctxJsxExpr {
			p.jsxReadToken()
			return
		}
		if context == ctxJsxOTag || context == ctxJsxCTag {
			if isIdentifierStart(code, true) {
				p.jsxReadWord()
				return
			}
			if code == 62 {
				p.pos++
				p.finishToken(ttJsxTagEnd)
				return
			}
			if (code == 34 || code == 39) && context == ctxJsxOTag {
				p.jsxReadString(code)
				return
			}
		}
		if code == 60 && p.exprAllowed && p.charCodeAt(p.pos+1) != 33 {
			p.pos++
			p.finishToken(ttJsxTagStart)
			return
		}
	}
	if isIdentifierStart(code, p.options.ecmaVersion >= 6) || code == 92 {
		p.readWord()
		return
	}
	p.getTokenFromCode(code)
}

func (p *parser) fullCharCodeAt(pos int) int {
	code := p.charCodeAt(pos)
	if code <= 0xd7ff || code >= 0xdc00 {
		return code
	}
	next := p.charCodeAt(pos + 1)
	if next < 0 {
		// A lead surrogate at the end: acorn computes with NaN and gets NaN.
		return -1
	}
	if next <= 0xdbff || next >= 0xe000 {
		return code
	}
	return (code << 10) + next - 0x35fdc00
}

func (p *parser) fullCharCodeAtPos() int { return p.fullCharCodeAt(p.pos) }

func (p *parser) indexOfStarSlash(from int) int {
	in := p.input
	for i := from; i+1 < len(in); i++ {
		if in[i] == '*' && in[i+1] == '/' {
			return i
		}
	}
	return -1
}

func (p *parser) skipBlockComment() {
	startLoc := p.curPosition()
	start := p.pos
	p.pos += 2
	end := p.indexOfStarSlash(p.pos)
	if end == -1 {
		p.raise(p.pos-2, "Unterminated comment")
	}
	p.pos = end + 2
	for pos := start; ; {
		nextBreak := nextLineBreak(p.input, pos, p.pos)
		if nextBreak <= -1 {
			break
		}
		p.curLine++
		pos = nextBreak
		p.lineStart = nextBreak
	}
	p.onComment(true, start+2, end, start, p.pos, startLoc, p.curPosition())
}

func (p *parser) skipLineComment(startSkip int) {
	start := p.pos
	startLoc := p.curPosition()
	p.pos += startSkip
	ch := p.charCodeAt(p.pos)
	for p.pos < len(p.input) && !isNewLine(ch) {
		p.pos++
		ch = p.charCodeAt(p.pos)
	}
	p.onComment(false, start+startSkip, p.pos, start, p.pos, startLoc, p.curPosition())
}

func (p *parser) skipSpace() {
loop:
	for p.pos < len(p.input) {
		ch := int(p.input[p.pos])
		switch ch {
		case 32, 160:
			p.pos++
		case 13:
			if p.charCodeAt(p.pos+1) == 10 {
				p.pos++
			}
			fallthrough
		case 10, 8232, 8233:
			p.pos++
			p.curLine++
			p.lineStart = p.pos
		case 47:
			switch p.charCodeAt(p.pos + 1) {
			case 42:
				p.skipBlockComment()
			case 47:
				p.skipLineComment(2)
			default:
				break loop
			}
		default:
			if ch > 8 && ch < 14 || ch >= 5760 && isNonASCIIWhitespace(ch) {
				p.pos++
			} else {
				break loop
			}
		}
	}
}

func (p *parser) finishToken(t *tokenType) {
	p.finishTokenVal(t, "")
}

func (p *parser) finishTokenVal(t *tokenType, val string) {
	p.end = p.pos
	p.endLoc = p.curPosition()
	prevType := p.typ
	p.typ = t
	p.value = val
	p.updateContext(prevType)
}

// ### Token context

func (p *parser) braceIsBlock(prevType *tokenType) bool {
	parent := p.curContext()
	if parent == ctxFExpr || parent == ctxFStat {
		return true
	}
	if prevType == ttColon && (parent == ctxBStat || parent == ctxBExpr) {
		return !parent.isExpr
	}
	if prevType == ttReturn || prevType == ttName && p.exprAllowed {
		return hasLineBreak(p.input, p.lastTokEnd, p.start)
	}
	if prevType == ttElse || prevType == ttSemi || prevType == ttEOF || prevType == ttParenR || prevType == ttArrow {
		return true
	}
	if prevType == ttBraceL {
		return parent == ctxBStat
	}
	if prevType == ttVar || prevType == ttConst || prevType == ttName {
		return false
	}
	return !p.exprAllowed
}

func (p *parser) inGeneratorContext() bool {
	for i := len(p.context) - 1; i >= 1; i-- {
		c := p.context[i]
		if c.token == "function" {
			return c.generator
		}
	}
	return false
}

func (p *parser) updateContext(prevType *tokenType) {
	t := p.typ
	if p.jsx {
		if t == ttBraceL {
			cur := p.curContext()
			if cur == ctxJsxOTag {
				p.context = append(p.context, ctxBExpr)
			} else if cur == ctxJsxExpr {
				p.context = append(p.context, ctxBTmpl)
			} else {
				p.baseUpdateContext(prevType)
			}
			p.exprAllowed = true
			return
		}
		if t == ttSlash && prevType == ttJsxTagStart {
			p.context = p.context[:len(p.context)-2]
			p.context = append(p.context, ctxJsxCTag)
			p.exprAllowed = false
			return
		}
	}
	p.baseUpdateContext(prevType)
}

func (p *parser) baseUpdateContext(prevType *tokenType) {
	t := p.typ
	if t.keyword != "" && prevType == ttDot {
		p.exprAllowed = false
		return
	}
	switch t {
	case ttParenR, ttBraceR:
		if len(p.context) == 1 {
			p.exprAllowed = true
			return
		}
		out := p.popContext()
		if out == ctxBStat && p.curContext().token == "function" {
			out = p.popContext()
		}
		p.exprAllowed = !out.isExpr
	case ttBraceL:
		if p.braceIsBlock(prevType) {
			p.context = append(p.context, ctxBStat)
		} else {
			p.context = append(p.context, ctxBExpr)
		}
		p.exprAllowed = true
	case ttDollarBraceL:
		p.context = append(p.context, ctxBTmpl)
		p.exprAllowed = true
	case ttParenL:
		statementParens := prevType == ttIf || prevType == ttFor || prevType == ttWith || prevType == ttWhile
		if statementParens {
			p.context = append(p.context, ctxPStat)
		} else {
			p.context = append(p.context, ctxPExpr)
		}
		p.exprAllowed = true
	case ttIncDec:
		// tokExprAllowed stays unchanged
	case ttFunction, ttClass:
		if prevType.beforeExpr && prevType != ttElse &&
			!(prevType == ttSemi && p.curContext() != ctxPStat) &&
			!(prevType == ttReturn && hasLineBreak(p.input, p.lastTokEnd, p.start)) &&
			!((prevType == ttColon || prevType == ttBraceL) && p.curContext() == ctxBStat) {
			p.context = append(p.context, ctxFExpr)
		} else {
			p.context = append(p.context, ctxFStat)
		}
		p.exprAllowed = false
	case ttColon:
		if p.curContext().token == "function" {
			p.popContext()
		}
		p.exprAllowed = true
	case ttBackQuote:
		if p.curContext() == ctxQTmpl {
			p.popContext()
		} else {
			p.context = append(p.context, ctxQTmpl)
		}
		p.exprAllowed = false
	case ttStar:
		if prevType == ttFunction {
			index := len(p.context) - 1
			if p.context[index] == ctxFExpr {
				p.context[index] = ctxFExprGen
			} else {
				p.context[index] = ctxFGen
			}
		}
		p.exprAllowed = true
	case ttName:
		allowed := false
		if p.options.ecmaVersion >= 6 && prevType != ttDot {
			if p.value == "of" && !p.exprAllowed || p.value == "yield" && p.inGeneratorContext() {
				allowed = true
			}
		}
		p.exprAllowed = allowed
	case ttJsxTagStart:
		p.context = append(p.context, ctxJsxExpr, ctxJsxOTag)
		p.exprAllowed = false
	case ttJsxTagEnd:
		out := p.popContext()
		if out == ctxJsxOTag && prevType == ttSlash || out == ctxJsxCTag {
			p.popContext()
			p.exprAllowed = p.curContext() == ctxJsxExpr
		} else {
			p.exprAllowed = true
		}
	default:
		p.exprAllowed = t.beforeExpr
	}
}

func (p *parser) popContext() *tokContext {
	n := len(p.context)
	if n == 0 {
		return nil
	}
	c := p.context[n-1]
	p.context = p.context[:n-1]
	return c
}

func (p *parser) overrideContext(tokenCtx *tokContext) {
	if p.curContext() != tokenCtx {
		p.context[len(p.context)-1] = tokenCtx
	}
}

// ### Token reading

func (p *parser) readTokenDot() {
	next := p.charCodeAt(p.pos + 1)
	if next >= 48 && next <= 57 {
		p.readNumber(true)
		return
	}
	next2 := p.charCodeAt(p.pos + 2)
	if p.options.ecmaVersion >= 6 && next == 46 && next2 == 46 {
		p.pos += 3
		p.finishToken(ttEllipsis)
		return
	}
	p.pos++
	p.finishToken(ttDot)
}

func (p *parser) readTokenSlash() {
	next := p.charCodeAt(p.pos + 1)
	if p.exprAllowed {
		p.pos++
		p.readRegexp()
		return
	}
	if next == 61 {
		p.finishOp(ttAssign, 2)
		return
	}
	p.finishOp(ttSlash, 1)
}

func (p *parser) readTokenMultModuloExp(code int) {
	next := p.charCodeAt(p.pos + 1)
	size := 1
	tokentype := ttModulo
	if code == 42 {
		tokentype = ttStar
	}
	if p.options.ecmaVersion >= 7 && code == 42 && next == 42 {
		size++
		tokentype = ttStarstar
		next = p.charCodeAt(p.pos + 2)
	}
	if next == 61 {
		p.finishOp(ttAssign, size+1)
		return
	}
	p.finishOp(tokentype, size)
}

func (p *parser) readTokenPipeAmp(code int) {
	next := p.charCodeAt(p.pos + 1)
	if next == code {
		if p.options.ecmaVersion >= 12 {
			if p.charCodeAt(p.pos+2) == 61 {
				p.finishOp(ttAssign, 3)
				return
			}
		}
		if code == 124 {
			p.finishOp(ttLogicalOR, 2)
		} else {
			p.finishOp(ttLogicalAND, 2)
		}
		return
	}
	if next == 61 {
		p.finishOp(ttAssign, 2)
		return
	}
	if code == 124 {
		p.finishOp(ttBitwiseOR, 1)
	} else {
		p.finishOp(ttBitwiseAND, 1)
	}
}

func (p *parser) readTokenCaret() {
	if p.charCodeAt(p.pos+1) == 61 {
		p.finishOp(ttAssign, 2)
		return
	}
	p.finishOp(ttBitwiseXOR, 1)
}

func (p *parser) readTokenPlusMin(code int) {
	next := p.charCodeAt(p.pos + 1)
	if next == code {
		if next == 45 && !p.inModule && p.charCodeAt(p.pos+2) == 62 &&
			(p.lastTokEnd == 0 || hasLineBreak(p.input, p.lastTokEnd, p.pos)) {
			// A `-->` line comment
			p.skipLineComment(3)
			p.skipSpace()
			p.nextToken()
			return
		}
		p.finishOp(ttIncDec, 2)
		return
	}
	if next == 61 {
		p.finishOp(ttAssign, 2)
		return
	}
	p.finishOp(ttPlusMin, 1)
}

func (p *parser) readTokenLtGt(code int) {
	next := p.charCodeAt(p.pos + 1)
	size := 1
	if next == code {
		size = 2
		if code == 62 && p.charCodeAt(p.pos+2) == 62 {
			size = 3
		}
		if p.charCodeAt(p.pos+size) == 61 {
			p.finishOp(ttAssign, size+1)
			return
		}
		p.finishOp(ttBitShift, size)
		return
	}
	if next == 33 && code == 60 && !p.inModule && p.charCodeAt(p.pos+2) == 45 && p.charCodeAt(p.pos+3) == 45 {
		// `<!--`, an XML-style comment that should be interpreted as a line comment
		p.skipLineComment(4)
		p.skipSpace()
		p.nextToken()
		return
	}
	if next == 61 {
		size = 2
	}
	p.finishOp(ttRelational, size)
}

func (p *parser) readTokenEqExcl(code int) {
	next := p.charCodeAt(p.pos + 1)
	if next == 61 {
		size := 2
		if p.charCodeAt(p.pos+2) == 61 {
			size = 3
		}
		p.finishOp(ttEquality, size)
		return
	}
	if code == 61 && next == 62 && p.options.ecmaVersion >= 6 {
		p.pos += 2
		p.finishToken(ttArrow)
		return
	}
	if code == 61 {
		p.finishOp(ttEq, 1)
	} else {
		p.finishOp(ttPrefix, 1)
	}
}

func (p *parser) readTokenQuestion() {
	ecmaVersion := p.options.ecmaVersion
	if ecmaVersion >= 11 {
		next := p.charCodeAt(p.pos + 1)
		if next == 46 {
			next2 := p.charCodeAt(p.pos + 2)
			if next2 >= 0 && (next2 < 48 || next2 > 57) { // NaN compares false
				p.finishOp(ttQuestionDot, 2)
				return
			}
		}
		if next == 63 {
			if ecmaVersion >= 12 {
				if p.charCodeAt(p.pos+2) == 61 {
					p.finishOp(ttAssign, 3)
					return
				}
			}
			p.finishOp(ttCoalesce, 2)
			return
		}
	}
	p.finishOp(ttQuestion, 1)
}

func (p *parser) readTokenNumberSign() {
	code := 35
	if p.options.ecmaVersion >= 13 {
		p.pos++
		code = p.fullCharCodeAtPos()
		if isIdentifierStart(code, true) || code == 92 {
			p.finishTokenVal(ttPrivateID, p.readWord1())
			return
		}
	}
	p.raise(p.pos, "Unexpected character '"+codePointString(code)+"'")
}

func codePointString(code int) string {
	if code < 0 {
		// codePointToString(NaN) in acorn: NaN is not <= 0xFFFF, so it builds the pair
		// (NaN >> 10) + 0xD800, (NaN & 1023) + 0xDC00, which is U+10000.
		return "\U00010000"
	}
	return string(ast.WTF8(nil, appendCodePoint(nil, code)))
}

func (p *parser) getTokenFromCode(code int) {
	switch code {
	case 46:
		p.readTokenDot()
		return
	case 40:
		p.pos++
		p.finishToken(ttParenL)
		return
	case 41:
		p.pos++
		p.finishToken(ttParenR)
		return
	case 59:
		p.pos++
		p.finishToken(ttSemi)
		return
	case 44:
		p.pos++
		p.finishToken(ttComma)
		return
	case 91:
		p.pos++
		p.finishToken(ttBracketL)
		return
	case 93:
		p.pos++
		p.finishToken(ttBracketR)
		return
	case 123:
		p.pos++
		p.finishToken(ttBraceL)
		return
	case 125:
		p.pos++
		p.finishToken(ttBraceR)
		return
	case 58:
		p.pos++
		p.finishToken(ttColon)
		return
	case 96:
		if p.options.ecmaVersion < 6 {
			break
		}
		p.pos++
		p.finishToken(ttBackQuote)
		return
	case 48:
		next := p.charCodeAt(p.pos + 1)
		if next == 120 || next == 88 {
			p.readRadixNumber(16)
			return
		}
		if p.options.ecmaVersion >= 6 {
			if next == 111 || next == 79 {
				p.readRadixNumber(8)
				return
			}
			if next == 98 || next == 66 {
				p.readRadixNumber(2)
				return
			}
		}
		p.readNumber(false)
		return
	case 49, 50, 51, 52, 53, 54, 55, 56, 57:
		p.readNumber(false)
		return
	case 34, 39:
		p.readString(code)
		return
	case 47:
		p.readTokenSlash()
		return
	case 37, 42:
		p.readTokenMultModuloExp(code)
		return
	case 124, 38:
		p.readTokenPipeAmp(code)
		return
	case 94:
		p.readTokenCaret()
		return
	case 43, 45:
		p.readTokenPlusMin(code)
		return
	case 60, 62:
		p.readTokenLtGt(code)
		return
	case 61, 33:
		p.readTokenEqExcl(code)
		return
	case 63:
		p.readTokenQuestion()
		return
	case 126:
		p.finishOp(ttPrefix, 1)
		return
	case 35:
		p.readTokenNumberSign()
		return
	}
	p.raise(p.pos, "Unexpected character '"+codePointString(code)+"'")
}

func (p *parser) finishOp(t *tokenType, size int) {
	str := p.slice(p.pos, p.pos+size)
	p.pos += size
	p.finishTokenVal(t, str)
}

func (p *parser) readRegexp() {
	escaped, inClass := false, false
	start := p.pos
	for {
		if p.pos >= len(p.input) {
			p.raise(start, "Unterminated regular expression")
		}
		ch := p.input[p.pos]
		if isNewLine(int(ch)) {
			p.raise(start, "Unterminated regular expression")
		}
		if !escaped {
			if ch == '[' {
				inClass = true
			} else if ch == ']' && inClass {
				inClass = false
			} else if ch == '/' && !inClass {
				break
			}
			escaped = ch == '\\'
		} else {
			escaped = false
		}
		p.pos++
	}
	patternUnits := p.input[start:p.pos]
	pattern := p.slice(start, p.pos)
	p.pos++
	flagsStart := p.pos
	flags := p.readWord1()
	if p.containsEsc {
		p.unexpectedAt(flagsStart)
	}

	state := p.regexpState
	if state == nil {
		state = newRegExpValidationState(p)
		p.regexpState = state
	}
	state.reset(start, patternUnits, pattern, flags)
	p.validateRegExpFlags(state)
	p.validateRegExpPattern(state)

	p.finishTokenVal(ttRegexp, "")
	p.regex = &regexValue{pattern: pattern, flags: flags, valueNull: state.v8Rejects}
}

// readInt reads an integer in the given radix; ok is false when zero digits were read (or,
// with length >= 0, when the count is not length).
func (p *parser) readInt(radix int, length int, hasLen bool, maybeLegacyOctalNumericLiteral bool) (float64, bool) {
	allowSeparators := p.options.ecmaVersion >= 12 && !hasLen
	isLegacyOctalNumericLiteral := maybeLegacyOctalNumericLiteral && p.charCodeAt(p.pos) == 48

	start := p.pos
	total := 0.0
	lastCode := 0
	e := length
	for i := 0; !hasLen || i < e; i, p.pos = i+1, p.pos+1 {
		code := p.charCodeAt(p.pos)
		var val int

		if allowSeparators && code == 95 {
			if isLegacyOctalNumericLiteral {
				p.raiseRecoverable(p.pos, "Numeric separator is not allowed in legacy octal numeric literals")
			}
			if lastCode == 95 {
				p.raiseRecoverable(p.pos, "Numeric separator must be exactly one underscore")
			}
			if i == 0 {
				p.raiseRecoverable(p.pos, "Numeric separator is not allowed at the first of digits")
			}
			lastCode = code
			continue
		}

		if code >= 97 {
			val = code - 97 + 10
		} else if code >= 65 {
			val = code - 65 + 10
		} else if code >= 48 && code <= 57 {
			val = code - 48
		} else {
			val = math.MaxInt32
		}
		if val >= radix {
			break
		}
		lastCode = code
		total = total*float64(radix) + float64(val)
	}

	if allowSeparators && lastCode == 95 {
		p.raiseRecoverable(p.pos-1, "Numeric separator is not allowed at the last of digits")
	}
	if p.pos == start || hasLen && p.pos-start != length {
		return 0, false
	}
	return total, true
}

// stringToBigInt is BigInt(str.replace(/_/g, "")).toString().
func stringToBigInt(str string) string {
	str = strings.ReplaceAll(str, "_", "")
	b := new(big.Int)
	base := 10
	if len(str) > 2 && str[0] == '0' {
		switch str[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 10 {
			str = str[2:]
		}
	}
	if _, ok := b.SetString(str, base); !ok {
		return "0"
	}
	return b.String()
}

func (p *parser) readRadixNumber(radix int) {
	start := p.pos
	p.pos += 2
	val, ok := p.readInt(radix, 0, false, false)
	if !ok {
		p.raise(p.start+2, "Expected number in radix "+strconv.Itoa(radix))
	}
	if p.options.ecmaVersion >= 11 && p.charCodeAt(p.pos) == 110 {
		big := stringToBigInt(p.slice(start, p.pos))
		p.pos++
		p.finishNum(0, true, big)
		return
	} else if isIdentifierStart(p.fullCharCodeAtPos(), true) {
		p.raise(p.pos, "Identifier directly after number")
	}
	p.finishNum(val, false, "")
}

func (p *parser) finishNum(val float64, isBig bool, big string) {
	p.finishTokenVal(ttNum, "")
	p.numValue = val
	p.isBig = isBig
	p.bigValue = big
}

func (p *parser) readNumber(startsWithDot bool) {
	start := p.pos
	if !startsWithDot {
		if _, ok := p.readInt(10, 0, false, true); !ok {
			p.raise(start, "Invalid number")
		}
	}
	octal := p.pos-start >= 2 && p.charCodeAt(start) == 48
	if octal && p.strict {
		p.raise(start, "Invalid number")
	}
	next := p.charCodeAt(p.pos)
	if !octal && !startsWithDot && p.options.ecmaVersion >= 11 && next == 110 {
		big := stringToBigInt(p.slice(start, p.pos))
		p.pos++
		if isIdentifierStart(p.fullCharCodeAtPos(), true) {
			p.raise(p.pos, "Identifier directly after number")
		}
		p.finishNum(0, true, big)
		return
	}
	if octal {
		for i := start; i < p.pos; i++ {
			if p.input[i] == '8' || p.input[i] == '9' {
				octal = false
				break
			}
		}
	}
	if next == 46 && !octal {
		p.pos++
		p.readInt(10, 0, false, false)
		next = p.charCodeAt(p.pos)
	}
	if (next == 69 || next == 101) && !octal {
		p.pos++
		next = p.charCodeAt(p.pos)
		if next == 43 || next == 45 {
			p.pos++
		}
		if _, ok := p.readInt(10, 0, false, false); !ok {
			p.raise(start, "Invalid number")
		}
	}
	if isIdentifierStart(p.fullCharCodeAtPos(), true) {
		p.raise(p.pos, "Identifier directly after number")
	}

	str := p.slice(start, p.pos)
	var val float64
	if octal {
		val = parseIntRadix(str, 8)
	} else {
		val, _ = strconv.ParseFloat(strings.ReplaceAll(str, "_", ""), 64)
		if math.IsInf(val, 0) {
			val = math.Inf(1)
		}
	}
	p.finishNum(val, false, "")
}

// parseIntRadix is parseInt(str, radix) for a string of valid digits.
func parseIntRadix(str string, radix int) float64 {
	b := new(big.Int)
	if _, ok := b.SetString(str, radix); !ok {
		return math.NaN()
	}
	f, _ := new(big.Float).SetInt(b).Float64()
	return f
}

func (p *parser) indexOfFrom(ch uint16, from int) int {
	for i := from; i < len(p.input); i++ {
		if p.input[i] == ch {
			return i
		}
	}
	return -1
}

func (p *parser) readCodePoint() int {
	ch := p.charCodeAt(p.pos)
	var code int
	if ch == 123 {
		if p.options.ecmaVersion < 6 {
			p.unexpected()
		}
		p.pos++
		codePos := p.pos
		code = p.readHexChar(p.indexOfFrom('}', p.pos) - p.pos)
		p.pos++
		if code > 0x10FFFF {
			p.invalidStringToken(codePos, "Code point out of bounds")
		}
	} else {
		code = p.readHexChar(4)
	}
	return code
}

func (p *parser) readString(quote int) {
	var out []uint16
	p.pos++
	chunkStart := p.pos
	for {
		if p.pos >= len(p.input) {
			p.raise(p.start, "Unterminated string constant")
		}
		ch := int(p.input[p.pos])
		if ch == quote {
			break
		}
		if ch == 92 {
			out = append(out, p.input[chunkStart:p.pos]...)
			out = p.readEscapedChar(out, false)
			chunkStart = p.pos
		} else if ch == 0x2028 || ch == 0x2029 {
			if p.options.ecmaVersion < 10 {
				p.raise(p.start, "Unterminated string constant")
			}
			p.pos++
			p.curLine++
			p.lineStart = p.pos
		} else {
			if isNewLine(ch) {
				p.raise(p.start, "Unterminated string constant")
			}
			p.pos++
		}
	}
	var val string
	if out == nil {
		val = p.slice(chunkStart, p.pos)
	} else {
		out = append(out, p.input[chunkStart:p.pos]...)
		val = string(ast.WTF8(nil, out))
	}
	p.pos++
	p.finishTokenVal(ttString, val)
}

// ### Templates

func (p *parser) tryReadTemplateToken() {
	p.inTemplateElement = true
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(invalidTemplateEscape); ok {
					p.readInvalidTemplateToken()
					return
				}
				panic(r)
			}
		}()
		p.readTmplToken()
	}()
	p.inTemplateElement = false
}

func (p *parser) invalidStringToken(position int, message string) {
	if p.inTemplateElement && p.options.ecmaVersion >= 9 {
		panic(invalidTemplateEscape{})
	}
	p.raise(position, message)
}

func (p *parser) readTmplToken() {
	var out []uint16
	chunkStart := p.pos
	for {
		if p.pos >= len(p.input) {
			p.raise(p.start, "Unterminated template")
		}
		ch := int(p.input[p.pos])
		if ch == 96 || ch == 36 && p.charCodeAt(p.pos+1) == 123 {
			if p.pos == p.start && (p.typ == ttTemplate || p.typ == ttInvalidTemplate) {
				if ch == 36 {
					p.pos += 2
					p.finishToken(ttDollarBraceL)
					return
				}
				p.pos++
				p.finishToken(ttBackQuote)
				return
			}
			out = append(out, p.input[chunkStart:p.pos]...)
			p.finishTokenVal(ttTemplate, string(ast.WTF8(nil, out)))
			p.valueNil = false
			return
		}
		if ch == 92 {
			out = append(out, p.input[chunkStart:p.pos]...)
			out = p.readEscapedChar(out, true)
			chunkStart = p.pos
		} else if isNewLine(ch) {
			out = append(out, p.input[chunkStart:p.pos]...)
			p.pos++
			switch ch {
			case 13:
				if p.charCodeAt(p.pos) == 10 {
					p.pos++
				}
				out = append(out, '\n')
			case 10:
				out = append(out, '\n')
			default:
				out = append(out, uint16(ch))
			}
			p.curLine++
			p.lineStart = p.pos
			chunkStart = p.pos
		} else {
			p.pos++
		}
	}
}

func (p *parser) readInvalidTemplateToken() {
	for ; p.pos < len(p.input); p.pos++ {
		switch p.input[p.pos] {
		case '\\':
			p.pos++
		case '$':
			if p.charCodeAt(p.pos+1) != '{' {
				break
			}
			p.finishTokenVal(ttInvalidTemplate, p.slice(p.start, p.pos))
			return
		case '`':
			p.finishTokenVal(ttInvalidTemplate, p.slice(p.start, p.pos))
			return
		case '\r':
			if p.charCodeAt(p.pos+1) == '\n' {
				p.pos++
			}
			p.curLine++
			p.lineStart = p.pos + 1
		case '\n', 0x2028, 0x2029:
			p.curLine++
			p.lineStart = p.pos + 1
		}
	}
	p.raise(p.start, "Unterminated template")
}

// readEscapedChar appends the escaped character's value to out.
func (p *parser) readEscapedChar(out []uint16, inTemplate bool) []uint16 {
	p.pos++
	ch := p.charCodeAt(p.pos)
	p.pos++
	switch ch {
	case 110:
		return append(out, '\n')
	case 114:
		return append(out, '\r')
	case 120:
		return append(out, uint16(p.readHexChar(2)))
	case 117:
		return appendCodePoint(out, p.readCodePoint())
	case 116:
		return append(out, '\t')
	case 98:
		return append(out, '\b')
	case 118:
		return append(out, 0x0b)
	case 102:
		return append(out, '\f')
	case 13:
		if p.charCodeAt(p.pos) == 10 {
			p.pos++
		}
		fallthrough
	case 10:
		p.lineStart = p.pos
		p.curLine++
		return out
	case 56, 57:
		if p.strict {
			p.invalidStringToken(p.pos-1, "Invalid escape sequence")
		}
		if inTemplate {
			p.invalidStringToken(p.pos-1, "Invalid escape sequence in template string")
		}
	}
	if ch >= 48 && ch <= 55 {
		// input.substr(pos - 1, 3).match(/^[0-7]+/)[0]
		n := 0
		for n < 3 && p.pos-1+n < len(p.input) && p.input[p.pos-1+n] >= '0' && p.input[p.pos-1+n] <= '7' {
			n++
		}
		octalStr := p.input[p.pos-1 : p.pos-1+n]
		octal := octalValue(octalStr)
		if octal > 255 {
			octalStr = octalStr[:len(octalStr)-1]
			octal = octalValue(octalStr)
		}
		p.pos += len(octalStr) - 1
		ch = p.charCodeAt(p.pos)
		if (!(len(octalStr) == 1 && octalStr[0] == '0') || ch == 56 || ch == 57) && (p.strict || inTemplate) {
			msg := "Octal literal in strict mode"
			if inTemplate {
				msg = "Octal literal in template string"
			}
			p.invalidStringToken(p.pos-1-len(octalStr), msg)
		}
		return append(out, uint16(octal))
	}
	if isNewLine(ch) {
		p.lineStart = p.pos
		p.curLine++
		return out
	}
	if ch < 0 {
		// String.fromCharCode(NaN) is "\u0000"; only reachable at the end of input, which then
		// raises an unterminated error.
		return append(out, 0)
	}
	return append(out, uint16(ch))
}

func octalValue(u []uint16) int {
	v := 0
	for _, c := range u {
		v = v*8 + int(c-'0')
	}
	return v
}

func (p *parser) readHexChar(length int) int {
	codePos := p.pos
	n, ok := p.readInt(16, length, true, false)
	if !ok {
		p.invalidStringToken(codePos, "Bad character escape sequence")
	}
	return int(n)
}

// readWord1 reads an identifier and sets containsEsc.
func (p *parser) readWord1() string {
	p.containsEsc = false
	var word []uint16
	first := true
	chunkStart := p.pos
	astral := p.options.ecmaVersion >= 6
	for p.pos < len(p.input) {
		ch := p.fullCharCodeAtPos()
		if isIdentifierChar(ch, astral) {
			if ch <= 0xffff {
				p.pos++
			} else {
				p.pos += 2
			}
		} else if ch == 92 {
			p.containsEsc = true
			word = append(word, p.input[chunkStart:p.pos]...)
			escStart := p.pos
			p.pos++
			if p.charCodeAt(p.pos) != 117 {
				p.invalidStringToken(p.pos, "Expecting Unicode escape sequence \\uXXXX")
			}
			p.pos++
			esc := p.readCodePoint()
			var ok bool
			if first {
				ok = isIdentifierStart(esc, astral)
			} else {
				ok = isIdentifierChar(esc, astral)
			}
			if !ok {
				p.invalidStringToken(escStart, "Invalid Unicode escape")
			}
			word = appendCodePoint(word, esc)
			chunkStart = p.pos
		} else {
			break
		}
		first = false
	}
	if word == nil {
		return p.slice(chunkStart, p.pos)
	}
	word = append(word, p.input[chunkStart:p.pos]...)
	return string(ast.WTF8(nil, word))
}

func (p *parser) readWord() {
	word := p.readWord1()
	t := ttName
	if p.keywords[word] {
		t = keywordTypes[word]
	}
	p.finishTokenVal(t, word)
}
