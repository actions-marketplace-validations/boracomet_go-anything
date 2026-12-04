// Ports the TypeScript 6.0.3 parser (src/compiler/parser.ts, as bundled in lib/typescript.js)
// fused with typescript-estree 8.72.2's converter (dist/convert.js, dist/node-utils.js): it
// parses with TypeScript's grammar decisions and builds the ESTree nodes typescript-estree
// would convert them to, then applies Prettier 3.10.1's
// src/language-js/parse/postprocess (see post.go).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// TypeScript is Apache-2.0 licensed, Copyright (c) Microsoft Corporation (LICENSE-typescript).
// typescript-estree is MIT licensed, Copyright (c) 2019 typescript-eslint and other
// contributors (LICENSE-typescript-estree).

// Package parse parses JavaScript and TypeScript into the ESTree that Prettier 3.10.1's
// `typescript` parser produces.
package parse

import (
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"format_go/port/js/ast"
	"format_go/port/options"
)

type ctx struct {
	yield, await, disallowIn, decorator, disallowCond bool
}

type parser struct {
	s       scanner
	src     string
	lastEnd int
	jsFile  bool
	ctx     ctx
	paren   map[*ast.Node]bool
	// checkedFns are class methods whose parameters were checked with their class context.
	checkedFns  map[*ast.Node]bool
	inClassDecl bool
	inOutOK     bool // type parameters may have in/out (class, interface, type alias)
	notArrow    map[int]bool
	// babel is the mode BabelErrors parses in: a missing semicolon where Babel's semicolon()
	// would report one is recorded in semis (Babel's MissingSemicolon, recoverable) and the
	// parse goes on; a character Babel's tokenizer refuses panics with babelInvalid.
	babel bool
	semis []int
}

type pstate struct {
	sc      scanState
	lastEnd int
	ctx     ctx
	nsemis  int
}

// Parse parses text as Prettier's typescript parser does for filepath (the extension decides
// TypeScript vs JavaScript-with-types, and JSX, as src/language-js/parse/typescript.js does).
// Any syntax error, or anything not implemented, returns an error wrapping
// options.ErrUnsupported.
func Parse(text, filepath string) (prog *ast.Program, err error) {
	return ParseJS(text, filepath, false)
}

// ParseJS is Parse; with babel (Prettier's babel parser on a .js, .mjs, .cjs or .jsx file) a
// character Babel's tokenizer refuses where TypeScript's skips it as whitespace (U+0085,
// U+200B) is an error too.
func ParseJS(text, filepath string, babel bool) (prog *ast.Program, err error) {
	ext := strings.ToLower(path.Ext(filepath))
	p := &parser{src: text, paren: map[*ast.Node]bool{}, notArrow: map[int]bool{}, checkedFns: map[*ast.Node]bool{}}
	var jsxGuess []bool
	switch ext {
	case ".js", ".mjs", ".cjs", ".jsx":
		p.jsFile = true
		p.s.jsx = true
		p.s.babel = babel
	case ".ts", ".mts", ".cts":
	case ".tsx":
		p.s.jsx = true
	default:
		return nil, options.Unsupported("typescript parser: unknown extension %q", ext)
	}
	_ = jsxGuess
	src := text
	if strings.HasPrefix(src, "#!") {
		src = "//" + src[2:]
	}
	p.src = src
	p.s.src = src
	defer func() {
		if r := recover(); r != nil {
			if pe, ok := r.(parseError); ok {
				prog, err = nil, options.Unsupported("typescript parser: %s", pe.msg)
				return
			}
			if bi, ok := r.(babelInvalid); ok {
				prog, err = nil, options.Unsupported("babel: unexpected character %q at %d", bi.c, bi.pos)
				return
			}
			panic(r)
		}
	}()
	root := p.parseSourceFile(ext)
	p.validate(root, nil)
	comments := make([]*ast.Node, 0, len(p.s.comments))
	for _, c := range p.s.comments {
		t := "Line"
		if c.block {
			t = "Block"
		}
		n := ast.New(t, c.start, c.end)
		n.Value = c.value
		n.IsBlock = c.block
		comments = append(comments, n)
	}
	prog = &ast.Program{Root: root, Comments: comments, Text: text}
	if err := postprocess(prog); err != nil {
		return nil, err
	}
	return prog, nil
}

// ---- token helpers ----

func (p *parser) tok() tok    { return p.s.tok }
func (p *parser) val() string { return p.s.val }
func (p *parser) start() int  { return p.s.start }
func (p *parser) nl() bool    { return p.s.nl }

func (p *parser) next() tok {
	p.lastEnd = p.s.pos
	return p.s.scan()
}

func (p *parser) save() pstate { return pstate{p.s.save(), p.lastEnd, p.ctx, len(p.semis)} }
func (p *parser) restore(st pstate) {
	p.s.restore(st.sc)
	p.lastEnd = st.lastEnd
	p.ctx = st.ctx
	p.semis = p.semis[:st.nsemis]
}

// lookAhead runs fn and rewinds; an error inside counts as false.
func (p *parser) lookAhead(fn func() bool) (r bool) {
	st := p.save()
	defer func() {
		if e := recover(); e != nil {
			if _, ok := e.(parseError); !ok {
				panic(e)
			}
			r = false
		}
		p.restore(st)
	}()
	return fn()
}

// tryParse runs fn; when it returns nil or fails, the state is rewound and nil returned.
func (p *parser) tryParse(fn func() *ast.Node) (n *ast.Node) {
	st := p.save()
	defer func() {
		if e := recover(); e != nil {
			if _, ok := e.(parseError); !ok {
				panic(e)
			}
			n = nil
		}
		if n == nil {
			p.restore(st)
		}
	}()
	return fn()
}

// tryBool is tryParse for a boolean callback.
func (p *parser) tryBool(fn func() bool) bool {
	return p.tryParse(func() *ast.Node {
		if fn() {
			return &ast.Node{}
		}
		return nil
	}) != nil
}

func (p *parser) expect(t tok) {
	if p.tok() != t {
		p.unexpected(tokText[t])
	}
	p.next()
}

func (p *parser) unexpected(what string) {
	fail(fmt.Sprintf("'%s' expected at %d.", what, p.start()))
}

func (p *parser) optional(t tok) bool {
	if p.tok() == t {
		p.next()
		return true
	}
	return false
}

func (p *parser) is(w string) bool { return p.s.tok == tIdent && p.s.val == w }

func (p *parser) expectWord(w string) {
	if !p.is(w) {
		p.unexpected(w)
	}
	p.next()
}

func (p *parser) optWord(w string) bool {
	if p.is(w) {
		p.next()
		return true
	}
	return false
}

func (p *parser) identOrKeyword() bool { return p.s.tok == tIdent || p.s.tok == tPrivate }

func (p *parser) isIdentifier() bool {
	if p.s.tok != tIdent {
		return false
	}
	v := p.s.val
	if reservedWords[v] {
		return false
	}
	if v == "yield" && p.ctx.yield || v == "await" && p.ctx.await {
		return false
	}
	return true
}

func (p *parser) isBindingIdentifier() bool { return p.s.tok == tIdent && !reservedWords[p.s.val] }

func (p *parser) isLiteralPropertyName() bool {
	switch p.s.tok {
	case tIdent, tPrivate, tStr, tNum, tBigInt:
		return true
	}
	return false
}

func (p *parser) canParseSemicolon() bool {
	return p.tok() == tSemi || p.tok() == tRBrace || p.tok() == tEOF || p.nl()
}

func (p *parser) parseSemicolon() {
	if p.tok() == tSemi {
		p.next()
		return
	}
	if !p.canParseSemicolon() {
		p.unexpected(";")
	}
}

// asiSemicolon is parseSemicolon where Babel calls semicolon() (statements, declarations,
// class properties): in babel mode a missing one is Babel's recoverable MissingSemicolon at
// the end of the previous token.
func (p *parser) asiSemicolon() {
	if p.babel && p.tok() != tSemi && !p.canParseSemicolon() {
		if babelContextual[p.wordBefore(p.lastEnd)] || p.tok() == tIdent && babelContinues[p.val()] {
			// A word Babel or one of the plugins Prettier enables may read with what follows
			// (`async x`, `module {`, `struct S`): not sure it is a missing semicolon there.
			fail("missing semicolon after a contextual word")
		}
		p.semis = append(p.semis, p.lastEnd)
		return
	}
	p.parseSemicolon()
}

// babelContextual are words that start or continue a construct in @babel/parser 8.1.0 with
// the plugins Prettier's babel parser enables (or in TypeScript and Flow syntax).
var babelContextual = map[string]bool{
	"async": true, "await": true, "yield": true, "let": true, "using": true, "of": true,
	"get": true, "set": true, "static": true, "accessor": true, "as": true, "from": true,
	"module": true, "struct": true, "source": true, "defer": true, "import": true, "export": true,
	"type": true, "interface": true, "declare": true, "abstract": true, "enum": true,
	"namespace": true, "global": true, "opaque": true, "readonly": true, "private": true,
	"public": true, "protected": true, "override": true, "satisfies": true,
	"asserts": true, "is": true, "infer": true, "keyof": true, "unique": true, "out": true,
	"in": true, "sync": true, "do": true, "function": true, "class": true,
}

