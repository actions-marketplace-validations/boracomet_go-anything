// Types: TypeScript 6.0.3's parser (parseType ... parseNonArrayType, type members, type
// parameters) building typescript-estree 8.72.2's TS* ESTree nodes (convert.js).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// TypeScript is Apache-2.0 licensed, Copyright (c) Microsoft Corporation (LICENSE-typescript).
// typescript-estree is MIT licensed, Copyright (c) 2019 typescript-eslint and other
// contributors (LICENSE-typescript-estree).

package parse

import (
	"format_go/port/js/ast"
)

var keywordTypes = map[string]string{
	"any": "TSAnyKeyword", "unknown": "TSUnknownKeyword", "string": "TSStringKeyword", "number": "TSNumberKeyword",
	"bigint": "TSBigIntKeyword", "symbol": "TSSymbolKeyword", "boolean": "TSBooleanKeyword", "undefined": "TSUndefinedKeyword",
	"never": "TSNeverKeyword", "object": "TSObjectKeyword",
}

// colonTypeAnnotation parses a type after a consumed ':' into a TSTypeAnnotation.
func (p *parser) colonTypeAnnotation() *ast.Node {
	st := p.lastEnd - 1
	t := p.parseType()
	return node("TSTypeAnnotation", st, p.lastEnd).Set("typeAnnotation", t)
}

// parseReturnType parses `: T` (or `=> T` for function types) into a TSTypeAnnotation.
func (p *parser) parseReturnType(t tok) *ast.Node {
	st := p.start()
	if t == tArrow {
		p.expect(tArrow)
	} else if !p.optional(tColon) {
		return nil
	}
	saved := p.ctx.disallowCond
	p.ctx.disallowCond = false
	ty := p.parseTypeOrTypePredicate()
	p.ctx.disallowCond = saved
	return node("TSTypeAnnotation", st, p.lastEnd).Set("typeAnnotation", ty)
}

func (p *parser) parseTypeOrTypePredicate() *ast.Node {
	st := p.start()
	var pred *ast.Node
	if p.isIdentifier() {
		pred = p.tryParse(func() *ast.Node {
			id := p.parseIdentifier()
			if p.is("is") && !p.nl() {
				p.next()
				return id
			}
			return nil
		})
	}
	t := p.parseType()
	if pred != nil {
		return p.fin(node("TSTypePredicate", st, 0)).Set("asserts", false).Set("parameterName", pred).
			Set("typeAnnotation", node("TSTypeAnnotation", t.Start, t.End).Set("typeAnnotation", t))
	}
	return t
}

func (p *parser) parseType() *ast.Node {
	if p.ctx.yield || p.ctx.await {
		saved := p.ctx
		p.ctx.yield, p.ctx.await = false, false
		t := p.parseType()
		p.ctx = saved
		return t
	}
	if p.isStartOfFunctionOrConstructorType() {
		return p.parseFunctionOrConstructorType()
	}
	st := p.start()
	t := p.parseUnionOrIntersection(tBar)
	if !p.ctx.disallowCond && !p.nl() && p.optWord("extends") {
		saved := p.ctx.disallowCond
		p.ctx.disallowCond = true
		ext := p.parseType()
		p.ctx.disallowCond = false
		p.expect(tQuestion)
		tt := p.parseType()
		p.expect(tColon)
		ft := p.parseType()
		p.ctx.disallowCond = saved
		return p.fin(node("TSConditionalType", st, 0)).Set("checkType", t).Set("extendsType", ext).Set("falseType", ft).Set("trueType", tt)
	}
	return t
}

func (p *parser) isStartOfFunctionOrConstructorType() bool {
	if p.tok() == tLt {
		return true
	}
	if p.tok() == tLParen && p.lookAhead(p.isUnambiguouslyStartOfFunctionType) {
		return true
	}
	return p.is("new") || p.is("abstract") && p.lookAhead(func() bool { p.next(); return p.is("new") })
}

func (p *parser) skipParameterStart() bool {
	if p.tok() == tIdent && modifierKinds[p.val()] {
		p.parseModifiers(false, false, false)
	}
	if p.isIdentifier() || p.is("this") {
		p.next()
		return true
	}
	if p.tok() == tLBracket || p.tok() == tLBrace {
		p.parseIdentifierOrPattern()
		return true
	}
	return false
}

