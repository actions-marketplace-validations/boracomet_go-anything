// Port of Prettier 3.10.1 src/language-js/print/jsx.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

// sameDocJsx is JavaScript's `===` on docs: strings by value, everything else by identity
// (arrays such as hardline by their backing array).
func sameDocJsx(a, b D) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []D:
		y, ok := b.([]D)
		return ok && len(x) > 0 && len(x) == len(y) && &x[0] == &y[0]
	}
	switch b.(type) {
	case nil, string, []D:
		return false
	}
	return a == b
}

// atJsx is `children[i]` (undefined, here nil, out of range).
func atJsx(s []D, i int) D {
	if i < 0 || i >= len(s) {
		return nil
	}
	return s[i]
}

// jsLengthJsx is `.length` of a doc that is a string (UTF-16 units) or an array; -1 otherwise.
func jsLengthJsx(d D) int {
	switch x := d.(type) {
	case string:
		n := 0
		for _, r := range x {
			if r >= 0x10000 {
				n += 2
			} else {
				n++
			}
		}
		return n
	case []D:
		return len(x)
	}
	return -1
}

func isEmptyStringOrAnyLine(d D) bool {
	return sameDocJsx(d, "") || sameDocJsx(d, doc.LineD) || sameDocJsx(d, doc.Hardline) || sameDocJsx(d, doc.Softline)
}

