// Ports acorn 8.19.0 (acorn/dist/acorn.js): expression.js (checkPropClash, parseExpression down
// to parseExprAtom, templates, objects, functions, arrows, parseIdent, yield and await) with
// acorn-jsx 5.3.2's parseExprAtom override.

package parser

import (
	"eslintgo/ast"
)

type propHashEntry struct{ init, get, set bool }

type propHash struct {
	proto bool
	m     map[string]*propHashEntry
}

func (p *parser) checkPropClash(prop *ast.Node, ph *propHash, r *destructuringErrors) {
	if p.options.ecmaVersion >= 9 && prop.Type == "SpreadElement" {
		return
	}
	if p.options.ecmaVersion >= 6 && (prop.Computed || prop.Method || prop.Shorthand) {
		return
	}
	key := prop.Key
	var name string
	switch key.Type {
	case "Identifier":
		name = key.Name
	case "Literal":
		name = literalToString(key)
	default:
		return
	}
	kind := prop.Kind
	if p.options.ecmaVersion >= 6 {
		if name == "__proto__" && kind == "init" {
			if ph.proto {
				if r != nil {
					if r.doubleProto < 0 {
						r.doubleProto = key.Start()
					}
				} else {
					p.raiseRecoverable(key.Start(), "Redefinition of __proto__ property")
				}
			}
			ph.proto = true
		}
		return
	}
	if ph.m == nil {
		ph.m = map[string]*propHashEntry{}
	}
	other := ph.m[name]
	if other != nil {
		var redefinition bool
		if kind == "init" {
			redefinition = p.strict && other.init || other.get || other.set
		} else {
			redefinition = other.init || kind == "get" && other.get || kind == "set" && other.set
		}
		if redefinition {
			p.raiseRecoverable(key.Start(), "Redefinition of property")
		}
	} else {
		other = &propHashEntry{}
		ph.m[name] = other
	}
	switch kind {
	case "init":
		other.init = true
	case "get":
		other.get = true
	case "set":
		other.set = true
	}
}

// literalToString is String(literal.value).
func literalToString(n *ast.Node) string {
	switch n.LitKind {
	case ast.LitString:
		return n.Str
	case ast.LitNumber:
		return numberToString(n.Num)
	case ast.LitBool:
		if n.Bool {
			return "true"
		}
		return "false"
	case ast.LitNull:
		return "null"
	case ast.LitBigInt:
		return n.Bigint
	case ast.LitRegExp:
		return "/" + n.Regex.Pattern + "/" + n.Regex.Flags
	}
	return ""
}

func (p *parser) parseExpression(forInit string, r *destructuringErrors) *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	expr := p.parseMaybeAssign(forInit, r, nil)
	if p.typ == ttComma {
		node := p.startNodeAt(startPos, startLoc)
		node.Expressions = []*ast.Node{expr}
		for p.eat(ttComma) {
			node.Expressions = append(node.Expressions, p.parseMaybeAssign(forInit, r, nil))
		}
		return p.finishNode(node, "SequenceExpression")
	}
	return expr
}

type afterLeftParseFn func(left *ast.Node, startPos int, startLoc ast.Position) *ast.Node

func (p *parser) parseMaybeAssign(forInit string, r *destructuringErrors, afterLeftParse afterLeftParseFn) *ast.Node {
	if p.isContextual("yield") {
		if p.inGenerator() {
			return p.parseYield(forInit)
		}
		p.exprAllowed = false
	}

	ownDestructuringErrors := false
	oldParenAssign, oldTrailingComma, oldDoubleProto := -1, -1, -1
	if r != nil {
		oldParenAssign = r.parenthesizedAssign
		oldTrailingComma = r.trailingComma
		oldDoubleProto = r.doubleProto
		r.parenthesizedAssign = -1
		r.trailingComma = -1
	} else {
		r = newDestructuringErrors()
		ownDestructuringErrors = true
	}

	startPos, startLoc := p.start, p.startLoc
	if p.typ == ttParenL || p.typ == ttName {
		p.potentialArrowAt = p.start
		p.potentialArrowInForAwait = forInit == "await"
	}
	left := p.parseMaybeConditional(forInit, r)
	if afterLeftParse != nil {
		left = afterLeftParse(left, startPos, startLoc)
	}
	if p.typ.isAssign {
		node := p.startNodeAt(startPos, startLoc)
		node.Operator = p.value
		if p.typ == ttEq {
			left = p.toAssignable(left, false, r)
		}
		if !ownDestructuringErrors {
			r.parenthesizedAssign = -1
			r.trailingComma = -1
			if r.shorthandAssign >= left.Start() {
				r.shorthandAssign = -1
			}
			if r.doubleProto >= left.Start() {
				r.doubleProto = -1
			}
		}
		if p.typ == ttEq {
			p.checkLValPattern(left, bindNone, nil)
		} else {
			p.checkLValSimple(left, bindNone, nil)
		}
		node.Left = left
		p.next(false)
		node.Right = p.parseMaybeAssign(forInit, nil, nil)
		if oldDoubleProto > -1 {
			r.doubleProto = oldDoubleProto
		}
		return p.finishNode(node, "AssignmentExpression")
	} else if ownDestructuringErrors {
		p.checkExpressionErrors(r, true)
	}
	if oldParenAssign > -1 {
		r.parenthesizedAssign = oldParenAssign
	}
	if oldTrailingComma > -1 {
		r.trailingComma = oldTrailingComma
	}
	return left
}