// babelContinues are words that may continue the statement before them in Babel's grammar
// (`export { a } as …`, `x as T`, `of`, `from`). Not `assert`: Babel 8 has no import
// assertions, so `import x from "y" assert {…}` is a missing semicolon there.
var babelContinues = map[string]bool{
	"as": true, "from": true, "with": true, "of": true, "satisfies": true, "is": true,
	"implements": true, "extends": true, "accessor": true, "in": true, "instanceof": true,
}

// wordBefore is the identifier or keyword that ends at end, or "".
func (p *parser) wordBefore(end int) string {
	i := end
	for i > 0 {
		r, n := utf8.DecodeLastRuneInString(p.src[:i])
		if !isIDPart(r) {
			break
		}
		i -= n
	}
	return p.src[i:end]
}

func (p *parser) fin(n *ast.Node) *ast.Node {
	n.End = p.lastEnd
	return n
}

func node(t string, start, end int) *ast.Node { return ast.New(t, start, end) }

func emptyList() []*ast.Node { return []*ast.Node{} }

func (p *parser) newIdent(name string, start, end int) *ast.Node {
	return node("Identifier", start, end).Set("decorators", emptyList()).Set("name", name).Set("optional", false)
}

// parseIdentifierWith is createIdentifier(isIdentifier): the current word as an Identifier.
func (p *parser) parseIdentifierWith(ok bool) *ast.Node {
	if !ok {
		p.unexpected("Identifier")
	}
	st := p.start()
	name := p.val()
	if p.tok() == tPrivate {
		fail("Identifier expected.")
	}
	p.next()
	return p.newIdent(name, st, p.lastEnd)
}

func (p *parser) parseIdentifier() *ast.Node { return p.parseIdentifierWith(p.isIdentifier()) }
func (p *parser) parseBindingIdentifier() *ast.Node {
	return p.parseIdentifierWith(p.isBindingIdentifier())
}
func (p *parser) parseIdentifierName() *ast.Node { return p.parseIdentifierWith(p.identOrKeyword()) }

func (p *parser) parsePrivateIdentifier() *ast.Node {
	st := p.start()
	name := p.val()[1:]
	p.next()
	return node("PrivateIdentifier", st, p.lastEnd).Set("name", name)
}

// ---- context helpers ----

func (p *parser) with(c ctx, fn func() *ast.Node) *ast.Node {
	saved := p.ctx
	p.ctx = c
	n := fn()
	p.ctx = saved
	return n
}

func (p *parser) allowIn(fn func() *ast.Node) *ast.Node {
	c := p.ctx
	c.disallowIn = false
	return p.with(c, fn)
}

func (p *parser) disallowInAnd(fn func() *ast.Node) *ast.Node {
	c := p.ctx
	c.disallowIn = true
	return p.with(c, fn)
}

// ---- source file and statements ----

func (p *parser) parseSourceFile(ext string) *ast.Node {
	script := ext == ".cjs" || ext == ".cts"
	if script {
		// A script that turns out to be a module is reparsed with top-level await (TypeScript's
		// reparseTopLevelAwait).
		st := p.save()
		root := p.parseSourceFileWorker(ext)
		if root.S("sourceType") == "script" {
			return root
		}
		p.restore(st)
		p.s.comments = p.s.comments[:0]
	}
	// typescript-estree marks the file as a module (setExternalModuleIndicator), so TypeScript
	// reparses statements with top-level await in an await context.
	p.ctx.await = true
	return p.parseSourceFileWorker(ext)
}

func (p *parser) parseSourceFileWorker(ext string) *ast.Node {
	p.s.scan()
	var body []*ast.Node
	for p.tok() != tEOF {
		body = append(body, p.parseStatement())
	}
	p.markDirectives(body)
	sourceType := "module"
	if ext == ".cjs" || ext == ".cts" {
		sourceType = "script"
		if isExternalModule(body) {
			sourceType = "module"
		}
	}
	if body == nil {
		body = emptyList()
	}
	return node("Program", 0, len(p.src)).Set("body", body).Set("sourceType", sourceType)
}

// isExternalModule is TypeScript's isFileProbablyExternalModule.
func isExternalModule(body []*ast.Node) bool {
	for _, s := range body {
		switch s.Type {
		case "ImportDeclaration", "ExportNamedDeclaration", "ExportDefaultDeclaration", "ExportAllDeclaration", "TSExportAssignment":
			return true
		case "TSImportEqualsDeclaration":
			if s.N("moduleReference").Is("TSExternalModuleReference") {
				return true
			}
		}
	}
	found := false
	var walk func(n *ast.Node)
	walk = func(n *ast.Node) {
		if found || n == nil {
			return
		}
		if n.Type == "MetaProperty" && n.N("meta").S("name") == "import" {
			found = true
			return
		}
		n.Children(func(_ string, _ int, c *ast.Node) { walk(c) })
	}
	for _, s := range body {
		walk(s)
	}
	return found
}

// markDirectives is convertBodyExpressions' directive prologue handling.
func (p *parser) markDirectives(body []*ast.Node) {
	for _, s := range body {
		if s.Type != "ExpressionStatement" {
			return
		}
		e := s.N("expression")
		if !e.Is("Literal") || p.paren[e] {
			return
		}
		raw := e.S("raw")
		if raw == "" || (raw[0] != '"' && raw[0] != '\'') {
			return
		}
		s.Set("directive", raw[1:len(raw)-1])
	}
}

func (p *parser) parseStatementList(end tok) []*ast.Node {
	list := emptyList()
	for p.tok() != end {
		if p.tok() == tEOF {
			p.unexpected(tokText[end])
		}
		list = append(list, p.parseStatement())
	}
	return list
}

func (p *parser) parseBlock() *ast.Node {
	st := p.start()
	p.expect(tLBrace)
	body := p.parseStatementList(tRBrace)
	p.expect(tRBrace)
	n := p.fin(node("BlockStatement", st, 0)).Set("body", body)
	if p.tok() == tEq {
		fail("Declaration or statement expected.")
	}
	return n
}

func (p *parser) parseFunctionBlock(yield, await bool) *ast.Node {
	saved := p.ctx
	p.ctx.yield, p.ctx.await = yield, await
	p.ctx.decorator = false
	b := p.parseBlock()
	p.ctx = saved
	p.markDirectives(b.L("body"))
	return b
}

func (p *parser) nextIsIdentOnSameLine() bool {
	p.next()
	return !p.nl() && p.isIdentifier()
}

func (p *parser) nextIsIdentOrKeywordOnSameLine() bool {
	p.next()
	return p.identOrKeyword() && !p.nl()
}

func (p *parser) nextIsIdentOrStringOnSameLine() bool {
	p.next()
	return !p.nl() && (p.isIdentifier() || p.tok() == tStr)
}

func (p *parser) nextIsBindingOrDestructuringOnSameLine(disallowOf bool) bool {
	p.next()
	if disallowOf && p.is("of") {
		return p.lookAhead(func() bool { p.next(); return p.tok() == tEq || p.tok() == tSemi || p.tok() == tColon })
	}
	return (p.isBindingIdentifier() || p.tok() == tLBrace) && !p.nl()
}

func (p *parser) isUsingDeclaration() bool {
	return p.lookAhead(func() bool { return p.nextIsBindingOrDestructuringOnSameLine(false) })
}

func (p *parser) isAwaitUsingDeclaration() bool {
	return p.lookAhead(func() bool {
		p.next()
		if !p.is("using") {
			return false
		}
		return p.nextIsBindingOrDestructuringOnSameLine(false)
	})
}

// isDeclaration is isDeclaration2 (called inside lookAhead).
func (p *parser) isDeclaration() bool {
	for {
		if p.tok() != tIdent {
			return false
		}
		switch p.val() {
		case "var", "let", "const", "function", "class", "enum":
			return true
		case "using":
			return p.isUsingDeclaration()
		case "await":
			return p.isAwaitUsingDeclaration()
		case "interface", "type", "defer":
			return p.nextIsIdentOnSameLine()
		case "module", "namespace":
			return p.nextIsIdentOrStringOnSameLine()
		case "abstract", "accessor", "async", "declare", "private", "protected", "public", "readonly":
			prev := p.val()
			p.next()
			if p.nl() {
				return false
			}
			if prev == "declare" && p.is("type") {
				return true
			}
			continue
		case "global":
			p.next()
			return p.tok() == tLBrace || p.tok() == tIdent && !keywords[p.val()] || p.is("export")
		case "import":
			p.next()
			return p.tok() == tStr || p.tok() == tStar || p.tok() == tLBrace || p.identOrKeyword()
		case "export":
			p.next()
			cur, isDefault, isAs := p.tok(), p.is("default"), p.is("as")
			if p.is("type") {
				st := p.save()
				p.next()
				cur, isDefault, isAs = p.tok(), p.is("default"), p.is("as")
				p.restore(st)
			}
			if cur == tEq || cur == tStar || cur == tLBrace || isDefault || isAs || cur == tAt {
				return true
			}
			continue
		case "static":
			p.next()
			continue
		default:
			return false
		}
	}
}

func (p *parser) isStartOfDeclaration() bool { return p.lookAhead(p.isDeclaration) }