func (p *parser) isUnambiguouslyStartOfFunctionType() bool {
	p.next()
	if p.tok() == tRParen || p.tok() == tDotDotDot {
		return true
	}
	if p.skipParameterStart() {
		switch p.tok() {
		case tColon, tComma, tQuestion, tEq:
			return true
		case tRParen:
			p.next()
			return p.tok() == tArrow
		}
	}
	return false
}

func (p *parser) parseFunctionOrConstructorType() *ast.Node {
	st := p.start()
	abstract := false
	if p.is("abstract") {
		p.next()
		abstract = true
	}
	isCtor := p.optWord("new")
	tp := p.parseTypeParameters()
	params := p.parseParameters(false, false)
	ret := p.parseReturnType(tArrow)
	var n *ast.Node
	if isCtor {
		n = p.fin(node("TSConstructorType", st, 0)).Set("abstract", abstract).Set("params", params).Set("returnType", ret)
	} else {
		n = p.fin(node("TSFunctionType", st, 0)).Set("params", params).Set("returnType", ret)
	}
	setOpt(n, "typeParameters", tp)
	return n
}

func (p *parser) parseUnionOrIntersection(op tok) *ast.Node {
	st := p.start()
	constituent := func() *ast.Node {
		if op == tBar {
			return p.parseUnionOrIntersection(tAmp)
		}
		return p.parseTypeOperatorOrHigher()
	}
	leading := p.optional(op)
	if leading && p.isStartOfFunctionOrConstructorType() {
		fail("Function type notation must be parenthesized when used in a union or intersection type.")
	}
	t := constituent()
	if p.tok() == op || leading {
		types := []*ast.Node{t}
		for p.optional(op) {
			if p.isStartOfFunctionOrConstructorType() {
				fail("Function type notation must be parenthesized when used in a union or intersection type.")
			}
			types = append(types, constituent())
		}
		if len(types) == 1 {
			// Prettier's postprocess replaces a single-type union/intersection with the type.
			return types[0]
		}
		typ := "TSUnionType"
		if op == tAmp {
			typ = "TSIntersectionType"
		}
		t = p.fin(node(typ, st, 0)).Set("types", types)
	}
	return t
}

func (p *parser) parseTypeOperatorOrHigher() *ast.Node {
	st := p.start()
	if p.tok() == tIdent {
		switch p.val() {
		case "keyof", "unique", "readonly":
			op := p.val()
			p.next()
			t := p.parseTypeOperatorOrHigher()
			return p.fin(node("TSTypeOperator", st, 0)).Set("operator", op).Set("typeAnnotation", t)
		case "infer":
			p.next()
			pst := p.start()
			name := p.parseIdentifier()
			constraint := p.tryParse(func() *ast.Node {
				if p.optWord("extends") {
					saved := p.ctx.disallowCond
					p.ctx.disallowCond = true
					c := p.parseType()
					p.ctx.disallowCond = saved
					if p.ctx.disallowCond || p.tok() != tQuestion {
						return c
					}
				}
				return nil
			})
			tpn := p.fin(node("TSTypeParameter", pst, 0)).Set("const", false)
			setOpt(tpn, "constraint", constraint)
			tpn.Set("in", false).Set("name", name).Set("out", false)
			return p.fin(node("TSInferType", st, 0)).Set("typeParameter", tpn)
		}
	}
	saved := p.ctx.disallowCond
	p.ctx.disallowCond = false
	t := p.parsePostfixType()
	p.ctx.disallowCond = saved
	return t
}

func (p *parser) parsePostfixType() *ast.Node {
	st := p.start()
	t := p.parseNonArrayType()
	for !p.nl() {
		switch p.tok() {
		case tBang:
			fail("JSDoc types can only be used inside documentation comments.")
		case tQuestion:
			if p.lookAhead(func() bool { p.next(); return p.isStartOfType(false) }) {
				return t
			}
			p.next()
			t = p.fin(node("JSDocNullable", st, 0)).Set("type", t)
		case tLBracket:
			p.next()
			if p.isStartOfType(false) {
				idx := p.parseType()
				p.expect(tRBracket)
				t = p.fin(node("TSIndexedAccessType", st, 0)).Set("indexType", idx).Set("objectType", t)
			} else {
				p.expect(tRBracket)
				t = p.fin(node("TSArrayType", st, 0)).Set("elementType", t)
			}
		default:
			return t
		}
	}
	return t
}

