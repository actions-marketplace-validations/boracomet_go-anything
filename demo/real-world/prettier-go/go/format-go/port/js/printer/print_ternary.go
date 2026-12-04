// Port of Prettier 3.10.1 src/language-js/print/ternary.js (printTernary; only the default
// path: experimentalTernaries is refused by checkOptions) and print/ternary-old.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printTernary is ternary.js printTernary for ConditionalExpression, TSConditionalType and
// ConditionalTypeAnnotation.
func (p *printer) printTernary(args *printArgs) D {
	if !p.o.ExperimentalTernaries {
		return p.printTernaryOld()
	}
	p.unsupported("experimentalTernaries")
	return nil
}

// conditionalExpressionChainContainsJsx: if we have nested conditional expressions, we want
// to print them in JSX mode if there's at least one JSXElement somewhere in the tree.
func conditionalExpressionChainContainsJsx(n *ast.Node) bool {
	conditionalExpressions := []*ast.Node{n}
	for index := 0; index < len(conditionalExpressions); index++ {
		conditionalExpression := conditionalExpressions[index]
		for _, property := range []string{"test", "consequent", "alternate"} {
			node := conditionalExpression.N(property)
			if isJsxElement(node) {
				return true
			}
			if node.Type == "ConditionalExpression" {
				conditionalExpressions = append(conditionalExpressions, node)
			}
		}
	}
	return false
}

func (p *printer) printTernaryTest() D {
	n := p.path.Node()
	isConditionalExpression := n.Type == "ConditionalExpression"
	alternateNodePropertyName := "falseType"
	if isConditionalExpression {
		alternateNodePropertyName = "alternate"
	}

	parent := p.path.Parent()

	var printed D
	if isConditionalExpression {
		printed = p.print("test")
	} else {
		printed = []D{p.print("checkType"), " ", "extends", " ", p.print("extendsType")}
	}
	//     a
	//       ? b
	//       : multiline
	//         test
	//         node
	//       ^^ align(2)
	//       ? d
	//       : e
	if parent.Type == n.Type && parent.N(alternateNodePropertyName) == n {
		return doc.AlignN(2, printed)
	}
	return printed
}

var ternaryAncestorNameMap = map[string]string{
	"AssignmentExpression": "right",
	"VariableDeclarator":   "init",
	"ReturnStatement":      "argument",
	"ThrowStatement":       "argument",
	"UnaryExpression":      "argument",
	"YieldExpression":      "argument",
	"AwaitExpression":      "argument",
}

func (p *printer) shouldExtraIndentForConditionalExpression() bool {
	n := p.path.Node()
	if n.Type != "ConditionalExpression" {
		return false
	}

	var parent *ast.Node
	child := n
	for ancestorCount := 0; parent == nil; ancestorCount++ {
		node := p.path.GetParentNode(ancestorCount)
		if node == nil {
			p.unsupported("conditional expression without parent")
		}

		if (isChainElementWrapper(node) && node.N("expression") == child) ||
			(isCallExpression(node) && node.N("callee") == child) ||
			(isMemberExpression(node) && node.N("object") == child) {
			child = node
			continue
		}

		// Reached chain root

		if (node.Type == "NewExpression" && node.N("callee") == child) ||
			(isBinaryCastExpression(node) && node.N("expression") == child) {
			parent = p.path.GetParentNode(ancestorCount + 1)
			child = node
			if parent == nil {
				p.unsupported("conditional expression without parent")
			}
		} else {
			parent = node
		}
	}

	// Do not add indent to direct `ConditionalExpression`
	if child == n {
		return false
	}

	name, ok := ternaryAncestorNameMap[parent.Type]
	return ok && parent.N(name) == child
}

