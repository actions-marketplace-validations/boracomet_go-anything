// Ports acorn 8.19.0 (acorn/dist/acorn.js): statement.js (parseTopLevel, parseStatement and
// every statement, class, import and export parser) with espree 11.2.0's parseTopLevel
// override (impliedStrict).

package parser

import (
	"eslintgo/ast"
)

func (p *parser) parseTopLevel(node *ast.Node) *ast.Node {
	if p.state.impliedStrict {
		p.strict = true
	}
	exports := map[string]bool{}
	node.BodyList = []*ast.Node{}
	for p.typ != ttEOF {
		stmt := p.parseStatement("", true, exports)
		node.BodyList = append(node.BodyList, stmt)
	}
	if p.inModule {
		for _, name := range p.undefinedExports.keys {
			p.raiseRecoverable(p.undefinedExports.m[name].Start(), "Export '"+name+"' is not defined")
		}
	}
	p.adaptDirectivePrologue(node.BodyList)
	p.next(false)
	if p.options.sourceType == "commonjs" {
		node.SourceType = "script"
	} else {
		node.SourceType = p.options.sourceType
	}
	return p.finishNode(node, "Program")
}

var loopLabel = &label{kind: "loop", statementStart: -1}
var switchLabel = &label{kind: "switch", statementStart: -1}

func (p *parser) isLet(context string) bool {
	if p.options.ecmaVersion < 6 || !p.isContextual("let") {
		return false
	}
	next := skipWhiteSpace(p.input, p.pos)
	nextCh := p.fullCharCodeAt(next)
	if nextCh == 91 || nextCh == 92 {
		return true
	}
	if context != "" {
		return false
	}
	if nextCh == 123 {
		return true
	}
	if isIdentifierStart(nextCh, true) {
		start := next
		for {
			if nextCh <= 0xffff {
				next++
			} else {
				next += 2
			}
			nextCh = p.fullCharCodeAt(next)
			if !isIdentifierChar(nextCh, true) {
				break
			}
		}
		if nextCh == 92 {
			return true
		}
		if !(p.matchAt(start, "in") && next == start+2 || p.matchAt(start, "instanceof") && next == start+10) {
			return true
		}
	}
	return false
}

func (p *parser) isAsyncFunction() bool {
	if p.options.ecmaVersion < 8 || !p.isContextual("async") {
		return false
	}
	next := skipWhiteSpace(p.input, p.pos)
	if hasLineBreak(p.input, p.pos, next) || !p.matchAt(next, "function") {
		return false
	}
	if next+8 == len(p.input) {
		return true
	}
	after := p.fullCharCodeAt(next + 8)
	return !(isIdentifierChar(after, true) || after == 92)
}

func (p *parser) isUsingKeyword(isAwaitUsing, isFor bool) bool {
	name := "using"
	if isAwaitUsing {
		name = "await"
	}
	if p.options.ecmaVersion < 17 || !p.isContextual(name) {
		return false
	}
	next := skipWhiteSpace(p.input, p.pos)
	if hasLineBreak(p.input, p.pos, next) {
		return false
	}
	if isAwaitUsing {
		usingEndPos := next + 5
		if !p.matchAt(next, "using") || usingEndPos == len(p.input) {
			return false
		}
		after := p.fullCharCodeAt(usingEndPos)
		if isIdentifierChar(after, true) || after == 92 {
			return false
		}
		next = skipWhiteSpace(p.input, usingEndPos)
		if hasLineBreak(p.input, usingEndPos, next) {
			return false
		}
	}
	ch := p.fullCharCodeAt(next)
	if !isIdentifierStart(ch, true) && ch != 92 {
		return false
	}
	idStart := next
	for {
		if ch <= 0xffff {
			next++
		} else {
			next += 2
		}
		ch = p.fullCharCodeAt(next)
		if !isIdentifierChar(ch, true) {
			break
		}
	}
	if ch == 92 {
		return true
	}
	idLen := next - idStart
	if idLen == 2 && p.matchAt(idStart, "in") || idLen == 10 && p.matchAt(idStart, "instanceof") {
		return false
	}
	if isFor && !isAwaitUsing && idLen == 2 && p.matchAt(idStart, "of") {
		next = skipWhiteSpace(p.input, next)
		if p.charCodeAt(next) != 61 {
			return false
		}
		ch = p.charCodeAt(next + 1)
		if ch == 61 || ch == 62 {
			return false
		}
	}
	return true
}

func (p *parser) isAwaitUsing(isFor bool) bool { return p.isUsingKeyword(true, isFor) }
func (p *parser) isUsing(isFor bool) bool      { return p.isUsingKeyword(false, isFor) }

