// Expressions, functions and JSX: TypeScript 6.0.3's parser (parseExpression ... parsePrimaryExpression,
// parseJsx*) building typescript-estree 8.72.2's ESTree nodes (convert.js).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// TypeScript is Apache-2.0 licensed, Copyright (c) Microsoft Corporation (LICENSE-typescript).
// typescript-estree is MIT licensed, Copyright (c) 2019 typescript-eslint and other
// contributors (LICENSE-typescript-estree).

package parse

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"format_go/port/js/ast"
)

func (p *parser) parseExpression() *ast.Node {
	saved := p.ctx.decorator
	p.ctx.decorator = false
	st := p.start()
	e := p.parseAssignmentExpression(true)
	if p.tok() == tComma {
		exprs := []*ast.Node{e}
		for p.optional(tComma) {
			exprs = append(exprs, p.parseAssignmentExpression(true))
		}
		e = p.fin(node("SequenceExpression", st, 0)).Set("expressions", exprs)
	}
	p.ctx.decorator = saved
	return e
}

func isAssignmentOp(t tok) bool {
	switch t {
	case tEq, tPlusEq, tMinusEq, tStarEq, tStarStarEq, tSlashEq, tPercentEq, tLtLtEq, tGtGtEq, tGtGtGtEq,
		tAmpEq, tBarEq, tCaretEq, tAmpAmpEq, tBarBarEq, tQQEq:
		return true
	}
	return false
}

var lhsTypes = map[string]bool{"MemberExpression": true, "ChainExpression": true, "CallExpression": true, "NewExpression": true,
	"JSXElement": true, "JSXFragment": true, "TaggedTemplateExpression": true, "ArrayExpression": true, "ObjectExpression": true,
	"ClassExpression": true, "FunctionExpression": true, "Identifier": true, "PrivateIdentifier": true, "Literal": true,
	"TemplateLiteral": true, "ThisExpression": true, "Super": true, "TSNonNullExpression": true, "TSInstantiationExpression": true,
	"MetaProperty": true, "ImportExpression": true}

func (p *parser) isLHS(n *ast.Node) bool { return p.paren[n] || lhsTypes[n.Type] }

func (p *parser) parseAssignmentExpression(allowRT bool) *ast.Node {
	if p.isYieldExpression() {
		return p.parseYield()
	}
	if a := p.tryParseParenthesizedArrow(allowRT); a != nil {
		return a
	}
	if a := p.tryParseAsyncSimpleArrow(allowRT); a != nil {
		return a
	}
	st := p.start()
	expr := p.parseBinaryExpression(0)
	if expr.Type == "Identifier" && !p.paren[expr] && p.tok() == tArrow {
		return p.parseSimpleArrow(st, expr, allowRT, false)
	}
	if p.isLHS(expr) && isAssignmentOp(p.s.reScanGreater()) {
		op := tokText[p.tok()]
		p.next()
		right := p.parseAssignmentExpression(allowRT)
		return p.fin(node("AssignmentExpression", st, 0)).Set("operator", op).Set("left", p.toPattern(expr)).Set("right", right)
	}
	return p.parseConditionalRest(expr, st, allowRT)
}

// toPattern is the converter with allowPattern set (destructuring assignment targets).
func (p *parser) toPattern(n *ast.Node) *ast.Node {
	if n == nil || p.paren[n] {
		return n
	}
	switch n.Type {
	case "ArrayExpression":
		var els []*ast.Node
		for _, e := range n.L("elements") {
			els = append(els, p.toPattern(e))
		}
		if els == nil {
			els = emptyList()
		}
		return node("ArrayPattern", n.Start, n.End).Set("decorators", emptyList()).Set("elements", els).Set("optional", false)
	case "ObjectExpression":
		props := emptyList()
		for _, pr := range n.L("properties") {
			if pr.Type == "Property" {
				pr.Set("value", p.toPattern(pr.N("value")))
			} else {
				pr = p.toPattern(pr)
			}
			props = append(props, pr)
		}
		return node("ObjectPattern", n.Start, n.End).Set("decorators", emptyList()).Set("optional", false).Set("properties", props)
	case "AssignmentExpression":
		return node("AssignmentPattern", n.Start, n.End).Set("decorators", emptyList()).Set("left", p.toPattern(n.N("left"))).
			Set("optional", false).Set("right", n.N("right"))
	case "SpreadElement":
		return node("RestElement", n.Start, n.End).Set("argument", p.toPattern(n.N("argument"))).Set("decorators", emptyList()).Set("optional", false)
	}
	return n
}

func (p *parser) parseConditionalRest(test *ast.Node, st int, allowRT bool) *ast.Node {
	if p.tok() != tQuestion {
		return test
	}
	p.next()
	saved := p.ctx
	p.ctx.disallowIn, p.ctx.decorator = false, false
	cons := p.parseAssignmentExpression(false)
	p.ctx = saved
	p.expect(tColon)
	alt := p.parseAssignmentExpression(allowRT)
	return p.fin(node("ConditionalExpression", st, 0)).Set("alternate", alt).Set("consequent", cons).Set("test", test)
}

func (p *parser) nextIsIdentOrKeywordOrLiteralOnSameLine() bool {
	p.next()
	return (p.identOrKeyword() || p.tok() == tNum || p.tok() == tBigInt || p.tok() == tStr) && !p.nl()
}

func (p *parser) isYieldExpression() bool {
	if p.is("yield") {
		if p.ctx.yield {
			return true
		}
		return p.lookAhead(p.nextIsIdentOrKeywordOrLiteralOnSameLine)
	}
	return false
}

func (p *parser) parseYield() *ast.Node {
	st := p.start()
	p.next()
	var arg *ast.Node
	delegate := false
	if !p.nl() && (p.tok() == tStar || p.isStartOfExpression()) {
		delegate = p.optional(tStar)
		arg = p.parseAssignmentExpression(true)
	}
	return p.fin(node("YieldExpression", st, 0)).Set("argument", arg).Set("delegate", delegate)
}

// ---- arrow functions ----

const (
	triFalse = iota
	triTrue
	triUnknown
)

func (p *parser) tryParseParenthesizedArrow(allowRT bool) *ast.Node {
	tri := p.isParenthesizedArrow()
	if tri == triFalse {
		return nil
	}
	if tri == triTrue {
		return p.parseParenthesizedArrow(true, true)
	}
	return p.tryParse(func() *ast.Node {
		pos := p.start()
		if p.notArrow[pos] {
			return nil
		}
		r := p.parseParenthesizedArrow(false, allowRT)
		if r == nil {
			p.notArrow[pos] = true
		}
		return r
	})
}