func (p *parser) isStartOfType(inStartOfParameter bool) bool {
	switch p.tok() {
	case tLBrace, tLBracket, tLt, tBar, tAmp, tStr, tNum, tBigInt, tStar, tQuestion, tBang, tDotDotDot, tNoSubTpl, tTplHead:
		return true
	case tIdent:
		switch p.val() {
		case "any", "unknown", "string", "number", "bigint", "boolean", "readonly", "symbol", "unique", "void", "undefined",
			"null", "this", "typeof", "never", "new", "true", "false", "object", "infer", "import", "asserts":
			return true
		case "function":
			return !inStartOfParameter
		}
	case tMinus:
		return !inStartOfParameter && p.lookAhead(func() bool { p.next(); return p.tok() == tNum || p.tok() == tBigInt })
	case tLParen:
		return !inStartOfParameter && p.lookAhead(func() bool {
			p.next()
			return p.tok() == tRParen || p.isStartOfParameter() || p.isStartOfType(false)
		})
	}
	return p.isIdentifier()
}

func (p *parser) isStartOfParameter() bool {
	return p.tok() == tDotDotDot || p.tok() == tLBrace || p.tok() == tLBracket || p.tok() == tPrivate || p.isBindingIdentifier() ||
		p.tok() == tIdent && modifierKinds[p.val()] || p.tok() == tAt || p.isStartOfType(true)
}

func (p *parser) parseNonArrayType() *ast.Node {
	st := p.start()
	switch p.tok() {
	case tStar, tStarEq, tQuestion, tQQ, tBang:
		fail("JSDoc types can only be used inside documentation comments.")
	case tNoSubTpl:
		lit := p.parseTemplateType()
		return node("TSLiteralType", st, lit.End).Set("literal", lit)
	case tStr, tNum, tBigInt:
		lit := p.parseLiteral()
		return node("TSLiteralType", st, lit.End).Set("literal", lit)
	case tMinus:
		if p.lookAhead(func() bool { p.next(); return p.tok() == tNum || p.tok() == tBigInt }) {
			p.next()
			lit := p.parseLiteral()
			u := node("UnaryExpression", st, lit.End).Set("argument", lit).Set("operator", "-").Set("prefix", true)
			return node("TSLiteralType", st, lit.End).Set("literal", u)
		}
		return p.parseTypeReference()
	case tLBrace:
		if p.lookAhead(p.isStartOfMappedType) {
			return p.parseMappedType()
		}
		members := p.parseObjectTypeMembers()
		return p.fin(node("TSTypeLiteral", st, 0)).Set("members", members)
	case tLBracket:
		return p.parseTupleType()
	case tLParen:
		p.next()
		t := p.parseType()
		p.expect(tRParen)
		return t
	case tTplHead:
		return p.parseTemplateType()
	case tIdent:
		v := p.val()
		if kt, ok := keywordTypes[v]; ok {
			if n := p.tryParse(func() *ast.Node {
				p.next()
				if p.tok() == tDot {
					return nil
				}
				return node(kt, st, p.lastEnd)
			}); n != nil {
				return n
			}
			return p.parseTypeReference()
		}
		switch v {
		case "true", "false":
			lit := p.parsePrimaryExpression()
			return node("TSLiteralType", st, lit.End).Set("literal", lit)
		case "null":
			p.next()
			return node("TSNullKeyword", st, p.lastEnd)
		case "function":
			fail("JSDoc types can only be used inside documentation comments.")
		case "void":
			p.next()
			return node("TSVoidKeyword", st, p.lastEnd)
		case "this":
			p.next()
			th := node("TSThisType", st, p.lastEnd)
			if p.is("is") && !p.nl() {
				p.next()
				t := p.parseType()
				return p.fin(node("TSTypePredicate", st, 0)).Set("asserts", false).Set("parameterName", th).
					Set("typeAnnotation", node("TSTypeAnnotation", t.Start, t.End).Set("typeAnnotation", t))
			}
			return th
		case "typeof":
			if p.lookAhead(func() bool { p.next(); return p.is("import") }) {
				return p.parseImportType()
			}
			return p.parseTypeQuery()
		case "import":
			return p.parseImportType()
		case "asserts":
			if p.lookAhead(p.nextIsIdentOrKeywordOnSameLine) {
				p.next()
				var param *ast.Node
				if p.is("this") {
					pst := p.start()
					p.next()
					param = node("TSThisType", pst, p.lastEnd)
				} else {
					param = p.parseIdentifier()
				}
				var ta any
				if p.optWord("is") {
					t := p.parseType()
					ta = node("TSTypeAnnotation", t.Start, t.End).Set("typeAnnotation", t)
				}
				return p.fin(node("TSTypePredicate", st, 0)).Set("asserts", true).Set("parameterName", param).Set("typeAnnotation", ta)
			}
		}
	}
	return p.parseTypeReference()
}