func (p *parser) parseMaybeConditional(forInit string, r *destructuringErrors) *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	expr := p.parseExprOps(forInit, r)
	if p.checkExpressionErrors(r, false) {
		return expr
	}
	if !(expr.Type == "ArrowFunctionExpression" && expr.Start() == startPos) && p.eat(ttQuestion) {
		node := p.startNodeAt(startPos, startLoc)
		node.Test = expr
		node.Consequent = p.parseMaybeAssign("", nil, nil)
		p.expect(ttColon)
		node.Alternate = p.parseMaybeAssign(forInit, nil, nil)
		return p.finishNode(node, "ConditionalExpression")
	}
	return expr
}

func (p *parser) parseExprOps(forInit string, r *destructuringErrors) *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	expr := p.parseMaybeUnary(r, false, false, forInit)
	if p.checkExpressionErrors(r, false) {
		return expr
	}
	if expr.Start() == startPos && expr.Type == "ArrowFunctionExpression" {
		return expr
	}
	return p.parseExprOp(expr, startPos, startLoc, -1, forInit)
}

func (p *parser) parseExprOp(left *ast.Node, leftStartPos int, leftStartLoc ast.Position, minPrec int, forInit string) *ast.Node {
	prec := p.typ.binop
	if prec != 0 && (forInit == "" || p.typ != ttIn) {
		if prec > minPrec {
			logical := p.typ == ttLogicalOR || p.typ == ttLogicalAND
			coalesce := p.typ == ttCoalesce
			if coalesce {
				prec = ttLogicalAND.binop
			}
			op := p.value
			p.next(false)
			startPos, startLoc := p.start, p.startLoc
			right := p.parseExprOp(p.parseMaybeUnary(nil, false, false, forInit), startPos, startLoc, prec, forInit)
			node := p.buildBinary(leftStartPos, leftStartLoc, left, right, op, logical || coalesce)
			if logical && p.typ == ttCoalesce || coalesce && (p.typ == ttLogicalOR || p.typ == ttLogicalAND) {
				p.raiseRecoverable(p.start, "Logical expressions and coalesce expressions cannot be mixed. Wrap either by parentheses")
			}
			return p.parseExprOp(node, leftStartPos, leftStartLoc, minPrec, forInit)
		}
	}
	return left
}

func (p *parser) buildBinary(startPos int, startLoc ast.Position, left, right *ast.Node, op string, logical bool) *ast.Node {
	if right.Type == "PrivateIdentifier" {
		p.raise(right.Start(), "Private identifier can only be left side of binary expression")
	}
	node := p.startNodeAt(startPos, startLoc)
	node.Left = left
	node.Operator = op
	node.Right = right
	if logical {
		return p.finishNode(node, "LogicalExpression")
	}
	return p.finishNode(node, "BinaryExpression")
}

func (p *parser) parseMaybeUnary(r *destructuringErrors, sawUnary, incDec bool, forInit string) *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	var expr *ast.Node
	if p.isContextual("await") && p.canAwait() {
		expr = p.parseAwait(forInit)
		sawUnary = true
	} else if p.typ.prefix {
		node := p.startNode()
		update := p.typ == ttIncDec
		node.Operator = p.value
		node.Prefix = true
		p.next(false)
		node.Argument = p.parseMaybeUnary(nil, true, update, forInit)
		p.checkExpressionErrors(r, true)
		if update {
			p.checkLValSimple(node.Argument, bindNone, nil)
		} else if p.strict && node.Operator == "delete" && isLocalVariableAccess(node.Argument) {
			p.raiseRecoverable(node.Start(), "Deleting local variable in strict mode")
		} else if node.Operator == "delete" && isPrivateFieldAccess(node.Argument) {
			p.raiseRecoverable(node.Start(), "Private fields can not be deleted")
		} else {
			sawUnary = true
		}
		if update {
			expr = p.finishNode(node, "UpdateExpression")
		} else {
			expr = p.finishNode(node, "UnaryExpression")
		}
	} else if !sawUnary && p.typ == ttPrivateID {
		if forInit != "" || len(p.privateNameStack) == 0 {
			p.unexpected()
		}
		expr = p.parsePrivateIdent()
		if p.typ != ttIn {
			p.unexpected()
		}
	} else {
		expr = p.parseExprSubscripts(r, forInit)
		if p.checkExpressionErrors(r, false) {
			return expr
		}
		for p.typ.postfix && !p.canInsertSemicolon() {
			node := p.startNodeAt(startPos, startLoc)
			node.Operator = p.value
			node.Prefix = false
			node.Argument = expr
			p.checkLValSimple(expr, bindNone, nil)
			p.next(false)
			expr = p.finishNode(node, "UpdateExpression")
		}
	}

	if !incDec && !(expr.Type == "ArrowFunctionExpression" && expr.Start() == startPos) && p.eat(ttStarstar) {
		if sawUnary {
			p.unexpectedAt(p.lastTokStart)
		}
		return p.buildBinary(startPos, startLoc, expr, p.parseMaybeUnary(nil, false, false, forInit), "**", false)
	}
	return expr
}

func isLocalVariableAccess(node *ast.Node) bool {
	return node.Type == "Identifier"
}

func isPrivateFieldAccess(node *ast.Node) bool {
	return node.Type == "MemberExpression" && node.Property.Type == "PrivateIdentifier" ||
		node.Type == "ChainExpression" && isPrivateFieldAccess(node.Expression)
}