func (p *parser) isParenthesizedArrow() int {
	if p.tok() == tLParen || p.tok() == tLt || p.is("async") {
		r := triFalse
		p.lookAhead(func() bool { r = p.isParenthesizedArrowWorker(); return false })
		return r
	}
	if p.tok() == tArrow {
		return triTrue
	}
	return triFalse
}

func (p *parser) isParenthesizedArrowWorker() int {
	if p.is("async") {
		p.next()
		if p.nl() {
			return triFalse
		}
		if p.tok() != tLParen && p.tok() != tLt {
			return triFalse
		}
	}
	first := p.tok()
	second := p.next()
	if first == tLParen {
		if second == tRParen {
			switch p.next() {
			case tArrow, tColon, tLBrace:
				return triTrue
			}
			return triFalse
		}
		if second == tLBracket || second == tLBrace {
			return triUnknown
		}
		if second == tDotDotDot {
			return triTrue
		}
		if second == tIdent && modifierKinds[p.val()] && p.val() != "async" && p.lookAhead(func() bool { p.next(); return p.isIdentifier() }) {
			p.next()
			if p.is("as") {
				return triFalse
			}
			return triTrue
		}
		if !p.isIdentifier() && !p.is("this") {
			return triFalse
		}
		switch p.next() {
		case tColon:
			return triTrue
		case tQuestion:
			p.next()
			if p.tok() == tColon || p.tok() == tComma || p.tok() == tEq || p.tok() == tRParen {
				return triTrue
			}
			return triFalse
		case tComma, tEq, tRParen:
			return triUnknown
		}
		return triFalse
	}
	if !p.isIdentifier() && !p.is("const") {
		return triFalse
	}
	if p.s.jsx {
		ok := p.lookAhead(func() bool {
			p.optWord("const")
			third := p.next()
			if third == tIdent && p.val() == "extends" {
				switch p.next() {
				case tEq, tGt, tSlash:
					return false
				}
				return true
			}
			return third == tComma || third == tEq
		})
		if ok {
			return triTrue
		}
		return triFalse
	}
	return triUnknown
}

func (p *parser) parseParenthesizedArrow(allowAmbiguity, allowRT bool) *ast.Node {
	st := p.start()
	isAsync := false
	if p.is("async") {
		p.next()
		isAsync = true
	}
	tp := p.parseTypeParameters()
	if p.tok() != tLParen {
		if !allowAmbiguity {
			return nil
		}
		p.unexpected("(")
	}
	p.next()
	saved := p.ctx
	p.ctx.yield, p.ctx.await = false, isAsync
	params := emptyList()
	for p.tok() != tRParen {
		prm := p.parseParameter(allowAmbiguity)
		if prm == nil {
			p.ctx = saved
			return nil
		}
		params = append(params, prm)
		if !p.optional(tComma) {
			break
		}
	}
	p.ctx = saved
	if p.tok() != tRParen {
		if !allowAmbiguity {
			return nil
		}
		p.unexpected(")")
	}
	p.next()
	hasReturnColon := p.tok() == tColon
	ret := p.parseReturnType(tColon)
	if !allowAmbiguity && p.tok() != tArrow && p.tok() != tLBrace {
		return nil
	}
	p.expectArrow()
	body := p.parseArrowBody(isAsync, allowRT)
	if !allowRT && hasReturnColon && p.tok() != tColon {
		return nil
	}
	n := p.fin(node("ArrowFunctionExpression", st, 0)).Set("async", isAsync).Set("body", body).Set("expression", body.Type != "BlockStatement").
		Set("generator", false).Set("id", nil).Set("params", params)
	setOpt(n, "returnType", ret)
	setOpt(n, "typeParameters", tp)
	return n
}

func (p *parser) parseArrowBody(isAsync, allowRT bool) *ast.Node {
	if p.tok() == tLBrace {
		return p.parseFunctionBlock(false, isAsync)
	}
	if p.tok() != tSemi && !p.is("function") && !p.is("class") && p.isStartOfStatement() && !p.isStartOfExpressionStatement() {
		fail("'{' expected.")
	}
	saved := p.ctx
	p.ctx.yield = false
	p.ctx.await = isAsync
	e := p.parseAssignmentExpression(allowRT)
	p.ctx = saved
	return e
}

func (p *parser) parseSimpleArrow(st int, param *ast.Node, allowRT, isAsync bool) *ast.Node {
	p.expectArrow()
	body := p.parseArrowBody(isAsync, allowRT)
	return p.fin(node("ArrowFunctionExpression", st, 0)).Set("async", isAsync).Set("body", body).Set("expression", body.Type != "BlockStatement").
		Set("generator", false).Set("id", nil).Set("params", []*ast.Node{param})
}

func (p *parser) tryParseAsyncSimpleArrow(allowRT bool) *ast.Node {
	if !p.is("async") {
		return nil
	}
	ok := p.lookAhead(func() bool {
		p.next()
		if p.nl() || p.tok() == tArrow {
			return false
		}
		e := p.parseBinaryExpression(0)
		return !p.nl() && e.Type == "Identifier" && !p.paren[e] && p.tok() == tArrow
	})
	if !ok {
		return nil
	}
	st := p.start()
	p.next()
	e := p.parseBinaryExpression(0)
	return p.parseSimpleArrow(st, e, allowRT, true)
}

func (p *parser) isStartOfStatement() bool {
	switch p.tok() {
	case tAt, tSemi, tLBrace:
		return true
	case tIdent:
		switch p.val() {
		case "var", "let", "using", "function", "class", "enum", "if", "do", "while", "for", "continue", "break", "return", "with",
			"switch", "throw", "try", "debugger", "catch", "finally":
			return true
		case "import":
			return p.isStartOfDeclaration() || p.lookAhead(func() bool {
				switch p.next() {
				case tLParen, tLt, tDot:
					return true
				}
				return false
			})
		case "const", "export":
			return p.isStartOfDeclaration()
		case "async", "declare", "interface", "module", "namespace", "type", "global", "defer":
			return true
		case "accessor", "public", "private", "protected", "static", "readonly":
			return p.isStartOfDeclaration() || !p.lookAhead(p.nextIsIdentOrKeywordOnSameLine)
		}
	}
	return p.isStartOfExpression()
}

func (p *parser) isStartOfExpressionStatement() bool {
	return p.tok() != tLBrace && !p.is("function") && !p.is("class") && p.tok() != tAt && p.isStartOfExpression()
}