func (p *parser) parseStatement(context string, topLevel bool, exports map[string]bool) *ast.Node {
	starttype := p.typ
	node := p.startNode()
	kind := ""

	if p.isLet(context) {
		starttype = ttVar
		kind = "let"
	}

	switch starttype {
	case ttBreak, ttContinue:
		return p.parseBreakContinueStatement(node, starttype.keyword)
	case ttDebugger:
		return p.parseDebuggerStatement(node)
	case ttDo:
		return p.parseDoStatement(node)
	case ttFor:
		return p.parseForStatement(node)
	case ttFunction:
		if context != "" && (p.strict || context != "if" && context != "label") && p.options.ecmaVersion >= 6 {
			p.unexpected()
		}
		return p.parseFunctionStatement(node, false, context == "")
	case ttClass:
		if context != "" {
			p.unexpected()
		}
		return p.parseClass(node, classStatement)
	case ttIf:
		return p.parseIfStatement(node)
	case ttReturn:
		return p.parseReturnStatement(node)
	case ttSwitch:
		return p.parseSwitchStatement(node)
	case ttThrow:
		return p.parseThrowStatement(node)
	case ttTry:
		return p.parseTryStatement(node)
	case ttConst, ttVar:
		if kind == "" {
			kind = p.value
		}
		if context != "" && kind != "var" {
			p.unexpected()
		}
		return p.parseVarStatement(node, kind, false)
	case ttWhile:
		return p.parseWhileStatement(node)
	case ttWith:
		return p.parseWithStatement(node)
	case ttBraceL:
		return p.parseBlock(true, node, false)
	case ttSemi:
		return p.parseEmptyStatement(node)
	case ttExport, ttImport:
		if p.options.ecmaVersion > 10 && starttype == ttImport {
			next := skipWhiteSpace(p.input, p.pos)
			nextCh := p.charCodeAt(next)
			if nextCh == 40 || nextCh == 46 {
				return p.parseExpressionStatement(node, p.parseExpression("", nil))
			}
		}
		if !topLevel {
			p.raise(p.start, "'import' and 'export' may only appear at the top level")
		}
		if !p.inModule {
			p.raise(p.start, "'import' and 'export' may appear only with 'sourceType: module'")
		}
		if starttype == ttImport {
			return p.parseImport(node)
		}
		return p.parseExport(node, exports)
	default:
		if p.isAsyncFunction() {
			if context != "" {
				p.unexpected()
			}
			p.next(false)
			return p.parseFunctionStatement(node, true, context == "")
		}

		usingKind := ""
		if p.isAwaitUsing(false) {
			usingKind = "await using"
		} else if p.isUsing(false) {
			usingKind = "using"
		}
		if usingKind != "" {
			if !p.allowUsing() {
				p.raise(p.start, "Using declaration cannot appear in the top level when source type is `script` or in the bare case statement")
			}
			if context != "" {
				p.raise(p.start, "Using declaration is not allowed in single-statement positions")
			}
			if usingKind == "await using" {
				if !p.canAwait() {
					p.raise(p.start, "Await using cannot appear outside of async function")
				}
				p.next(false)
			}
			p.next(false)
			p.parseVar(node, false, usingKind, false)
			p.semicolon()
			return p.finishNode(node, "VariableDeclaration")
		}

		maybeName := p.value
		expr := p.parseExpression("", nil)
		if starttype == ttName && expr.Type == "Identifier" && p.eat(ttColon) {
			return p.parseLabeledStatement(node, maybeName, expr, context)
		}
		return p.parseExpressionStatement(node, expr)
	}
}

func (p *parser) parseBreakContinueStatement(node *ast.Node, keyword string) *ast.Node {
	isBreak := keyword == "break"
	p.next(false)
	if p.eat(ttSemi) || p.insertSemicolon() {
		node.Label = nil
	} else if p.typ != ttName {
		p.unexpected()
	} else {
		node.Label = p.parseIdent(false)
		p.semicolon()
	}

	i := 0
	for ; i < len(p.labels); i++ {
		lab := p.labels[i]
		if node.Label == nil || lab.name == node.Label.Name {
			if lab.kind != "" && (isBreak || lab.kind == "loop") {
				break
			}
			if node.Label != nil && isBreak {
				break
			}
		}
	}
	if i == len(p.labels) {
		p.raise(node.Start(), "Unsyntactic "+keyword)
	}
	if isBreak {
		return p.finishNode(node, "BreakStatement")
	}
	return p.finishNode(node, "ContinueStatement")
}

func (p *parser) parseDebuggerStatement(node *ast.Node) *ast.Node {
	p.next(false)
	p.semicolon()
	return p.finishNode(node, "DebuggerStatement")
}

func (p *parser) parseDoStatement(node *ast.Node) *ast.Node {
	p.next(false)
	p.labels = append(p.labels, loopLabel)
	node.Body = p.parseStatement("do", false, nil)
	p.labels = p.labels[:len(p.labels)-1]
	p.expect(ttWhile)
	node.Test = p.parseParenExpression()
	if p.options.ecmaVersion >= 6 {
		p.eat(ttSemi)
	} else {
		p.semicolon()
	}
	return p.finishNode(node, "DoWhileStatement")
}

func (p *parser) parseForStatement(node *ast.Node) *ast.Node {
	p.next(false)
	awaitAt := -1
	if p.options.ecmaVersion >= 9 && p.canAwait() && p.eatContextual("await") {
		awaitAt = p.lastTokStart
	}
	p.labels = append(p.labels, loopLabel)
	p.enterScope(0)
	p.expect(ttParenL)
	if p.typ == ttSemi {
		if awaitAt > -1 {
			p.unexpectedAt(awaitAt)
		}
		return p.parseFor(node, nil)
	}
	isLet := p.isLet("")
	if p.typ == ttVar || p.typ == ttConst || isLet {
		init := p.startNode()
		kind := p.value
		if isLet {
			kind = "let"
		}
		p.next(false)
		p.parseVar(init, true, kind, false)
		p.finishNode(init, "VariableDeclaration")
		return p.parseForAfterInit(node, init, awaitAt)
	}
	startsWithLet := p.isContextual("let")
	isForOf := false

	usingKind := ""
	if p.isUsing(true) {
		usingKind = "using"
	} else if p.isAwaitUsing(true) {
		usingKind = "await using"
	}
	if usingKind != "" {
		init := p.startNode()
		p.next(false)
		if usingKind == "await using" {
			if !p.canAwait() {
				p.raise(p.start, "Await using cannot appear outside of async function")
			}
			p.next(false)
		}
		p.parseVar(init, true, usingKind, false)
		p.finishNode(init, "VariableDeclaration")
		return p.parseForAfterInit(node, init, awaitAt)
	}
	containsEsc := p.containsEsc
	refDestructuringErrors := newDestructuringErrors()
	initPos := p.start
	var init *ast.Node
	if awaitAt > -1 {
		init = p.parseExprSubscripts(refDestructuringErrors, "await")
	} else {
		init = p.parseExpression("true", refDestructuringErrors)
	}
	if p.typ == ttIn || func() bool { isForOf = p.options.ecmaVersion >= 6 && p.isContextual("of"); return isForOf }() {
		if awaitAt > -1 {
			if p.typ == ttIn {
				p.unexpectedAt(awaitAt)
			}
			p.setForAwait(node, true)
		} else if isForOf && p.options.ecmaVersion >= 8 {
			if init.Start() == initPos && !containsEsc && init.Type == "Identifier" && init.Name == "async" {
				p.unexpected()
			} else if p.options.ecmaVersion >= 9 {
				p.setForAwait(node, false)
			}
		}
		if startsWithLet && isForOf {
			p.raise(init.Start(), "The left-hand side of a for-of loop may not start with 'let'.")
		}
		p.toAssignable(init, false, refDestructuringErrors)
		p.checkLValPattern(init, bindNone, nil)
		return p.parseForIn(node, init)
	} else {
		p.checkExpressionErrors(refDestructuringErrors, true)
	}
	if awaitAt > -1 {
		p.unexpectedAt(awaitAt)
	}
	return p.parseFor(node, init)
}