func (p *parser) parseExprSubscripts(r *destructuringErrors, forInit string) *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	oldDoubleProto, oldShorthandAssign := -1, -1
	if r != nil {
		oldDoubleProto = r.doubleProto
		oldShorthandAssign = r.shorthandAssign
		r.doubleProto = -1
		r.shorthandAssign = -1
	}
	expr := p.parseExprAtom(r, forInit, false)
	if expr.Type == "ArrowFunctionExpression" && !(p.lastTokEnd-p.lastTokStart == 1 && p.charCodeAt(p.lastTokStart) == ')') {
		return expr
	}
	result := p.parseSubscripts(expr, startPos, startLoc, false, forInit)
	if r != nil {
		if result.End() > expr.End() {
			p.checkExpressionErrors(r, true)
			if r.parenthesizedAssign >= result.Start() {
				r.parenthesizedAssign = -1
			}
			if r.parenthesizedBind >= result.Start() {
				r.parenthesizedBind = -1
			}
			if r.trailingComma >= result.Start() {
				r.trailingComma = -1
			}
		}
		if oldDoubleProto > -1 {
			r.doubleProto = oldDoubleProto
		}
		if oldShorthandAssign > -1 {
			r.shorthandAssign = oldShorthandAssign
		}
	}
	return result
}

func (p *parser) parseSubscripts(base *ast.Node, startPos int, startLoc ast.Position, noCalls bool, forInit string) *ast.Node {
	maybeAsyncArrow := p.options.ecmaVersion >= 8 && base.Type == "Identifier" && base.Name == "async" &&
		p.lastTokEnd == base.End() && !p.canInsertSemicolon() && base.End()-base.Start() == 5 &&
		p.potentialArrowAt == base.Start()
	optionalChained := false

	for {
		element := p.parseSubscript(base, startPos, startLoc, noCalls, maybeAsyncArrow, optionalChained, forInit)

		if element.Optional {
			optionalChained = true
		}
		if element.End() == base.End() || element.Type == "ArrowFunctionExpression" {
			if optionalChained {
				chainNode := p.startNodeAt(startPos, startLoc)
				chainNode.Expression = element
				element = p.finishNode(chainNode, "ChainExpression")
			}
			return element
		}
		base = element
		maybeAsyncArrow = false
	}
}

func (p *parser) shouldParseAsyncArrow() bool {
	return !p.canInsertSemicolon() && p.eat(ttArrow)
}

func (p *parser) parseSubscriptAsyncArrow(startPos int, startLoc ast.Position, exprList []*ast.Node, forInit string) *ast.Node {
	return p.parseArrowExpression(p.startNodeAt(startPos, startLoc), exprList, true, forInit)
}

func (p *parser) parseSubscript(base *ast.Node, startPos int, startLoc ast.Position, noCalls, maybeAsyncArrow, optionalChained bool, forInit string) *ast.Node {
	optionalSupported := p.options.ecmaVersion >= 11
	optional := optionalSupported && p.eat(ttQuestionDot)
	if noCalls && optional {
		p.raise(p.lastTokStart, "Optional chaining cannot appear in the callee of new expressions")
	}

	computed := p.eat(ttBracketL)
	if computed || optional && p.typ != ttParenL && p.typ != ttBackQuote || p.eat(ttDot) {
		node := p.startNodeAt(startPos, startLoc)
		node.Object = base
		if computed {
			node.Property = p.parseExpression("", nil)
			p.expect(ttBracketR)
		} else if p.typ == ttPrivateID && base.Type != "Super" {
			node.Property = p.parsePrivateIdent()
		} else {
			node.Property = p.parseIdent(p.options.allowReserved != reservedNever)
		}
		node.Computed = computed
		if optionalSupported {
			node.Optional = optional
		}
		base = p.finishNode(node, "MemberExpression")
	} else if !noCalls && p.eat(ttParenL) {
		r := newDestructuringErrors()
		oldYieldPos, oldAwaitPos, oldAwaitIdentPos := p.yieldPos, p.awaitPos, p.awaitIdentPos
		p.yieldPos = 0
		p.awaitPos = 0
		p.awaitIdentPos = 0
		exprList := p.parseExprList(ttParenR, p.options.ecmaVersion >= 8, false, r)
		if maybeAsyncArrow && !optional && p.shouldParseAsyncArrow() {
			p.checkPatternErrors(r, false)
			p.checkYieldAwaitInDefaultParams()
			if p.awaitIdentPos > 0 {
				p.raise(p.awaitIdentPos, "Cannot use 'await' as identifier inside an async function")
			}
			p.yieldPos = oldYieldPos
			p.awaitPos = oldAwaitPos
			p.awaitIdentPos = oldAwaitIdentPos
			return p.parseSubscriptAsyncArrow(startPos, startLoc, exprList, forInit)
		}
		p.checkExpressionErrors(r, true)
		if oldYieldPos != 0 {
			p.yieldPos = oldYieldPos
		}
		if oldAwaitPos != 0 {
			p.awaitPos = oldAwaitPos
		}
		if oldAwaitIdentPos != 0 {
			p.awaitIdentPos = oldAwaitIdentPos
		}
		node := p.startNodeAt(startPos, startLoc)
		node.Callee = base
		node.Arguments = exprList
		if optionalSupported {
			node.Optional = optional
		}
		base = p.finishNode(node, "CallExpression")
	} else if p.typ == ttBackQuote {
		if optional || optionalChained {
			p.raise(p.start, "Optional chaining cannot appear in the tag of tagged template expressions")
		}
		node := p.startNodeAt(startPos, startLoc)
		node.Tag = base
		node.Quasi = p.parseTemplate(true)
		base = p.finishNode(node, "TaggedTemplateExpression")
	}
	return base
}