func (p *parser) isStartOfLeftHandSideExpression() bool {
	switch p.tok() {
	case tNum, tBigInt, tStr, tNoSubTpl, tTplHead, tLParen, tLBracket, tLBrace, tSlash, tSlashEq:
		return true
	case tIdent:
		switch p.val() {
		case "this", "super", "null", "true", "false", "function", "class", "new":
			return true
		case "import":
			return p.lookAhead(func() bool {
				switch p.next() {
				case tLParen, tLt, tDot:
					return true
				}
				return false
			})
		}
	}
	return p.isIdentifier()
}

func (p *parser) isStartOfExpression() bool {
	if p.isStartOfLeftHandSideExpression() {
		return true
	}
	switch p.tok() {
	case tPlus, tMinus, tTilde, tBang, tPlusPlus, tMinusMinus, tLt, tPrivate, tAt:
		return true
	case tIdent:
		switch p.val() {
		case "delete", "typeof", "void", "await", "yield":
			return true
		}
	}
	if p.isBinaryOperator() {
		return true
	}
	return p.isIdentifier()
}

// ---- binary and unary ----

func (p *parser) precedence() int {
	switch p.tok() {
	case tQQ, tBarBar:
		return 5
	case tAmpAmp:
		return 6
	case tBar:
		return 7
	case tCaret:
		return 8
	case tAmp:
		return 9
	case tEqEq, tNotEq, tEqEqEq, tNotEqEq:
		return 10
	case tLt, tGt, tLtEq, tGtEq:
		return 11
	case tLtLt, tGtGt, tGtGtGt:
		return 12
	case tPlus, tMinus:
		return 13
	case tStar, tSlash, tPercent:
		return 14
	case tStarStar:
		return 15
	case tIdent:
		switch p.val() {
		case "instanceof", "in", "as", "satisfies":
			return 11
		}
	}
	return -1
}

func (p *parser) isBinaryOperator() bool {
	if p.ctx.disallowIn && p.is("in") {
		return false
	}
	return p.precedence() > 0
}

func (p *parser) parseBinaryExpression(prec int) *ast.Node {
	st := p.start()
	left := p.parseUnary()
	return p.parseBinaryRest(prec, left, st)
}

func (p *parser) parseBinaryRest(prec int, left *ast.Node, st int) *ast.Node {
	for {
		p.s.reScanGreater()
		np := p.precedence()
		consume := np > prec
		if p.tok() == tStarStar {
			consume = np >= prec
		}
		if !consume {
			break
		}
		if p.is("in") && p.ctx.disallowIn {
			break
		}
		if p.is("as") || p.is("satisfies") {
			if p.nl() {
				break
			}
			t := "TSAsExpression"
			if p.is("satisfies") {
				t = "TSSatisfiesExpression"
			}
			p.next()
			typ := p.parseType()
			left = p.fin(node(t, st, 0)).Set("expression", left).Set("typeAnnotation", typ)
			continue
		}
		op := tokText[p.tok()]
		if p.tok() == tIdent {
			op = p.val()
		}
		p.next()
		right := p.parseBinaryExpression(np)
		t := "BinaryExpression"
		if op == "&&" || op == "||" || op == "??" {
			t = "LogicalExpression"
		}
		left = p.fin(node(t, st, 0)).Set("operator", op).Set("left", left).Set("right", right)
	}
	return left
}

func (p *parser) isUpdateExpression() bool {
	switch p.tok() {
	case tPlus, tMinus, tTilde, tBang:
		return false
	case tLt:
		return p.s.jsx
	case tIdent:
		switch p.val() {
		case "delete", "typeof", "void", "await":
			return false
		}
	}
	return true
}

func (p *parser) parseUnary() *ast.Node {
	if p.isUpdateExpression() {
		st := p.start()
		e := p.parseUpdateExpression()
		if p.tok() == tStarStar {
			return p.parseBinaryRest(15, e, st)
		}
		return e
	}
	e := p.parseSimpleUnary()
	if p.tok() == tStarStar {
		fail("An unary expression is not allowed in the left-hand side of an exponentiation expression.")
	}
	return e
}

func (p *parser) unaryNode(op string) *ast.Node {
	st := p.start()
	p.next()
	arg := p.parseSimpleUnary()
	return p.fin(node("UnaryExpression", st, 0)).Set("argument", arg).Set("operator", op).Set("prefix", true)
}

func (p *parser) parseSimpleUnary() *ast.Node {
	switch p.tok() {
	case tPlus, tMinus, tTilde, tBang:
		return p.unaryNode(tokText[p.tok()])
	case tLt:
		if p.s.jsx {
			return p.parseJsxElement(true, true)
		}
		return p.parseTypeAssertion()
	case tIdent:
		switch p.val() {
		case "delete", "typeof", "void":
			return p.unaryNode(p.val())
		case "await":
			if p.is("await") && (p.ctx.await || p.lookAhead(p.nextIsIdentOrKeywordOrLiteralOnSameLine)) {
				st := p.start()
				p.next()
				arg := p.parseSimpleUnary()
				return p.fin(node("AwaitExpression", st, 0)).Set("argument", arg)
			}
		}
	}
	return p.parseUpdateExpression()
}

func (p *parser) parseTypeAssertion() *ast.Node {
	st := p.start()
	p.expect(tLt)
	t := p.parseType()
	p.expect(tGt)
	e := p.parseSimpleUnary()
	return p.fin(node("TSTypeAssertion", st, 0)).Set("expression", e).Set("typeAnnotation", t)
}

func (p *parser) parseUpdateExpression() *ast.Node {
	if p.tok() == tPlusPlus || p.tok() == tMinusMinus {
		st := p.start()
		op := tokText[p.tok()]
		p.next()
		arg := p.parseLeftHandSideExpression()
		return p.fin(node("UpdateExpression", st, 0)).Set("argument", arg).Set("operator", op).Set("prefix", true)
	}
	if p.s.jsx && p.tok() == tLt && p.lookAhead(func() bool { p.next(); return p.identOrKeyword() || p.tok() == tGt }) {
		return p.parseJsxElement(true, false)
	}
	st := p.start()
	e := p.parseLeftHandSideExpression()
	if (p.tok() == tPlusPlus || p.tok() == tMinusMinus) && !p.nl() {
		op := tokText[p.tok()]
		p.next()
		return p.fin(node("UpdateExpression", st, 0)).Set("argument", e).Set("operator", op).Set("prefix", false)
	}
	return e
}

// ---- left-hand side ----

