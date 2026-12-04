// Ports acorn 8.19.0 (acorn/dist/acorn.js): lval.js (toAssignable, toAssignableList,
// parseSpread, parseRestBinding, parseBindingAtom, parseBindingList, parseMaybeDefault,
// checkLValSimple, checkLValPattern, checkLValInnerPattern).

package parser

import (
	"eslintgo/ast"
)

func (p *parser) toAssignable(node *ast.Node, isBinding bool, r *destructuringErrors) *ast.Node {
	if p.options.ecmaVersion >= 6 && node != nil {
		switch node.Type {
		case "Identifier":
			if p.inAsync() && node.Name == "await" {
				p.raise(node.Start(), "Cannot use 'await' as identifier inside an async function")
			}
		case "ObjectPattern", "ArrayPattern", "AssignmentPattern", "RestElement":
		case "ObjectExpression":
			node.Type = "ObjectPattern"
			if r != nil {
				p.checkPatternErrors(r, true)
			}
			for _, prop := range node.Properties {
				p.toAssignable(prop, isBinding, nil)
				if prop.Type == "RestElement" && (prop.Argument.Type == "ArrayPattern" || prop.Argument.Type == "ObjectPattern") {
					p.raise(prop.Argument.Start(), "Unexpected token")
				}
			}
		case "Property":
			if node.Kind != "init" {
				p.raise(node.Key.Start(), "Object pattern can't contain getter or setter")
			}
			p.toAssignable(node.Value, isBinding, nil)
		case "ArrayExpression":
			node.Type = "ArrayPattern"
			if r != nil {
				p.checkPatternErrors(r, true)
			}
			p.toAssignableList(node.Elements, isBinding)
		case "SpreadElement":
			node.Type = "RestElement"
			p.toAssignable(node.Argument, isBinding, nil)
			if node.Argument.Type == "AssignmentPattern" {
				p.raise(node.Argument.Start(), "Rest elements cannot have a default value")
			}
		case "AssignmentExpression":
			if node.Operator != "=" {
				p.raise(node.Left.End(), "Only '=' operator can be used for specifying default value.")
			}
			node.Type = "AssignmentPattern"
			node.Operator = ""
			p.toAssignable(node.Left, isBinding, nil)
		case "ChainExpression":
			p.raiseRecoverable(node.Start(), "Optional chaining cannot appear in left-hand side")
		case "MemberExpression":
			if !isBinding {
				break
			}
			p.raise(node.Start(), "Assigning to rvalue")
		default:
			p.raise(node.Start(), "Assigning to rvalue")
		}
	} else if r != nil {
		p.checkPatternErrors(r, true)
	}
	return node
}

func (p *parser) toAssignableList(exprList []*ast.Node, isBinding bool) []*ast.Node {
	end := len(exprList)
	for i := 0; i < end; i++ {
		if elt := exprList[i]; elt != nil {
			p.toAssignable(elt, isBinding, nil)
		}
	}
	if end > 0 {
		last := exprList[end-1]
		if p.options.ecmaVersion == 6 && isBinding && last != nil && last.Type == "RestElement" && last.Argument.Type != "Identifier" {
			p.unexpectedAt(last.Argument.Start())
		}
	}
	return exprList
}

func (p *parser) parseSpread(r *destructuringErrors) *ast.Node {
	node := p.startNode()
	p.next(false)
	node.Argument = p.parseMaybeAssign("", r, nil)
	return p.finishNode(node, "SpreadElement")
}

func (p *parser) parseRestBinding() *ast.Node {
	node := p.startNode()
	p.next(false)
	if p.options.ecmaVersion == 6 && p.typ != ttName {
		p.unexpected()
	}
	node.Argument = p.parseBindingAtom()
	return p.finishNode(node, "RestElement")
}

func (p *parser) parseBindingAtom() *ast.Node {
	if p.options.ecmaVersion >= 6 {
		switch p.typ {
		case ttBracketL:
			node := p.startNode()
			p.next(false)
			node.Elements = p.parseBindingList(ttBracketR, true, true, false)
			return p.finishNode(node, "ArrayPattern")
		case ttBraceL:
			return p.parseObj(true, nil)
		}
	}
	return p.parseIdent(false)
}