// printJsxElementInternal: JSX expands children from the inside-out, instead of the
// outside-in (see Prettier's comment).
func (p *printer) printJsxElementInternal() D {
	n := p.path.Node()

	if n.Type == "JSXElement" && isEmptyJsxElement(n) {
		return []D{p.print("openingElement"), p.print("closingElement")}
	}

	var openingLines, closingLines D
	if n.Type == "JSXElement" {
		openingLines = p.print("openingElement")
		closingLines = p.print("closingElement")
	} else {
		openingLines = p.print("openingFragment")
		closingLines = p.print("closingFragment")
	}

	children0 := n.L("children")
	if len(children0) == 1 && children0[0].Type == "JSXExpressionContainer" &&
		(children0[0].N("expression").Is("TemplateLiteral", "TaggedTemplateExpression")) {
		out := []D{openingLines}
		out = append(out, p.mapPrint("children")...)
		return append(out, closingLines)
	}

	// Convert `{" "}` to text nodes containing a space.
	newChildren := make([]*ast.Node, len(children0))
	for i, child := range children0 {
		if isJsxWhitespaceExpression(child) {
			t := ast.New("JSXText", child.Start, child.End)
			t.Set("value", " ")
			t.Set("raw", " ")
			newChildren[i] = t
			continue
		}
		newChildren[i] = child
	}
	n.Set("children", newChildren)

	containsTag := false
	nContainers := 0
	containsText := false
	for _, c := range newChildren {
		if isJsxElement(c) {
			containsTag = true
		}
		if c != nil && c.Type == "JSXExpressionContainer" {
			nContainers++
		}
		if c != nil && isMeaningfulJsxText(c) {
			containsText = true
		}
	}
	containsMultipleExpressions := nContainers > 1
	containsMultipleAttributes := n.Type == "JSXElement" && len(n.N("openingElement").L("attributes")) > 1

	// Record any breaks. Should never go from true to false, only false to true.
	forcedBreak := doc.WillBreak(openingLines) || containsTag || containsMultipleAttributes || containsMultipleExpressions

	// isMdxBlock: path.parent.rootMarker === "mdx" never holds for the estree parsers.
	rawJsxWhitespace := `{" "}`
	if p.o.SingleQuote {
		rawJsxWhitespace = "{' '}"
	}
	var whitespace D = doc.IfBreakB([]D{rawJsxWhitespace, doc.Softline}, " ")

	isFacebookTranslationTag := n.N("openingElement").N("name").S("name") == "fbt"

	children := p.printJsxChildren(whitespace, isFacebookTranslationTag)

	// We can end up we multiple whitespace elements with empty string content between them.
	// We need to remove empty whitespace and softlines before JSX whitespace to get the
	// correct output.
	for i := len(children) - 2; i >= 0; i-- {
		c0, c1, c2 := atJsx(children, i), atJsx(children, i+1), atJsx(children, i+2)
		isPairOfEmptyStrings := sameDocJsx(c0, "") && sameDocJsx(c1, "")
		isPairOfHardlines := sameDocJsx(c0, doc.Hardline) && sameDocJsx(c1, "") && sameDocJsx(c2, doc.Hardline)
		isLineFollowedByJsxWhitespace := (sameDocJsx(c0, doc.Softline) || sameDocJsx(c0, doc.Hardline)) &&
			sameDocJsx(c1, "") && sameDocJsx(c2, whitespace)
		isJsxWhitespaceFollowedByLine := sameDocJsx(c0, whitespace) && sameDocJsx(c1, "") &&
			(sameDocJsx(c2, doc.Softline) || sameDocJsx(c2, doc.Hardline))
		isDoubleJsxWhitespace := sameDocJsx(c0, whitespace) && sameDocJsx(c1, "") && sameDocJsx(c2, whitespace)
		isPairOfHardOrSoftLines := (sameDocJsx(c0, doc.Softline) && sameDocJsx(c1, "") && sameDocJsx(c2, doc.Hardline)) ||
			(sameDocJsx(c0, doc.Hardline) && sameDocJsx(c1, "") && sameDocJsx(c2, doc.Softline))

		if (isPairOfHardlines && containsText) || isPairOfEmptyStrings || isLineFollowedByJsxWhitespace ||
			isDoubleJsxWhitespace || isPairOfHardOrSoftLines {
			children = spliceJsx(children, i, 2)
		} else if isJsxWhitespaceFollowedByLine {
			children = spliceJsx(children, i+1, 2)
		}
	}

	// Trim trailing lines (or empty strings)
	for len(children) > 0 && isEmptyStringOrAnyLine(children[len(children)-1]) {
		children = children[:len(children)-1]
	}

	// Trim leading lines (or empty strings)
	for len(children) > 1 && isEmptyStringOrAnyLine(children[0]) && isEmptyStringOrAnyLine(children[1]) {
		children = children[2:]
	}

	// Tweak how we format children if outputting this element over multiple lines.
	multilineChildren := []D{""}
	pushPopped := func(d D) {
		last := multilineChildren[len(multilineChildren)-1]
		multilineChildren[len(multilineChildren)-1] = []D{last, d}
	}
	for i, child := range children {
		if sameDocJsx(child, whitespace) {
			if i == 1 && doc.IsEmptyDoc(children[i-1]) {
				if len(children) == 2 {
					// Solitary whitespace
					pushPopped(rawJsxWhitespace)
					continue
				}
				// Leading whitespace
				multilineChildren = append(multilineChildren, []D{rawJsxWhitespace, doc.Hardline}, "")
				continue
			}

			if i == len(children)-1 {
				// Trailing whitespace
				pushPopped(rawJsxWhitespace)
				continue
			}

			if sameDocJsx(atJsx(children, i-1), "") && sameDocJsx(atJsx(children, i-2), doc.Hardline) {
				// Whitespace after line break
				pushPopped(rawJsxWhitespace)
				continue
			}
		}

		if i%2 == 0 {
			// non-line-like
			pushPopped(child)
		} else {
			// line-like
			multilineChildren = append(multilineChildren, child, "")
		}

		if doc.WillBreak(child) {
			forcedBreak = true
		}
	}

	// If there is text we use `fill` to fit as much onto each line as possible. When there is
	// no text (just tags and expressions) we use `group` to output each on a separate line.
	var content D
	if containsText {
		content = doc.FillB(multilineChildren)
	} else {
		content = doc.GroupOpts(multilineChildren, true, nil)
	}

	// (cursor handling: no cursor in this port.)

	multiLineElem := doc.GroupB([]D{
		openingLines,
		doc.IndentB([]D{doc.Hardline, content}),
		doc.Hardline,
		closingLines,
	})

	if forcedBreak {
		return multiLineElem
	}

	flat := []D{openingLines}
	flat = append(flat, children...)
	flat = append(flat, closingLines)
	return doc.ConditionalGroup([]D{doc.GroupB(flat), multiLineElem}, false)
}