func (p *parser) parseLeftHandSideExpression() *ast.Node {
	st := p.start()
	var e *ast.Node
	switch {
	case p.is("import"):
		if p.lookAhead(func() bool { p.next(); return p.tok() == tLParen || p.tok() == tLt }) {
			p.next()
			e = node("_Import", st, p.lastEnd)
		} else if p.lookAhead(func() bool { p.next(); return p.tok() == tDot }) {
			p.next()
			meta := p.newIdent("import", st, p.lastEnd)
			p.next()
			prop := p.parseIdentifierName()
			e = p.fin(node("MetaProperty", st, 0)).Set("meta", meta).Set("property", prop)
		} else {
			e = p.parseMemberExpressionRest(st, p.parsePrimaryExpression(), true)
		}
	case p.is("super"):
		e = p.parseSuper()
	default:
		e = p.parseMemberExpressionRest(st, p.parsePrimaryExpression(), true)
	}
	return p.parseCallExpressionRest(st, e)
}

func (p *parser) parseSuper() *ast.Node {
	st := p.start()
	p.next()
	e := node("Super", st, p.lastEnd)
	if p.tok() == tLt {
		if p.tryParse(p.parseTypeArgumentsInExpression) != nil {
			fail("super may not use type arguments.")
		}
	}
	if p.tok() == tLParen || p.tok() == tDot || p.tok() == tLBracket {
		return e
	}
	fail("'super' must be followed by an argument list or member access.")
	return nil
}

// chain is Converter.convertChainExpression.
func (p *parser) chain(n *ast.Node, childKey string, optional bool) *ast.Node {
	child := n.N(childKey)
	unwrap := child.Is("ChainExpression") && !p.paren[child]
	if !unwrap && !optional {
		return n
	}
	if unwrap {
		n.Set(childKey, child.N("expression"))
	}
	return node("ChainExpression", n.Start, n.End).Set("expression", n)
}

func (p *parser) parseRightSideOfDot(allowPrivate bool) *ast.Node {
	if p.nl() && p.identOrKeyword() && p.lookAhead(p.nextIsIdentOrKeywordOnSameLine) {
		fail("Identifier expected.")
	}
	if p.tok() == tPrivate {
		if !allowPrivate {
			fail("Identifier expected.")
		}
		return p.parsePrivateIdentifier()
	}
	return p.parseIdentifierName()
}

func (p *parser) isTemplateStart() bool { return p.tok() == tNoSubTpl || p.tok() == tTplHead }

func (p *parser) parseMemberExpressionRest(st int, e *ast.Node, allowOptionalChain bool) *ast.Node {
	for {
		questionDot := false
		isProp := false
		if allowOptionalChain && p.tok() == tQDot && p.lookAhead(func() bool {
			p.next()
			return p.identOrKeyword() || p.tok() == tLBracket || p.isTemplateStart()
		}) {
			p.next()
			questionDot = true
			isProp = p.identOrKeyword()
		} else {
			isProp = p.optional(tDot)
		}
		if isProp {
			name := p.parseRightSideOfDot(true)
			if questionDot && name.Type == "PrivateIdentifier" {
				fail("An optional chain cannot contain private identifiers.")
			}
			if e.Type == "TSInstantiationExpression" && !p.paren[e] {
				fail("An instantiation expression cannot be followed by a property access.")
			}
			m := p.fin(node("MemberExpression", st, 0)).Set("computed", false).Set("object", e).Set("optional", questionDot).Set("property", name)
			e = p.chain(m, "object", questionDot)
			continue
		}
		if (questionDot || !p.ctx.decorator) && p.optional(tLBracket) {
			if p.tok() == tRBracket {
				fail("An element access expression should take an argument.")
			}
			prop := p.allowIn(p.parseExpression)
			p.expect(tRBracket)
			m := p.fin(node("MemberExpression", st, 0)).Set("computed", true).Set("object", e).Set("optional", questionDot).Set("property", prop)
			e = p.chain(m, "object", questionDot)
			continue
		}
		if p.isTemplateStart() {
			if questionDot {
				fail("Tagged template expressions are not permitted in an optional chain.")
			}
			var ta *ast.Node
			if e.Type == "TSInstantiationExpression" && !p.paren[e] {
				ta = e.N("typeArguments")
				e = e.N("expression")
			}
			if e.Type == "ChainExpression" && !p.paren[e] {
				fail("Tagged template expressions are not permitted in an optional chain.")
			}
			quasi := p.parseTemplate(true)
			n := p.fin(node("TaggedTemplateExpression", st, 0)).Set("quasi", quasi).Set("tag", e)
			setOpt(n, "typeArguments", ta)
			e = n
			continue
		}
		if !questionDot {
			if p.tok() == tBang && !p.nl() {
				p.next()
				nn := p.fin(node("TSNonNullExpression", st, 0)).Set("expression", e)
				e = p.chain(nn, "expression", false)
				continue
			}
			if ta := p.tryParse(p.parseTypeArgumentsInExpression); ta != nil {
				e = p.fin(node("TSInstantiationExpression", st, 0)).Set("expression", e).Set("typeArguments", ta)
				continue
			}
		}
		return e
	}
}

func (p *parser) parseCallExpressionRest(st int, e *ast.Node) *ast.Node {
	for {
		e = p.parseMemberExpressionRest(st, e, true)
		var ta *ast.Node
		questionDot := false
		if p.tok() == tQDot {
			p.next()
			questionDot = true
			ta = p.tryParse(p.parseTypeArgumentsInExpression)
			if p.isTemplateStart() {
				fail("Tagged template expressions are not permitted in an optional chain.")
			}
		}
		if ta != nil || p.tok() == tLParen {
			if !questionDot && e.Type == "TSInstantiationExpression" && !p.paren[e] {
				ta = e.N("typeArguments")
				e = e.N("expression")
			}
			args := p.parseArgumentList()
			if e.Type == "_Import" || e.Type == "MetaProperty" && e.N("meta").S("name") == "import" && e.N("property").S("name") == "defer" {
				if ta != nil || questionDot || len(args) == 0 {
					fail("Unsupported dynamic import form.")
				}
				var phase any
				if e.Type == "MetaProperty" {
					phase = "defer"
				}
				var opts *ast.Node
				if len(args) > 1 {
					opts = args[1]
				}
				if len(args) > 2 || args[0].Type == "SpreadElement" || opts != nil && opts.Type == "SpreadElement" {
					fail("Dynamic import cannot have more than two arguments.")
				}
				e = p.fin(node("ImportExpression", st, 0)).Set("options", opts).Set("phase", phase).Set("source", args[0])
				continue
			}
			c := p.fin(node("CallExpression", st, 0)).Set("arguments", args).Set("callee", e).Set("optional", questionDot)
			setOpt(c, "typeArguments", ta)
			e = p.chain(c, "callee", questionDot)
			continue
		}
		if questionDot {
			fail("Identifier expected.")
		}
		break
	}
	if e.Type == "_Import" {
		fail("'(' expected.")
	}
	return e
}