func (p *parser) parseForAfterInit(node, init *ast.Node, awaitAt int) *ast.Node {
	if (p.typ == ttIn || p.options.ecmaVersion >= 6 && p.isContextual("of")) && len(init.Declarations) == 1 {
		if p.typ == ttIn {
			if (init.Kind == "using" || init.Kind == "await using") && init.Declarations[0].Init == nil {
				p.raise(p.start, "Using declaration is not allowed in for-in loops")
			}
			if p.options.ecmaVersion >= 9 && awaitAt > -1 {
				p.unexpectedAt(awaitAt)
			}
		} else if p.options.ecmaVersion >= 9 {
			p.setForAwait(node, awaitAt > -1)
		}
		return p.parseForIn(node, init)
	}
	if awaitAt > -1 {
		p.unexpectedAt(awaitAt)
	}
	return p.parseFor(node, init)
}

func (p *parser) parseFunctionStatement(node *ast.Node, isAsync, declarationPosition bool) *ast.Node {
	p.next(false)
	flags := funcStatement
	if !declarationPosition {
		flags |= funcHangingStatement
	}
	return p.parseFunction(node, flags, false, isAsync, "")
}

func (p *parser) parseIfStatement(node *ast.Node) *ast.Node {
	p.next(false)
	node.Test = p.parseParenExpression()
	node.Consequent = p.parseStatement("if", false, nil)
	if p.eat(ttElse) {
		node.Alternate = p.parseStatement("if", false, nil)
	} else {
		node.Alternate = nil
	}
	return p.finishNode(node, "IfStatement")
}

func (p *parser) parseReturnStatement(node *ast.Node) *ast.Node {
	if !p.allowReturn() {
		p.raise(p.start, "'return' outside of function")
	}
	p.next(false)
	if p.eat(ttSemi) || p.insertSemicolon() {
		node.Argument = nil
	} else {
		node.Argument = p.parseExpression("", nil)
		p.semicolon()
	}
	return p.finishNode(node, "ReturnStatement")
}

func (p *parser) parseSwitchStatement(node *ast.Node) *ast.Node {
	p.next(false)
	node.Discriminant = p.parseParenExpression()
	node.Cases = []*ast.Node{}
	p.expect(ttBraceL)
	p.labels = append(p.labels, switchLabel)
	p.enterScope(scopeSwitch)

	var cur *ast.Node
	for sawDefault := false; p.typ != ttBraceR; {
		if p.typ == ttCase || p.typ == ttDefault {
			isCase := p.typ == ttCase
			if cur != nil {
				p.finishNode(cur, "SwitchCase")
			}
			cur = p.startNode()
			node.Cases = append(node.Cases, cur)
			cur.ConsequentList = []*ast.Node{}
			p.next(false)
			if isCase {
				cur.Test = p.parseExpression("", nil)
			} else {
				if sawDefault {
					p.raiseRecoverable(p.lastTokStart, "Multiple default clauses")
				}
				sawDefault = true
				cur.Test = nil
			}
			p.expect(ttColon)
		} else {
			if cur == nil {
				p.unexpected()
			}
			cur.ConsequentList = append(cur.ConsequentList, p.parseStatement("", false, nil))
		}
	}
	p.exitScope()
	if cur != nil {
		p.finishNode(cur, "SwitchCase")
	}
	p.next(false)
	p.labels = p.labels[:len(p.labels)-1]
	return p.finishNode(node, "SwitchStatement")
}

func (p *parser) parseThrowStatement(node *ast.Node) *ast.Node {
	p.next(false)
	if hasLineBreak(p.input, p.lastTokEnd, p.start) {
		p.raise(p.lastTokEnd, "Illegal newline after throw")
	}
	node.Argument = p.parseExpression("", nil)
	p.semicolon()
	return p.finishNode(node, "ThrowStatement")
}

func (p *parser) parseCatchClauseParam() *ast.Node {
	param := p.parseBindingAtom()
	simple := param.Type == "Identifier"
	if simple {
		p.enterScope(scopeSimpleCatch)
		p.checkLValPattern(param, bindSimpleCatch, nil)
	} else {
		p.enterScope(0)
		p.checkLValPattern(param, bindLexical, nil)
	}
	p.expect(ttParenR)
	return param
}

func (p *parser) parseTryStatement(node *ast.Node) *ast.Node {
	p.next(false)
	node.Block = p.parseBlock(true, nil, false)
	node.Handler = nil
	if p.typ == ttCatch {
		clause := p.startNode()
		p.next(false)
		if p.eat(ttParenL) {
			clause.Param = p.parseCatchClauseParam()
		} else {
			if p.options.ecmaVersion < 10 {
				p.unexpected()
			}
			clause.Param = nil
			p.enterScope(0)
		}
		clause.Body = p.parseBlock(false, nil, false)
		p.exitScope()
		node.Handler = p.finishNode(clause, "CatchClause")
	}
	if p.eat(ttFinally) {
		node.Finalizer = p.parseBlock(true, nil, false)
	} else {
		node.Finalizer = nil
	}
	if node.Handler == nil && node.Finalizer == nil {
		p.raise(node.Start(), "Missing catch or finally clause")
	}
	return p.finishNode(node, "TryStatement")
}