func (p *parser) parseTypeReference() *ast.Node {
	st := p.start()
	name := p.parseEntityName(true)
	var ta *ast.Node
	if !p.nl() && p.s.reScanLessThan() == tLt {
		ta = p.parseTypeArgumentsBracketed()
	}
	n := p.fin(node("TSTypeReference", st, 0))
	setOpt(n, "typeArguments", ta)
	return n.Set("typeName", name)
}

func (p *parser) parseEntityName(allowReserved bool) *ast.Node {
	st := p.start()
	var e *ast.Node
	if allowReserved {
		e = p.parseIdentifierName()
	} else {
		e = p.parseIdentifier()
	}
	for p.optional(tDot) {
		if p.tok() == tLt {
			break
		}
		var right *ast.Node
		if p.nl() && p.identOrKeyword() && p.lookAhead(p.nextIsIdentOrKeywordOnSameLine) {
			fail("Identifier expected.")
		}
		if p.tok() == tPrivate {
			fail("Identifier expected.")
		}
		if allowReserved {
			right = p.parseIdentifierName()
		} else {
			right = p.parseIdentifier()
		}
		e = p.fin(node("TSQualifiedName", st, 0)).Set("left", e).Set("right", right)
	}
	return e
}

func (p *parser) parseTypeArgumentsBracketed() *ast.Node {
	st := p.start()
	p.expect(tLt)
	params := emptyList()
	for p.tok() != tGt {
		params = append(params, p.parseType())
		if !p.optional(tComma) {
			break
		}
	}
	p.expect(tGt)
	if len(params) == 0 {
		fail("Type argument list cannot be empty.")
	}
	return p.fin(node("TSTypeParameterInstantiation", st, 0)).Set("params", params)
}

func (p *parser) parseTypeQuery() *ast.Node {
	st := p.start()
	p.next()
	name := p.parseEntityName(true)
	// isThisInTypeQuery: `typeof this.x` uses a ThisExpression.
	left := name
	var parent *ast.Node
	for left.Type == "TSQualifiedName" {
		parent = left
		left = left.N("left")
	}
	if left.S("name") == "this" && left.End-left.Start == 4 {
		th := node("ThisExpression", left.Start, left.End)
		if parent == nil {
			name = th
		} else {
			parent.Set("left", th)
		}
	}
	var ta *ast.Node
	if !p.nl() && p.tok() == tLt {
		ta = p.parseTypeArgumentsBracketed()
	}
	n := p.fin(node("TSTypeQuery", st, 0)).Set("exprName", name)
	setOpt(n, "typeArguments", ta)
	return n
}