func (p *parser) parseStatement() *ast.Node {
	switch p.tok() {
	case tSemi:
		st := p.start()
		p.next()
		return p.fin(node("EmptyStatement", st, 0))
	case tLBrace:
		return p.parseBlock()
	case tAt:
		return p.parseDeclaration()
	case tIdent:
		switch p.val() {
		case "var":
			return p.parseVariableStatement(p.start(), nil)
		case "let":
			if p.lookAhead(func() bool {
				p.next()
				return p.isBindingIdentifier() || p.tok() == tLBrace || p.tok() == tLBracket
			}) {
				return p.parseVariableStatement(p.start(), nil)
			}
		case "await":
			if p.isAwaitUsingDeclaration() {
				return p.parseVariableStatement(p.start(), nil)
			}
		case "using":
			if p.isUsingDeclaration() {
				return p.parseVariableStatement(p.start(), nil)
			}
		case "function":
			return p.parseFunctionDeclaration(p.start(), nil)
		case "class":
			return p.parseClass(p.start(), nil, false)
		case "if":
			return p.parseIf()
		case "do":
			return p.parseDo()
		case "while":
			st := p.start()
			p.next()
			p.expect(tLParen)
			test := p.allowIn(p.parseExpression)
			p.expect(tRParen)
			body := p.parseStatement()
			return p.fin(node("WhileStatement", st, 0)).Set("body", body).Set("test", test)
		case "for":
			return p.parseFor()
		case "continue", "break":
			st := p.start()
			t := "BreakStatement"
			if p.val() == "continue" {
				t = "ContinueStatement"
			}
			p.next()
			var label *ast.Node
			if !p.canParseSemicolon() {
				label = p.parseIdentifier()
			}
			p.asiSemicolon()
			return p.fin(node(t, st, 0)).Set("label", label)
		case "return":
			st := p.start()
			p.next()
			var arg *ast.Node
			if !p.canParseSemicolon() {
				arg = p.allowIn(p.parseExpression)
			}
			p.asiSemicolon()
			return p.fin(node("ReturnStatement", st, 0)).Set("argument", arg)
		case "with":
			st := p.start()
			p.next()
			p.expect(tLParen)
			obj := p.allowIn(p.parseExpression)
			p.expect(tRParen)
			body := p.parseStatement()
			return p.fin(node("WithStatement", st, 0)).Set("body", body).Set("object", obj)
		case "switch":
			return p.parseSwitch()
		case "throw":
			st := p.start()
			p.next()
			if p.nl() {
				fail("Line break not permitted here.")
			}
			arg := p.allowIn(p.parseExpression)
			p.asiSemicolon()
			return p.fin(node("ThrowStatement", st, 0)).Set("argument", arg)
		case "try", "catch", "finally":
			return p.parseTry()
		case "debugger":
			st := p.start()
			p.next()
			p.asiSemicolon()
			return p.fin(node("DebuggerStatement", st, 0))
		case "async", "interface", "type", "module", "namespace", "declare", "const", "enum", "export", "import",
			"private", "protected", "public", "abstract", "accessor", "static", "readonly", "global":
			if p.isStartOfDeclaration() {
				return p.parseDeclaration()
			}
		}
	}
	return p.parseExpressionOrLabeledStatement()
}

func (p *parser) parseExpressionOrLabeledStatement() *ast.Node {
	st := p.start()
	expr := p.allowIn(p.parseExpression)
	if expr.Type == "Identifier" && !p.paren[expr] && p.tok() == tColon {
		p.next()
		body := p.parseStatement()
		return p.fin(node("LabeledStatement", st, 0)).Set("body", body).Set("label", expr)
	}
	// parseErrorForMissingSemicolonAfter reports nothing after a bare `declare`.
	if p.babel || !(expr.Type == "Identifier" && !p.paren[expr] && expr.S("name") == "declare" && expr.End-expr.Start == 7) {
		p.asiSemicolon()
	} else if p.tok() == tSemi {
		p.next()
	}
	return p.fin(node("ExpressionStatement", st, 0)).Set("expression", expr)
}

func (p *parser) parseIf() *ast.Node {
	st := p.start()
	p.next()
	p.expect(tLParen)
	test := p.allowIn(p.parseExpression)
	p.expect(tRParen)
	cons := p.parseStatement()
	var alt *ast.Node
	if p.optWord("else") {
		alt = p.parseStatement()
	}
	return p.fin(node("IfStatement", st, 0)).Set("alternate", alt).Set("consequent", cons).Set("test", test)
}

func (p *parser) parseDo() *ast.Node {
	st := p.start()
	p.next()
	body := p.parseStatement()
	p.expectWord("while")
	p.expect(tLParen)
	test := p.allowIn(p.parseExpression)
	p.expect(tRParen)
	p.optional(tSemi)
	return p.fin(node("DoWhileStatement", st, 0)).Set("body", body).Set("test", test)
}

func (p *parser) parseFor() *ast.Node {
	st := p.start()
	p.next()
	await := false
	if p.is("await") {
		await = true
		p.next()
	}
	p.expect(tLParen)
	var init *ast.Node
	isDecl := false
	if p.tok() != tSemi {
		if p.is("var") || p.is("let") || p.is("const") ||
			p.is("using") && p.lookAhead(func() bool { return p.nextIsBindingOrDestructuringOnSameLine(true) }) ||
			p.is("await") && p.lookAhead(func() bool {
				p.next()
				return p.is("using") && p.nextIsBindingOrDestructuringOnSameLine(false)
			}) {
			init = p.parseVariableDeclarationList(true)
			isDecl = true
		} else {
			init = p.disallowInAnd(p.parseExpression)
		}
	}
	if (await && func() bool { p.expectWord("of"); return true }()) || (!await && p.optWord("of")) {
		right := p.allowIn(func() *ast.Node { return p.parseAssignmentExpression(true) })
		p.expect(tRParen)
		body := p.parseStatement()
		return p.fin(node("ForOfStatement", st, 0)).Set("await", await).Set("body", body).Set("left", p.forLeft(init, isDecl)).Set("right", right)
	}
	if p.optWord("in") {
		right := p.allowIn(p.parseExpression)
		p.expect(tRParen)
		body := p.parseStatement()
		if isDecl && strings.HasSuffix(init.S("kind"), "using") {
			fail("The left-hand side of a 'for...in' statement cannot be a 'using' declaration.")
		}
		return p.fin(node("ForInStatement", st, 0)).Set("body", body).Set("left", p.forLeft(init, isDecl)).Set("right", right)
	}
	p.expect(tSemi)
	var test, update *ast.Node
	if p.tok() != tSemi && p.tok() != tRParen {
		test = p.allowIn(p.parseExpression)
	}
	p.expect(tSemi)
	if p.tok() != tRParen {
		update = p.allowIn(p.parseExpression)
	}
	p.expect(tRParen)
	body := p.parseStatement()
	return p.fin(node("ForStatement", st, 0)).Set("body", body).Set("init", init).Set("test", test).Set("update", update)
}

func (p *parser) forLeft(init *ast.Node, isDecl bool) *ast.Node {
	if init == nil {
		fail("Variable declaration expected.")
	}
	if isDecl {
		ds := init.L("declarations")
		if len(ds) != 1 || ds[0].N("init") != nil || ds[0].N("id").Has("typeAnnotation") ||
			strings.HasSuffix(init.S("kind"), "using") && ds[0].N("id").Type != "Identifier" {
			fail("Invalid for...in/for...of declaration.")
		}
		return init
	}
	if !p.isValidAssignmentTarget(init) && !(!p.paren[init] && (init.Type == "ObjectExpression" || init.Type == "ArrayExpression")) {
		fail("The left-hand side of a for...in/for...of statement must be a variable or a property access.")
	}
	return p.toPattern(init)
}

// isValidAssignmentTarget is node-utils' isValidAssignmentTarget.
func (p *parser) isValidAssignmentTarget(n *ast.Node) bool {
	switch n.Type {
	case "Identifier":
		return true
	case "MemberExpression":
		return true
	case "TSAsExpression", "TSSatisfiesExpression", "TSNonNullExpression", "TSTypeAssertion":
		return p.isValidAssignmentTarget(n.N("expression"))
	}
	return false
}

func (p *parser) parseSwitch() *ast.Node {
	st := p.start()
	p.next()
	p.expect(tLParen)
	disc := p.allowIn(p.parseExpression)
	p.expect(tRParen)
	p.expect(tLBrace)
	cases := emptyList()
	ndefault := 0
	for p.tok() != tRBrace {
		cst := p.start()
		var test *ast.Node
		if p.optWord("case") {
			test = p.allowIn(p.parseExpression)
		} else {
			p.expectWord("default")
			ndefault++
		}
		p.expect(tColon)
		cons := emptyList()
		for p.tok() != tRBrace && !p.is("case") && !p.is("default") {
			if p.tok() == tEOF {
				p.unexpected("}")
			}
			cons = append(cons, p.parseStatement())
		}
		cases = append(cases, p.fin(node("SwitchCase", cst, 0)).Set("consequent", cons).Set("test", test))
	}
	p.expect(tRBrace)
	if ndefault > 1 {
		fail("A 'default' clause cannot appear more than once in a 'switch' statement.")
	}
	return p.fin(node("SwitchStatement", st, 0)).Set("cases", cases).Set("discriminant", disc)
}

