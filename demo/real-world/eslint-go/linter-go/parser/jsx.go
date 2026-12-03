// Ports acorn-jsx 5.3.2 (acorn-jsx/index.js): the JSX tokenizer (jsx_readToken,
// jsx_readNewLine, jsx_readString, jsx_readEntity, jsx_readWord) and parser
// (jsx_parseIdentifier ... jsx_parseElement), with espree 11.2.0's jsx_readString override.
// The readToken, updateContext and parseExprAtom overrides are in tokenize.go and
// expression.go.

package parser

import (
	"strconv"

	"eslintgo/ast"
)

func (p *parser) jsxReadToken() {
	var out []uint16
	chunkStart := p.pos
	for {
		if p.pos >= len(p.input) {
			p.raise(p.start, "Unterminated JSX contents")
		}
		ch := int(p.input[p.pos])
		switch ch {
		case 60, 123:
			if p.pos == p.start {
				if ch == 60 && p.exprAllowed {
					p.pos++
					p.finishToken(ttJsxTagStart)
					return
				}
				p.getTokenFromCode(ch)
				return
			}
			out = append(out, p.input[chunkStart:p.pos]...)
			p.finishTokenVal(ttJsxText, string(ast.WTF8(nil, out)))
			return
		case 38:
			out = append(out, p.input[chunkStart:p.pos]...)
			out = p.jsxReadEntity(out)
			chunkStart = p.pos
		case 62, 125:
			c := string(rune(ch))
			alt := "&rbrace;"
			if ch == 62 {
				alt = "&gt;"
			}
			p.raise(p.pos, "Unexpected token `"+c+"`. Did you mean `"+alt+"` or `{\""+c+"\"}`?")
		default:
			if isNewLine(ch) {
				out = append(out, p.input[chunkStart:p.pos]...)
				out = p.jsxReadNewLine(out, true)
				chunkStart = p.pos
			} else {
				p.pos++
			}
		}
	}
}

func (p *parser) jsxReadNewLine(out []uint16, normalizeCRLF bool) []uint16 {
	ch := p.input[p.pos]
	p.pos++
	if ch == 13 && p.charCodeAt(p.pos) == 10 {
		p.pos++
		if normalizeCRLF {
			out = append(out, '\n')
		} else {
			out = append(out, '\r', '\n')
		}
	} else {
		out = append(out, ch)
	}
	p.curLine++
	p.lineStart = p.pos
	return out
}

func (p *parser) jsxReadString(quote int) {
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
		if ch == 38 {
			out = append(out, p.input[chunkStart:p.pos]...)
			out = p.jsxReadEntity(out)
			chunkStart = p.pos
		} else if isNewLine(ch) {
			out = append(out, p.input[chunkStart:p.pos]...)
			out = p.jsxReadNewLine(out, false)
			chunkStart = p.pos
		} else {
			p.pos++
		}
	}
	out = append(out, p.input[chunkStart:p.pos]...)
	p.pos++
	p.finishTokenVal(ttString, string(ast.WTF8(nil, out)))
	// espree: the next string token is a JSX attribute value.
	p.state.jsxAttrValueToken = true
}