// spliceJsx is `s.splice(i, n)` (in place, returns the shortened slice).
func spliceJsx(s []D, i, n int) []D {
	if i >= len(s) {
		return s
	}
	end := i + n
	if end > len(s) {
		end = len(s)
	}
	return append(s[:i], s[end:]...)
}

// printJsxChildren returns a Doc array that satisfies the rule of `fill()`.
func (p *printer) printJsxChildren(whitespace D, isFacebookTranslationTag bool) []D {
	var prevPart D = ""
	parts := []D{prevPart}
	push := func(d D) {
		prevPart = d
		last := parts[len(parts)-1]
		parts[len(parts)-1] = []D{last, d}
	}
	pushLine := func(d D) {
		if sameDocJsx(d, "") {
			return
		}
		prevPart = d
		parts = append(parts, d, "")
	}
	p.path.Each(func(int) {
		node, next := p.path.Node(), p.path.Next()
		if node.Type == "JSXText" {
			text := getRaw(node)

			// Contains a non-whitespace character
			if isMeaningfulJsxText(node) {
				words := jsxWhitespaceSplit(text, true)

				// Starts with whitespace
				if words[0] == "" {
					words = words[1:]
					if strings.Contains(words[0], "\n") {
						trailingWhitespace := jsxWhitespaceTrailing(text)
						nn := next
						if trailingWhitespace != "" && !strings.Contains(trailingWhitespace, "\n") {
							nn = nil
						}
						var w1 D
						if len(words) > 1 {
							w1 = words[1]
						}
						pushLine(separatorWithWhitespace(isFacebookTranslationTag, w1, node, nn))
					} else {
						pushLine(whitespace)
					}
					words = words[1:]
				}

				endWhitespace, hasEnd := "", false
				// Ends with whitespace
				if len(words) > 0 && words[len(words)-1] == "" {
					words = words[:len(words)-1]
					if len(words) > 0 {
						endWhitespace, hasEnd = words[len(words)-1], true
						words = words[:len(words)-1]
					}
				}

				// This was whitespace only without a new line.
				if len(words) == 0 {
					return
				}

				for i, word := range words {
					if i%2 == 1 {
						pushLine(doc.LineD)
					} else {
						push(word)
					}
				}

				if hasEnd {
					if strings.Contains(endWhitespace, "\n") {
						pushLine(separatorWithWhitespace(isFacebookTranslationTag, prevPart, node, next))
					} else {
						pushLine(whitespace)
					}
				} else {
					pushLine(separatorNoWhitespace(isFacebookTranslationTag, prevPart, node, next))
				}
			} else if strings.Contains(text, "\n") {
				// Keep (up to one) blank line between tags/expressions/text.
				// Note: We don't keep blank lines between text elements.
				if strings.Count(text, "\n") > 1 {
					pushLine(doc.Hardline)
				}
			} else {
				pushLine(whitespace)
			}
		} else {
			printedChild := p.print()
			push(printedChild)

			directlyFollowedByMeaningfulText := next != nil && isMeaningfulJsxText(next)
			if directlyFollowedByMeaningfulText {
				trimmed := jsxWhitespaceTrim(getRaw(next))
				firstWord := jsxWhitespaceSplit(trimmed, false)[0]
				pushLine(separatorNoWhitespace(isFacebookTranslationTag, firstWord, node, next))
			} else {
				pushLine(doc.Hardline)
			}
		}
	}, "children")
	return parts
}

func isSelfClosingJsxElement(n *ast.Node) bool {
	return n != nil && n.Type == "JSXElement" && n.N("closingElement") == nil
}

func separatorNoWhitespace(isFacebookTranslationTag bool, child D, childNode, nextNode *ast.Node) D {
	if isFacebookTranslationTag {
		return ""
	}
	if isSelfClosingJsxElement(childNode) || isSelfClosingJsxElement(nextNode) {
		if jsLengthJsx(child) == 1 {
			return doc.Softline
		}
		return doc.Hardline
	}
	return doc.Softline
}