func (p *parser) parseTry() *ast.Node {
	st := p.start()
	p.expectWord("try")
	block := p.parseBlock()
	var handler, finalizer *ast.Node
	if p.is("catch") {
		cst := p.start()
		p.next()
		var param *ast.Node
		if p.optional(tLParen) {
			param = p.parseIdentifierOrPattern()
			if p.optional(tColon) {
				p.addTypeAnnotation(param, p.colonTypeAnnotation())
			}
			if p.tok() == tEq {
				fail("Catch clause variable cannot have an initializer.")
			}
			p.expect(tRParen)
		}
		body := p.parseBlock()
		handler = p.fin(node("CatchClause", cst, 0)).Set("body", body).Set("param", param)
	}
	if handler == nil || p.is("finally") {
		p.expectWord("finally")
		finalizer = p.parseBlock()
	}
	return p.fin(node("TryStatement", st, 0)).Set("block", block).Set("finalizer", finalizer).Set("handler", handler)
}

// ---- variables and binding patterns ----

func (p *parser) parseVariableDeclarationList(inFor bool) *ast.Node {
	st := p.start()
	kind := p.val()
	if kind == "await" {
		p.next()
		kind = "await using"
	}
	p.next()
	decls := emptyList()
	if p.is("of") && p.lookAhead(func() bool {
		p.next()
		if !p.isIdentifier() {
			return false
		}
		return p.next() == tRParen
	}) {
		// for (let of x): missing declaration list
	} else {
		saved := p.ctx.disallowIn
		p.ctx.disallowIn = inFor
		for {
			decls = append(decls, p.parseVariableDeclaration(!inFor, kind))
			if !p.optional(tComma) {
				break
			}
			if !(p.isBindingIdentifier() || p.tok() == tLBrace || p.tok() == tLBracket || p.tok() == tPrivate) {
				if p.s.babel {
					// TypeScript's list takes a trailing comma; Babel's parseVar expects a
					// declaration after every comma.
					p.unexpected("declaration")
				}
				break
			}
		}
		p.ctx.disallowIn = saved
	}
	return p.fin(node("VariableDeclaration", st, 0)).Set("declarations", decls).Set("declare", false).Set("kind", kind)
}

func (p *parser) parseVariableDeclaration(allowExclamation bool, kind string) *ast.Node {
	st := p.start()
	id := p.parseIdentifierOrPattern()
	definite := false
	if allowExclamation && id.Type == "Identifier" && p.tok() == tBang && !p.nl() {
		p.next()
		definite = true
	}
	hasType := false
	if p.optional(tColon) {
		p.addTypeAnnotation(id, p.colonTypeAnnotation())
		hasType = true
	}
	var init *ast.Node
	if !(p.is("in") || p.is("of")) && p.optional(tEq) {
		init = p.parseAssignmentExpression(true)
	}
	if definite && (init != nil || !hasType) {
		fail("Definite assignment assertion error.")
	}
	return p.fin(node("VariableDeclarator", st, 0)).Set("definite", definite).Set("id", id).Set("init", init)
}

func (p *parser) parseVariableStatement(st int, m *mods) *ast.Node {
	decl := p.parseVariableDeclarationList(false)
	p.asiSemicolon()
	decl.Start = st
	p.fin(decl)
	decl.Set("declare", m.has("declare"))
	if (decl.S("kind") == "using" || decl.S("kind") == "await using") || m.has("declare") {
		for _, d := range decl.L("declarations") {
			if decl.S("kind") != "var" && decl.S("kind") != "let" && decl.S("kind") != "const" && (d.N("init") == nil || d.N("id").Type != "Identifier") {
				fail("Invalid 'using' declaration.")
			}
			if m.has("declare") && d.N("init") != nil && (decl.S("kind") != "const" || d.N("id").Has("typeAnnotation")) {
				fail("Initializers are not permitted in ambient contexts.")
			}
		}
	}
	return p.fixExports(decl, m)
}

func (p *parser) parseIdentifierOrPattern() *ast.Node {
	switch p.tok() {
	case tLBracket:
		return p.parseArrayBindingPattern()
	case tLBrace:
		return p.parseObjectBindingPattern()
	}
	return p.parseBindingIdentifier()
}

func (p *parser) parseInitializer() *ast.Node {
	if p.optional(tEq) {
		return p.parseAssignmentExpression(true)
	}
	return nil
}

func (p *parser) parseArrayBindingPattern() *ast.Node {
	st := p.start()
	p.expect(tLBracket)
	elems := emptyList()
	saved := p.ctx.disallowIn
	p.ctx.disallowIn = false
	for p.tok() != tRBracket {
		if p.tok() == tComma {
			p.next()
			elems = append(elems, nil)
			continue
		}
		est := p.start()
		rest := p.optional(tDotDotDot)
		name := p.parseIdentifierOrPattern()
		init := p.parseInitializer()
		var el *ast.Node
		switch {
		case init != nil:
			el = p.fin(node("AssignmentPattern", est, 0)).Set("decorators", emptyList()).Set("left", name).Set("optional", false).Set("right", init)
		case rest:
			el = p.fin(node("RestElement", est, 0)).Set("argument", name).Set("decorators", emptyList()).Set("optional", false)
		default:
			el = name
		}
		elems = append(elems, el)
		if !p.optional(tComma) {
			break
		}
	}
	p.ctx.disallowIn = saved
	p.expect(tRBracket)
	return p.fin(node("ArrayPattern", st, 0)).Set("decorators", emptyList()).Set("elements", elems).Set("optional", false)
}

func (p *parser) parseObjectBindingPattern() *ast.Node {
	st := p.start()
	p.expect(tLBrace)
	props := emptyList()
	saved := p.ctx.disallowIn
	p.ctx.disallowIn = false
	for p.tok() != tRBrace {
		est := p.start()
		rest := p.optional(tDotDotDot)
		isIdent := p.isBindingIdentifier()
		key, computed := p.parsePropertyName()
		var name *ast.Node
		shorthand := false
		if isIdent && p.tok() != tColon {
			name = cloneIdent(key)
			shorthand = true
		} else {
			p.expect(tColon)
			name = p.parseIdentifierOrPattern()
		}
		init := p.parseInitializer()
		var el *ast.Node
		if rest {
			arg := key
			if shorthand {
				arg = name
			}
			el = p.fin(node("RestElement", est, 0)).Set("argument", arg).Set("decorators", emptyList()).Set("optional", false)
		} else {
			el = p.fin(node("Property", est, 0)).Set("computed", computed).Set("key", key).Set("kind", "init").
				Set("method", false).Set("optional", false).Set("shorthand", shorthand).Set("value", name)
		}
		if init != nil {
			left := name
			if shorthand {
				left = cloneIdent(name)
			}
			el.Set("value", node("AssignmentPattern", name.Start, init.End).Set("decorators", emptyList()).Set("left", left).Set("optional", false).Set("right", init))
		}
		props = append(props, el)
		if !p.optional(tComma) {
			break
		}
	}
	p.ctx.disallowIn = saved
	p.expect(tRBrace)
	return p.fin(node("ObjectPattern", st, 0)).Set("decorators", emptyList()).Set("optional", false).Set("properties", props)
}

func cloneIdent(n *ast.Node) *ast.Node {
	c := ast.New(n.Type, n.Start, n.End)
	for _, f := range n.Fields() {
		v := f.Value
		if l, ok := v.([]*ast.Node); ok {
			v = append([]*ast.Node{}, l...)
		}
		c.Set(f.Key, v)
	}
	return c
}

// parsePropertyName is parsePropertyName (computed allowed); it returns the converted key.
func (p *parser) parsePropertyName() (*ast.Node, bool) {
	switch p.tok() {
	case tStr, tNum, tBigInt:
		return p.parseLiteral(), false
	case tLBracket:
		p.next()
		e := p.allowIn(p.parseExpression)
		p.expect(tRBracket)
		return e, true
	case tPrivate:
		return p.parsePrivateIdentifier(), false
	}
	return p.parseIdentifierName(), false
}

// addTypeAnnotation sets n.typeAnnotation and widens n's range (fixParentLocation).
func (p *parser) addTypeAnnotation(n, ta *ast.Node) {
	n.Set("typeAnnotation", ta)
	if ta.End > n.End {
		n.End = ta.End
	}
	if ta.Start < n.Start {
		n.Start = ta.Start
	}
}

// ---- modifiers ----

type modifier struct {
	kind       string // "@" for a decorator
	start, end int
	dec        *ast.Node
}

type mods struct {
	list  []modifier
	start int
}

func (m *mods) has(k string) bool {
	if m == nil {
		return false
	}
	for _, x := range m.list {
		if x.kind == k {
			return true
		}
	}
	return false
}

func (m *mods) decorators() []*ast.Node {
	out := emptyList()
	if m == nil {
		return out
	}
	for _, x := range m.list {
		if x.dec != nil {
			out = append(out, x.dec)
		}
	}
	return out
}

// plain returns the modifiers that are not decorators (getModifiers).
func (m *mods) plain() []modifier {
	if m == nil {
		return nil
	}
	var out []modifier
	for _, x := range m.list {
		if x.dec == nil {
			out = append(out, x)
		}
	}
	return out
}

func (m *mods) accessibility() any {
	for _, x := range m.plain() {
		switch x.kind {
		case "public", "protected", "private":
			return x.kind
		}
	}
	return nil
}