func (p *parser) parseArgumentList() []*ast.Node {
	p.expect(tLParen)
	saved := p.ctx
	p.ctx.disallowIn, p.ctx.decorator = false, false
	args := emptyList()
	for p.tok() != tRParen {
		a := p.parseArgumentOrArrayElement()
		if a == nil {
			fail("Argument expression expected.")
		}
		args = append(args, a)
		if !p.optional(tComma) {
			break
		}
	}
	p.ctx = saved
	p.expect(tRParen)
	return args
}

func (p *parser) parseArgumentOrArrayElement() *ast.Node {
	if p.tok() == tDotDotDot {
		st := p.start()
		p.next()
		arg := p.parseAssignmentExpression(true)
		return p.fin(node("SpreadElement", st, 0)).Set("argument", arg)
	}
	if p.tok() == tComma {
		return nil
	}
	return p.parseAssignmentExpression(true)
}

func (p *parser) parseTypeArgumentsInExpression() *ast.Node {
	if p.jsFile {
		return nil
	}
	if p.s.reScanLessThan() != tLt {
		return nil
	}
	st := p.start()
	p.next()
	params := emptyList()
	for p.tok() != tGt {
		params = append(params, p.parseType())
		if !p.optional(tComma) {
			break
		}
	}
	if p.s.reScanGreater() != tGt {
		return nil
	}
	p.next()
	if len(params) == 0 {
		fail("Type argument list cannot be empty.")
	}
	if !p.canFollowTypeArgumentsInExpression() {
		return nil
	}
	return node("TSTypeParameterInstantiation", st, p.lastEnd).Set("params", params)
}

func (p *parser) canFollowTypeArgumentsInExpression() bool {
	switch p.tok() {
	case tLParen, tNoSubTpl, tTplHead:
		return true
	case tLt, tGt, tPlus, tMinus:
		return false
	}
	return p.nl() || p.isBinaryOperator() || !p.isStartOfExpression()
}

// ---- primary ----

func (p *parser) parsePrimaryExpression() *ast.Node {
	switch p.tok() {
	case tNoSubTpl, tTplHead:
		return p.parseTemplate(false)
	case tNum, tBigInt, tStr:
		return p.parseLiteral()
	case tLParen:
		p.next()
		e := p.allowIn(p.parseExpression)
		p.expect(tRParen)
		p.paren[e] = true
		return e
	case tLBracket:
		return p.parseArrayLiteral()
	case tLBrace:
		return p.parseObjectLiteral()
	case tAt:
		st := p.start()
		m := p.parseModifiers(true, false, false)
		if len(m.plain()) > 0 {
			fail("Modifiers cannot appear here.")
		}
		if p.is("class") {
			return p.parseClass(st, m, true)
		}
		fail("Expression expected.")
	case tSlash, tSlashEq:
		if p.s.reScanSlash() == tRegex {
			return p.parseRegex()
		}
	case tPrivate:
		return p.parsePrivateIdentifier()
	case tIdent:
		st := p.start()
		switch p.val() {
		case "this":
			p.next()
			return node("ThisExpression", st, p.lastEnd)
		case "super":
			p.next()
			return node("Super", st, p.lastEnd)
		case "null":
			p.next()
			return node("Literal", st, p.lastEnd).Set("raw", "null").Set("value", nil)
		case "true", "false":
			v := p.val() == "true"
			p.next()
			return node("Literal", st, p.lastEnd).Set("raw", p.src[st:p.lastEnd]).Set("value", v)
		case "async":
			if p.lookAhead(func() bool { p.next(); return p.is("function") && !p.nl() }) {
				return p.parseFunctionExpression()
			}
		case "function":
			return p.parseFunctionExpression()
		case "class":
			return p.parseClass(st, nil, true)
		case "new":
			return p.parseNew()
		}
	}
	return p.parseIdentifier()
}

func (p *parser) parseRegex() *ast.Node {
	st := p.start()
	text := p.val()
	i := strings.LastIndexByte(text, '/')
	pattern, flags := text[1:i], text[i+1:]
	p.next()
	return node("Literal", st, p.lastEnd).Set("raw", text).
		Set("regex", (&ast.Node{}).Set("flags", flags).Set("pattern", pattern)).
		Set("value", regexValue(pattern, flags))
}

func (p *parser) parseLiteral() *ast.Node {
	st := p.start()
	switch p.tok() {
	case tStr:
		v := p.val()
		p.next()
		return node("Literal", st, p.lastEnd).Set("raw", p.src[st:p.lastEnd]).Set("value", v)
	case tNum:
		raw := p.val()
		p.next()
		return node("Literal", st, p.lastEnd).Set("raw", raw).Set("value", numberValue(raw))
	case tBigInt:
		raw := p.val()
		p.next()
		digits := strings.ReplaceAll(raw[:len(raw)-1], "_", "")
		b, ok := new(big.Int).SetString(digits, 0)
		if !ok {
			fail("Invalid bigint.")
		}
		d := b.String()
		return node("Literal", st, p.lastEnd).Set("bigint", d).Set("raw", raw).Set("value", &ast.BigInt{Digits: d})
	}
	p.unexpected("literal")
	return nil
}

// numberValue is Number(text) of a numeric literal (separators removed).
func numberValue(raw string) float64 {
	s := strings.ReplaceAll(raw, "_", "")
	if len(s) > 2 && s[0] == '0' {
		base := 0
		switch s[1] | 0x20 {
		case 'x':
			base = 16
		case 'o':
			base = 8
		case 'b':
			base = 2
		}
		if base != 0 {
			b, ok := new(big.Int).SetString(s[2:], base)
			if !ok {
				fail("Invalid number.")
			}
			f, _ := new(big.Float).SetInt(b).Float64()
			return f
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f
		}
		fail("Invalid number.")
	}
	if math.IsInf(f, 0) {
		return f
	}
	return f
}

// ---- templates ----

func isValidEscape(raw string) bool {
	for i := 0; i+1 < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		switch raw[i+1] {
		case 'u':
			if i+2 < len(raw) && raw[i+2] == '{' {
				continue
			}
			for k := 2; k < 6; k++ {
				if i+k >= len(raw) || !isHexDigit(raw[i+k]) {
					return false
				}
			}
		case 'x':
			for k := 2; k < 4; k++ {
				if i+k >= len(raw) || !isHexDigit(raw[i+k]) {
					return false
				}
			}
		}
	}
	return true
}