func (p *parser) parseVarStatement(node *ast.Node, kind string, allowMissingInitializer bool) *ast.Node {
	p.next(false)
	p.parseVar(node, false, kind, allowMissingInitializer)
	p.semicolon()
	return p.finishNode(node, "VariableDeclaration")
}

func (p *parser) parseWhileStatement(node *ast.Node) *ast.Node {
	p.next(false)
	node.Test = p.parseParenExpression()
	p.labels = append(p.labels, loopLabel)
	node.Body = p.parseStatement("while", false, nil)
	p.labels = p.labels[:len(p.labels)-1]
	return p.finishNode(node, "WhileStatement")
}

func (p *parser) parseWithStatement(node *ast.Node) *ast.Node {
	if p.strict {
		p.raise(p.start, "'with' in strict mode")
	}
	p.next(false)
	node.Object = p.parseParenExpression()
	node.Body = p.parseStatement("with", false, nil)
	return p.finishNode(node, "WithStatement")
}

func (p *parser) parseEmptyStatement(node *ast.Node) *ast.Node {
	p.next(false)
	return p.finishNode(node, "EmptyStatement")
}

func containsLabel(s string) bool {
	for i := 0; i+5 <= len(s); i++ {
		if s[i:i+5] == "label" {
			return true
		}
	}
	return false
}

func (p *parser) parseLabeledStatement(node *ast.Node, maybeName string, expr *ast.Node, context string) *ast.Node {
	for _, l := range p.labels {
		if l.name == maybeName {
			p.raise(expr.Start(), "Label '"+maybeName+"' is already declared")
		}
	}
	kind := ""
	if p.typ.isLoop {
		kind = "loop"
	} else if p.typ == ttSwitch {
		kind = "switch"
	}
	for i := len(p.labels) - 1; i >= 0; i-- {
		l := p.labels[i]
		if l.statementStart == node.Start() {
			l.statementStart = p.start
			l.kind = kind
		} else {
			break
		}
	}
	p.labels = append(p.labels, &label{name: maybeName, kind: kind, statementStart: p.start})
	ctx := "label"
	if context != "" {
		if !containsLabel(context) {
			ctx = context + "label"
		} else {
			ctx = context
		}
	}
	node.Body = p.parseStatement(ctx, false, nil)
	p.labels = p.labels[:len(p.labels)-1]
	node.Label = expr
	return p.finishNode(node, "LabeledStatement")
}

func (p *parser) parseExpressionStatement(node, expr *ast.Node) *ast.Node {
	node.Expression = expr
	p.semicolon()
	return p.finishNode(node, "ExpressionStatement")
}

func (p *parser) parseBlock(createNewLexicalScope bool, node *ast.Node, exitStrict bool) *ast.Node {
	if node == nil {
		node = p.startNode()
	}
	node.BodyList = []*ast.Node{}
	p.expect(ttBraceL)
	if createNewLexicalScope {
		p.enterScope(0)
	}
	for p.typ != ttBraceR {
		stmt := p.parseStatement("", false, nil)
		node.BodyList = append(node.BodyList, stmt)
	}
	if exitStrict {
		p.strict = false
	}
	p.next(false)
	if createNewLexicalScope {
		p.exitScope()
	}
	return p.finishNode(node, "BlockStatement")
}

func (p *parser) parseFor(node, init *ast.Node) *ast.Node {
	node.Init = init
	p.expect(ttSemi)
	if p.typ == ttSemi {
		node.Test = nil
	} else {
		node.Test = p.parseExpression("", nil)
	}
	p.expect(ttSemi)
	if p.typ == ttParenR {
		node.Update = nil
	} else {
		node.Update = p.parseExpression("", nil)
	}
	p.expect(ttParenR)
	node.Body = p.parseStatement("for", false, nil)
	p.exitScope()
	p.labels = p.labels[:len(p.labels)-1]
	return p.finishNode(node, "ForStatement")
}

func (p *parser) parseForIn(node, init *ast.Node) *ast.Node {
	isForIn := p.typ == ttIn
	p.next(false)

	if init.Type == "VariableDeclaration" && init.Declarations[0].Init != nil &&
		(!isForIn || p.options.ecmaVersion < 8 || p.strict || init.Kind != "var" || init.Declarations[0].ID.Type != "Identifier") {
		if isForIn {
			p.raise(init.Start(), "for-in loop variable declaration may not have an initializer")
		}
		p.raise(init.Start(), "for-of loop variable declaration may not have an initializer")
	}
	node.Left = init
	if isForIn {
		node.Right = p.parseExpression("", nil)
	} else {
		node.Right = p.parseMaybeAssign("", nil, nil)
	}
	p.expect(ttParenR)
	node.Body = p.parseStatement("for", false, nil)
	p.exitScope()
	p.labels = p.labels[:len(p.labels)-1]
	if isForIn {
		return p.finishNode(node, "ForInStatement")
	}
	return p.finishNode(node, "ForOfStatement")
}