var modifierKinds = map[string]bool{"abstract": true, "accessor": true, "async": true, "const": true, "declare": true, "default": true,
	"export": true, "in": true, "public": true, "private": true, "protected": true, "readonly": true, "static": true, "out": true, "override": true}

func (p *parser) canFollowModifier() bool {
	return p.tok() == tLBracket || p.tok() == tLBrace || p.tok() == tStar || p.tok() == tDotDotDot || p.isLiteralPropertyName()
}

func (p *parser) nextCanFollowDefault() bool {
	p.next()
	return p.is("class") || p.is("function") || p.is("interface") || p.tok() == tAt ||
		p.is("abstract") && p.lookAhead(func() bool { p.next(); return p.is("class") && !p.nl() }) ||
		p.is("async") && p.lookAhead(func() bool { p.next(); return p.is("function") && !p.nl() })
}

func (p *parser) canFollowExportModifier() bool {
	return p.tok() == tAt || p.tok() != tStar && !p.is("as") && p.tok() != tLBrace && p.canFollowModifier()
}

func (p *parser) nextTokenCanFollowModifier() bool {
	switch p.val() {
	case "const":
		p.next()
		return p.is("enum")
	case "export":
		p.next()
		if p.is("default") {
			return p.lookAhead(p.nextCanFollowDefault)
		}
		if p.is("type") {
			return p.lookAhead(func() bool { p.next(); return p.canFollowExportModifier() })
		}
		return p.canFollowExportModifier()
	case "default":
		return p.nextCanFollowDefault()
	case "static":
		p.next()
		return p.canFollowModifier()
	case "get", "set":
		p.next()
		return p.tok() == tLBracket || p.isLiteralPropertyName()
	}
	p.next()
	if p.nl() {
		return false
	}
	return p.canFollowModifier()
}

func (p *parser) parseContextualModifier(w string) bool {
	return p.is(w) && p.tryBool(p.nextTokenCanFollowModifier)
}

func (p *parser) tryParseModifier(seenStatic, permitConst, stopOnStaticBlock bool) *modifier {
	if p.tok() != tIdent {
		return nil
	}
	st := p.start()
	kind := p.val()
	if kind == "const" && permitConst {
		if !p.tryBool(func() bool {
			p.next()
			return !p.nl() && p.canFollowModifier()
		}) {
			return nil
		}
	} else if stopOnStaticBlock && kind == "static" && p.lookAhead(func() bool { p.next(); return p.tok() == tLBrace }) {
		return nil
	} else if seenStatic && kind == "static" {
		return nil
	} else if !(modifierKinds[kind] && p.tryBool(p.nextTokenCanFollowModifier)) {
		return nil
	}
	return &modifier{kind: kind, start: st, end: p.lastEnd}
}

func (p *parser) parseDecorator() *ast.Node {
	st := p.start()
	p.expect(tAt)
	saved := p.ctx
	p.ctx.decorator = true
	var expr *ast.Node
	if p.ctx.await && p.is("await") {
		est := p.start()
		id := p.parseIdentifierWith(true)
		expr = p.parseCallExpressionRest(est, p.parseMemberExpressionRest(est, id, true))
	} else {
		expr = p.parseLeftHandSideExpression()
	}
	p.ctx = saved
	return p.fin(node("Decorator", st, 0)).Set("expression", expr)
}

func (p *parser) parseModifiers(allowDecorators, permitConst, stopOnStaticBlock bool) *mods {
	m := &mods{start: p.start()}
	seenStatic := false
	if allowDecorators && p.tok() == tAt {
		for p.tok() == tAt {
			d := p.parseDecorator()
			m.list = append(m.list, modifier{kind: "@", start: d.Start, end: d.End, dec: d})
		}
	}
	leading := false
	for {
		x := p.tryParseModifier(seenStatic, permitConst, stopOnStaticBlock)
		if x == nil {
			break
		}
		if x.kind == "static" {
			seenStatic = true
		}
		m.list = append(m.list, *x)
		leading = true
	}
	if leading && allowDecorators && p.tok() == tAt {
		trailing := false
		for p.tok() == tAt {
			d := p.parseDecorator()
			m.list = append(m.list, modifier{kind: "@", start: d.Start, end: d.End, dec: d})
			trailing = true
		}
		if trailing {
			for {
				x := p.tryParseModifier(seenStatic, permitConst, stopOnStaticBlock)
				if x == nil {
					break
				}
				if x.kind == "static" {
					seenStatic = true
				}
				m.list = append(m.list, *x)
			}
		}
	}
	if len(m.list) == 0 {
		return nil
	}
	return m
}

// ---- declarations ----

func (p *parser) parseDeclaration() *ast.Node {
	st := p.start()
	m := p.parseModifiers(true, false, false)
	kind := "other"
	switch {
	case p.is("var") || p.is("let") || p.is("const") || p.is("using") || p.is("await"):
		kind = "var"
		if m.has("declare") && (p.is("using") || p.is("await")) {
			fail("'declare' modifier cannot appear on a 'using' declaration.")
		}
	case p.is("function"):
		kind = "function"
	case p.is("class"):
		kind = "class"
	case p.is("enum"):
		kind = "enum"
	}
	p.checkMods(m, kind, false, false)
	switch {
	case p.is("var") || p.is("let") || p.is("const") || p.is("using"):
		return p.parseVariableStatement(st, m)
	case p.is("await") && p.isAwaitUsingDeclaration():
		return p.parseVariableStatement(st, m)
	case p.is("function"):
		return p.parseFunctionDeclaration(st, m)
	case p.is("class"):
		return p.parseClass(st, m, false)
	case p.is("interface"):
		return p.parseInterface(st, m)
	case p.is("type"):
		return p.parseTypeAlias(st, m)
	case p.is("enum"):
		return p.parseEnum(st, m)
	case p.is("global") || p.is("module") || p.is("namespace"):
		return p.parseModuleDeclaration(st, m)
	case p.is("import"):
		return p.parseImport(st, m)
	case p.is("export"):
		p.next()
		switch {
		case p.is("default") || p.tok() == tEq:
			return p.parseExportAssignment(st, m)
		case p.is("as"):
			p.next()
			p.expectWord("namespace")
			id := p.parseIdentifier()
			p.parseSemicolon()
			return p.fin(node("TSNamespaceExportDeclaration", st, 0)).Set("id", id)
		}
		return p.parseExportDeclaration(st, m)
	}
	fail("Declaration expected.")
	return nil
}

// fixExports is Converter.fixExports.
func (p *parser) fixExports(result *ast.Node, m *mods) *ast.Node {
	pl := m.plain()
	if len(pl) == 0 || pl[0].kind != "export" {
		return result
	}
	exp := pl[0]
	isDefault := len(pl) > 1 && pl[1].kind == "default"
	after := exp.end
	if isDefault {
		after = pl[1].end
	}
	result.Start = p.tokenStartAfter(after)
	if isDefault {
		return node("ExportDefaultDeclaration", exp.start, result.End).Set("declaration", result).Set("exportKind", "value")
	}
	kind := "value"
	if result.Type == "TSInterfaceDeclaration" || result.Type == "TSTypeAliasDeclaration" || result.B("declare") {
		kind = "type"
	}
	return node("ExportNamedDeclaration", exp.start, result.End).Set("attributes", emptyList()).Set("declaration", result).
		Set("exportKind", kind).Set("source", nil).Set("specifiers", emptyList())
}

// tokenStartAfter returns the start of the first token at or after pos (skipping trivia).
func (p *parser) tokenStartAfter(pos int) int {
	sc := scanner{src: p.src}
	sc.pos = pos
	sc.jsx = p.s.jsx
	sc.scan()
	return sc.start
}

func (p *parser) parseFunctionDeclaration(st int, m *mods) *ast.Node {
	savedAwait := p.ctx.await
	p.expectWord("function")
	gen := p.optional(tStar)
	isAsync := m.has("async")
	var id *ast.Node
	if m.has("default") {
		if p.isBindingIdentifier() {
			id = p.parseBindingIdentifier()
		}
	} else {
		id = p.parseBindingIdentifier()
	}
	tp := p.parseTypeParameters()
	if m.has("export") {
		p.ctx.await = true
	}
	params := p.parseParameters(gen, isAsync)
	ret := p.parseReturnType(tColon)
	var body *ast.Node
	if p.tok() == tLBrace || !p.canParseSemicolon() {
		body = p.parseFunctionBlock(gen, isAsync)
	} else {
		p.parseSemicolon()
	}
	p.ctx.await = savedAwait
	typ := "FunctionDeclaration"
	if body == nil {
		typ = "TSDeclareFunction"
	}
	declare := m.has("declare")
	if declare && (body != nil || isAsync || gen) || !declare && body == nil && gen {
		fail("Invalid ambient function.")
	}
	n := p.fin(node(typ, st, 0)).Set("async", isAsync)
	if body != nil {
		n.Set("body", body)
	}
	n.Set("declare", declare).Set("expression", false).Set("generator", gen).Set("id", id).Set("params", params)
	setOpt(n, "returnType", ret)
	setOpt(n, "typeParameters", tp)
	return p.fixExports(n, m)
}

func setOpt(n *ast.Node, key string, v *ast.Node) {
	if v != nil {
		n.Set(key, v)
	}
}