func (p *parser) parseExprAtom(r *destructuringErrors, forInit string, forNew bool) *ast.Node {
	if p.jsx {
		if p.typ == ttJsxText {
			return p.jsxParseText()
		} else if p.typ == ttJsxTagStart {
			return p.jsxParseElement()
		}
	}
	if p.typ == ttSlash {
		p.readRegexp()
	}

	var node *ast.Node
	canBeArrow := p.potentialArrowAt == p.start
	switch p.typ {
	case ttSuper:
		if !p.allowSuper() {
			p.raise(p.start, "'super' keyword outside a method")
		}
		node = p.startNode()
		p.next(false)
		if p.typ == ttParenL && !p.allowDirectSuper() {
			p.raise(node.Start(), "super() call outside constructor of a subclass")
		}
		if p.typ != ttDot && p.typ != ttBracketL && p.typ != ttParenL {
			p.unexpected()
		}
		return p.finishNode(node, "Super")

	case ttThis:
		node = p.startNode()
		p.next(false)
		return p.finishNode(node, "ThisExpression")

	case ttName:
		startPos, startLoc, containsEsc := p.start, p.startLoc, p.containsEsc
		id := p.parseIdent(false)
		if p.options.ecmaVersion >= 8 && !containsEsc && id.Name == "async" && !p.canInsertSemicolon() && p.eat(ttFunction) {
			p.overrideContext(ctxFExpr)
			return p.parseFunction(p.startNodeAt(startPos, startLoc), 0, false, true, forInit)
		}
		if canBeArrow && !p.canInsertSemicolon() {
			if p.eat(ttArrow) {
				return p.parseArrowExpression(p.startNodeAt(startPos, startLoc), []*ast.Node{id}, false, forInit)
			}
			if p.options.ecmaVersion >= 8 && id.Name == "async" && p.typ == ttName && !containsEsc &&
				(!p.potentialArrowInForAwait || p.value != "of" || p.containsEsc) {
				id = p.parseIdent(false)
				if p.canInsertSemicolon() || !p.eat(ttArrow) {
					p.unexpected()
				}
				return p.parseArrowExpression(p.startNodeAt(startPos, startLoc), []*ast.Node{id}, true, forInit)
			}
		}
		return id

	case ttRegexp:
		rv := p.regex
		node = p.parseLiteral()
		node.LitKind = ast.LitRegExp
		node.Regex = &ast.Regex{Pattern: rv.pattern, Flags: rv.flags}
		node.RegexValueNull = regexValueNull(rv)
		return node

	case ttNum, ttString:
		return p.parseLiteral()

	case ttNull, ttTrue, ttFalse:
		node = p.startNode()
		if p.typ == ttNull {
			node.LitKind = ast.LitNull
		} else {
			node.LitKind = ast.LitBool
			node.Bool = p.typ == ttTrue
		}
		node.Raw = p.typ.keyword
		p.next(false)
		return p.finishNode(node, "Literal")

	case ttParenL:
		start := p.start
		expr := p.parseParenAndDistinguishExpression(canBeArrow, forInit)
		if r != nil {
			if r.parenthesizedAssign < 0 && !p.isSimpleAssignTarget(expr) {
				r.parenthesizedAssign = start
			}
			if r.parenthesizedBind < 0 {
				r.parenthesizedBind = start
			}
		}
		return expr

	case ttBracketL:
		node = p.startNode()
		p.next(false)
		node.Elements = p.parseExprList(ttBracketR, true, true, r)
		return p.finishNode(node, "ArrayExpression")

	case ttBraceL:
		p.overrideContext(ctxBExpr)
		return p.parseObj(false, r)

	case ttFunction:
		node = p.startNode()
		p.next(false)
		return p.parseFunction(node, 0, false, false, "")

	case ttClass:
		return p.parseClass(p.startNode(), classExpression)

	case ttNew:
		return p.parseNew()

	case ttBackQuote:
		return p.parseTemplate(false)

	case ttImport:
		if p.options.ecmaVersion >= 11 {
			return p.parseExprImport(forNew)
		}
		p.unexpected()
	}
	p.unexpected()
	return nil
}

func (p *parser) parseExprImport(forNew bool) *ast.Node {
	node := p.startNode()
	if p.containsEsc {
		p.raiseRecoverable(p.start, "Escape sequence in keyword import")
	}
	p.next(false)

	if p.typ == ttParenL && !forNew {
		return p.parseDynamicImport(node)
	} else if p.typ == ttDot {
		meta := p.startNodeAt(node.Start(), node.Loc.Start)
		meta.Name = "import"
		node.Meta = p.finishNode(meta, "Identifier")
		return p.parseImportMeta(node)
	}
	p.unexpected()
	return nil
}

func (p *parser) parseDynamicImport(node *ast.Node) *ast.Node {
	p.next(false)
	node.Source = p.parseMaybeAssign("", nil, nil)

	if p.options.ecmaVersion >= 16 {
		if !p.eat(ttParenR) {
			p.expect(ttComma)
			if !p.afterTrailingComma(ttParenR, false) {
				node.Options = p.parseMaybeAssign("", nil, nil)
				if !p.eat(ttParenR) {
					p.expect(ttComma)
					if !p.afterTrailingComma(ttParenR, false) {
						p.unexpected()
					}
				}
			} else {
				node.Options = nil
			}
		} else {
			node.Options = nil
		}
	} else {
		if !p.eat(ttParenR) {
			errorPos := p.start
			if p.eat(ttComma) && p.eat(ttParenR) {
				p.raiseRecoverable(errorPos, "Trailing comma is not allowed in import()")
			} else {
				p.unexpectedAt(errorPos)
			}
		}
	}
	return p.finishNode(node, "ImportExpression")
}