func (p *parser) parseVar(node *ast.Node, isFor bool, kind string, allowMissingInitializer bool) *ast.Node {
	node.Declarations = []*ast.Node{}
	node.Kind = kind
	forInit := ""
	if isFor {
		forInit = "true"
	}
	for {
		decl := p.startNode()
		p.parseVarID(decl, kind)
		if p.eat(ttEq) {
			decl.Init = p.parseMaybeAssign(forInit, nil, nil)
		} else if !allowMissingInitializer && kind == "const" && !(p.typ == ttIn || p.options.ecmaVersion >= 6 && p.isContextual("of")) {
			p.unexpected()
		} else if !allowMissingInitializer && (kind == "using" || kind == "await using") && p.options.ecmaVersion >= 17 && p.typ != ttIn && !p.isContextual("of") {
			p.raise(p.lastTokEnd, "Missing initializer in "+kind+" declaration")
		} else if !allowMissingInitializer && decl.ID.Type != "Identifier" && !(isFor && (p.typ == ttIn || p.isContextual("of"))) {
			p.raise(p.lastTokEnd, "Complex binding patterns require an initialization value")
		} else {
			decl.Init = nil
		}
		node.Declarations = append(node.Declarations, p.finishNode(decl, "VariableDeclarator"))
		if !p.eat(ttComma) {
			break
		}
	}
	return node
}

func (p *parser) parseVarID(decl *ast.Node, kind string) {
	if kind == "using" || kind == "await using" {
		decl.ID = p.parseIdent(false)
	} else {
		decl.ID = p.parseBindingAtom()
	}
	if kind == "var" {
		p.checkLValPattern(decl.ID, bindVar, nil)
	} else {
		p.checkLValPattern(decl.ID, bindLexical, nil)
	}
}

const (
	funcStatement        = 1
	funcHangingStatement = 2
	funcNullableID       = 4
)

func (p *parser) parseFunction(node *ast.Node, statement int, allowExpressionBody bool, isAsync bool, forInit string) *ast.Node {
	p.initFunction(node)
	if p.options.ecmaVersion >= 9 || p.options.ecmaVersion >= 6 && !isAsync {
		if p.typ == ttStar && statement&funcHangingStatement != 0 {
			p.unexpected()
		}
		node.Generator = p.eat(ttStar)
	}
	if p.options.ecmaVersion >= 8 {
		node.Async = isAsync
	}

	if statement&funcStatement != 0 {
		if statement&funcNullableID != 0 && p.typ != ttName {
			node.ID = nil
		} else {
			node.ID = p.parseIdent(false)
		}
		if node.ID != nil && statement&funcHangingStatement == 0 {
			bt := bindFunction
			if p.strict || node.Generator || node.Async {
				if p.treatFunctionsAsVar() {
					bt = bindVar
				} else {
					bt = bindLexical
				}
			}
			p.checkLValSimple(node.ID, bt, nil)
		}
	}

	oldYieldPos, oldAwaitPos, oldAwaitIdentPos := p.yieldPos, p.awaitPos, p.awaitIdentPos
	p.yieldPos = 0
	p.awaitPos = 0
	p.awaitIdentPos = 0
	p.enterScope(functionFlags(node.Async, node.Generator))

	if statement&funcStatement == 0 {
		if p.typ == ttName {
			node.ID = p.parseIdent(false)
		} else {
			node.ID = nil
		}
	}

	p.parseFunctionParams(node)
	p.parseFunctionBody(node, allowExpressionBody, false, forInit)

	p.yieldPos = oldYieldPos
	p.awaitPos = oldAwaitPos
	p.awaitIdentPos = oldAwaitIdentPos
	if statement&funcStatement != 0 {
		return p.finishNode(node, "FunctionDeclaration")
	}
	return p.finishNode(node, "FunctionExpression")
}

func (p *parser) parseFunctionParams(node *ast.Node) {
	p.expect(ttParenL)
	node.Params = p.parseBindingList(ttParenR, false, p.options.ecmaVersion >= 8, false)
	p.checkYieldAwaitInDefaultParams()
}

// isStatement values for parseClass: acorn passes true, false or "nullableID".
const (
	classExpression = 0
	classStatement  = 1
	classNullableID = 2
)

func (p *parser) parseClass(node *ast.Node, isStatement int) *ast.Node {
	p.next(false)

	oldStrict := p.strict
	p.strict = true

	p.parseClassID(node, isStatement)
	p.parseClassSuper(node)
	privateNameMap := p.enterClassBody()
	classBody := p.startNode()
	hadConstructor := false
	classBody.BodyList = []*ast.Node{}
	p.expect(ttBraceL)
	for p.typ != ttBraceR {
		element := p.parseClassElement(node.SuperClass != nil)
		if element != nil {
			classBody.BodyList = append(classBody.BodyList, element)
			if element.Type == "MethodDefinition" && element.Kind == "constructor" {
				if hadConstructor {
					p.raiseRecoverable(element.Start(), "Duplicate constructor in the same class")
				}
				hadConstructor = true
			} else if element.Key != nil && element.Key.Type == "PrivateIdentifier" && isPrivateNameConflicted(privateNameMap, element) {
				p.raiseRecoverable(element.Key.Start(), "Identifier '#"+element.Key.Name+"' has already been declared")
			}
		}
	}
	p.strict = oldStrict
	p.next(false)
	node.Body = p.finishNode(classBody, "ClassBody")
	p.exitClassBody()
	if isStatement != classExpression {
		return p.finishNode(node, "ClassDeclaration")
	}
	return p.finishNode(node, "ClassExpression")
}