func (p *parser) parseImportType() *ast.Node {
	st := p.start()
	isTypeOf := p.optWord("typeof")
	ist := p.start()
	p.expectWord("import")
	p.expect(tLParen)
	arg := p.parseType()
	if arg.Type != "TSLiteralType" || arg.N("literal").Type != "Literal" {
		fail("String literal expected.")
	}
	var options *ast.Node
	if p.optional(tComma) {
		ost := p.start()
		p.expect(tLBrace)
		wst, wend := p.start(), 0
		wname := p.val()
		if !p.is("with") && !p.is("assert") {
			p.unexpected("with")
		}
		p.next()
		wend = p.lastEnd
		p.expect(tColon)
		ast0 := p.start()
		p.expect(tLBrace)
		props := emptyList()
		for p.tok() != tRBrace {
			pst := p.start()
			var key *ast.Node
			if p.identOrKeyword() {
				key = p.parseIdentifierName()
			} else if p.tok() == tStr {
				key = p.parseLiteral()
			} else {
				p.unexpected("Identifier")
			}
			p.expect(tColon)
			v := p.parseAssignmentExpression(true)
			props = append(props, p.fin(node("Property", pst, 0)).Set("computed", false).Set("key", key).Set("kind", "init").
				Set("method", false).Set("optional", false).Set("shorthand", false).Set("value", v))
			if !p.optional(tComma) {
				break
			}
		}
		p.expect(tRBrace)
		value := p.fin(node("ObjectExpression", ast0, 0)).Set("properties", props)
		p.optional(tComma)
		p.expect(tRBrace)
		key := p.newIdent(wname, wst, wend)
		prop := node("Property", wst, value.End).Set("computed", false).Set("key", key).Set("kind", "init").
			Set("method", false).Set("optional", false).Set("shorthand", false).Set("value", value)
		options = p.fin(node("ObjectExpression", ost, 0)).Set("properties", []*ast.Node{prop})
	}
	p.expect(tRParen)
	var qualifier *ast.Node
	if p.optional(tDot) {
		qualifier = p.parseEntityName(true)
	}
	var ta *ast.Node
	if !p.nl() && p.s.reScanLessThan() == tLt {
		ta = p.parseTypeArgumentsBracketed()
	}
	rst := st
	if isTypeOf {
		rst = ist
	}
	n := p.fin(node("TSImportType", rst, 0)).Set("options", options).Set("qualifier", qualifier).Set("source", arg.N("literal")).Set("typeArguments", ta)
	if isTypeOf {
		return p.fin(node("TSTypeQuery", st, 0)).Set("exprName", n)
	}
	return n
}

func (p *parser) isStartOfMappedType() bool {
	p.next()
	if p.tok() == tPlus || p.tok() == tMinus {
		p.next()
		return p.is("readonly")
	}
	if p.is("readonly") {
		p.next()
	}
	if p.tok() != tLBracket {
		return false
	}
	p.next()
	if !p.isIdentifier() {
		return false
	}
	p.next()
	return p.is("in")
}

func (p *parser) parseMappedType() *ast.Node {
	st := p.start()
	p.expect(tLBrace)
	var readonly any
	if p.is("readonly") || p.tok() == tPlus || p.tok() == tMinus {
		if p.is("readonly") {
			readonly = true
			p.next()
		} else {
			readonly = tokText[p.tok()]
			p.next()
			p.expectWord("readonly")
		}
	}
	p.expect(tLBracket)
	key := p.parseIdentifierName()
	p.expectWord("in")
	constraint := p.parseType()
	var nameType *ast.Node
	if p.optWord("as") {
		nameType = p.parseType()
	}
	p.expect(tRBracket)
	var optional any = false
	if p.tok() == tQuestion || p.tok() == tPlus || p.tok() == tMinus {
		if p.tok() == tQuestion {
			optional = true
			p.next()
		} else {
			optional = tokText[p.tok()]
			p.next()
			p.expect(tQuestion)
		}
	}
	var ta *ast.Node
	if p.optional(tColon) {
		ta = p.parseType()
	}
	p.parseSemicolon()
	if p.tok() != tRBrace {
		fail("Mapped type members are not supported.")
	}
	p.expect(tRBrace)
	n := p.fin(node("TSMappedType", st, 0)).Set("constraint", constraint).Set("key", key).Set("nameType", nameType).Set("optional", optional)
	if readonly != nil {
		n.Set("readonly", readonly)
	}
	setOpt(n, "typeAnnotation", ta)
	return n
}

func (p *parser) parseTupleType() *ast.Node {
	st := p.start()
	p.expect(tLBracket)
	els := emptyList()
	for p.tok() != tRBracket {
		els = append(els, p.parseTupleElement())
		if !p.optional(tComma) {
			break
		}
	}
	p.expect(tRBracket)
	return p.fin(node("TSTupleType", st, 0)).Set("elementTypes", els)
}

func (p *parser) isNextColonOrQuestionColon() bool {
	p.next()
	if p.tok() == tColon {
		return true
	}
	return p.tok() == tQuestion && p.next() == tColon
}

func (p *parser) parseTupleElement() *ast.Node {
	if p.lookAhead(func() bool {
		if p.tok() == tDotDotDot {
			p.next()
		}
		return p.identOrKeyword() && p.isNextColonOrQuestionColon()
	}) {
		st := p.start()
		rest := p.optional(tDotDotDot)
		label := p.parseIdentifierName()
		q := p.optional(tQuestion)
		p.expect(tColon)
		t := p.parseTupleElementType()
		m := p.fin(node("TSNamedTupleMember", st, 0)).Set("elementType", t).Set("label", label).Set("optional", q)
		if rest {
			m.Start = label.Start
			return p.fin(node("TSRestType", st, 0)).Set("typeAnnotation", m)
		}
		return m
	}
	return p.parseTupleElementType()
}