func (p *parser) parseImportMeta(node *ast.Node) *ast.Node {
	p.next(false)
	containsEsc := p.containsEsc
	node.Property = p.parseIdent(true)
	if node.Property.Name != "meta" {
		p.raiseRecoverable(node.Property.Start(), "The only valid meta property for import is 'import.meta'")
	}
	if containsEsc {
		p.raiseRecoverable(node.Start(), "'import.meta' must not contain escaped characters")
	}
	if p.options.sourceType != "module" {
		p.raiseRecoverable(node.Start(), "Cannot use 'import.meta' outside a module")
	}
	return p.finishNode(node, "MetaProperty")
}

// parseLiteral is acorn's parseLiteral(this.value) for num, string, regexp and JSX text tokens.
func (p *parser) parseLiteral() *ast.Node {
	node := p.startNode()
	switch p.typ {
	case ttNum:
		if p.isBig {
			node.LitKind = ast.LitBigInt
			node.Bigint = p.bigValue
		} else {
			node.LitKind = ast.LitNumber
			node.Num = p.numValue
		}
	case ttRegexp:
	default:
		node.LitKind = ast.LitString
		node.Str = p.value
	}
	node.Raw = p.slice(p.start, p.end)
	p.next(false)
	return p.finishNode(node, "Literal")
}

func (p *parser) parseParenExpression() *ast.Node {
	p.expect(ttParenL)
	val := p.parseExpression("", nil)
	p.expect(ttParenR)
	return val
}

func (p *parser) shouldParseArrow(exprList []*ast.Node) bool {
	return !p.canInsertSemicolon()
}

func (p *parser) parseParenAndDistinguishExpression(canBeArrow bool, forInit string) *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	var val *ast.Node
	allowTrailingComma := p.options.ecmaVersion >= 8
	if p.options.ecmaVersion >= 6 {
		p.next(false)

		innerStartPos, innerStartLoc := p.start, p.startLoc
		exprList := []*ast.Node{}
		first, lastIsComma := true, false
		r := newDestructuringErrors()
		oldYieldPos, oldAwaitPos := p.yieldPos, p.awaitPos
		spreadStart := 0
		p.yieldPos = 0
		p.awaitPos = 0
		for p.typ != ttParenR {
			if first {
				first = false
			} else {
				p.expect(ttComma)
			}
			if allowTrailingComma && p.afterTrailingComma(ttParenR, true) {
				lastIsComma = true
				break
			} else if p.typ == ttEllipsis {
				spreadStart = p.start
				exprList = append(exprList, p.parseParenItem(p.parseRestBinding()))
				if p.typ == ttComma {
					p.raiseRecoverable(p.start, "Comma is not permitted after the rest element")
				}
				break
			} else {
				exprList = append(exprList, p.parseMaybeAssign("", r, p.parseParenItemAfter))
			}
		}
		innerEndPos, innerEndLoc := p.lastTokEnd, p.lastTokEndLoc
		p.expect(ttParenR)

		if canBeArrow && p.shouldParseArrow(exprList) && p.eat(ttArrow) {
			p.checkPatternErrors(r, false)
			p.checkYieldAwaitInDefaultParams()
			p.yieldPos = oldYieldPos
			p.awaitPos = oldAwaitPos
			return p.parseParenArrowList(startPos, startLoc, exprList, forInit)
		}

		if len(exprList) == 0 || lastIsComma {
			p.unexpectedAt(p.lastTokStart)
		}
		if spreadStart != 0 {
			p.unexpectedAt(spreadStart)
		}
		p.checkExpressionErrors(r, true)
		if oldYieldPos != 0 {
			p.yieldPos = oldYieldPos
		}
		if oldAwaitPos != 0 {
			p.awaitPos = oldAwaitPos
		}

		if len(exprList) > 1 {
			val = p.startNodeAt(innerStartPos, innerStartLoc)
			val.Expressions = exprList
			p.finishNodeAt(val, "SequenceExpression", innerEndPos, innerEndLoc)
		} else {
			val = exprList[0]
		}
	} else {
		val = p.parseParenExpression()
	}
	return val
}

func (p *parser) parseParenItem(item *ast.Node) *ast.Node { return item }

func (p *parser) parseParenItemAfter(item *ast.Node, _ int, _ ast.Position) *ast.Node { return item }

func (p *parser) parseParenArrowList(startPos int, startLoc ast.Position, exprList []*ast.Node, forInit string) *ast.Node {
	return p.parseArrowExpression(p.startNodeAt(startPos, startLoc), exprList, false, forInit)
}

func (p *parser) parseNew() *ast.Node {
	if p.containsEsc {
		p.raiseRecoverable(p.start, "Escape sequence in keyword new")
	}
	node := p.startNode()
	p.next(false)
	if p.options.ecmaVersion >= 6 && p.typ == ttDot {
		meta := p.startNodeAt(node.Start(), node.Loc.Start)
		meta.Name = "new"
		node.Meta = p.finishNode(meta, "Identifier")
		p.next(false)
		containsEsc := p.containsEsc
		node.Property = p.parseIdent(true)
		if node.Property.Name != "target" {
			p.raiseRecoverable(node.Property.Start(), "The only valid meta property for new is 'new.target'")
		}
		if containsEsc {
			p.raiseRecoverable(node.Start(), "'new.target' must not contain escaped characters")
		}
		if !p.allowNewDotTarget() {
			p.raiseRecoverable(node.Start(), "'new.target' can only be used in functions and class static block")
		}
		return p.finishNode(node, "MetaProperty")
	}
	startPos, startLoc := p.start, p.startLoc
	node.Callee = p.parseSubscripts(p.parseExprAtom(nil, "", true), startPos, startLoc, true, "")
	if node.Callee.Type == "Super" {
		p.raiseRecoverable(startPos, "Invalid use of 'super'")
	}
	if p.eat(ttParenL) {
		node.Arguments = p.parseExprList(ttParenR, p.options.ecmaVersion >= 8, false, nil)
	} else {
		node.Arguments = []*ast.Node{}
	}
	return p.finishNode(node, "NewExpression")
}