// ---- classes ----

func (p *parser) parseClass(st int, m *mods, expr bool) *ast.Node {
	savedAwait := p.ctx.await
	p.expectWord("class")
	var id *ast.Node
	if p.isBindingIdentifier() && !(p.is("implements") && p.lookAhead(func() bool { p.next(); return p.identOrKeyword() })) {
		id = p.parseIdentifierWith(true)
	}
	p.inOutOK = true
	tp := p.parseTypeParameters()
	p.inOutOK = false
	if m.has("export") {
		p.ctx.await = true
	}
	var superClass, superTA *ast.Node
	impls := emptyList()
	seenExt, seenImpl := false, false
	for p.is("extends") || p.is("implements") {
		isExt := p.is("extends")
		if isExt && (seenExt || seenImpl) || !isExt && seenImpl {
			fail("Invalid heritage clause order.")
		}
		seenExt, seenImpl = seenExt || isExt, seenImpl || !isExt
		p.next()
		nTypes := 0
		for {
			h := p.parseExpressionWithTypeArguments()
			nTypes++
			if isExt && nTypes > 1 {
				fail("Classes can only extend a single class.")
			}
			if isExt {
				if superClass == nil {
					superClass = h.N("expression")
					superTA = h.N("typeArguments")
				}
			} else {
				h.Type = "TSClassImplements"
				impls = append(impls, h)
			}
			if !p.optional(tComma) {
				break
			}
		}
	}
	bst := p.start()
	p.expect(tLBrace)
	savedDecl := p.inClassDecl
	p.inClassDecl = !expr
	defer func() { p.inClassDecl = savedDecl }()
	members := emptyList()
	for p.tok() != tRBrace {
		if p.tok() == tEOF {
			p.unexpected("}")
		}
		if mem := p.parseClassElement(); mem != nil {
			members = append(members, mem)
		}
	}
	p.expect(tRBrace)
	p.ctx.await = savedAwait
	body := p.fin(node("ClassBody", bst, 0)).Set("body", members)
	typ := "ClassDeclaration"
	if expr {
		typ = "ClassExpression"
	}
	n := p.fin(node(typ, st, 0)).Set("abstract", m.has("abstract")).Set("body", body).Set("declare", m.has("declare")).
		Set("decorators", m.decorators()).Set("id", id).Set("implements", impls).Set("superClass", superClass)
	setOpt(n, "superTypeArguments", superTA)
	setOpt(n, "typeParameters", tp)
	if expr {
		return n
	}
	return p.fixExports(n, m)
}

// parseExpressionWithTypeArguments returns a node with expression and typeArguments
// (type to be decided by the caller).
func (p *parser) parseExpressionWithTypeArguments() *ast.Node {
	st := p.start()
	expr := p.parseLeftHandSideExpression()
	var ta *ast.Node
	if expr.Type == "TSInstantiationExpression" && !p.paren[expr] {
		ta = expr.N("typeArguments")
		expr = expr.N("expression")
	} else if p.tok() == tLt {
		ta = p.parseTypeArgumentsBracketed()
	}
	n := p.fin(node("TSInterfaceHeritage", st, 0)).Set("expression", expr)
	setOpt(n, "typeArguments", ta)
	return n
}

func (p *parser) parseClassElement() *ast.Node {
	st := p.start()
	if p.tok() == tSemi {
		p.next()
		return nil
	}
	var m *mods
	n := p.parseClassElementWith(st, &m)
	kind, hasBody := "property", false
	switch n.Type {
	case "StaticBlock":
		kind = "staticBlock"
	case "TSIndexSignature":
		kind = "indexSig"
	case "MethodDefinition", "TSAbstractMethodDefinition":
		fn := n.N("value")
		hasBody = fn.Type == "FunctionExpression"
		kind = n.S("kind")
		if kind == "constructor" {
			kind = "ctor"
		}
		if kind == "ctor" && n.B("static") {
			kind = "method"
		}
		if kind == "ctor" && m.has("abstract") {
			fail("'abstract' modifier cannot appear on a constructor.")
		}
		p.checkFunctionParams(fn, hasBody && p.inClassDecl && kind != "get", kind == "ctor" && hasBody)
		p.checkedFns[fn] = true
	}
	if kind == "staticBlock" && m != nil {
		fail("Modifiers cannot appear here.")
	}
	p.checkMods(m, kind, true, hasBody)
	return n
}

func (p *parser) parseClassElementWith(st int, mp **mods) *ast.Node {
	if p.tok() == tSemi {
		p.next()
		return nil
	}
	m := p.parseModifiers(true, true, true)
	*mp = m
	if p.is("static") && p.lookAhead(func() bool { p.next(); return p.tok() == tLBrace }) {
		p.next()
		saved := p.ctx
		p.ctx.await = true
		p.ctx.yield = false
		b := p.parseBlock()
		p.ctx = saved
		body := b.L("body")
		p.markDirectives(body)
		return p.fin(node("StaticBlock", st, 0)).Set("body", body)
	}
	if p.parseContextualModifier("get") {
		return p.parseAccessor(st, m, "get", false, true)
	}
	if p.parseContextualModifier("set") {
		return p.parseAccessor(st, m, "set", false, true)
	}
	if p.is("constructor") || p.tok() == tStr {
		if c := p.tryParse(func() *ast.Node { return p.parseConstructor(st, m) }); c != nil {
			return c
		}
	}
	if p.isIndexSignature() {
		return p.parseIndexSignature(st, m)
	}
	switch p.tok() {
	case tIdent, tPrivate, tStr, tNum, tBigInt, tStar, tLBracket:
		return p.parsePropertyOrMethod(st, m)
	}
	fail("Declaration expected.")
	return nil
}

func (p *parser) parseConstructor(st int, m *mods) *ast.Node {
	var key *ast.Node
	if p.is("constructor") {
		kst := p.start()
		p.next()
		key = p.newIdent("constructor", kst, p.lastEnd)
	} else if p.tok() == tStr && p.lookAhead(func() bool { p.next(); return p.tok() == tLParen }) {
		lit := p.parseLiteral()
		if lit.S("value") != "constructor" {
			return nil
		}
		key = lit
	} else {
		return nil
	}
	tp := p.parseTypeParameters()
	fst := p.start()
	params := p.parseParameters(false, false)
	ret := p.parseReturnType(tColon)
	body := p.parseFunctionBlockOrSemicolon(false, false)
	fn := p.methodFunction(fst, false, false, body, params, ret, tp)
	isStatic := m.has("static")
	typ := "MethodDefinition"
	if m.has("abstract") {
		typ = "TSAbstractMethodDefinition"
	}
	kind := "constructor"
	if isStatic {
		kind = "method"
	}
	n := p.fin(node(typ, st, 0))
	if a := m.accessibility(); a != nil {
		n.Set("accessibility", a)
	}
	return n.Set("computed", false).Set("decorators", emptyList()).Set("key", key).Set("kind", kind).Set("optional", false).
		Set("override", false).Set("static", isStatic).Set("value", fn)
}

func (p *parser) parseFunctionBlockOrSemicolon(gen, isAsync bool) *ast.Node {
	if p.tok() != tLBrace && p.canParseSemicolon() {
		p.parseSemicolon()
		return nil
	}
	return p.parseFunctionBlock(gen, isAsync)
}

// methodFunction builds the FunctionExpression/TSEmptyBodyFunctionExpression of a method.
func (p *parser) methodFunction(parenStart int, isAsync, gen bool, body *ast.Node, params []*ast.Node, ret, tp *ast.Node) *ast.Node {
	typ := "FunctionExpression"
	if body == nil {
		typ = "TSEmptyBodyFunctionExpression"
	}
	fn := p.fin(node(typ, parenStart, 0)).Set("async", isAsync).Set("body", body).Set("declare", false).Set("expression", false).
		Set("generator", gen).Set("id", nil).Set("params", params)
	setOpt(fn, "returnType", ret)
	if tp != nil {
		fn.Set("typeParameters", tp)
		if tp.Start < fn.Start {
			fn.Start = tp.Start
		}
	}
	return fn
}

func (p *parser) parseAccessor(st int, m *mods, kind string, inObject, inClass bool) *ast.Node {
	key, computed := p.parsePropertyName()
	tp := p.parseTypeParameters()
	fst := p.start()
	params := p.parseParameters(false, false)
	ret := p.parseReturnType(tColon)
	body := p.parseFunctionBlockOrSemicolon(false, false)
	fn := p.methodFunction(fst, false, false, body, params, ret, tp)
	if inObject {
		for _, prm := range params {
			_ = prm
		}
		return p.fin(node("Property", st, 0)).Set("computed", computed).Set("key", key).Set("kind", kind).Set("method", false).
			Set("optional", false).Set("shorthand", false).Set("value", fn)
	}
	typ := "MethodDefinition"
	if m.has("abstract") {
		typ = "TSAbstractMethodDefinition"
	}
	n := p.fin(node(typ, st, 0))
	if a := m.accessibility(); a != nil {
		n.Set("accessibility", a)
	}
	return n.Set("computed", computed).Set("decorators", m.decorators()).Set("key", key).Set("kind", kind).Set("optional", false).
		Set("override", m.has("override")).Set("static", m.has("static")).Set("value", fn)
}

