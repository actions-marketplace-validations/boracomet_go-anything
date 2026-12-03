// Ports acorn 8.19.0 (acorn/dist/acorn.js): the Parser constructor and its state, the
// prototype accessors (inFunction, canAwait, allowReturn, ...), scope.js (Scope, enterScope,
// declareName, ...), location.js (raise, curPosition), node.js (startNode, finishNode,
// copyNode) and parseutil.js (strictDirective, eat, isContextual, semicolon, expect,
// DestructuringErrors, checkPatternErrors, ...). raise and unexpected are espree 11.2.0's
// overrides (espree.cjs), which throw Esprima-style errors.

package parser

import (
	"unicode/utf8"

	"eslintgo/ast"
)

// Scope flags.
const (
	scopeTop              = 1
	scopeFunction         = 2
	scopeAsync            = 4
	scopeGenerator        = 8
	scopeArrow            = 16
	scopeSimpleCatch      = 32
	scopeSuper            = 64
	scopeDirectSuper      = 128
	scopeClassStaticBlock = 256
	scopeClassFieldInit   = 512
	scopeSwitch           = 1024
	scopeVar              = scopeTop | scopeFunction | scopeClassStaticBlock
)

func functionFlags(async, generator bool) int {
	f := scopeFunction
	if async {
		f |= scopeAsync
	}
	if generator {
		f |= scopeGenerator
	}
	return f
}

// Binding types.
const (
	bindNone        = 0
	bindVar         = 1
	bindLexical     = 2
	bindFunction    = 3
	bindSimpleCatch = 4
	bindOutside     = 5
)

// allowReserved values: acorn's false, true and "never".
const (
	reservedFalse = 0
	reservedTrue  = 1
	reservedNever = 2
)

type acornOptions struct {
	ecmaVersion                int
	sourceType                 string
	allowReserved              int
	allowReturnOutsideFunction bool
	allowHashBang              bool
}

type scope struct {
	flags     int
	vars      []string
	lexical   []string
	functions []string
}

type label struct {
	name           string // "" for loopLabel / switchLabel
	kind           string // "" (null), "loop", "switch"
	statementStart int    // -1 when undefined
}

type privateNames struct {
	declared map[string]string
	used     []*ast.Node
}

type orderedNodes struct {
	keys []string
	m    map[string]*ast.Node
}

func (o *orderedNodes) set(k string, n *ast.Node) {
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.m[k] = n
}