func separatorWithWhitespace(isFacebookTranslationTag bool, child D, childNode, nextNode *ast.Node) D {
	if isFacebookTranslationTag {
		return doc.Hardline
	}
	if jsLengthJsx(child) == 1 {
		if isSelfClosingJsxElement(childNode) || isSelfClosingJsxElement(nextNode) {
			return doc.Hardline
		}
		return doc.Softline
	}
	return doc.Hardline
}

var isNoWrapParent = typeCheck("ArrayExpression", "JSXAttribute", "JSXElement", "JSXExpressionContainer",
	"JSXFragment", "ExpressionStatement", "NewExpression", "CallExpression", "OptionalCallExpression",
	"ConditionalExpression", "JsExpressionRoot", "MatchExpressionCase")

func (p *printer) maybeWrapJsxElementInParens(elem D) D {
	if isNoWrapParent(p.path.Parent()) {
		return elem
	}
	shouldBreak := shouldBreakJsxElement(p.path)
	needsParens := p.needsParens()
	var open, cl D = doc.IfBreakB("(", ""), doc.IfBreakB(")", "")
	if needsParens {
		open, cl = "", ""
	}
	return doc.GroupOpts([]D{
		open,
		doc.IndentB([]D{doc.Softline, elem}),
		doc.Softline,
		cl,
	}, shouldBreak, nil)
}

func shouldBreakJsxElement(path *AstPath) bool {
	return path.Match(
		nil,
		func(n *ast.Node, key string, _ int) bool { return key == "body" && n.Type == "ArrowFunctionExpression" },
		func(n *ast.Node, key string, _ int) bool { return key == "arguments" && isCallExpression(n) },
	) &&
		// Babel
		(path.Match(nil, nil, nil,
			func(n *ast.Node, key string, _ int) bool {
				return key == "expression" && n.Type == "JSXExpressionContainer"
			}) ||
			// Estree
			path.Match(nil, nil, nil,
				func(n *ast.Node, key string, _ int) bool { return key == "expression" && n.Type == "ChainExpression" },
				func(n *ast.Node, key string, _ int) bool {
					return key == "expression" && n.Type == "JSXExpressionContainer"
				}))
}

func (p *printer) printJsxAttribute() D {
	n := p.path.Node()
	parts := []D{p.print("name")}

	if v := n.N("value"); v != nil {
		var res D
		if isStringLiteral(v) {
			raw := getRaw(v)
			// Remove enclosing quotes and unescape all quotes so we get an accurate preferred
			// quote
			final := raw[1 : len(raw)-1]
			final = strings.ReplaceAll(final, "&apos;", "'")
			final = strings.ReplaceAll(final, "&quot;", `"`)
			quote := getPreferredQuote(final, p.o.JSXSingleQuote)
			if quote == '"' {
				final = strings.ReplaceAll(final, `"`, "&quot;")
			} else {
				final = strings.ReplaceAll(final, "'", "&apos;")
			}
			q := string(quote)
			res = p.path.Call(func() any {
				return p.printComments(doc.ReplaceEndOfLine(q+final+q, doc.Literalline))
			}, "value").(D)
		} else {
			res = p.print("value")
		}
		parts = append(parts, "=", res)
	}
	return parts
}

func shouldInlineJsxExpression(n, parent *ast.Node) bool {
	return n.Type == "JSXEmptyExpression" ||
		(!hasComment(n, 0) &&
			(isArrayExpression(n) ||
				isObjectExpression(n) ||
				n.Type == "ArrowFunctionExpression" ||
				(n.Type == "AwaitExpression" &&
					(shouldInlineJsxExpression(n.N("argument"), n) || n.N("argument").Type == "JSXElement")) ||
				isCallExpression(stripChainElementWrappers(n)) ||
				n.Type == "FunctionExpression" ||
				n.Type == "TemplateLiteral" ||
				n.Type == "TaggedTemplateExpression" ||
				n.Type == "DoExpression" ||
				(isJsxElement(parent) && (n.Type == "ConditionalExpression" || isBinaryish(n)))))
}