func (p *parser) parseClassElement(constructorAllowsSuper bool) *ast.Node {
	if p.eat(ttSemi) {
		return nil
	}

	ecmaVersion := p.options.ecmaVersion
	node := p.startNode()
	keyName := ""
	isGenerator := false
	isAsync := false
	kind := "method"
	isStatic := false

	if p.eatContextual("static") {
		if ecmaVersion >= 13 && p.eat(ttBraceL) {
			p.parseClassStaticBlock(node)
			return node
		}
		if p.isClassElementNameStart() || p.typ == ttStar {
			isStatic = true
		} else {
			keyName = "static"
		}
	}
	node.Static = isStatic
	if keyName == "" && ecmaVersion >= 8 && p.eatContextual("async") {
		if (p.isClassElementNameStart() || p.typ == ttStar) && !p.canInsertSemicolon() {
			isAsync = true
		} else {
			keyName = "async"
		}
	}
	if keyName == "" && (ecmaVersion >= 9 || !isAsync) && p.eat(ttStar) {
		isGenerator = true
	}
	if keyName == "" && !isAsync && !isGenerator {
		lastValue := p.value
		if p.eatContextual("get") || p.eatContextual("set") {
			if p.isClassElementNameStart() {
				kind = lastValue
			} else {
				keyName = lastValue
			}
		}
	}

	if keyName != "" {
		node.Computed = false
		node.Key = p.startNodeAt(p.lastTokStart, p.lastTokStartLoc)
		node.Key.Name = keyName
		p.finishNode(node.Key, "Identifier")
	} else {
		p.parseClassElementName(node)
	}

	if ecmaVersion < 13 || p.typ == ttParenL || kind != "method" || isGenerator || isAsync {
		isConstructor := !node.Static && checkKeyName(node, "constructor")
		allowsDirectSuper := isConstructor && constructorAllowsSuper
		if isConstructor && kind != "method" {
			p.raise(node.Key.Start(), "Constructor can't have get/set modifier")
		}
		if isConstructor {
			node.Kind = "constructor"
		} else {
			node.Kind = kind
		}
		p.parseClassMethod(node, isGenerator, isAsync, allowsDirectSuper)
	} else {
		p.parseClassField(node)
	}
	return node
}

func (p *parser) isClassElementNameStart() bool {
	return p.typ == ttName || p.typ == ttPrivateID || p.typ == ttNum || p.typ == ttString || p.typ == ttBracketL || p.typ.keyword != ""
}

func (p *parser) parseClassElementName(element *ast.Node) {
	if p.typ == ttPrivateID {
		if p.value == "constructor" {
			p.raise(p.start, "Classes can't have an element named '#constructor'")
		}
		element.Computed = false
		element.Key = p.parsePrivateIdent()
	} else {
		p.parsePropertyName(element)
	}
}

func (p *parser) parseClassMethod(method *ast.Node, isGenerator, isAsync, allowsDirectSuper bool) *ast.Node {
	key := method.Key
	if method.Kind == "constructor" {
		if isGenerator {
			p.raise(key.Start(), "Constructor can't be a generator")
		}
		if isAsync {
			p.raise(key.Start(), "Constructor can't be an async method")
		}
	} else if method.Static && checkKeyName(method, "prototype") {
		p.raise(key.Start(), "Classes may not have a static property named prototype")
	}

	value := p.parseMethod(isGenerator, isAsync, allowsDirectSuper)
	method.Value = value

	if method.Kind == "get" && len(value.Params) != 0 {
		p.raiseRecoverable(value.Start(), "getter should have no params")
	}
	if method.Kind == "set" && len(value.Params) != 1 {
		p.raiseRecoverable(value.Start(), "setter should have exactly one param")
	}
	if method.Kind == "set" && value.Params[0].Type == "RestElement" {
		p.raiseRecoverable(value.Params[0].Start(), "Setter cannot use rest params")
	}
	return p.finishNode(method, "MethodDefinition")
}

func (p *parser) parseClassField(field *ast.Node) *ast.Node {
	if checkKeyName(field, "constructor") {
		p.raise(field.Key.Start(), "Classes can't have a field named 'constructor'")
	} else if field.Static && checkKeyName(field, "prototype") {
		p.raise(field.Key.Start(), "Classes can't have a static field named 'prototype'")
	}

	if p.eat(ttEq) {
		p.enterScope(scopeClassFieldInit | scopeSuper)
		field.Value = p.parseMaybeAssign("", nil, nil)
		p.exitScope()
	} else {
		field.Value = nil
	}
	p.semicolon()
	return p.finishNode(field, "PropertyDefinition")
}

func (p *parser) parseClassStaticBlock(node *ast.Node) *ast.Node {
	node.BodyList = []*ast.Node{}
	oldLabels := p.labels
	p.labels = nil
	p.enterScope(scopeClassStaticBlock | scopeSuper)
	for p.typ != ttBraceR {
		stmt := p.parseStatement("", false, nil)
		node.BodyList = append(node.BodyList, stmt)
	}
	p.next(false)
	p.exitScope()
	p.labels = oldLabels
	return p.finishNode(node, "StaticBlock")
}

func (p *parser) parseClassID(node *ast.Node, isStatement int) {
	if p.typ == ttName {
		node.ID = p.parseIdent(false)
		if isStatement != classExpression {
			p.checkLValSimple(node.ID, bindLexical, nil)
		}
	} else {
		if isStatement == classStatement {
			p.unexpected()
		}
		node.ID = nil
	}
}

func (p *parser) parseClassSuper(node *ast.Node) {
	if p.eat(ttExtends) {
		node.SuperClass = p.parseExprSubscripts(nil, "")
	} else {
		node.SuperClass = nil
	}
}

func (p *parser) enterClassBody() map[string]string {
	element := &privateNames{declared: map[string]string{}}
	p.privateNameStack = append(p.privateNameStack, element)
	return element.declared
}

func (p *parser) exitClassBody() {
	n := len(p.privateNameStack)
	ref := p.privateNameStack[n-1]
	p.privateNameStack = p.privateNameStack[:n-1]
	declared, used := ref.declared, ref.used
	var parent *privateNames
	if n-1 > 0 {
		parent = p.privateNameStack[n-2]
	}
	for _, id := range used {
		if _, ok := declared[id.Name]; !ok {
			if parent != nil {
				parent.used = append(parent.used, id)
			} else {
				p.raiseRecoverable(id.Start(), "Private field '#"+id.Name+"' must be declared in an enclosing class")
			}
		}
	}
}