func (p *parser) parseTupleElementType() *ast.Node {
	st := p.start()
	if p.optional(tDotDotDot) {
		t := p.parseType()
		return p.fin(node("TSRestType", st, 0)).Set("typeAnnotation", t)
	}
	t := p.parseType()
	if t.Type == "JSDocNullable" {
		return node("TSOptionalType", t.Start, t.End).Set("typeAnnotation", t.N("type"))
	}
	return t
}

func (p *parser) parseTemplateType() *ast.Node {
	st := p.start()
	if p.tok() == tNoSubTpl {
		el := p.templateElement(false, true)
		return p.fin(node("TemplateLiteral", st, 0)).Set("expressions", emptyList()).Set("quasis", []*ast.Node{el})
	}
	quasis := []*ast.Node{p.templateElement(false, true)}
	types := emptyList()
	for {
		types = append(types, p.parseType())
		if p.tok() != tRBrace {
			p.unexpected("}")
		}
		p.s.reScanTemplate()
		el := p.templateElement(false, true)
		quasis = append(quasis, el)
		if el.B("tail") {
			break
		}
	}
	return p.fin(node("TSTemplateLiteralType", st, 0)).Set("quasis", quasis).Set("types", types)
}

// ---- type parameters ----

func (p *parser) parseTypeParameters() *ast.Node {
	if p.tok() != tLt {
		return nil
	}
	inOut := p.inOutOK
	p.inOutOK = false
	defer func() { p.inOutOK = inOut }()
	st := p.start()
	p.next()
	params := emptyList()
	for p.tok() != tGt {
		params = append(params, p.parseTypeParameter(inOut))
		if !p.optional(tComma) {
			break
		}
	}
	p.expect(tGt)
	if len(params) == 0 {
		fail("Type parameter list cannot be empty.")
	}
	return p.fin(node("TSTypeParameterDeclaration", st, 0)).Set("params", params)
}

func (p *parser) parseTypeParameter(inOutOK bool) *ast.Node {
	st := p.start()
	m := p.parseModifiers(false, true, false)
	for _, x := range m.plain() {
		if x.kind != "const" && x.kind != "in" && x.kind != "out" || x.kind != "const" && !inOutOK {
			fail("Modifier cannot appear on a type parameter.")
		}
	}
	name := p.parseIdentifier()
	var constraint, def *ast.Node
	if p.optWord("extends") {
		if p.isStartOfType(false) || !p.isStartOfExpression() {
			constraint = p.parseType()
		} else {
			fail("Type expected.")
		}
	}
	if p.optional(tEq) {
		def = p.parseType()
	}
	n := p.fin(node("TSTypeParameter", st, 0)).Set("const", m.has("const"))
	setOpt(n, "constraint", constraint)
	setOpt(n, "default", def)
	return n.Set("in", m.has("in")).Set("name", name).Set("out", m.has("out"))
}

// ---- type members ----

func (p *parser) parseObjectTypeMembers() []*ast.Node {
	p.expect(tLBrace)
	members := emptyList()
	for p.tok() != tRBrace {
		if p.tok() == tEOF {
			p.unexpected("}")
		}
		members = append(members, p.parseTypeMember())
	}
	p.expect(tRBrace)
	return members
}

func (p *parser) typeMemberSemicolon() {
	if p.optional(tComma) {
		return
	}
	p.parseSemicolon()
}

func (p *parser) parseSignatureMember(typ string) *ast.Node {
	st := p.start()
	if typ == "TSConstructSignatureDeclaration" {
		p.next()
	}
	tp := p.parseTypeParameters()
	params := p.parseParameters(false, false)
	ret := p.parseMemberReturnType()
	p.typeMemberSemicolon()
	n := p.fin(node(typ, st, 0)).Set("params", params)
	setOpt(n, "returnType", ret)
	setOpt(n, "typeParameters", tp)
	return n
}

func (p *parser) parseMemberReturnType() *ast.Node {
	if p.tok() == tArrow {
		fail("':' expected.")
	}
	return p.parseReturnType(tColon)
}