func (p *printer) printJsxExpressionContainer() D {
	n := p.path.Node()
	if shouldInlineJsxExpression(n.N("expression"), p.path.Parent()) {
		return doc.GroupB([]D{"{", p.print("expression"), doc.LineSuffixBoundary, "}"})
	}
	return doc.GroupB([]D{
		"{",
		doc.IndentB([]D{doc.Softline, p.print("expression")}),
		doc.Softline,
		doc.LineSuffixBoundary,
		"}",
	})
}

func (p *printer) printJsxOpeningElement() D {
	n := p.path.Node()
	attrs := n.L("attributes")

	nameHasComments := hasComment(n.N("name"), 0) || hasComment(n.N("typeArguments"), 0)

	// Don't break self-closing elements with no attributes and no comments
	if n.B("selfClosing") && len(attrs) == 0 && !nameHasComments {
		return []D{"<", p.print("name"), p.print("typeArguments"), " />"}
	}

	// don't break up opening elements with a single long text attribute
	if len(attrs) == 1 && isStringLiteral(attrs[0].N("value")) &&
		!strings.Contains(attrs[0].N("value").S("value"), "\n") &&
		!nameHasComments && !hasComment(attrs[0], 0) {
		out := []D{"<", p.print("name"), p.print("typeArguments"), " "}
		out = append(out, p.mapPrint("attributes")...)
		if n.B("selfClosing") {
			out = append(out, " />")
		} else {
			out = append(out, ">")
		}
		return doc.GroupB(out)
	}

	// We should print the opening element expanded if any prop value is a string literal with
	// newlines
	shouldBreak := false
	for _, a := range attrs {
		if isStringLiteral(a.N("value")) && strings.Contains(a.N("value").S("value"), "\n") {
			shouldBreak = true
			break
		}
	}

	var attributeLine D = doc.LineD
	if p.o.SingleAttributePerLine && len(attrs) > 1 {
		attributeLine = doc.Hardline
	}

	printedAttrs := p.path.Map(func(int) any {
		var sep D
		if p.path.IsFirst() {
			sep = attributeLine
		} else if p.isNextLineEmpty(p.path.Previous()) {
			sep = []D{doc.Hardline, doc.Hardline}
		} else {
			sep = attributeLine
		}
		return []D{sep, p.print()}
	}, "attributes")

	out := []D{"<", p.printJsxElementName(), p.print("typeArguments"), doc.IndentB(printedAttrs)}
	out = append(out, p.printEndOfOpeningTag(n, nameHasComments)...)
	return doc.GroupOpts(out, shouldBreak, nil)
}

func (p *printer) printJsxClosingElement() D {
	return []D{"</", p.printJsxElementName(), ">"}
}

func (p *printer) printEndOfOpeningTag(n *ast.Node, nameHasComments bool) []D {
	if n.B("selfClosing") {
		return []D{doc.LineD, "/>"}
	}
	if p.shouldPrintBracketSameLine(n, nameHasComments) {
		return []D{">"}
	}
	return []D{doc.Softline, ">"}
}

func (p *printer) shouldPrintBracketSameLine(n *ast.Node, nameHasComments bool) bool {
	attrs := n.L("attributes")
	lastAttrHasTrailingComments := len(attrs) > 0 && hasComment(attrs[len(attrs)-1], cfTrailing)
	// options.jsxBracketSameLine (deprecated) is not an option of this port.
	return (len(attrs) == 0 && !nameHasComments) ||
		(p.o.BracketSameLine &&
			(!nameHasComments || len(attrs) > 0) &&
			!lastAttrHasTrailingComments)
}

func (p *printer) printJsxElementName() D {
	n := p.path.Node()
	nameNode := n.N("name")
	printed := p.print("name")
	if hasComment(nameNode, cfLeading|cfLine) {
		var after D = ""
		if n.Type == "JSXClosingElement" {
			after = doc.Hardline
		}
		return []D{doc.IndentB([]D{doc.Hardline, printed}), after}
	}
	if hasComment(nameNode, cfLeading|cfBlock) {
		return []D{" ", printed}
	}
	return printed
}