func isPrivateNameConflicted(privateNameMap map[string]string, element *ast.Node) bool {
	name := element.Key.Name
	curr := privateNameMap[name]

	next := "true"
	if element.Type == "MethodDefinition" && (element.Kind == "get" || element.Kind == "set") {
		if element.Static {
			next = "s" + element.Kind
		} else {
			next = "i" + element.Kind
		}
	}
	if curr == "iget" && next == "iset" || curr == "iset" && next == "iget" || curr == "sget" && next == "sset" || curr == "sset" && next == "sget" {
		privateNameMap[name] = "true"
		return false
	} else if curr == "" {
		privateNameMap[name] = next
		return false
	}
	return true
}

func checkKeyName(node *ast.Node, name string) bool {
	key := node.Key
	return !node.Computed && (key.Type == "Identifier" && key.Name == name || key.Type == "Literal" && key.LitKind == ast.LitString && key.Str == name)
}

func (p *parser) parseExportAllDeclaration(node *ast.Node, exports map[string]bool) *ast.Node {
	if p.options.ecmaVersion >= 11 {
		if p.eatContextual("as") {
			node.Exported = p.parseModuleExportName()
			p.checkExport(exports, exportName(node.Exported), p.lastTokStart)
		} else {
			node.Exported = nil
		}
	}
	p.expectContextual("from")
	if p.typ != ttString {
		p.unexpected()
	}
	node.Source = p.parseExprAtom(nil, "", false)
	if p.options.ecmaVersion >= 16 {
		node.Attributes = p.parseWithClause()
	}
	p.semicolon()
	return p.finishNode(node, "ExportAllDeclaration")
}

// exportName is checkExport's name for a node: an Identifier's name or a Literal's value.
func exportName(n *ast.Node) string {
	if n.Type == "Identifier" {
		return n.Name
	}
	return n.Str
}

func (p *parser) parseExport(node *ast.Node, exports map[string]bool) *ast.Node {
	p.next(false)
	if p.eat(ttStar) {
		return p.parseExportAllDeclaration(node, exports)
	}
	if p.eat(ttDefault) {
		p.checkExport(exports, "default", p.lastTokStart)
		node.Declaration = p.parseExportDefaultDeclaration()
		return p.finishNode(node, "ExportDefaultDeclaration")
	}
	if p.shouldParseExportStatement() {
		node.Declaration = p.parseExportDeclaration(node)
		if node.Declaration.Type == "VariableDeclaration" {
			p.checkVariableExport(exports, node.Declaration.Declarations)
		} else {
			p.checkExport(exports, exportName(node.Declaration.ID), node.Declaration.ID.Start())
		}
		node.Specifiers = []*ast.Node{}
		node.Source = nil
		if p.options.ecmaVersion >= 16 {
			node.Attributes = []*ast.Node{}
		}
	} else {
		node.Declaration = nil
		node.Specifiers = p.parseExportSpecifiers(exports)
		if p.eatContextual("from") {
			if p.typ != ttString {
				p.unexpected()
			}
			node.Source = p.parseExprAtom(nil, "", false)
			if p.options.ecmaVersion >= 16 {
				node.Attributes = p.parseWithClause()
			}
		} else {
			for _, spec := range node.Specifiers {
				p.checkUnreserved(spec.Local)
				p.checkLocalExport(spec.Local)
				if spec.Local.Type == "Literal" {
					p.raise(spec.Local.Start(), "A string literal cannot be used as an exported binding without `from`.")
				}
			}
			node.Source = nil
			if p.options.ecmaVersion >= 16 {
				node.Attributes = []*ast.Node{}
			}
		}
		p.semicolon()
	}
	return p.finishNode(node, "ExportNamedDeclaration")
}

func (p *parser) parseExportDeclaration(node *ast.Node) *ast.Node {
	return p.parseStatement("", false, nil)
}

func (p *parser) parseExportDefaultDeclaration() *ast.Node {
	isAsync := false
	if p.typ == ttFunction || func() bool { isAsync = p.isAsyncFunction(); return isAsync }() {
		fNode := p.startNode()
		p.next(false)
		if isAsync {
			p.next(false)
		}
		return p.parseFunction(fNode, funcStatement|funcNullableID, false, isAsync, "")
	} else if p.typ == ttClass {
		cNode := p.startNode()
		return p.parseClass(cNode, classNullableID)
	}
	declaration := p.parseMaybeAssign("", nil, nil)
	p.semicolon()
	return declaration
}

func (p *parser) checkExport(exports map[string]bool, name string, pos int) {
	if exports == nil {
		return
	}
	if exports[name] {
		p.raiseRecoverable(pos, "Duplicate export '"+name+"'")
	}
	exports[name] = true
}

func (p *parser) checkPatternExport(exports map[string]bool, pat *ast.Node) {
	switch pat.Type {
	case "Identifier":
		p.checkExport(exports, pat.Name, pat.Start())
	case "ObjectPattern":
		for _, prop := range pat.Properties {
			p.checkPatternExport(exports, prop)
		}
	case "ArrayPattern":
		for _, elt := range pat.Elements {
			if elt != nil {
				p.checkPatternExport(exports, elt)
			}
		}
	case "Property":
		p.checkPatternExport(exports, pat.Value)
	case "AssignmentPattern":
		p.checkPatternExport(exports, pat.Left)
	case "RestElement":
		p.checkPatternExport(exports, pat.Argument)
	}
}

func (p *parser) checkVariableExport(exports map[string]bool, decls []*ast.Node) {
	if exports == nil {
		return
	}
	for _, decl := range decls {
		p.checkPatternExport(exports, decl.ID)
	}
}

func (p *parser) shouldParseExportStatement() bool {
	k := p.typ.keyword
	return k == "var" || k == "const" || k == "class" || k == "function" || p.isLet("") || p.isAsyncFunction()
}