// templateElement builds the current template token's TemplateElement (Prettier's range).
func (p *parser) templateElement(tagged, typeContext bool) *ast.Node {
	tail := p.tok() == tNoSubTpl || p.tok() == tTplTail
	st := p.start() + 1
	end := p.s.pos - 2
	if tail {
		end = p.s.pos - 1
	}
	raw := p.src[st:end]
	var cooked any = p.val()
	if p.s.invalidEsc {
		if tagged {
			if !isValidEscape(raw) {
				cooked = nil
			}
		} else if !typeContext {
			fail("Invalid escape sequence in template.")
		}
	}
	p.next()
	return node("TemplateElement", st, end).Set("tail", tail).Set("value", (&ast.Node{}).Set("cooked", cooked).Set("raw", raw))
}

func (p *parser) parseTemplate(tagged bool) *ast.Node {
	st := p.start()
	if p.tok() == tNoSubTpl {
		el := p.templateElement(tagged, false)
		return p.fin(node("TemplateLiteral", st, 0)).Set("expressions", emptyList()).Set("quasis", []*ast.Node{el})
	}
	if p.tok() != tTplHead {
		p.unexpected("template")
	}
	quasis := []*ast.Node{p.templateElement(tagged, false)}
	exprs := emptyList()
	for {
		exprs = append(exprs, p.allowIn(p.parseExpression))
		if p.tok() != tRBrace {
			p.unexpected("}")
		}
		p.s.reScanTemplate()
		el := p.templateElement(tagged, false)
		quasis = append(quasis, el)
		if el.B("tail") {
			break
		}
	}
	return p.fin(node("TemplateLiteral", st, 0)).Set("expressions", exprs).Set("quasis", quasis)
}

// ---- array and object literals ----

func (p *parser) parseArrayLiteral() *ast.Node {
	st := p.start()
	p.expect(tLBracket)
	els := emptyList()
	for p.tok() != tRBracket {
		els = append(els, p.parseArgumentOrArrayElement())
		if !p.optional(tComma) {
			break
		}
	}
	p.expect(tRBracket)
	return p.fin(node("ArrayExpression", st, 0)).Set("elements", els)
}

func (p *parser) parseObjectLiteral() *ast.Node {
	st := p.start()
	p.expect(tLBrace)
	props := emptyList()
	for p.tok() != tRBrace {
		props = append(props, p.parseObjectLiteralElement())
		if !p.optional(tComma) {
			break
		}
	}
	p.expect(tRBrace)
	return p.fin(node("ObjectExpression", st, 0)).Set("properties", props)
}

func (p *parser) parseObjectLiteralElement() *ast.Node {
	st := p.start()
	if p.optional(tDotDotDot) {
		arg := p.parseAssignmentExpression(true)
		return p.fin(node("SpreadElement", st, 0)).Set("argument", arg)
	}
	m := p.parseModifiers(true, false, false)
	for _, x := range m.plain() {
		if x.kind != "async" {
			fail("Modifiers cannot appear here.")
		}
	}
	if len(m.decorators()) > 0 {
		fail("Decorators are not valid here.")
	}
	if p.parseContextualModifier("get") {
		return p.parseAccessor(st, m, "get", true, false)
	}
	if p.parseContextualModifier("set") {
		return p.parseAccessor(st, m, "set", true, false)
	}
	gen := p.optional(tStar)
	isIdent := p.isIdentifier()
	key, computed := p.parsePropertyName()
	question := p.optional(tQuestion)
	if question && !(gen || p.tok() == tLParen || p.tok() == tLt) {
		fail("A property assignment cannot have a question token.")
	}
	if p.tok() == tBang {
		fail("'!' is not allowed here.")
	}
	if gen || p.tok() == tLParen || p.tok() == tLt {
		isAsync := m.has("async")
		tp := p.parseTypeParameters()
		fst := p.start()
		params := p.parseParameters(gen, isAsync)
		ret := p.parseReturnType(tColon)
		body := p.parseFunctionBlockOrSemicolon(gen, isAsync)
		fn := p.methodFunction(fst, isAsync, gen, body, params, ret, tp)
		return p.fin(node("Property", st, 0)).Set("computed", computed).Set("key", key).Set("kind", "init").Set("method", true).
			Set("optional", question).Set("shorthand", false).Set("value", fn)
	}
	if m != nil {
		fail("Modifiers cannot appear here.")
	}
	if isIdent && p.tok() != tColon {
		var value *ast.Node = cloneIdent(key)
		if p.optional(tEq) {
			init := p.allowIn(func() *ast.Node { return p.parseAssignmentExpression(true) })
			value = node("AssignmentPattern", st, init.End).Set("decorators", emptyList()).Set("left", value).Set("optional", false).Set("right", init)
		}
		return p.fin(node("Property", st, 0)).Set("computed", false).Set("key", key).Set("kind", "init").Set("method", false).
			Set("optional", false).Set("shorthand", true).Set("value", value)
	}
	p.expect(tColon)
	value := p.allowIn(func() *ast.Node { return p.parseAssignmentExpression(true) })
	return p.fin(node("Property", st, 0)).Set("computed", computed).Set("key", key).Set("kind", "init").Set("method", false).
		Set("optional", false).Set("shorthand", false).Set("value", value)
}

// ---- functions ----

func (p *parser) parseFunctionExpression() *ast.Node {
	savedDec := p.ctx.decorator
	p.ctx.decorator = false
	st := p.start()
	isAsync := p.optWord("async")
	p.expectWord("function")
	gen := p.optional(tStar)
	var id *ast.Node
	saved := p.ctx
	p.ctx.yield, p.ctx.await = gen, isAsync
	if p.isBindingIdentifier() {
		id = p.parseBindingIdentifier()
	}
	p.ctx = saved
	tp := p.parseTypeParameters()
	params := p.parseParameters(gen, isAsync)
	ret := p.parseReturnType(tColon)
	body := p.parseFunctionBlock(gen, isAsync)
	p.ctx.decorator = savedDec
	n := p.fin(node("FunctionExpression", st, 0)).Set("async", isAsync).Set("body", body).Set("declare", false).Set("expression", false).
		Set("generator", gen).Set("id", id).Set("params", params)
	setOpt(n, "returnType", ret)
	setOpt(n, "typeParameters", tp)
	return n
}

func (p *parser) parseNew() *ast.Node {
	st := p.start()
	p.next()
	if p.optional(tDot) {
		meta := p.newIdent("new", st, st+3)
		prop := p.parseIdentifierName()
		return p.fin(node("MetaProperty", st, 0)).Set("meta", meta).Set("property", prop)
	}
	est := p.start()
	e := p.parseMemberExpressionRest(est, p.parsePrimaryExpression(), false)
	var ta *ast.Node
	if e.Type == "TSInstantiationExpression" && !p.paren[e] {
		ta = e.N("typeArguments")
		e = e.N("expression")
	}
	if p.tok() == tQDot {
		fail("Invalid optional chain from new expression.")
	}
	args := emptyList()
	if p.tok() == tLParen {
		args = p.parseArgumentList()
	}
	n := p.fin(node("NewExpression", st, 0)).Set("arguments", args).Set("callee", e)
	setOpt(n, "typeArguments", ta)
	return n
}