func (p *printer) printJsxOpeningClosingFragment() D {
	n := p.path.Node()
	nodeHasComment := hasComment(n, 0)
	hasOwnLineComment := hasComment(n, cfLine)
	isOpeningFragment := n.Type == "JSXOpeningFragment"
	var open D = "</"
	if isOpeningFragment {
		open = "<"
	}
	var first D = ""
	if hasOwnLineComment {
		first = doc.Hardline
	} else if nodeHasComment && !isOpeningFragment {
		first = " "
	}
	var after D = ""
	if hasOwnLineComment {
		after = doc.Hardline
	}
	return []D{
		open,
		doc.IndentB([]D{first, p.printDanglingComments(danglingOpts{})}),
		after,
		">",
	}
}

func (p *printer) printJsxElement() D {
	elem := p.printComments(p.printJsxElementInternal())
	return p.maybeWrapJsxElementInParens(elem)
}

func (p *printer) printJsxEmptyExpression() D {
	n := p.path.Node()
	requiresHardline := hasComment(n, cfLine)
	var after D = ""
	if requiresHardline {
		after = doc.Hardline
	}
	return []D{p.printDanglingComments(danglingOpts{indent: requiresHardline}), after}
}

// printJsxSpreadAttributeOrChild prints `JSXSpreadAttribute` and `JSXSpreadChild`.
func (p *printer) printJsxSpreadAttributeOrChild() D {
	n := p.path.Node()
	key := "expression"
	if n.Type == "JSXSpreadAttribute" {
		key = "argument"
	}
	inner := p.path.Call(func() any {
		printed := []D{"...", p.print()}
		if !hasComment(p.path.Node(), 0) {
			return D(printed)
		}
		return D([]D{
			doc.IndentB([]D{doc.Softline, p.printComments(printed)}),
			doc.Softline,
		})
	}, key).(D)
	return []D{"{", inner, "}"}
}

// printJsx is printJsx(path, options, print): false for non-JSX nodes (JS returns undefined).
func (p *printer) printJsx() (D, bool) {
	n := p.path.Node()

	// JSX nodes always starts with `JSX`
	if !strings.HasPrefix(n.Type, "JSX") {
		return nil, false
	}

	switch n.Type {
	case "JSXAttribute":
		return p.printJsxAttribute(), true
	case "JSXIdentifier":
		return n.S("name"), true
	case "JSXNamespacedName":
		return doc.Join(":", []D{p.print("namespace"), p.print("name")}), true
	case "JSXMemberExpression":
		return doc.Join(".", []D{p.print("object"), p.print("property")}), true
	case "JSXSpreadAttribute", "JSXSpreadChild":
		return p.printJsxSpreadAttributeOrChild(), true
	case "JSXExpressionContainer":
		return p.printJsxExpressionContainer(), true
	case "JSXFragment", "JSXElement":
		return p.printJsxElement(), true
	case "JSXOpeningElement":
		return p.printJsxOpeningElement(), true
	case "JSXClosingElement":
		return p.printJsxClosingElement(), true
	case "JSXOpeningFragment", "JSXClosingFragment":
		return p.printJsxOpeningClosingFragment(), true
	case "JSXEmptyExpression":
		return p.printJsxEmptyExpression(), true
	case "JSXText":
		p.unsupported("JSXText should be handled by JSXElement")
	}
	p.unsupported("unexpected JSX node %s", n.Type)
	return nil, false
}

func isEmptyJsxElement(n *ast.Node) bool {
	children := n.L("children")
	if len(children) == 0 {
		return true
	}
	if len(children) > 1 {
		return false
	}
	// if there is one text child and does not contain any meaningful text we can treat the
	// element as empty.
	child := children[0]
	return child.Type == "JSXText" && !isMeaningfulJsxText(child)
}

// isJsxWhitespaceExpression detects an expression node representing `{" "}`.
func isJsxWhitespaceExpression(n *ast.Node) bool {
	return n.Type == "JSXExpressionContainer" &&
		isStringLiteral(n.N("expression")) &&
		n.N("expression").S("value") == " " &&
		!hasComment(n.N("expression"), 0)
}