// normalizeCRLF is value.replace(/\r\n?/g, "\n").
func normalizeCRLF(s string) string {
	if !containsByte(s, '\r') {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' {
			out = append(out, '\n')
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			continue
		}
		out = append(out, s[i])
	}
	return string(out)
}

func (p *parser) parseTemplateElement(isTagged bool) *ast.Node {
	elem := p.startNode()
	if p.typ == ttInvalidTemplate {
		if !isTagged {
			p.raiseRecoverable(p.start, "Bad escape sequence in untagged template literal")
		}
		elem.Raw = normalizeCRLF(p.value)
		elem.CookedNull = true
	} else {
		elem.Raw = normalizeCRLF(p.slice(p.start, p.end))
		elem.Cooked = p.value
	}
	p.next(false)
	elem.Tail = p.typ == ttBackQuote
	return p.finishNode(elem, "TemplateElement")
}

func (p *parser) parseTemplate(isTagged bool) *ast.Node {
	node := p.startNode()
	p.next(false)
	node.Expressions = []*ast.Node{}
	curElt := p.parseTemplateElement(isTagged)
	node.Quasis = []*ast.Node{curElt}
	for !curElt.Tail {
		if p.typ == ttEOF {
			p.raise(p.pos, "Unterminated template literal")
		}
		p.expect(ttDollarBraceL)
		node.Expressions = append(node.Expressions, p.parseExpression("", nil))
		p.expect(ttBraceR)
		curElt = p.parseTemplateElement(isTagged)
		node.Quasis = append(node.Quasis, curElt)
	}
	p.next(false)
	return p.finishNode(node, "TemplateLiteral")
}

func (p *parser) isAsyncProp(prop *ast.Node) bool {
	return !prop.Computed && prop.Key.Type == "Identifier" && prop.Key.Name == "async" &&
		(p.typ == ttName || p.typ == ttNum || p.typ == ttString || p.typ == ttBracketL || p.typ.keyword != "" || p.options.ecmaVersion >= 9 && p.typ == ttStar) &&
		!hasLineBreak(p.input, p.lastTokEnd, p.start)
}

func (p *parser) parseObj(isPattern bool, r *destructuringErrors) *ast.Node {
	node := p.startNode()
	first := true
	ph := &propHash{}
	node.Properties = []*ast.Node{}
	p.next(false)
	for !p.eat(ttBraceR) {
		if !first {
			p.expect(ttComma)
			if p.options.ecmaVersion >= 5 && p.afterTrailingComma(ttBraceR, false) {
				break
			}
		} else {
			first = false
		}
		prop := p.parseProperty(isPattern, r)
		if !isPattern {
			p.checkPropClash(prop, ph, r)
		}
		node.Properties = append(node.Properties, prop)
	}
	if isPattern {
		return p.finishNode(node, "ObjectPattern")
	}
	return p.finishNode(node, "ObjectExpression")
}

func (p *parser) parseProperty(isPattern bool, r *destructuringErrors) *ast.Node {
	prop := p.startNode()
	var isGenerator, isAsync bool
	startPos, startLoc := 0, ast.Position{}
	if p.options.ecmaVersion >= 9 && p.eat(ttEllipsis) {
		if isPattern {
			prop.Argument = p.parseIdent(false)
			if p.typ == ttComma {
				p.raiseRecoverable(p.start, "Comma is not permitted after the rest element")
			}
			return p.finishNode(prop, "RestElement")
		}
		prop.Argument = p.parseMaybeAssign("", r, nil)
		if p.typ == ttComma && r != nil && r.trailingComma < 0 {
			r.trailingComma = p.start
		}
		return p.finishNode(prop, "SpreadElement")
	}
	if p.options.ecmaVersion >= 6 {
		prop.Method = false
		prop.Shorthand = false
		if isPattern || r != nil {
			startPos = p.start
			startLoc = p.startLoc
		}
		if !isPattern {
			isGenerator = p.eat(ttStar)
		}
	}
	containsEsc := p.containsEsc
	p.parsePropertyName(prop)
	if !isPattern && !containsEsc && p.options.ecmaVersion >= 8 && !isGenerator && p.isAsyncProp(prop) {
		isAsync = true
		isGenerator = p.options.ecmaVersion >= 9 && p.eat(ttStar)
		p.parsePropertyName(prop)
	} else {
		isAsync = false
	}
	p.parsePropertyValue(prop, isPattern, isGenerator, isAsync, startPos, startLoc, r, containsEsc)
	return p.finishNode(prop, "Property")
}

func (p *parser) parseGetterSetter(prop *ast.Node) {
	kind := prop.Key.Name
	p.parsePropertyName(prop)
	prop.Value = p.parseMethod(false, false, false)
	prop.Kind = kind
	paramCount := 1
	if prop.Kind == "get" {
		paramCount = 0
	}
	if len(prop.Value.Params) != paramCount {
		start := prop.Value.Start()
		if prop.Kind == "get" {
			p.raiseRecoverable(start, "getter should have no params")
		} else {
			p.raiseRecoverable(start, "setter should have exactly one param")
		}
	} else {
		if prop.Kind == "set" && prop.Value.Params[0].Type == "RestElement" {
			p.raiseRecoverable(prop.Value.Params[0].Start(), "Setter cannot use rest params")
		}
	}
}