func (p *parser) parseExportSpecifier(exports map[string]bool) *ast.Node {
	node := p.startNode()
	node.Local = p.parseModuleExportName()
	if p.eatContextual("as") {
		node.Exported = p.parseModuleExportName()
	} else {
		node.Exported = node.Local
	}
	p.checkExport(exports, exportName(node.Exported), node.Exported.Start())
	return p.finishNode(node, "ExportSpecifier")
}

func (p *parser) parseExportSpecifiers(exports map[string]bool) []*ast.Node {
	nodes := []*ast.Node{}
	first := true
	p.expect(ttBraceL)
	for !p.eat(ttBraceR) {
		if !first {
			p.expect(ttComma)
			if p.afterTrailingComma(ttBraceR, false) {
				break
			}
		} else {
			first = false
		}
		nodes = append(nodes, p.parseExportSpecifier(exports))
	}
	return nodes
}

func (p *parser) parseImport(node *ast.Node) *ast.Node {
	p.next(false)
	if p.typ == ttString {
		node.Specifiers = []*ast.Node{}
		node.Source = p.parseExprAtom(nil, "", false)
	} else {
		node.Specifiers = p.parseImportSpecifiers()
		p.expectContextual("from")
		if p.typ == ttString {
			node.Source = p.parseExprAtom(nil, "", false)
		} else {
			p.unexpected()
		}
	}
	if p.options.ecmaVersion >= 16 {
		node.Attributes = p.parseWithClause()
	}
	p.semicolon()
	return p.finishNode(node, "ImportDeclaration")
}

func (p *parser) parseImportSpecifier() *ast.Node {
	node := p.startNode()
	node.Imported = p.parseModuleExportName()
	if p.eatContextual("as") {
		node.Local = p.parseIdent(false)
	} else {
		p.checkUnreserved(node.Imported)
		node.Local = node.Imported
	}
	p.checkLValSimple(node.Local, bindLexical, nil)
	return p.finishNode(node, "ImportSpecifier")
}

func (p *parser) parseImportDefaultSpecifier() *ast.Node {
	node := p.startNode()
	node.Local = p.parseIdent(false)
	p.checkLValSimple(node.Local, bindLexical, nil)
	return p.finishNode(node, "ImportDefaultSpecifier")
}

func (p *parser) parseImportNamespaceSpecifier() *ast.Node {
	node := p.startNode()
	p.next(false)
	p.expectContextual("as")
	node.Local = p.parseIdent(false)
	p.checkLValSimple(node.Local, bindLexical, nil)
	return p.finishNode(node, "ImportNamespaceSpecifier")
}

func (p *parser) parseImportSpecifiers() []*ast.Node {
	nodes := []*ast.Node{}
	first := true
	if p.typ == ttName {
		nodes = append(nodes, p.parseImportDefaultSpecifier())
		if !p.eat(ttComma) {
			return nodes
		}
	}
	if p.typ == ttStar {
		nodes = append(nodes, p.parseImportNamespaceSpecifier())
		return nodes
	}
	p.expect(ttBraceL)
	for !p.eat(ttBraceR) {
		if !first {
			p.expect(ttComma)
			if p.afterTrailingComma(ttBraceR, false) {
				break
			}
		} else {
			first = false
		}
		nodes = append(nodes, p.parseImportSpecifier())
	}
	return nodes
}

func (p *parser) parseWithClause() []*ast.Node {
	nodes := []*ast.Node{}
	if !p.eat(ttWith) {
		return nodes
	}
	p.expect(ttBraceL)
	attributeKeys := map[string]bool{}
	first := true
	for !p.eat(ttBraceR) {
		if !first {
			p.expect(ttComma)
			if p.afterTrailingComma(ttBraceR, false) {
				break
			}
		} else {
			first = false
		}
		attr := p.parseImportAttribute()
		keyName := exportName(attr.Key)
		if attributeKeys[keyName] {
			p.raiseRecoverable(attr.Key.Start(), "Duplicate attribute key '"+keyName+"'")
		}
		// A plain object: assigning "__proto__" sets the prototype, not an own property.
		if keyName != "__proto__" {
			attributeKeys[keyName] = true
		}
		nodes = append(nodes, attr)
	}
	return nodes
}

func (p *parser) parseImportAttribute() *ast.Node {
	node := p.startNode()
	if p.typ == ttString {
		node.Key = p.parseExprAtom(nil, "", false)
	} else {
		node.Key = p.parseIdent(p.options.allowReserved != reservedNever)
	}
	p.expect(ttColon)
	if p.typ != ttString {
		p.unexpected()
	}
	node.Value = p.parseExprAtom(nil, "", false)
	return p.finishNode(node, "ImportAttribute")
}

func (p *parser) parseModuleExportName() *ast.Node {
	if p.options.ecmaVersion >= 13 && p.typ == ttString {
		stringLiteral := p.parseLiteral()
		if hasLoneSurrogate(stringLiteral.Str) {
			p.raise(stringLiteral.Start(), "An export name cannot include a lone surrogate.")
		}
		return stringLiteral
	}
	return p.parseIdent(true)
}

// hasLoneSurrogate tests a WTF-8 string for a lone surrogate's three-byte form.
func hasLoneSurrogate(s string) bool {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == 0xED && s[i+1] >= 0xA0 {
			return true
		}
	}
	return false
}

func (p *parser) adaptDirectivePrologue(statements []*ast.Node) {
	for i := 0; i < len(statements) && p.isDirectiveCandidate(statements[i]); i++ {
		raw := statements[i].Expression.Raw
		statements[i].Directive = raw[1 : len(raw)-1]
		statements[i].HasDirective = true
	}
}

func (p *parser) isDirectiveCandidate(statement *ast.Node) bool {
	if p.options.ecmaVersion < 5 || statement.Type != "ExpressionStatement" || statement.Expression.Type != "Literal" || statement.Expression.LitKind != ast.LitString {
		return false
	}
	c := p.charCodeAt(statement.Start())
	return c == '"' || c == '\''
}