func (o *orderedNodes) del(k string) {
	if _, ok := o.m[k]; !ok {
		return
	}
	delete(o.m, k)
	for i, x := range o.keys {
		if x == k {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

// regexValue is a regexp token's value: {pattern, flags}.
type regexValue struct {
	pattern   string
	flags     string
	valueNull bool // new RegExp(pattern, flags) throws in Node 26
}

type parser struct {
	options acornOptions
	jsx     bool

	keywords                wordSet
	reservedWords           wordSet
	reservedWordsStrict     wordSet
	reservedWordsStrictBind wordSet

	input   []uint16
	src     string // the input as given, used for slices when ascii
	ascii   bool
	byteOff []int32 // UTF-16 offset -> byte offset, for valid UTF-8 non-ASCII input

	containsEsc bool

	pos       int
	curLine   int
	lineStart int

	// The current token.
	typ      *tokenType
	value    string // string value of name, string, template, keyword, privateId, jsx tokens, operators
	numValue float64
	bigValue string // BigInt value (decimal digits) when a num token is a BigInt
	isBig    bool
	regex    *regexValue
	valueNil bool // template: an invalid template's cooked value is null
	start    int
	end      int
	startLoc ast.Position
	endLoc   ast.Position

	lastTokEndLoc   ast.Position
	lastTokStartLoc ast.Position
	lastTokStart    int
	lastTokEnd      int

	context     []*tokContext
	exprAllowed bool

	inModule bool
	strict   bool

	potentialArrowAt         int
	potentialArrowInForAwait bool

	yieldPos      int
	awaitPos      int
	awaitIdentPos int

	labels           []*label
	undefinedExports orderedNodes

	scopeStack []*scope

	regexpState *regExpValidationState

	privateNameStack []*privateNames

	inTemplateElement bool

	// espree state.
	state espreeState

	nodeSlab  []ast.Node
	tokenSlab []ast.Token
}

// parseError is the panic value carrying a raised error.
type parseError struct{ err *ParseError }

func newParser(opts acornOptions, input string, jsx bool) *parser {
	p := &parser{options: opts, jsx: jsx}
	kwKey := ecma5AndLessKeywords
	if opts.ecmaVersion >= 6 {
		kwKey = ecma5AndLessKeywords + " const class extends export import super"
	} else if opts.sourceType == "module" {
		kwKey = ecma5AndLessKeywords + " export import"
	}
	p.keywords = wordsSet(kwKey)
	reserved := ""
	if opts.allowReserved != reservedTrue {
		if opts.ecmaVersion >= 6 {
			reserved = reservedWordsLists["6"]
		} else if opts.ecmaVersion == 5 {
			reserved = reservedWordsLists["5"]
		} else {
			reserved = reservedWordsLists["3"]
		}
		if opts.sourceType == "module" {
			reserved += " await"
		}
	}
	p.reservedWords = wordsSet(reserved)
	reservedStrict := reservedWordsLists["strict"]
	if reserved != "" {
		reservedStrict = reserved + " " + reservedStrict
	}
	p.reservedWordsStrict = wordsSet(reservedStrict)
	p.reservedWordsStrictBind = wordsSet(reservedStrict + " " + reservedWordsLists["strictBind"])

	p.src = input
	p.ascii = true
	for i := 0; i < len(input); i++ {
		if input[i] >= 0x80 {
			p.ascii = false
			break
		}
	}
	if p.ascii {
		p.input = make([]uint16, len(input))
		for i := 0; i < len(input); i++ {
			p.input[i] = uint16(input[i])
		}
	} else {
		p.input = ast.UTF16(input)
		if utf8.ValidString(input) {
			// byteOff[i] is the byte offset of UTF-16 unit i (-1 inside a surrogate pair).
			p.byteOff = make([]int32, 0, len(p.input)+1)
			for i, r := range input {
				p.byteOff = append(p.byteOff, int32(i))
				if r >= 0x10000 {
					p.byteOff = append(p.byteOff, -1)
				}
			}
			p.byteOff = append(p.byteOff, int32(len(input)))
		}
	}

	p.pos = 0
	p.curLine = 1
	p.lineStart = 0
	p.typ = ttEOF
	p.start, p.end = p.pos, p.pos
	p.startLoc = p.curPosition()
	p.endLoc = p.startLoc
	p.lastTokStart, p.lastTokEnd = p.pos, p.pos

	p.context = []*tokContext{ctxBStat}
	p.exprAllowed = true

	p.inModule = opts.sourceType == "module"
	p.undefinedExports.m = map[string]*ast.Node{}
	p.potentialArrowAt = -1
	return p
}

// init is the rest of acorn's constructor: it may raise, so it runs under Parse's recover.
func (p *parser) init(impliedStrictOption bool) {
	p.strict = p.inModule || impliedStrictOption || p.strictDirective(p.pos)
	if p.pos == 0 && p.options.allowHashBang && p.matchAt(0, "#!") {
		p.skipLineComment(2)
	}
	if p.options.sourceType == "commonjs" {
		p.enterScope(scopeFunction)
	} else {
		p.enterScope(scopeTop)
	}
}

// slice returns input[start:end] as a Go string (WTF-8 for lone surrogates).
func (p *parser) slice(start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(p.input) {
		end = len(p.input)
	}
	if start >= end {
		return ""
	}
	if p.ascii {
		return p.src[start:end]
	}
	if p.byteOff != nil && p.byteOff[start] >= 0 && p.byteOff[end] >= 0 {
		return p.src[p.byteOff[start]:p.byteOff[end]]
	}
	return string(ast.WTF8(nil, p.input[start:end]))
}

// matchAt reports whether input[pos:] starts with the ASCII string s.
func (p *parser) matchAt(pos int, s string) bool {
	if pos < 0 || pos+len(s) > len(p.input) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if p.input[pos+i] != uint16(s[i]) {
			return false
		}
	}
	return true
}

// charCodeAt is input.charCodeAt(pos), with NaN as -1.
func (p *parser) charCodeAt(pos int) int {
	if pos < 0 || pos >= len(p.input) {
		return -1
	}
	return int(p.input[pos])
}

// ## Accessors

func (p *parser) inFunction() bool  { return p.currentVarScope().flags&scopeFunction > 0 }
func (p *parser) inGenerator() bool { return p.currentVarScope().flags&scopeGenerator > 0 }
func (p *parser) inAsync() bool     { return p.currentVarScope().flags&scopeAsync > 0 }

func (p *parser) canAwait() bool {
	for i := len(p.scopeStack) - 1; i >= 0; i-- {
		flags := p.scopeStack[i].flags
		if flags&(scopeClassStaticBlock|scopeClassFieldInit) != 0 {
			return false
		}
		if flags&scopeFunction != 0 {
			return flags&scopeAsync > 0
		}
	}
	return p.inModule && p.options.ecmaVersion >= 13
}

func (p *parser) allowReturn() bool {
	if p.inFunction() {
		return true
	}
	if p.options.allowReturnOutsideFunction && p.currentVarScope().flags&scopeTop != 0 {
		return true
	}
	return false
}

func (p *parser) allowSuper() bool {
	return p.currentThisScope().flags&scopeSuper > 0
}

func (p *parser) allowDirectSuper() bool {
	return p.currentThisScope().flags&scopeDirectSuper > 0
}

func (p *parser) treatFunctionsAsVar() bool {
	return p.treatFunctionsAsVarInScope(p.currentScope())
}

func (p *parser) allowNewDotTarget() bool {
	for i := len(p.scopeStack) - 1; i >= 0; i-- {
		flags := p.scopeStack[i].flags
		if flags&(scopeClassStaticBlock|scopeClassFieldInit) != 0 || (flags&scopeFunction != 0 && flags&scopeArrow == 0) {
			return true
		}
	}
	return false
}

func (p *parser) allowUsing() bool {
	flags := p.currentScope().flags
	if flags&scopeSwitch != 0 {
		return false
	}
	if !p.inModule && flags&scopeTop != 0 {
		return false
	}
	return true
}

func (p *parser) inClassStaticBlock() bool {
	return p.currentVarScope().flags&scopeClassStaticBlock > 0
}

// ## Scope

func (p *parser) enterScope(flags int) {
	p.scopeStack = append(p.scopeStack, &scope{flags: flags})
}

func (p *parser) exitScope() {
	p.scopeStack = p.scopeStack[:len(p.scopeStack)-1]
}

func (p *parser) treatFunctionsAsVarInScope(s *scope) bool {
	return s.flags&scopeFunction != 0 || !p.inModule && s.flags&scopeTop != 0
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

func (p *parser) declareName(name string, bindingType int, pos int) {
	redeclared := false
	switch bindingType {
	case bindLexical:
		s := p.currentScope()
		redeclared = indexOf(s.lexical, name) > -1 || indexOf(s.functions, name) > -1 || indexOf(s.vars, name) > -1
		s.lexical = append(s.lexical, name)
		if p.inModule && s.flags&scopeTop != 0 {
			p.undefinedExports.del(name)
		}
	case bindSimpleCatch:
		s := p.currentScope()
		s.lexical = append(s.lexical, name)
	case bindFunction:
		s := p.currentScope()
		if p.treatFunctionsAsVar() {
			redeclared = indexOf(s.lexical, name) > -1
		} else {
			redeclared = indexOf(s.lexical, name) > -1 || indexOf(s.vars, name) > -1
		}
		s.functions = append(s.functions, name)
	default:
		for i := len(p.scopeStack) - 1; i >= 0; i-- {
			s := p.scopeStack[i]
			if indexOf(s.lexical, name) > -1 && !(s.flags&scopeSimpleCatch != 0 && s.lexical[0] == name) ||
				!p.treatFunctionsAsVarInScope(s) && indexOf(s.functions, name) > -1 {
				redeclared = true
				break
			}
			s.vars = append(s.vars, name)
			if p.inModule && s.flags&scopeTop != 0 {
				p.undefinedExports.del(name)
			}
			if s.flags&scopeVar != 0 {
				break
			}
		}
	}
	if redeclared {
		p.raiseRecoverable(pos, "Identifier '"+name+"' has already been declared")
	}
}

func (p *parser) checkLocalExport(id *ast.Node) {
	if indexOf(p.scopeStack[0].lexical, id.Name) == -1 && indexOf(p.scopeStack[0].vars, id.Name) == -1 {
		p.undefinedExports.set(id.Name, id)
	}
}

func (p *parser) currentScope() *scope { return p.scopeStack[len(p.scopeStack)-1] }

func (p *parser) currentVarScope() *scope {
	for i := len(p.scopeStack) - 1; ; i-- {
		s := p.scopeStack[i]
		if s.flags&(scopeVar|scopeClassFieldInit|scopeClassStaticBlock) != 0 {
			return s
		}
	}
}

func (p *parser) currentThisScope() *scope {
	for i := len(p.scopeStack) - 1; ; i-- {
		s := p.scopeStack[i]
		if s.flags&(scopeVar|scopeClassFieldInit|scopeClassStaticBlock) != 0 && s.flags&scopeArrow == 0 {
			return s
		}
	}
}

// ## Location

// getLineInfo is acorn's getLineInfo.
func getLineInfo(input []uint16, offset int) ast.Position {
	line, cur := 1, 0
	if offset > len(input) {
		offset = len(input)
	}
	for {
		nextBreak := nextLineBreak(input, cur, offset)
		if nextBreak < 0 {
			return ast.Position{Line: line, Column: offset - cur}
		}
		line++
		cur = nextBreak
	}
}

// raise is espree's raise: an Esprima-style error with index, lineNumber and column (1-based).
func (p *parser) raise(pos int, message string) {
	loc := getLineInfo(p.input, pos)
	panic(parseError{&ParseError{Index: pos, LineNumber: loc.Line, Column: loc.Column + 1, Message: message}})
}

func (p *parser) raiseRecoverable(pos int, message string) { p.raise(pos, message) }

func (p *parser) curPosition() ast.Position {
	return ast.Position{Line: p.curLine, Column: p.pos - p.lineStart}
}

// unexpected is espree's unexpected: it re-reads the token at pos and names it.
func (p *parser) unexpected() { p.unexpectedAt(-1) }

func (p *parser) unexpectedAt(pos int) {
	message := "Unexpected token"
	if pos >= 0 {
		p.pos = pos
		for p.pos < p.lineStart {
			p.lineStart = lastIndexOfNewline(p.input, p.lineStart-2) + 1
			p.curLine--
		}
		p.nextToken()
	}
	if p.end > p.start {
		message += " " + p.slice(p.start, p.end)
	}
	p.raise(p.start, message)
}

// lastIndexOfNewline is input.lastIndexOf("\n", from).
func lastIndexOfNewline(in []uint16, from int) int {
	if from >= len(in) {
		from = len(in) - 1
	}
	if from < 0 {
		// lastIndexOf with a negative fromIndex searches from 0.
		if len(in) > 0 && in[0] == '\n' {
			return 0
		}
		return -1
	}
	for i := from; i >= 0; i-- {
		if in[i] == '\n' {
			return i
		}
	}
	return -1
}

// ## Nodes

func (p *parser) startNode() *ast.Node {
	return p.startNodeAt(p.start, p.startLoc)
}

// newNode takes a zeroed node from a slab: nodes are large, and one allocation per node is
// most of the parse time.
func (p *parser) newNode() *ast.Node {
	if len(p.nodeSlab) == 0 {
		p.nodeSlab = make([]ast.Node, 128)
	}
	n := &p.nodeSlab[0]
	p.nodeSlab = p.nodeSlab[1:]
	return n
}

func (p *parser) startNodeAt(pos int, loc ast.Position) *ast.Node {
	n := p.newNode()
	n.Range[0] = pos
	n.Loc.Start = loc
	return n
}

func (p *parser) finishNodeAt(node *ast.Node, typ string, pos int, loc ast.Position) *ast.Node {
	node.Type = typ
	node.Range[1] = pos
	node.Loc.End = loc
	if typ == "TemplateElement" {
		p.state.templateElements = append(p.state.templateElements, node)
	}
	return node
}

func (p *parser) finishNode(node *ast.Node, typ string) *ast.Node {
	return p.finishNodeAt(node, typ, p.lastTokEnd, p.lastTokEndLoc)
}

func (p *parser) copyNode(node *ast.Node) *ast.Node {
	c := p.newNode()
	*c = *node
	return c
}

// ## Parse utilities

// stringLiteralAt matches acorn's `literal` regexp at start: a single- or double-quoted string
// whose body has no unescaped quote of its kind. It returns the body and the match length.
func (p *parser) stringLiteralAt(start int) (body []uint16, length int, ok bool) {
	in := p.input
	if start >= len(in) {
		return nil, 0, false
	}
	q := in[start]
	if q != '\'' && q != '"' {
		return nil, 0, false
	}
	for i := start + 1; i < len(in); i++ {
		c := in[i]
		if c == '\\' {
			i++
			if i >= len(in) {
				return nil, 0, false
			}
			continue
		}
		if c == q {
			return in[start+1 : i], i + 1 - start, true
		}
	}
	return nil, 0, false
}

func unitsEqual(u []uint16, s string) bool {
	if len(u) != len(s) {
		return false
	}
	for i := range u {
		if u[i] != uint16(s[i]) {
			return false
		}
	}
	return true
}

func (p *parser) strictDirective(start int) bool {
	if p.options.ecmaVersion < 5 {
		return false
	}
	for {
		start = skipWhiteSpace(p.input, start)
		body, length, ok := p.stringLiteralAt(start)
		if !ok {
			return false
		}
		if unitsEqual(body, "use strict") {
			spaceStart := start + length
			end := skipWhiteSpace(p.input, spaceStart)
			next := p.charCodeAt(end)
			if next == ';' || next == '}' {
				return true
			}
			if !hasLineBreak(p.input, spaceStart, end) {
				return false
			}
			switch next {
			case '(', '`', '.', '[', '+', '-', '/', '*', '%', '<', '>', '=', ',', '?', '^', '&':
				return false
			case '!':
				return p.charCodeAt(end+1) != '='
			case 'i':
				return !keywordOpAt(p, end)
			}
			return true
		}
		start += length
		start = skipWhiteSpace(p.input, start)
		if p.charCodeAt(start) == ';' {
			start++
		}
	}
}

// keywordOpAt scans for `in` or `instanceof` at pos, knowing there is an `i` there.
func keywordOpAt(p *parser, pos int) bool {
	end, stop := pos+1, len(p.input)
	if pos+11 < stop {
		stop = pos + 11
	}
	for end < stop {
		ch := p.fullCharCodeAt(end)
		if !isIdentifierChar(ch, true) {
			break
		}
		if ch <= 0xffff {
			end++
		} else {
			end += 2
		}
	}
	return end == pos+2 && p.matchAt(pos, "in") || end == pos+10 && p.matchAt(pos, "instanceof")
}

func (p *parser) eat(t *tokenType) bool {
	if p.typ == t {
		p.next(false)
		return true
	}
	return false
}

func (p *parser) isContextual(name string) bool {
	return p.typ == ttName && p.value == name && !p.containsEsc
}

func (p *parser) eatContextual(name string) bool {
	if !p.isContextual(name) {
		return false
	}
	p.next(false)
	return true
}

func (p *parser) expectContextual(name string) {
	if !p.eatContextual(name) {
		p.unexpected()
	}
}

func (p *parser) canInsertSemicolon() bool {
	return p.typ == ttEOF || p.typ == ttBraceR || hasLineBreak(p.input, p.lastTokEnd, p.start)
}

func (p *parser) insertSemicolon() bool {
	return p.canInsertSemicolon()
}

func (p *parser) semicolon() {
	if !p.eat(ttSemi) && !p.insertSemicolon() {
		p.unexpected()
	}
}

func (p *parser) afterTrailingComma(tokType *tokenType, notNext bool) bool {
	if p.typ == tokType {
		if !notNext {
			p.next(false)
		}
		return true
	}
	return false
}

func (p *parser) expect(t *tokenType) {
	if !p.eat(t) {
		p.unexpected()
	}
}

type destructuringErrors struct {
	shorthandAssign     int
	trailingComma       int
	parenthesizedAssign int
	parenthesizedBind   int
	doubleProto         int
}

func newDestructuringErrors() *destructuringErrors {
	return &destructuringErrors{-1, -1, -1, -1, -1}
}

func (p *parser) checkPatternErrors(r *destructuringErrors, isAssign bool) {
	if r == nil {
		return
	}
	if r.trailingComma > -1 {
		p.raiseRecoverable(r.trailingComma, "Comma is not permitted after the rest element")
	}
	parens := r.parenthesizedBind
	if isAssign {
		parens = r.parenthesizedAssign
	}
	if parens > -1 {
		if isAssign {
			p.raiseRecoverable(parens, "Assigning to rvalue")
		} else {
			p.raiseRecoverable(parens, "Parenthesized pattern")
		}
	}
}

func (p *parser) checkExpressionErrors(r *destructuringErrors, andThrow bool) bool {
	if r == nil {
		return false
	}
	if !andThrow {
		return r.shorthandAssign >= 0 || r.doubleProto >= 0
	}
	if r.shorthandAssign >= 0 {
		p.raise(r.shorthandAssign, "Shorthand property assignments are valid only in destructuring patterns")
	}
	if r.doubleProto >= 0 {
		p.raiseRecoverable(r.doubleProto, "Redefinition of __proto__ property")
	}
	return false
}

func (p *parser) checkYieldAwaitInDefaultParams() {
	if p.yieldPos != 0 && (p.awaitPos == 0 || p.yieldPos < p.awaitPos) {
		p.raise(p.yieldPos, "Yield expression cannot be a default value")
	}
	if p.awaitPos != 0 {
		p.raise(p.awaitPos, "Await expression cannot be a default value")
	}
}

func (p *parser) isSimpleAssignTarget(expr *ast.Node) bool {
	return expr.Type == "Identifier" || expr.Type == "MemberExpression"
}