func (p *parser) parsePropertyValue(prop *ast.Node, isPattern, isGenerator, isAsync bool, startPos int, startLoc ast.Position, r *destructuringErrors, containsEsc bool) {
	if (isGenerator || isAsync) && p.typ == ttColon {
		p.unexpected()
	}

	if p.eat(ttColon) {
		if isPattern {
			prop.Value = p.parseMaybeDefault(p.start, p.startLoc, nil)
		} else {
			prop.Value = p.parseMaybeAssign("", r, nil)
		}
		prop.Kind = "init"
	} else if p.options.ecmaVersion >= 6 && p.typ == ttParenL {
		if isPattern {
			p.unexpected()
		}
		prop.Method = true
		prop.Value = p.parseMethod(isGenerator, isAsync, false)
		prop.Kind = "init"
	} else if !isPattern && !containsEsc &&
		p.options.ecmaVersion >= 5 && !prop.Computed && prop.Key.Type == "Identifier" &&
		(prop.Key.Name == "get" || prop.Key.Name == "set") &&
		(p.typ != ttComma && p.typ != ttBraceR && p.typ != ttEq) {
		if isGenerator || isAsync {
			p.unexpected()
		}
		p.parseGetterSetter(prop)
	} else if p.options.ecmaVersion >= 6 && !prop.Computed && prop.Key.Type == "Identifier" {
		if isGenerator || isAsync {
			p.unexpected()
		}
		p.checkUnreserved(prop.Key)
		if prop.Key.Name == "await" && p.awaitIdentPos == 0 {
			p.awaitIdentPos = startPos
		}
		if isPattern {
			prop.Value = p.parseMaybeDefault(startPos, startLoc, p.copyNode(prop.Key))
		} else if p.typ == ttEq && r != nil {
			if r.shorthandAssign < 0 {
				r.shorthandAssign = p.start
			}
			prop.Value = p.parseMaybeDefault(startPos, startLoc, p.copyNode(prop.Key))
		} else {
			prop.Value = p.copyNode(prop.Key)
		}
		prop.Kind = "init"
		prop.Shorthand = true
	} else {
		p.unexpected()
	}
}

func (p *parser) parsePropertyName(prop *ast.Node) *ast.Node {
	if p.options.ecmaVersion >= 6 {
		if p.eat(ttBracketL) {
			prop.Computed = true
			prop.Key = p.parseMaybeAssign("", nil, nil)
			p.expect(ttBracketR)
			return prop.Key
		}
		prop.Computed = false
	}
	if p.typ == ttNum || p.typ == ttString {
		prop.Key = p.parseExprAtom(nil, "", false)
	} else {
		prop.Key = p.parseIdent(p.options.allowReserved != reservedNever)
	}
	return prop.Key
}

func (p *parser) initFunction(node *ast.Node) {
	node.ID = nil
	if p.options.ecmaVersion >= 6 {
		node.Generator = false
		node.ExpressionBody = false
	}
	if p.options.ecmaVersion >= 8 {
		node.Async = false
	}
}

func (p *parser) parseMethod(isGenerator, isAsync, allowDirectSuper bool) *ast.Node {
	node := p.startNode()
	oldYieldPos, oldAwaitPos, oldAwaitIdentPos := p.yieldPos, p.awaitPos, p.awaitIdentPos

	p.initFunction(node)
	if p.options.ecmaVersion >= 6 {
		node.Generator = isGenerator
	}
	if p.options.ecmaVersion >= 8 {
		node.Async = isAsync
	}

	p.yieldPos = 0
	p.awaitPos = 0
	p.awaitIdentPos = 0
	flags := functionFlags(isAsync, node.Generator) | scopeSuper
	if allowDirectSuper {
		flags |= scopeDirectSuper
	}
	p.enterScope(flags)

	p.expect(ttParenL)
	node.Params = p.parseBindingList(ttParenR, false, p.options.ecmaVersion >= 8, false)
	p.checkYieldAwaitInDefaultParams()
	p.parseFunctionBody(node, false, true, "")

	p.yieldPos = oldYieldPos
	p.awaitPos = oldAwaitPos
	p.awaitIdentPos = oldAwaitIdentPos
	return p.finishNode(node, "FunctionExpression")
}

func (p *parser) parseArrowExpression(node *ast.Node, params []*ast.Node, isAsync bool, forInit string) *ast.Node {
	oldYieldPos, oldAwaitPos, oldAwaitIdentPos := p.yieldPos, p.awaitPos, p.awaitIdentPos

	p.enterScope(functionFlags(isAsync, false) | scopeArrow)
	p.initFunction(node)
	if p.options.ecmaVersion >= 8 {
		node.Async = isAsync
	}

	p.yieldPos = 0
	p.awaitPos = 0
	p.awaitIdentPos = 0

	node.Params = p.toAssignableList(params, true)
	p.parseFunctionBody(node, true, false, forInit)

	p.yieldPos = oldYieldPos
	p.awaitPos = oldAwaitPos
	p.awaitIdentPos = oldAwaitIdentPos
	return p.finishNode(node, "ArrowFunctionExpression")
}