func (p *parser) parseTypeMember() *ast.Node {
	if p.tok() == tLParen || p.tok() == tLt {
		return p.parseSignatureMember("TSCallSignatureDeclaration")
	}
	if p.is("new") && p.lookAhead(func() bool { p.next(); return p.tok() == tLParen || p.tok() == tLt }) {
		return p.parseSignatureMember("TSConstructSignatureDeclaration")
	}
	st := p.start()
	m := p.parseModifiers(false, false, false)
	if p.isIndexSignature() {
		p.checkMods(m, "indexSig", false, false)
	} else {
		p.checkMods(m, "propSig", false, false)
	}
	for _, kind := range []string{"get", "set"} {
		if p.parseContextualModifier(kind) {
			key, computed := p.parsePropertyName()
			tp := p.parseTypeParameters()
			params := p.parseParameters(false, false)
			ret := p.parseMemberReturnType()
			if p.tok() == tLBrace {
				fail("An implementation cannot be declared in type contexts.")
			}
			p.typeMemberSemicolon()
			return p.methodSignature(st, m, key, computed, kind, false, params, ret, tp)
		}
	}
	if p.isIndexSignature() {
		return p.parseIndexSignature(st, m)
	}
	key, computed := p.parsePropertyName()
	q := p.optional(tQuestion)
	if p.tok() == tLParen || p.tok() == tLt {
		tp := p.parseTypeParameters()
		params := p.parseParameters(false, false)
		ret := p.parseMemberReturnType()
		p.typeMemberSemicolon()
		return p.methodSignature(st, m, key, computed, "method", q, params, ret, tp)
	}
	var ta *ast.Node
	if p.optional(tColon) {
		ta = p.colonTypeAnnotation()
	}
	if p.tok() == tEq {
		fail("A property signature cannot have an initializer.")
	}
	p.typeMemberSemicolon()
	n := p.fin(node("TSPropertySignature", st, 0))
	if a := m.accessibility(); a != nil {
		n.Set("accessibility", a)
	}
	n.Set("computed", computed).Set("key", key).Set("optional", q).Set("readonly", m.has("readonly")).Set("static", m.has("static"))
	setOpt(n, "typeAnnotation", ta)
	return n
}

func (p *parser) methodSignature(st int, m *mods, key *ast.Node, computed bool, kind string, optional bool, params []*ast.Node, ret, tp *ast.Node) *ast.Node {
	n := p.fin(node("TSMethodSignature", st, 0))
	if a := m.accessibility(); a != nil {
		n.Set("accessibility", a)
	}
	n.Set("computed", computed).Set("key", key).Set("kind", kind).Set("optional", optional).Set("params", params).Set("readonly", m.has("readonly"))
	setOpt(n, "returnType", ret)
	n.Set("static", m.has("static"))
	setOpt(n, "typeParameters", tp)
	return n
}

func (p *parser) isIndexSignature() bool {
	return p.tok() == tLBracket && p.lookAhead(func() bool {
		p.next()
		if p.tok() == tDotDotDot || p.tok() == tRBracket {
			return true
		}
		if p.tok() == tIdent && modifierKinds[p.val()] {
			p.next()
			if p.isIdentifier() {
				return true
			}
		} else if !p.isIdentifier() {
			return false
		} else {
			p.next()
		}
		if p.tok() == tColon || p.tok() == tComma {
			return true
		}
		if p.tok() != tQuestion {
			return false
		}
		p.next()
		return p.tok() == tColon || p.tok() == tComma || p.tok() == tRBracket
	})
}

func (p *parser) parseIndexSignature(st int, m *mods) *ast.Node {
	p.expect(tLBracket)
	params := emptyList()
	for p.tok() != tRBracket {
		params = append(params, p.parseParameter(true))
		if !p.optional(tComma) {
			break
		}
	}
	p.expect(tRBracket)
	var ta *ast.Node
	if p.optional(tColon) {
		ta = p.colonTypeAnnotation()
	}
	p.typeMemberSemicolon()
	n := p.fin(node("TSIndexSignature", st, 0))
	if a := m.accessibility(); a != nil {
		n.Set("accessibility", a)
	}
	n.Set("parameters", params).Set("readonly", m.has("readonly")).Set("static", m.has("static"))
	setOpt(n, "typeAnnotation", ta)
	return n
}