func isAllDigits(s []uint16, hex bool) bool {
	if len(s) == 0 {
		return false
	}
	for _, c := range s {
		if c >= '0' && c <= '9' {
			continue
		}
		if hex && (c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}

func (p *parser) jsxReadEntity(out []uint16) []uint16 {
	var str []uint16
	count := 0
	var entity []uint16
	found := false
	if p.charCodeAt(p.pos) != '&' {
		p.raise(p.pos, "Entity must start with an ampersand")
	}
	p.pos++
	startPos := p.pos
	for p.pos < len(p.input) && count < 10 {
		count++
		ch := p.input[p.pos]
		p.pos++
		if ch == ';' {
			if len(str) > 0 && str[0] == '#' {
				if len(str) > 1 && str[1] == 'x' {
					s := str[2:]
					if isAllDigits(s, true) {
						v, _ := strconv.ParseUint(string(ast.WTF8(nil, s)), 16, 64)
						entity, found = []uint16{uint16(v)}, true
					}
				} else {
					s := str[1:]
					if isAllDigits(s, false) {
						v, _ := strconv.ParseUint(string(ast.WTF8(nil, s)), 10, 64)
						entity, found = []uint16{uint16(v)}, true
					}
				}
			} else if e, ok := xhtmlEntities[string(ast.WTF8(nil, str))]; ok {
				entity, found = ast.UTF16(e), true
			}
			break
		}
		str = append(str, ch)
	}
	// `if (!entity)`: an empty string is falsy too, but no entity is empty.
	if !found {
		p.pos = startPos
		return append(out, '&')
	}
	return append(out, entity...)
}

func (p *parser) jsxReadWord() {
	start := p.pos
	for {
		p.pos++
		ch := p.charCodeAt(p.pos)
		if !(isIdentifierChar(ch, true) || ch == 45) {
			break
		}
	}
	p.finishTokenVal(ttJsxName, p.slice(start, p.pos))
}

func (p *parser) jsxParseIdentifier() *ast.Node {
	node := p.startNode()
	if p.typ == ttJsxName {
		node.Name = p.value
	} else if p.typ.keyword != "" {
		node.Name = p.typ.keyword
	} else {
		p.unexpected()
	}
	p.next(false)
	return p.finishNode(node, "JSXIdentifier")
}

func (p *parser) jsxParseNamespacedName() *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	name := p.jsxParseIdentifier()
	if !p.eat(ttColon) {
		return name
	}
	node := p.startNodeAt(startPos, startLoc)
	node.Namespace = name
	node.NameNode = p.jsxParseIdentifier()
	return p.finishNode(node, "JSXNamespacedName")
}

func (p *parser) jsxParseElementName() *ast.Node {
	if p.typ == ttJsxTagEnd {
		return nil
	}
	startPos, startLoc := p.start, p.startLoc
	node := p.jsxParseNamespacedName()
	if p.typ == ttDot && node.Type == "JSXNamespacedName" {
		p.unexpected()
	}
	for p.eat(ttDot) {
		newNode := p.startNodeAt(startPos, startLoc)
		newNode.Object = node
		newNode.Property = p.jsxParseIdentifier()
		node = p.finishNode(newNode, "JSXMemberExpression")
	}
	return node
}

func (p *parser) jsxParseAttributeValue() *ast.Node {
	switch p.typ {
	case ttBraceL:
		node := p.jsxParseExpressionContainer()
		if node.Expression.Type == "JSXEmptyExpression" {
			p.raise(node.Start(), "JSX attributes must only be assigned a non-empty expression")
		}
		return node
	case ttJsxTagStart, ttString:
		return p.parseExprAtom(nil, "", false)
	}
	p.raise(p.start, "JSX value should be either an expression or a quoted JSX text")
	return nil
}

func (p *parser) jsxParseEmptyExpression() *ast.Node {
	node := p.startNodeAt(p.lastTokEnd, p.lastTokEndLoc)
	return p.finishNodeAt(node, "JSXEmptyExpression", p.start, p.startLoc)
}

func (p *parser) jsxParseExpressionContainer() *ast.Node {
	node := p.startNode()
	p.next(false)
	if p.typ == ttBraceR {
		node.Expression = p.jsxParseEmptyExpression()
	} else {
		node.Expression = p.parseExpression("", nil)
	}
	p.expect(ttBraceR)
	return p.finishNode(node, "JSXExpressionContainer")
}

func (p *parser) jsxParseAttribute() *ast.Node {
	node := p.startNode()
	if p.eat(ttBraceL) {
		p.expect(ttEllipsis)
		node.Argument = p.parseMaybeAssign("", nil, nil)
		p.expect(ttBraceR)
		return p.finishNode(node, "JSXSpreadAttribute")
	}
	node.NameNode = p.jsxParseNamespacedName()
	if p.eat(ttEq) {
		node.Value = p.jsxParseAttributeValue()
	} else {
		node.Value = nil
	}
	return p.finishNode(node, "JSXAttribute")
}

func (p *parser) jsxParseOpeningElementAt(startPos int, startLoc ast.Position) *ast.Node {
	node := p.startNodeAt(startPos, startLoc)
	node.Attributes = []*ast.Node{}
	nodeName := p.jsxParseElementName()
	if nodeName != nil {
		node.NameNode = nodeName
	}
	for p.typ != ttSlash && p.typ != ttJsxTagEnd {
		node.Attributes = append(node.Attributes, p.jsxParseAttribute())
	}
	node.SelfClosing = p.eat(ttSlash)
	p.expect(ttJsxTagEnd)
	if nodeName != nil {
		return p.finishNode(node, "JSXOpeningElement")
	}
	return p.finishNode(node, "JSXOpeningFragment")
}

func (p *parser) jsxParseClosingElementAt(startPos int, startLoc ast.Position) *ast.Node {
	node := p.startNodeAt(startPos, startLoc)
	nodeName := p.jsxParseElementName()
	if nodeName != nil {
		node.NameNode = nodeName
	}
	p.expect(ttJsxTagEnd)
	if nodeName != nil {
		return p.finishNode(node, "JSXClosingElement")
	}
	return p.finishNode(node, "JSXClosingFragment")
}

// getQualifiedJSXName transforms a JSX element name to a string ("" for none).
func getQualifiedJSXName(object *ast.Node) (string, bool) {
	if object == nil {
		return "", false
	}
	switch object.Type {
	case "JSXIdentifier":
		return object.Name, true
	case "JSXNamespacedName":
		return object.Namespace.Name + ":" + object.NameNode.Name, true
	case "JSXMemberExpression":
		a, _ := getQualifiedJSXName(object.Object)
		b, _ := getQualifiedJSXName(object.Property)
		return a + "." + b, true
	}
	return "", false
}

func (p *parser) jsxParseElementAt(startPos int, startLoc ast.Position) *ast.Node {
	node := p.startNodeAt(startPos, startLoc)
	children := []*ast.Node{}
	openingElement := p.jsxParseOpeningElementAt(startPos, startLoc)
	var closingElement *ast.Node

	if !openingElement.SelfClosing {
	contents:
		for {
			switch p.typ {
			case ttJsxTagStart:
				startPos, startLoc = p.start, p.startLoc
				p.next(false)
				if p.eat(ttSlash) {
					closingElement = p.jsxParseClosingElementAt(startPos, startLoc)
					break contents
				}
				children = append(children, p.jsxParseElementAt(startPos, startLoc))
			case ttJsxText:
				children = append(children, p.parseExprAtom(nil, "", false))
			case ttBraceL:
				children = append(children, p.jsxParseExpressionContainer())
			default:
				p.unexpected()
			}
		}
		cn, cok := getQualifiedJSXName(closingElement.NameNode)
		on, ook := getQualifiedJSXName(openingElement.NameNode)
		if cn != on || cok != ook {
			p.raise(closingElement.Start(), "Expected corresponding JSX closing tag for <"+jsxNameOrUndefined(on, ook)+">")
		}
	}
	if openingElement.NameNode != nil {
		node.OpeningElement = openingElement
		node.ClosingElement = closingElement
	} else {
		node.OpeningFragment = openingElement
		node.ClosingFragment = closingElement
	}
	node.Children = children
	if p.typ == ttRelational && p.value == "<" {
		p.raise(p.start, "Adjacent JSX elements must be wrapped in an enclosing tag")
	}
	if openingElement.NameNode != nil {
		return p.finishNode(node, "JSXElement")
	}
	return p.finishNode(node, "JSXFragment")
}

func jsxNameOrUndefined(s string, ok bool) string {
	if !ok {
		return "undefined"
	}
	return s
}

func (p *parser) jsxParseText() *ast.Node {
	node := p.parseLiteral()
	node.Type = "JSXText"
	node.LitKind = ast.LitNone
	return node
}

func (p *parser) jsxParseElement() *ast.Node {
	startPos, startLoc := p.start, p.startLoc
	p.next(false)
	return p.jsxParseElementAt(startPos, startLoc)
}