func (p *parser) parseBindingList(close *tokenType, allowEmpty, allowTrailingComma, allowModifiers bool) []*ast.Node {
	elts := []*ast.Node{}
	first := true
	for !p.eat(close) {
		if first {
			first = false
		} else {
			p.expect(ttComma)
		}
		if allowEmpty && p.typ == ttComma {
			elts = append(elts, nil)
		} else if allowTrailingComma && p.afterTrailingComma(close, false) {
			break
		} else if p.typ == ttEllipsis {
			rest := p.parseRestBinding()
			elts = append(elts, rest)
			if p.typ == ttComma {
				p.raiseRecoverable(p.start, "Comma is not permitted after the rest element")
			}
			p.expect(close)
			break
		} else {
			elts = append(elts, p.parseMaybeDefault(p.start, p.startLoc, nil))
		}
	}
	return elts
}

func (p *parser) parseMaybeDefault(startPos int, startLoc ast.Position, left *ast.Node) *ast.Node {
	if left == nil {
		left = p.parseBindingAtom()
	}
	if p.options.ecmaVersion < 6 || !p.eat(ttEq) {
		return left
	}
	node := p.startNodeAt(startPos, startLoc)
	node.Left = left
	node.Right = p.parseMaybeAssign("", nil, nil)
	return p.finishNode(node, "AssignmentPattern")
}

func (p *parser) checkLValSimple(expr *ast.Node, bindingType int, checkClashes map[string]bool) {
	isBind := bindingType != bindNone
	switch expr.Type {
	case "Identifier":
		if p.strict && p.reservedWordsStrictBind[expr.Name] {
			if isBind {
				p.raiseRecoverable(expr.Start(), "Binding "+expr.Name+" in strict mode")
			}
			p.raiseRecoverable(expr.Start(), "Assigning to "+expr.Name+" in strict mode")
		}
		if isBind {
			if bindingType == bindLexical && expr.Name == "let" {
				p.raiseRecoverable(expr.Start(), "let is disallowed as a lexically bound name")
			}
			if checkClashes != nil {
				if checkClashes[expr.Name] {
					p.raiseRecoverable(expr.Start(), "Argument name clash")
				}
				checkClashes[expr.Name] = true
			}
			if bindingType != bindOutside {
				p.declareName(expr.Name, bindingType, expr.Start())
			}
		}
	case "ChainExpression":
		p.raiseRecoverable(expr.Start(), "Optional chaining cannot appear in left-hand side")
	case "MemberExpression":
		if isBind {
			p.raiseRecoverable(expr.Start(), "Binding member expression")
		}
	default:
		if isBind {
			p.raise(expr.Start(), "Binding rvalue")
		}
		p.raise(expr.Start(), "Assigning to rvalue")
	}
}

func (p *parser) checkLValPattern(expr *ast.Node, bindingType int, checkClashes map[string]bool) {
	switch expr.Type {
	case "ObjectPattern":
		for _, prop := range expr.Properties {
			p.checkLValInnerPattern(prop, bindingType, checkClashes)
		}
	case "ArrayPattern":
		for _, elem := range expr.Elements {
			if elem != nil {
				p.checkLValInnerPattern(elem, bindingType, checkClashes)
			}
		}
	default:
		p.checkLValSimple(expr, bindingType, checkClashes)
	}
}

func (p *parser) checkLValInnerPattern(expr *ast.Node, bindingType int, checkClashes map[string]bool) {
	switch expr.Type {
	case "Property":
		p.checkLValInnerPattern(expr.Value, bindingType, checkClashes)
	case "AssignmentPattern":
		p.checkLValPattern(expr.Left, bindingType, checkClashes)
	case "RestElement":
		p.checkLValPattern(expr.Argument, bindingType, checkClashes)
	default:
		p.checkLValPattern(expr, bindingType, checkClashes)
	}
}