func (p *parser) parsePropertyOrMethod(st int, m *mods) *ast.Node {
	gen := p.optional(tStar)
	keyTok := p.tok()
	key, computed := p.parsePropertyName()
	optional := p.optional(tQuestion)
	if gen || p.tok() == tLParen || p.tok() == tLt {
		isAsync := m.has("async")
		tp := p.parseTypeParameters()
		fst := p.start()
		params := p.parseParameters(gen, isAsync)
		ret := p.parseReturnType(tColon)
		body := p.parseFunctionBlockOrSemicolon(gen, isAsync)
		fn := p.methodFunction(fst, isAsync, gen, body, params, ret, tp)
		typ := "MethodDefinition"
		if m.has("abstract") {
			typ = "TSAbstractMethodDefinition"
		}
		n := p.fin(node(typ, st, 0))
		if a := m.accessibility(); a != nil {
			n.Set("accessibility", a)
		}
		kind := "method"
		if !m.has("static") && keyTok == tStr && key.S("value") == "constructor" {
			kind = "constructor"
		}
		return n.Set("computed", computed).Set("decorators", m.decorators()).Set("key", key).Set("kind", kind).Set("optional", optional).
			Set("override", m.has("override")).Set("static", m.has("static")).Set("value", fn)
	}
	definite := false
	if !optional && !p.nl() && p.tok() == tBang {
		p.next()
		definite = true
	}
	var ta *ast.Node
	if p.optional(tColon) {
		ta = p.colonTypeAnnotation()
	}
	var value *ast.Node
	if p.tok() == tEq {
		saved := p.ctx
		p.ctx.yield, p.ctx.await, p.ctx.disallowIn = false, false, false
		value = p.parseInitializer()
		p.ctx = saved
	}
	// parseSemicolonAfterPropertyName
	if p.tok() == tSemi {
		p.next()
	} else if !p.canParseSemicolon() {
		// Babel's parseClassMember throws "Unexpected token" here: not a recorded error.
		p.unexpected(";")
	}
	isAbstract, isAccessor := m.has("abstract"), m.has("accessor")
	if isAbstract && value != nil || definite && (isAbstract || ta == nil || value != nil) || keyTok == tStr && key.S("value") == "constructor" {
		fail("Invalid property declaration.")
	}
	typ := "PropertyDefinition"
	switch {
	case isAccessor && isAbstract:
		typ = "TSAbstractAccessorProperty"
	case isAccessor:
		typ = "AccessorProperty"
	case isAbstract:
		typ = "TSAbstractPropertyDefinition"
	}
	if isAbstract {
		value = nil
	}
	n := p.fin(node(typ, st, 0))
	if a := m.accessibility(); a != nil {
		n.Set("accessibility", a)
	}
	n.Set("computed", computed).Set("declare", m.has("declare")).Set("decorators", m.decorators()).Set("definite", definite).
		Set("key", key).Set("optional", optional && (key.Type == "Literal" || keyTok == tIdent || computed || keyTok == tPrivate)).
		Set("override", m.has("override")).Set("readonly", m.has("readonly")).Set("static", m.has("static"))
	setOpt(n, "typeAnnotation", ta)
	n.Set("value", value)
	return n
}

// ---- interfaces, aliases, enums, modules ----

func (p *parser) parseInterface(st int, m *mods) *ast.Node {
	p.expectWord("interface")
	id := p.parseIdentifier()
	p.inOutOK = true
	tp := p.parseTypeParameters()
	p.inOutOK = false
	ext := emptyList()
	for p.is("extends") || p.is("implements") {
		isExt := p.is("extends")
		p.next()
		for {
			h := p.parseExpressionWithTypeArguments()
			if isExt {
				ext = append(ext, h)
			} else {
				fail("Interface declaration cannot have 'implements' clause.")
			}
			if !p.optional(tComma) {
				break
			}
		}
	}
	bst := p.start()
	members := p.parseObjectTypeMembers()
	body := p.fin(node("TSInterfaceBody", bst, 0)).Set("body", members)
	n := p.fin(node("TSInterfaceDeclaration", st, 0)).Set("body", body).Set("declare", m.has("declare")).Set("extends", ext).Set("id", id)
	setOpt(n, "typeParameters", tp)
	return p.fixExports(n, m)
}

func (p *parser) parseTypeAlias(st int, m *mods) *ast.Node {
	p.expectWord("type")
	if p.nl() {
		fail("Line break not permitted here.")
	}
	id := p.parseIdentifier()
	p.inOutOK = true
	tp := p.parseTypeParameters()
	p.inOutOK = false
	p.expect(tEq)
	var t *ast.Node
	if p.is("intrinsic") {
		t = p.tryParse(func() *ast.Node {
			kst := p.start()
			p.next()
			if p.tok() == tDot {
				return nil
			}
			return node("TSIntrinsicKeyword", kst, p.lastEnd)
		})
	}
	if t == nil {
		t = p.parseType()
	}
	p.parseSemicolon()
	n := p.fin(node("TSTypeAliasDeclaration", st, 0)).Set("declare", m.has("declare")).Set("id", id).Set("typeAnnotation", t)
	setOpt(n, "typeParameters", tp)
	return p.fixExports(n, m)
}

func (p *parser) parseEnum(st int, m *mods) *ast.Node {
	p.expectWord("enum")
	id := p.parseIdentifier()
	bst := p.start()
	p.expect(tLBrace)
	members := emptyList()
	saved := p.ctx
	p.ctx.yield, p.ctx.await = false, false
	for p.tok() != tRBrace {
		mst := p.start()
		key, computed := p.parsePropertyName()
		if computed {
			fail("Computed property names are not allowed in enums.")
		}
		var init *ast.Node
		if p.tok() == tEq {
			init = p.allowIn(p.parseInitializer)
		}
		mem := p.fin(node("TSEnumMember", mst, 0)).Set("id", key)
		setOpt(mem, "initializer", init)
		members = append(members, mem)
		if !p.optional(tComma) {
			break
		}
	}
	p.ctx = saved
	p.expect(tRBrace)
	body := p.fin(node("TSEnumBody", bst, 0)).Set("members", members)
	n := p.fin(node("TSEnumDeclaration", st, 0)).Set("body", body).Set("const", m.has("const")).Set("declare", m.has("declare")).Set("id", id)
	return p.fixExports(n, m)
}

func (p *parser) parseModuleBlock() *ast.Node {
	st := p.start()
	p.expect(tLBrace)
	body := p.parseStatementList(tRBrace)
	p.expect(tRBrace)
	p.markDirectives(body)
	return p.fin(node("TSModuleBlock", st, 0)).Set("body", body)
}

func (p *parser) parseModuleDeclaration(st int, m *mods) *ast.Node {
	declare := m.has("declare")
	if p.is("global") || p.is("module") && p.lookAhead(func() bool { p.next(); return p.tok() == tStr }) {
		global := p.is("global")
		var id *ast.Node
		if global {
			id = p.parseIdentifier()
		} else {
			p.next()
			id = p.parseLiteral()
		}
		var body *ast.Node
		if p.tok() == tLBrace {
			body = p.parseModuleBlock()
		} else {
			p.parseSemicolon()
		}
		n := p.fin(node("TSModuleDeclaration", st, 0))
		if global {
			n.Set("body", body).Set("declare", declare).Set("global", true).Set("id", id).Set("kind", "global")
		} else {
			n.Set("kind", "module")
			setOpt(n, "body", body)
			n.Set("declare", declare).Set("global", false).Set("id", id)
		}
		return p.fixExports(n, m)
	}
	kind := "module"
	if p.is("namespace") {
		kind = "namespace"
	}
	p.next()
	id := p.parseIdentifier()
	for p.optional(tDot) {
		right := p.parseIdentifierName()
		id = node("TSQualifiedName", id.Start, right.End).Set("left", id).Set("right", right)
	}
	body := p.parseModuleBlock()
	n := p.fin(node("TSModuleDeclaration", st, 0)).Set("body", body).Set("declare", declare).Set("global", false).Set("id", id).Set("kind", kind)
	return p.fixExports(n, m)
}

// ---- imports and exports ----

func (p *parser) parseModuleSpecifier() *ast.Node {
	if p.tok() == tStr {
		return p.parseLiteral()
	}
	return p.parseExpression()
}

func (p *parser) parseImportAttributes() []*ast.Node {
	out := emptyList()
	if p.is("with") || p.is("assert") && !p.nl() && !p.babel {
		p.next()
		p.expect(tLBrace)
		for p.tok() != tRBrace {
			ast0 := p.start()
			var key *ast.Node
			if p.identOrKeyword() {
				key = p.parseIdentifierName()
			} else if p.tok() == tStr {
				key = p.parseLiteral()
			} else {
				p.unexpected("Identifier or string")
			}
			p.expect(tColon)
			v := p.parseAssignmentExpression(true)
			out = append(out, p.fin(node("ImportAttribute", ast0, 0)).Set("key", key).Set("value", v))
			if !p.optional(tComma) {
				break
			}
		}
		p.expect(tRBrace)
	}
	return out
}