// printTernaryOld is ternary-old.js printTernaryOld.
func (p *printer) printTernaryOld() D {
	n := p.path.Node()
	isConditionalExpression := n.Type == "ConditionalExpression"
	consequentNodePropertyName, alternateNodePropertyName := "trueType", "falseType"
	testNodePropertyNames := []string{"checkType", "extendsType"}
	if isConditionalExpression {
		consequentNodePropertyName, alternateNodePropertyName = "consequent", "alternate"
		testNodePropertyNames = []string{"test"}
	}
	consequentNode := n.N(consequentNodePropertyName)
	alternateNode := n.N(alternateNodePropertyName)
	var parts []D

	// We print a ConditionalExpression in either "JSX mode" or "normal mode".
	// See `tests/format/jsx/jsx/conditional-expression.js` for more info.
	jsxMode := false
	parent := p.path.Parent()
	isParentTest := false
	if parent.Type == n.Type {
		for _, prop := range testNodePropertyNames {
			if parent.N(prop) == n {
				isParentTest = true
			}
		}
	}
	forceNoIndent := parent.Type == n.Type && !isParentTest

	// Find the outermost non-ConditionalExpression parent, and the outermost
	// ConditionalExpression parent. We'll use these to determine if we should
	// print in JSX mode.
	var currentParent, previousParent *ast.Node
	i := 0
	for {
		if currentParent != nil {
			previousParent = currentParent
		} else {
			previousParent = n
		}
		currentParent = p.path.GetParentNode(i)
		i++
		if !(currentParent != nil && currentParent.Type == n.Type) {
			break
		}
		every := true
		for _, prop := range testNodePropertyNames {
			if currentParent.N(prop) == previousParent {
				every = false
			}
		}
		if !every {
			break
		}
	}
	firstNonConditionalParent := currentParent
	if firstNonConditionalParent == nil {
		firstNonConditionalParent = parent
	}
	lastConditionalParent := previousParent

	if isConditionalExpression &&
		(isJsxElement(n.N(testNodePropertyNames[0])) ||
			isJsxElement(consequentNode) ||
			isJsxElement(alternateNode) ||
			conditionalExpressionChainContainsJsx(lastConditionalParent)) {
		jsxMode = true
		forceNoIndent = true

		// Even though they don't need parens, we wrap (almost) everything in
		// parens when using ?: within JSX, because the parens are analogous to
		// curly braces in an if statement.
		wrap := func(d D) D {
			return []D{doc.IfBreakB("(", ""), doc.IndentB([]D{doc.Softline, d}), doc.Softline, doc.IfBreakB(")", "")}
		}

		// The only things we don't wrap are:
		// * Nested conditional expressions in alternates
		// * null
		// * undefined
		isNil := func(n *ast.Node) bool {
			return n.Type == "NullLiteral" || isNullLiteral(n) ||
				(n.Type == "Identifier" && n.S("name") == "undefined")
		}

		var cons, alt D
		if isNil(consequentNode) {
			cons = p.print(consequentNodePropertyName)
		} else {
			cons = wrap(p.print(consequentNodePropertyName))
		}
		if alternateNode.Type == n.Type || isNil(alternateNode) {
			alt = p.print(alternateNodePropertyName)
		} else {
			alt = wrap(p.print(alternateNodePropertyName))
		}
		parts = append(parts, " ? ", cons, " : ", alt)
	} else {
		// This does not mean to indent, but make the doc aligned with the first character
		// after `? ` or `: `, so we use `2` instead of `options.tabWidth` here.
		printBranch := func(nodePropertyName string) D {
			if p.o.UseTabs {
				return doc.IndentB(p.print(nodePropertyName))
			}
			return doc.AlignN(2, p.print(nodePropertyName))
		}
		// normal mode
		var open, cl D = "", ""
		if consequentNode.Type == n.Type {
			open, cl = doc.IfBreakB("", "("), doc.IfBreakB("", ")")
		}
		part := []D{
			doc.LineD,
			"? ",
			open,
			printBranch(consequentNodePropertyName),
			cl,
			doc.LineD,
			": ",
			printBranch(alternateNodePropertyName),
		}
		var pd D
		switch {
		case parent.Type != n.Type || parent.N(alternateNodePropertyName) == n || isParentTest:
			pd = part
		case p.o.UseTabs:
			pd = doc.Dedent(doc.IndentB(part))
		default:
			pd = doc.AlignN(max(0, p.o.TabWidth-2), part)
		}
		parts = append(parts, pd)
	}

	maybeGroup := func(d D) D {
		if parent == firstNonConditionalParent {
			return doc.GroupB(d)
		}
		return d
	}

	// Break the closing paren to keep the chain right after it:
	// (a
	//   ? b
	//   : c
	// ).call()
	breakClosingParen := !jsxMode &&
		(isMemberExpression(parent) || (parent.Type == "NGPipeExpression" && parent.N("left") == n)) &&
		!parent.B("computed")

	shouldExtraIndent := p.shouldExtraIndentForConditionalExpression()

	var body D = parts
	if !forceNoIndent {
		body = doc.IndentB(parts)
	}
	var tail D = ""
	if isConditionalExpression && breakClosingParen && !shouldExtraIndent {
		tail = doc.Softline
	}
	result := maybeGroup([]D{p.printTernaryTest(), body, tail})

	if isParentTest || shouldExtraIndent {
		return doc.GroupB([]D{doc.IndentB([]D{doc.Softline, result}), doc.Softline})
	}
	return result
}