func (p *parser) parseParameters(gen, isAsync bool) []*ast.Node {
	p.expect(tLParen)
	saved := p.ctx
	p.ctx.yield, p.ctx.await = gen, isAsync
	params := emptyList()
	for p.tok() != tRParen {
		params = append(params, p.parseParameter(true))
		if !p.optional(tComma) {
			break
		}
	}
	p.ctx = saved
	p.expect(tRParen)
	return params
}

func (p *parser) parseParameter(allowAmbiguity bool) *ast.Node {
	st := p.start()
	m := p.parseModifiers(true, false, false)
	p.checkMods(m, "param", false, false)
	for _, x := range m.plain() {
		if x.kind == "export" || x.kind == "declare" || x.kind == "async" || x.kind == "static" {
			fail("Modifier cannot appear on a parameter.")
		}
	}
	if p.is("this") {
		tst := p.start()
		p.next()
		id := p.newIdent("this", tst, p.lastEnd)
		if p.optional(tColon) {
			p.addTypeAnnotation(id, p.colonTypeAnnotation())
		}
		if m != nil {
			fail("Neither decorators nor modifiers may be applied to 'this' parameters.")
		}
		return id
	}
	rest := p.optional(tDotDotDot)
	if !allowAmbiguity && !(p.isBindingIdentifier() || p.tok() == tLBracket || p.tok() == tLBrace) {
		return nil
	}
	name := p.parseIdentifierOrPattern()
	question := p.tok() == tQuestion
	qEnd := 0
	if question {
		p.next()
		qEnd = p.lastEnd
	}
	var ta *ast.Node
	if p.optional(tColon) {
		ta = p.colonTypeAnnotation()
	}
	init := p.parseInitializer()
	end := p.lastEnd
	var parameter, result *ast.Node
	switch {
	case rest:
		result = node("RestElement", st, end).Set("argument", name).Set("decorators", emptyList()).Set("optional", false)
		parameter = result
	case init != nil:
		parameter = name
		result = node("AssignmentPattern", name.Start, init.End).Set("decorators", emptyList()).Set("left", name).Set("optional", false).Set("right", init)
	default:
		parameter, result = name, name
	}
	if ta != nil {
		p.addTypeAnnotation(parameter, ta)
	}
	if question {
		if qEnd > parameter.End {
			parameter.End = qEnd
		}
		parameter.Set("optional", true)
	}
	if len(m.plain()) > 0 {
		n := node("TSParameterProperty", st, end)
		if a := m.accessibility(); a != nil {
			n.Set("accessibility", a)
		}
		return n.Set("decorators", m.decorators()).Set("override", m.has("override")).Set("parameter", result).
			Set("readonly", m.has("readonly")).Set("static", m.has("static"))
	}
	if m != nil {
		result.Set("decorators", m.decorators())
	}
	return result
}

// ---- JSX ----

func (p *parser) scanJsxText() {
	p.lastEnd = p.s.pos
	p.s.scanJsxToken()
}

func jsxTagKey(n *ast.Node) string {
	switch n.Type {
	case "JSXIdentifier":
		return n.S("name")
	case "JSXNamespacedName":
		return n.N("namespace").S("name") + ":" + n.N("name").S("name")
	case "JSXMemberExpression":
		return jsxTagKey(n.N("object")) + "." + n.N("property").S("name")
	}
	return ""
}

func (p *parser) parseJsxElement(inExpr, mustBeUnary bool) *ast.Node {
	st := p.start()
	opening, kind := p.parseJsxOpening(inExpr)
	var result *ast.Node
	switch kind {
	case "element":
		children := p.parseJsxChildren()
		closing := p.parseJsxClosingElement(opening, inExpr)
		if jsxTagKey(opening.N("name")) != jsxTagKey(closing.N("name")) {
			fail("Expected corresponding JSX closing tag.")
		}
		result = p.fin(node("JSXElement", st, 0)).Set("children", children).Set("closingElement", closing).Set("openingElement", opening)
	case "fragment":
		children := p.parseJsxChildren()
		cst := p.start()
		p.expect(tLtSlash)
		if p.tok() != tGt {
			p.unexpected(">")
		}
		if inExpr {
			p.next()
		} else {
			p.scanJsxText()
		}
		closing := node("JSXClosingFragment", cst, p.lastEnd)
		result = p.fin(node("JSXFragment", st, 0)).Set("children", children).Set("closingFragment", closing).Set("openingFragment", opening)
	default:
		result = node("JSXElement", st, opening.End).Set("children", emptyList()).Set("closingElement", nil).Set("openingElement", opening)
	}
	if !mustBeUnary && inExpr && p.tok() == tLt {
		if p.tryParse(func() *ast.Node { return p.parseJsxElement(true, false) }) != nil {
			fail("JSX expressions must have one parent element.")
		}
	}
	return result
}

func (p *parser) parseJsxOpening(inExpr bool) (*ast.Node, string) {
	st := p.start()
	p.expect(tLt)
	if p.tok() == tGt {
		p.scanJsxText()
		return node("JSXOpeningFragment", st, p.lastEnd), "fragment"
	}
	name := p.parseJsxElementName()
	var ta *ast.Node
	if !p.jsFile && p.tok() == tLt {
		ta = p.parseTypeArgumentsBracketed()
	}
	attrs := emptyList()
	for p.identOrKeyword() || p.tok() == tLBrace {
		attrs = append(attrs, p.parseJsxAttribute())
	}
	n := node("JSXOpeningElement", st, 0).Set("attributes", attrs).Set("name", name)
	kind := "element"
	if p.tok() == tGt {
		p.scanJsxText()
		n.Set("selfClosing", false)
	} else {
		p.expect(tSlash)
		if p.tok() != tGt {
			p.unexpected(">")
		}
		if inExpr {
			p.next()
		} else {
			p.scanJsxText()
		}
		n.Set("selfClosing", true)
		kind = "self"
	}
	setOpt(n, "typeArguments", ta)
	return p.fin(n), kind
}

func (p *parser) jsxIdentifier() *ast.Node {
	if !p.identOrKeyword() {
		p.unexpected("Identifier")
	}
	if p.s.esc {
		fail("Unicode escape sequence cannot appear here.")
	}
	st := p.start()
	p.next()
	return node("JSXIdentifier", st, p.lastEnd).Set("name", p.src[st:p.lastEnd])
}