func (p *parser) parseFunctionBody(node *ast.Node, isArrowFunction, isMethod bool, forInit string) {
	isExpression := isArrowFunction && p.typ != ttBraceL
	oldStrict := p.strict
	useStrict := false

	if isExpression {
		node.Body = p.parseMaybeAssign(forInit, nil, nil)
		node.ExpressionBody = true
		p.checkParams(node, false)
	} else {
		nonSimple := p.options.ecmaVersion >= 7 && !p.isSimpleParamList(node.Params)
		if !oldStrict || nonSimple {
			useStrict = p.strictDirective(p.end)
			if useStrict && nonSimple {
				p.raiseRecoverable(node.Start(), "Illegal 'use strict' directive in function with non-simple parameter list")
			}
		}
		oldLabels := p.labels
		p.labels = nil
		if useStrict {
			p.strict = true
		}

		p.checkParams(node, !oldStrict && !useStrict && !isArrowFunction && !isMethod && p.isSimpleParamList(node.Params))
		if p.strict && node.ID != nil {
			p.checkLValSimple(node.ID, bindOutside, nil)
		}
		node.Body = p.parseBlock(false, nil, useStrict && !oldStrict)
		node.ExpressionBody = false
		p.adaptDirectivePrologue(node.Body.BodyList)
		p.labels = oldLabels
	}
	p.exitScope()
}

func (p *parser) isSimpleParamList(params []*ast.Node) bool {
	for _, param := range params {
		if param.Type != "Identifier" {
			return false
		}
	}
	return true
}

func (p *parser) checkParams(node *ast.Node, allowDuplicates bool) {
	var nameHash map[string]bool
	if !allowDuplicates {
		nameHash = map[string]bool{}
	}
	for _, param := range node.Params {
		p.checkLValInnerPattern(param, bindVar, nameHash)
	}
}

func (p *parser) parseExprList(close *tokenType, allowTrailingComma, allowEmpty bool, r *destructuringErrors) []*ast.Node {
	elts := []*ast.Node{}
	first := true
	for !p.eat(close) {
		if !first {
			p.expect(ttComma)
			if allowTrailingComma && p.afterTrailingComma(close, false) {
				break
			}
		} else {
			first = false
		}

		var elt *ast.Node
		if allowEmpty && p.typ == ttComma {
			elt = nil
		} else if p.typ == ttEllipsis {
			elt = p.parseSpread(r)
			if r != nil && p.typ == ttComma && r.trailingComma < 0 {
				r.trailingComma = p.start
			}
		} else {
			elt = p.parseMaybeAssign("", r, nil)
		}
		elts = append(elts, elt)
	}
	return elts
}

func (p *parser) checkUnreserved(ref *ast.Node) {
	start, end, name := ref.Start(), ref.End(), ref.Name
	if p.inGenerator() && name == "yield" {
		p.raiseRecoverable(start, "Cannot use 'yield' as identifier inside a generator")
	}
	if p.inAsync() && name == "await" {
		p.raiseRecoverable(start, "Cannot use 'await' as identifier inside an async function")
	}
	if p.currentThisScope().flags&scopeVar == 0 && name == "arguments" {
		p.raiseRecoverable(start, "Cannot use 'arguments' in class field initializer")
	}
	if p.inClassStaticBlock() && (name == "arguments" || name == "await") {
		p.raise(start, "Cannot use "+name+" in class static initialization block")
	}
	if p.keywords[name] {
		p.raise(start, "Unexpected keyword '"+name+"'")
	}
	if p.options.ecmaVersion < 6 {
		for i := start; i < end && i < len(p.input); i++ {
			if p.input[i] == '\\' {
				return
			}
		}
	}
	re := p.reservedWords
	if p.strict {
		re = p.reservedWordsStrict
	}
	if re[name] {
		if !p.inAsync() && name == "await" {
			p.raiseRecoverable(start, "Cannot use keyword 'await' outside an async function")
		}
		p.raiseRecoverable(start, "The keyword '"+name+"' is reserved")
	}
}

func (p *parser) parseIdent(liberal bool) *ast.Node {
	node := p.parseIdentNode()
	p.next(liberal)
	p.finishNode(node, "Identifier")
	if !liberal {
		p.checkUnreserved(node)
		if node.Name == "await" && p.awaitIdentPos == 0 {
			p.awaitIdentPos = node.Start()
		}
	}
	return node
}

func (p *parser) parseIdentNode() *ast.Node {
	node := p.startNode()
	if p.typ == ttName {
		node.Name = p.value
	} else if p.typ.keyword != "" {
		node.Name = p.typ.keyword
		if (node.Name == "class" || node.Name == "function") &&
			(p.lastTokEnd != p.lastTokStart+1 || p.charCodeAt(p.lastTokStart) != 46) {
			p.popContext()
		}
		p.typ = ttName
	} else {
		p.unexpected()
	}
	return node
}

func (p *parser) parsePrivateIdent() *ast.Node {
	node := p.startNode()
	if p.typ == ttPrivateID {
		node.Name = p.value
	} else {
		p.unexpected()
	}
	p.next(false)
	p.finishNode(node, "PrivateIdentifier")

	if len(p.privateNameStack) == 0 {
		p.raise(node.Start(), "Private field '#"+node.Name+"' must be declared in an enclosing class")
	} else {
		top := p.privateNameStack[len(p.privateNameStack)-1]
		top.used = append(top.used, node)
	}
	return node
}

func (p *parser) parseYield(forInit string) *ast.Node {
	if p.yieldPos == 0 {
		p.yieldPos = p.start
	}
	node := p.startNode()
	p.next(false)
	if p.typ == ttSemi || p.canInsertSemicolon() || p.typ != ttStar && !p.typ.startsExpr {
		node.Delegate = false
		node.Argument = nil
	} else {
		node.Delegate = p.eat(ttStar)
		node.Argument = p.parseMaybeAssign(forInit, nil, nil)
	}
	return p.finishNode(node, "YieldExpression")
}

func (p *parser) parseAwait(forInit string) *ast.Node {
	if p.awaitPos == 0 {
		p.awaitPos = p.start
	}
	node := p.startNode()
	p.next(false)
	node.Argument = p.parseMaybeUnary(nil, true, false, forInit)
	return p.finishNode(node, "AwaitExpression")
}