func (p *parser) parseImport(st int, m *mods) *ast.Node {
	p.expectWord("import")
	var identifier *ast.Node
	if p.isIdentifier() {
		identifier = p.parseIdentifier()
	}
	phase := ""
	if identifier != nil && identifier.S("name") == "type" && identifier.End-identifier.Start == 4 &&
		(!p.is("from") || p.isIdentifier() && p.lookAhead(func() bool { p.next(); return p.is("from") || p.tok() == tEq })) &&
		(p.isIdentifier() || p.tok() == tStar || p.tok() == tLBrace) {
		phase = "type"
		identifier = nil
		if p.isIdentifier() {
			identifier = p.parseIdentifier()
		}
	} else if identifier != nil && identifier.S("name") == "defer" && identifier.End-identifier.Start == 5 &&
		(func() bool {
			if p.is("from") {
				return !p.lookAhead(func() bool { p.next(); return p.tok() == tStr })
			}
			return p.tok() != tComma && p.tok() != tEq
		}()) {
		phase = "defer"
		identifier = nil
		if p.isIdentifier() {
			identifier = p.parseIdentifier()
		}
	}
	if identifier != nil && !(p.tok() == tComma || p.is("from")) && phase != "defer" {
		// import x = require("...") / import x = A.B
		p.expect(tEq)
		var ref *ast.Node
		if p.is("require") && p.lookAhead(func() bool { p.next(); return p.tok() == tLParen }) {
			rst := p.start()
			p.next()
			p.expect(tLParen)
			e := p.parseModuleSpecifier()
			p.expect(tRParen)
			ref = p.fin(node("TSExternalModuleReference", rst, 0)).Set("expression", e)
		} else {
			ref = p.parseEntityName(false)
		}
		p.parseSemicolon()
		kind := "value"
		if phase == "type" {
			kind = "type"
		}
		n := p.fin(node("TSImportEqualsDeclaration", st, 0)).Set("id", identifier).Set("importKind", kind).Set("moduleReference", ref)
		return p.fixExports(n, m)
	}
	specs := emptyList()
	if identifier != nil || p.tok() == tStar || p.tok() == tLBrace {
		if identifier != nil {
			specs = append(specs, node("ImportDefaultSpecifier", identifier.Start, identifier.End).Set("local", identifier))
		}
		if identifier == nil || p.optional(tComma) {
			if p.tok() == tStar {
				nst := p.start()
				p.next()
				p.expectWord("as")
				local := p.parseIdentifier()
				specs = append(specs, p.fin(node("ImportNamespaceSpecifier", nst, 0)).Set("local", local))
			} else {
				specs = append(specs, p.parseNamedSpecifiers(true)...)
			}
		}
		p.expectWord("from")
	}
	src := p.parseModuleSpecifier()
	attrs := p.parseImportAttributes()
	p.asiSemicolon()
	kind := "value"
	if phase == "type" {
		kind = "type"
	}
	var ph any
	if phase == "defer" {
		ph = "defer"
	}
	n := p.fin(node("ImportDeclaration", st, 0)).Set("attributes", attrs).Set("importKind", kind).Set("phase", ph).Set("source", src).Set("specifiers", specs)
	if m != nil {
		fail("Modifiers cannot appear here.")
	}
	return n
}

func (p *parser) parseModuleExportName() *ast.Node {
	if p.tok() == tStr {
		return p.parseLiteral()
	}
	return p.parseIdentifierName()
}

func (p *parser) canParseModuleExportName() bool { return p.identOrKeyword() || p.tok() == tStr }

func (p *parser) parseNamedSpecifiers(isImport bool) []*ast.Node {
	p.expect(tLBrace)
	out := emptyList()
	for p.tok() != tRBrace {
		st := p.start()
		isTypeOnly := false
		var propertyName *ast.Node
		name := p.parseModuleExportName()
		if name.Type == "Identifier" && name.S("name") == "type" && name.End-name.Start == 4 {
			if p.is("as") {
				firstAs := p.parseIdentifierName()
				if p.is("as") {
					secondAs := p.parseIdentifierName()
					if p.canParseModuleExportName() {
						isTypeOnly = true
						propertyName = firstAs
						name = p.parseModuleExportName()
					} else {
						propertyName = name
						name = secondAs
					}
				} else if p.canParseModuleExportName() {
					propertyName = name
					name = p.parseModuleExportName()
				} else {
					isTypeOnly = true
					name = firstAs
				}
			} else if p.canParseModuleExportName() {
				isTypeOnly = true
				name = p.parseModuleExportName()
			}
		}
		if p.is("as") {
			p.next()
			propertyName = name
			name = p.parseModuleExportName()
		}
		kind := "value"
		if isTypeOnly {
			kind = "type"
		}
		if isImport {
			if name.Type != "Identifier" || reservedWords[name.S("name")] {
				fail("Identifier expected.")
			}
			imported := propertyName
			if imported == nil {
				imported = cloneIdent(name)
			}
			out = append(out, p.fin(node("ImportSpecifier", st, 0)).Set("imported", imported).Set("importKind", kind).Set("local", name))
		} else {
			local := propertyName
			if local == nil {
				local = cloneIdent(name)
			}
			out = append(out, p.fin(node("ExportSpecifier", st, 0)).Set("exported", name).Set("exportKind", kind).Set("local", local))
		}
		if !p.optional(tComma) {
			break
		}
	}
	p.expect(tRBrace)
	return out
}

func (p *parser) parseExportDeclaration(st int, m *mods) *ast.Node {
	saved := p.ctx.await
	p.ctx.await = true
	isType := p.optWord("type")
	kind := "value"
	if isType {
		kind = "type"
	}
	var n *ast.Node
	if p.optional(tStar) {
		var exported *ast.Node
		if p.optWord("as") {
			exported = p.parseModuleExportName()
		}
		p.expectWord("from")
		src := p.parseModuleSpecifier()
		attrs := p.parseImportAttributesIf(true)
		p.asiSemicolon()
		n = p.fin(node("ExportAllDeclaration", st, 0)).Set("attributes", attrs).Set("exported", exported).Set("exportKind", kind).Set("source", src)
	} else {
		specs := p.parseNamedSpecifiers(false)
		var src *ast.Node
		if p.is("from") || p.tok() == tStr && !p.nl() {
			p.expectWord("from")
			src = p.parseModuleSpecifier()
		}
		attrs := p.parseImportAttributesIf(src != nil)
		p.asiSemicolon()
		n = p.fin(node("ExportNamedDeclaration", st, 0)).Set("attributes", attrs).Set("declaration", nil).Set("exportKind", kind).Set("source", src).Set("specifiers", specs)
	}
	p.ctx.await = saved
	if m != nil {
		fail("Modifiers cannot appear here.")
	}
	return n
}

func (p *parser) parseImportAttributesIf(ok bool) []*ast.Node {
	if ok && (p.is("with") || p.is("assert") && !p.babel) && !p.nl() {
		return p.parseImportAttributes()
	}
	return emptyList()
}

func (p *parser) parseExportAssignment(st int, m *mods) *ast.Node {
	saved := p.ctx.await
	p.ctx.await = true
	equals := p.optional(tEq)
	if !equals {
		p.expectWord("default")
	}
	e := p.parseAssignmentExpression(true)
	p.asiSemicolon()
	p.ctx.await = saved
	if m != nil {
		fail("Modifiers cannot appear here.")
	}
	if equals {
		return p.fin(node("TSExportAssignment", st, 0)).Set("expression", e)
	}
	return p.fin(node("ExportDefaultDeclaration", st, 0)).Set("declaration", e).Set("exportKind", "value")
}

// BabelResult is what a parse in Babel's error mode found (see BabelErrors).
type BabelResult struct {
	// Semis are the byte offsets of Babel's MissingSemicolon errors, in the order Babel
	// records them: where a semicolon is missing and Babel's semicolon() goes on without it.
	Semis []int
	// Invalid is the byte offset of the first character Babel's tokenizer refuses, or -1;
	// Char is that character.
	Invalid int
	Char    rune
	// Complete is true when the parse reached the end of the text (no other error).
	Complete bool
}

// BabelErrors parses text (a .js, .mjs, .cjs or .jsx file) as Parse does, except that a
// semicolon missing where Babel's semicolon() would record MissingSemicolon is recorded and
// skipped, `assert` is not an import attributes keyword (Babel 8 knows only `with`), and the
// parse stops at the first character Babel's tokenizer refuses. It is the parse of
// @babel/parser 8.1.0 with errorRecovery for those two errors only; the caller checks the
// rest (see port's babelSyntaxError).
func BabelErrors(text, filepath string) (res BabelResult) {
	res.Invalid = -1
	ext := strings.ToLower(path.Ext(filepath))
	switch ext {
	case ".js", ".mjs", ".cjs", ".jsx":
	default:
		return res
	}
	p := &parser{paren: map[*ast.Node]bool{}, notArrow: map[int]bool{}, checkedFns: map[*ast.Node]bool{}, babel: true}
	p.jsFile = true
	p.s.jsx = true
	p.s.babel = true
	src := text
	if strings.HasPrefix(src, "#!") {
		src = "//" + src[2:]
	}
	p.src = src
	p.s.src = src
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case parseError:
				res.Complete = false
			case babelInvalid:
				res.Invalid, res.Char = e.pos, e.c
			default:
				panic(r)
			}
		}
		res.Semis = append([]int(nil), p.semis...)
	}()
	p.parseSourceFile(ext)
	res.Complete = true
	return res
}