func (p *parser) parseJsxTagOrAttrName() *ast.Node {
	st := p.start()
	p.s.scanJsxIdentifier()
	id := p.jsxIdentifier()
	if p.optional(tColon) {
		p.s.scanJsxIdentifier()
		name := p.jsxIdentifier()
		return p.fin(node("JSXNamespacedName", st, 0)).Set("name", name).Set("namespace", id)
	}
	return id
}

func (p *parser) parseJsxElementName() *ast.Node {
	st := p.start()
	e := p.parseJsxTagOrAttrName()
	if e.Type == "JSXNamespacedName" {
		return e
	}
	for p.optional(tDot) {
		if p.tok() == tPrivate {
			fail("Non-private identifier expected.")
		}
		if p.nl() && p.identOrKeyword() && p.lookAhead(p.nextIsIdentOrKeywordOnSameLine) {
			fail("Identifier expected.")
		}
		prop := p.jsxIdentifier()
		e = p.fin(node("JSXMemberExpression", st, 0)).Set("object", e).Set("property", prop)
	}
	return e
}

func (p *parser) parseJsxAttribute() *ast.Node {
	st := p.start()
	if p.tok() == tLBrace {
		p.next()
		p.expect(tDotDotDot)
		e := p.parseExpression()
		p.expect(tRBrace)
		return p.fin(node("JSXSpreadAttribute", st, 0)).Set("argument", e)
	}
	name := p.parseJsxTagOrAttrName()
	var value *ast.Node
	if p.tok() == tEq {
		p.lastEnd = p.s.pos
		switch p.s.scanJsxAttributeValue() {
		case tStr:
			vst := p.start()
			raw := p.src[vst:p.s.pos]
			text := raw[1 : len(raw)-1]
			p.next()
			value = node("Literal", vst, p.lastEnd).Set("raw", raw).Set("value", unescapeEntities(text))
		case tLBrace:
			value = p.parseJsxExpression(true)
		case tLt:
			value = p.parseJsxElement(true, false)
		default:
			fail("'{' or JSX element expected.")
		}
	}
	return p.fin(node("JSXAttribute", st, 0)).Set("name", name).Set("value", value)
}

func (p *parser) parseJsxExpression(inExpr bool) *ast.Node {
	st := p.start()
	p.expect(tLBrace)
	var expr *ast.Node
	spread := false
	if p.tok() != tRBrace {
		if !inExpr {
			spread = p.optional(tDotDotDot)
		}
		expr = p.parseExpression()
	}
	if p.tok() != tRBrace {
		p.unexpected("}")
	}
	if inExpr {
		p.next()
	} else {
		p.scanJsxText()
	}
	end := p.lastEnd
	if expr == nil {
		expr = node("JSXEmptyExpression", st+1, end-1)
	}
	if spread {
		return node("JSXSpreadChild", st, end).Set("expression", expr)
	}
	return node("JSXExpressionContainer", st, end).Set("expression", expr)
}

func (p *parser) parseJsxChildren() []*ast.Node {
	list := emptyList()
	for {
		switch p.s.reScanJsx() {
		case tEOF:
			fail("JSX element has no corresponding closing tag.")
		case tLtSlash:
			return list
		case tJsxText, tJsxTextWS:
			st, end := p.s.fullStart, p.s.pos
			text := p.src[st:end]
			list = append(list, node("JSXText", st, end).Set("raw", text).Set("value", unescapeEntities(text)))
			p.scanJsxText()
		case tLBrace:
			list = append(list, p.parseJsxExpression(false))
		case tLt:
			list = append(list, p.parseJsxElement(false, false))
		default:
			fail("Unexpected JSX token.")
		}
	}
}

func (p *parser) parseJsxClosingElement(open *ast.Node, inExpr bool) *ast.Node {
	st := p.start()
	p.expect(tLtSlash)
	name := p.parseJsxElementName()
	if p.tok() != tGt {
		p.unexpected(">")
	}
	if inExpr || jsxTagKey(open.N("name")) != jsxTagKey(name) {
		p.next()
	} else {
		p.scanJsxText()
	}
	return p.fin(node("JSXClosingElement", st, 0)).Set("name", name)
}

// unescapeEntities is node-utils' unescapeStringLiteralText as Prettier bundles it: its
// xhtmlEntities table is empty there, so only numeric references are decoded, and a name
// found on Object.prototype yields that function's source text.
func unescapeEntities(text string) string {
	if !strings.Contains(text, "&") {
		return text
	}
	var sb strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '&' {
			j := strings.IndexByte(text[i:], ';')
			if j > 1 {
				if r, ok := entityValue(text[i+1 : i+j]); ok {
					sb.WriteString(r)
					i += j + 1
					continue
				}
			}
		}
		sb.WriteByte(text[i])
		i++
	}
	return sb.String()
}

var prototypeNames = map[string]string{
	"constructor": "Object", "hasOwnProperty": "hasOwnProperty", "isPrototypeOf": "isPrototypeOf",
	"propertyIsEnumerable": "propertyIsEnumerable", "toLocaleString": "toLocaleString", "toString": "toString", "valueOf": "valueOf",
}

func entityValue(item string) (string, bool) {
	if item[0] == '#' {
		digits, base := item[1:], 10
		if len(item) > 2 && item[1] == 'x' {
			digits, base = item[2:], 16
		}
		if digits == "" {
			return "", false
		}
		for _, c := range []byte(digits) {
			if base == 16 && !isHexDigit(c) || base == 10 && !isDigit(c) {
				return "", false
			}
		}
		v, err := strconv.ParseUint(digits, base, 64)
		if err != nil || v > 0x10FFFF {
			return "", false
		}
		var sb strings.Builder
		writeCodeUnit(&sb, rune(v))
		return sb.String(), true
	}
	for _, c := range []byte(item) {
		if !(isDigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return "", false
		}
	}
	if fn, ok := prototypeNames[item]; ok {
		return "function " + fn + "() { [native code] }", true
	}
	return "", false
}

// regexValue is the Literal's value: a RegExp, or null when V8 rejects the flags.
func regexValue(pattern, flags string) any {
	if strings.Contains(flags, "u") && strings.Contains(flags, "v") {
		return nil
	}
	for i := range flags {
		if strings.IndexByte(flags[i+1:], flags[i]) >= 0 {
			return nil
		}
	}
	return &ast.Regex{Pattern: pattern, Flags: flags}
}

// expectArrow consumes an arrow function's `=>`. TypeScript's parser takes a line break
// before it (its checker reports it); Babel throws "Unexpected token" there, a line break
// inside a comment included.
func (p *parser) expectArrow() {
	if p.s.babel && p.tok() == tArrow && p.nl() {
		fail("line break before '=>'")
	}
	p.expect(tArrow)
}
