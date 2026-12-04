// This file ports Prettier 3.10.1 src/language-css/print/comma-separated-value-group.js,
// print/parenthesized-value-group.js and the value helpers of utilities/index.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package css

import (
	"strings"

	"format_go/port/doc"
)

func isOp(n *node, v string) bool { return n != nil && n.typ == "value-operator" && n.value == v }

func isMultiplicationNode(n *node) bool { return isOp(n, "*") }
func isDivisionNode(n *node) bool       { return isOp(n, "/") }
func isAdditionNode(n *node) bool       { return isOp(n, "+") }
func isSubtractionNode(n *node) bool    { return isOp(n, "-") }
func isModuloNode(n *node) bool         { return isOp(n, "%") }

func isMathOperatorNode(n *node) bool {
	return isMultiplicationNode(n) || isDivisionNode(n) || isAdditionNode(n) || isSubtractionNode(n) || isModuloNode(n)
}

func isWordValue(n *node, vals ...string) bool {
	if n == nil || n.typ != "value-word" {
		return false
	}
	for _, v := range vals {
		if n.value == v {
			return true
		}
	}
	return false
}

func isIfElseKeywordNode(n *node) bool      { return isWordValue(n, "and", "or", "not") }
func isEachKeywordNode(n *node) bool        { return isWordValue(n, "in") }
func isForKeywordNode(n *node) bool         { return isWordValue(n, "from", "through", "end") }
func isEqualityOperatorNode(n *node) bool   { return isWordValue(n, "==", "!=") }
func isRelationalOperatorNode(n *node) bool { return isWordValue(n, "<", ">", "<=", ">=") }
func isHashNode(n *node) bool               { return isWordValue(n, "#") }
func isLeftCurlyBraceNode(n *node) bool     { return isWordValue(n, "{") }
func isRightCurlyBraceNode(n *node) bool    { return isWordValue(n, "}") }
func isWordNode(n *node) bool               { return n != nil && (n.typ == "value-word" || n.typ == "value-atword") }
func isColonNode(n *node) bool              { return n != nil && n.typ == "value-colon" }

func isInlineValueCommentNode(n *node) bool { return n != nil && n.typ == "value-comment" && n.inline }

func hasEmptyRawBefore(n *node) bool {
	return n != nil && n.hasRaws && n.raws.hasBefore && n.raws.before == ""
}

func isPostcssSimpleVarNode(cur, next *node) bool {
	return cur.value == "$$" && cur.typ == "value-func" && next != nil && next.typ == "value-word" && next.raws.before == ""
}

var colorAdjusterFunctions = map[string]bool{
	"red": true, "green": true, "blue": true, "alpha": true, "a": true, "rgb": true, "hue": true,
	"h": true, "saturation": true, "s": true, "lightness": true, "l": true, "whiteness": true,
	"w": true, "blackness": true, "b": true, "tint": true, "shade": true, "blend": true,
	"blenda": true, "contrast": true, "hsl": true, "hsla": true, "hwb": true, "hwba": true,
}

func isColorAdjusterFuncNode(n *node) bool {
	return n.typ == "value-func" && colorAdjusterFunctions[jsLower(n.value)]
}

func isParenGroupNode(n *node) bool {
	return n != nil && n.typ == "value-paren_group" && n.open != nil && n.open.value == "(" && n.close != nil && n.close.value == ")"
}

func skipLeadingComments(groups []*node) []*node {
	for i, g := range groups {
		if g.typ != "value-comment" {
			return groups[i:]
		}
	}
	return nil
}

func isKeyValuePairNode(n *node) bool {
	if n == nil || n.typ != "value-comma_group" {
		return false
	}
	g := skipLeadingComments(n.groups)
	return len(g) > 1 && g[1].typ == "value-colon"
}

func isDedentedMapEntryNode(n, parent *node) bool {
	if parent == nil || parent.typ != "value-paren_group" || parent.open == nil || !isKeyValuePairNode(n) {
		return false
	}
	g := skipLeadingComments(n.groups)
	key := g[0]
	return key.typ != "value-paren_group" && len(g) > 2 && g[2].typ == "value-paren_group"
}

func isKeyValuePairInParenGroupNode(n *node) bool {
	if n == nil {
		unsupported("TypeError in isKeyValuePairInParenGroupNode")
	}
	return n.typ == "value-paren_group" && len(n.groups) > 0 && isKeyValuePairNode(n.groups[0])
}

func (pr *printer) isSCSSMapItemNode() bool {
	if pr.o.parser != "scss" {
		return false
	}
	n := pr.path.node()
	if len(n.groups) == 0 {
		return false
	}
	if n.typ == "value-paren_group" && n.open != nil && n.close != nil && len(n.groups) == 1 && n.groups[0].typ != "value-comma_group" {
		return false
	}
	parent := pr.path.parent()
	if parent != nil && parent.typ == "value-func" && parent.value == "if" {
		return false
	}
	gp := pr.path.grandparent()
	if !isKeyValuePairInParenGroupNode(n) && !(gp != nil && isKeyValuePairInParenGroupNode(gp)) {
		return false
	}
	decl := pr.path.findAncestor(func(x *node) bool { return x.typ == "css-decl" })
	if decl != nil && strings.HasPrefix(decl.prop, "$") {
		return true
	}
	if isKeyValuePairInParenGroupNode(gp) {
		for _, g := range parent.groups {
			if isMathOperatorNode(g) {
				return false
			}
		}
		return true
	}
	if gp.typ == "value-func" {
		return true
	}
	return false
}

func isKeyInValuePairNode(n, parent *node) bool {
	if !isKeyValuePairNode(parent) {
		return false
	}
	for i, g := range parent.groups {
		if g == n {
			return i+1 < len(parent.groups) && isColonNode(parent.groups[i+1])
		}
	}
	return false
}

func isConfigurationNode(n, parent *node) bool {
	if n.open == nil || n.open.value != "(" || n.close == nil || n.close.value != ")" {
		return false
	}
	for _, g := range n.groups {
		if g.typ != "value-comma_group" {
			return false
		}
	}
	if parent.typ == "value-comma_group" {
		idx := -1
		for i, g := range parent.groups {
			if g == n {
				idx = i
				break
			}
		}
		if idx-1 >= 0 {
			w := parent.groups[idx-1]
			if w.typ == "value-word" && w.value == "with" {
				return true
			}
		}
	}
	return false
}

func isURLFunctionNode(n *node) bool { return n.typ == "value-func" && jsLower(n.value) == "url" }
func isVarFunctionNode(n *node) bool { return n.typ == "value-func" && jsLower(n.value) == "var" }

func valueStr(n *node) (string, bool) {
	if n == nil || !n.hasValue || n.isStr {
		return "", false
	}
	return n.value, true
}

func isPossibleFontSize(n *node) bool {
	if n == nil {
		return false
	}
	if n.typ == "value-number" {
		return true
	}
	if n.typ != "value-func" {
		return false
	}
	v := jsLower(n.value)
	return v == "var" || v == "calc" || v == "min" || v == "max" || v == "clamp" || strings.HasPrefix(v, "--")
}

func pushPop(parts []doc.Doc, d doc.Doc) []doc.Doc {
	last := parts[len(parts)-1]
	parts[len(parts)-1] = []doc.Doc{last, d}
	return parts
}

func (pr *printer) printCommaSeparatedValueGroup() doc.Doc {
	n := pr.path.node()
	o := pr.o
	parentNode := pr.path.parent()
	parentParentNode := pr.path.grandparent()
	declProp := pr.getPropOfDeclNode()
	isGridValue := declProp != "" && parentNode.typ == "value-value" && (declProp == "grid" || strings.HasPrefix(declProp, "grid-template"))
	atRule := pr.path.findAncestor(func(x *node) bool { return x.typ == "css-atrule" })
	isControlDirective := atRule != nil && isSCSSControlDirectiveNode(atRule, o)
	hasLogicalOperator := false
	if isControlDirective {
		for _, g := range n.groups {
			if isIfElseKeywordNode(g) {
				hasLogicalOperator = true
			}
		}
	}
	isDedentedByParent := isDedentedMapEntryNode(n, parentNode) && !isControlDirective
	hasInlineComment := false
	for _, g := range n.groups {
		if isInlineValueCommentNode(g) {
			hasInlineComment = true
		}
	}
	printed := pr.mapChildren(n.groups, "groups", nil)
	parts := []doc.Doc{""}
	insideURLFunction := pr.insideValueFunctionNode("url")
	insideInterpolationInString := false
	didBreak := false
	insideForward := pr.insideAtRuleNode("forward")
	insideUtility := pr.insideAtRuleNode("utility")
	insideCalc := pr.insideValueFunctionNode("calc")
	insideType := pr.insideValueFunctionNode("type")
	scssIf := o.parser == "scss" && pr.path.match(nil,
		func(x *node, key string) bool { return key == "groups" && x.typ == "value-paren_group" },
		func(x *node, key string) bool { return key == "group" && x.typ == "value-func" && x.value == "if" })

	for i := 0; i < len(n.groups); i++ {
		var iPrev, iNext *node
		if i > 0 {
			iPrev = n.groups[i-1]
		}
		iNode := n.groups[i]
		if i+1 < len(n.groups) {
			iNext = n.groups[i+1]
		}
		if isInlineValueCommentNode(iNode) && iNext == nil {
			parts = pushPop(parts, doc.LineSuffixB([]doc.Doc{" ", printed[i]}))
			continue
		}
		parts = pushPop(parts, printed[i])
		if insideURLFunction {
			if (iNext != nil && isAdditionNode(iNext)) || isAdditionNode(iNode) {
				parts = pushPop(parts, " ")
			}
			continue
		}
		iVal, iHas := valueStr(iNode)
		if insideForward && iNode.typ == "value-word" && iVal != "" && iPrev != nil && iPrev.typ == "value-word" && iPrev.value == "as" {
			if iNext == nil {
				unsupported("TypeError: iNextNode undefined")
			}
			if iNext.typ == "value-operator" && iNext.value == "*" {
				continue
			}
		}
		if insideUtility && iNode.typ == "value-word" && iNext != nil && iNext.typ == "value-operator" && iNext.value == "*" {
			continue
		}
		if iNext == nil {
			continue
		}
		if scssIf && iNext.typ == "value-word" && iNext.value == ";" {
			continue
		}
		if iNode.typ == "value-word" && isAtWordPlaceholderNode(iNext) && locEnd(iNode) == locStart(iNext) {
			continue
		}
		if iNode.typ == "value-string" && iNode.quoted {
			open := strings.LastIndex(iNode.value, "#{")
			cl := strings.LastIndex(iNode.value, "}")
			if open != -1 && cl != -1 {
				insideInterpolationInString = open > cl
			} else if open != -1 {
				insideInterpolationInString = true
			} else if cl != -1 {
				insideInterpolationInString = false
			}
		}
		if insideInterpolationInString {
			continue
		}
		if isColonNode(iNode) || isColonNode(iNext) {
			continue
		}
		if iNode.typ == "value-atword" && (iNode.value == "" || strings.HasSuffix(iNode.value, "[")) {
			continue
		}
		if iNext.typ == "value-word" && strings.HasPrefix(iNext.value, "]") {
			continue
		}
		if iHas && iVal == "~" {
			continue
		}
		if o.parser == "less" {
			if iNext.typ == "value-word" && iNext.value == "[" {
				continue
			}
			if iNode.typ == "value-word" && strings.HasSuffix(iNode.value, "[") && (iNext.typ == "value-atword" || iNext.typ == "value-word") {
				ok := false
				for idx, g := range n.groups {
					if idx > i {
						if v, has := valueStr(g); has && (strings.HasPrefix(v, "]") || strings.HasSuffix(v, "]")) {
							ok = true
						}
					}
				}
				if !ok {
					unsupported("AssertionError")
				}
				continue
			}
			if (iNode.typ == "value-word" || iNode.typ == "value-atword") && strings.HasSuffix(iNode.value, "[$") && iNext.typ == "value-atword" {
				continue
			}
			if iNode.typ == "value-word" && iNode.value == "$" && iPrev != nil && (iPrev.typ == "value-word" || iPrev.typ == "value-atword") && strings.HasSuffix(iPrev.value, "[") && iNext.typ == "value-atword" {
				continue
			}
		}
		if iNode.typ != "value-string" && iHas && iVal != "" && strings.Contains(iVal, "\\") && iNext.typ != "value-comment" {
			continue
		}
		if pv, ok := valueStr(iPrev); ok && pv != "" && strings.Index(pv, "\\") == len(pv)-1 && iNode.typ == "value-operator" && iNode.value == "/" {
			continue
		}
		if iHas && iVal == "\\" {
			continue
		}
		if isPostcssSimpleVarNode(iNode, iNext) {
			continue
		}
		if isHashNode(iNode) || isLeftCurlyBraceNode(iNode) || isRightCurlyBraceNode(iNext) ||
			(isLeftCurlyBraceNode(iNext) && hasEmptyRawBefore(iNext)) ||
			(isRightCurlyBraceNode(iNode) && hasEmptyRawBefore(iNext)) {
			continue
		}
		if iHas && iVal == "--" && isHashNode(iNext) {
			continue
		}
		isMathOperator := isMathOperatorNode(iNode)
		isNextMathOperator := isMathOperatorNode(iNext)
		if ((isMathOperator && isHashNode(iNext)) || (isNextMathOperator && isRightCurlyBraceNode(iNode))) && hasEmptyRawBefore(iNext) {
			continue
		}
		if isAdditionNode(iNext) && insideType && hasEmptyRawBefore(iNext) {
			continue
		}
		if iPrev == nil && isDivisionNode(iNode) {
			continue
		}
		if insideCalc && (isAdditionNode(iNode) || isAdditionNode(iNext) || isSubtractionNode(iNode) || isSubtractionNode(iNext)) && hasEmptyRawBefore(iNext) {
			continue
		}
		if o.parser == "scss" && isMathOperator && iNode.value == "-" && iNext.typ == "value-func" && locEnd(iNode) != locStart(iNext) {
			parts = pushPop(parts, " ")
			continue
		}
		var iNextNext *node
		if i+2 < len(n.groups) {
			iNextNext = n.groups[i+2]
		}
		isColorAdjusterNode := (isAdditionNode(iNode) || isSubtractionNode(iNode)) && i == 0 &&
			(iNext.typ == "value-number" || iNext.isHex) && parentParentNode != nil &&
			isColorAdjusterFuncNode(parentParentNode) && !hasEmptyRawBefore(iNext)
		requireSpaceBeforeOperator := (iNextNext != nil && iNextNext.typ == "value-func") || (iNextNext != nil && isWordNode(iNextNext)) || iNode.typ == "value-func" || isWordNode(iNode)
		requireSpaceAfterOperator := iNext.typ == "value-func" || isWordNode(iNext) || (iPrev != nil && iPrev.typ == "value-func") || (iPrev != nil && isWordNode(iPrev))
		if !(isMultiplicationNode(iNext) || isMultiplicationNode(iNode)) &&
			!insideCalc && !isColorAdjusterNode &&
			((isDivisionNode(iNext) && !requireSpaceBeforeOperator) ||
				(isDivisionNode(iNode) && !requireSpaceAfterOperator) ||
				(isAdditionNode(iNext) && !requireSpaceBeforeOperator) ||
				(isAdditionNode(iNode) && !requireSpaceAfterOperator) ||
				isSubtractionNode(iNext) || isSubtractionNode(iNode)) &&
			(hasEmptyRawBefore(iNext) || (isMathOperator && (iPrev == nil || isMathOperatorNode(iPrev)))) {
			continue
		}
		if (o.parser == "scss" || o.parser == "less") && isMathOperator && iNode.value == "-" && isParenGroupNode(iNext) &&
			locEnd(iNode) == locStart(iNext.open) && iNext.open.value == "(" {
			continue
		}
		if isInlineValueCommentNode(iNode) {
			if parentNode.typ == "value-paren_group" {
				if isDedentedByParent {
					parts = append(parts, doc.Hardline, "")
				} else {
					parts = append(parts, doc.Dedent(doc.Hardline), "")
				}
				continue
			}
			parts = append(parts, doc.Hardline, "")
			continue
		}
		if isControlDirective && (isEqualityOperatorNode(iNext) || isRelationalOperatorNode(iNext) ||
			(hasLogicalOperator && (isEqualityOperatorNode(iNode) || isRelationalOperatorNode(iNode))) ||
			isIfElseKeywordNode(iNext) || isEachKeywordNode(iNode) || isForKeywordNode(iNode)) {
			parts = pushPop(parts, " ")
			continue
		}
		if atRule != nil && jsLower(atRule.name) == "namespace" {
			parts = pushPop(parts, " ")
			continue
		}
		if isGridValue {
			if iNode.hasSource && iNext.hasSource && iNode.lcStart != nil && iNext.lcStart != nil && iNode.lcStart.line != iNext.lcStart.line {
				parts = append(parts, doc.Hardline, "")
				didBreak = true
			} else if iNode.hasSource && iNext.hasSource && (iNode.lcStart == nil || iNext.lcStart == nil) {
				unsupported("grid value without line")
			} else {
				parts = pushPop(parts, " ")
			}
			continue
		}
		if declProp != "" && (declProp == "font" || strings.HasPrefix(declProp, "--")) {
			if isDivisionNode(iNext) && hasEmptyRawBefore(iNext) && isPossibleFontSize(iNode) {
				continue
			}
			if isDivisionNode(iNode) && hasEmptyRawBefore(iNode) && isPossibleFontSize(iPrev) {
				continue
			}
		}
		if isNextMathOperator {
			parts = pushPop(parts, " ")
			continue
		}
		if v, ok := valueStr(iNext); ok && v == "..." {
			continue
		}
		if isAtWordPlaceholderNode(iNode) && isAtWordPlaceholderNode(iNext) && locEnd(iNode) == locStart(iNext) {
			continue
		}
		if isAtWordPlaceholderNode(iNode) && isParenGroupNode(iNext) && locEnd(iNode) == locStart(iNext.open) {
			parts = append(parts, doc.Softline, "")
			continue
		}
		if iHas && iVal == "with" && isParenGroupNode(iNext) {
			parts = []doc.Doc{[]doc.Doc{doc.FillB(parts), " "}}
			continue
		}
		if iHas && strings.HasSuffix(iVal, "#") && iNext.value == "{" && isParenGroupNode(iNext.group) {
			continue
		}
		if isInlineValueCommentNode(iNext) && iNextNext == nil {
			continue
		}
		if atRule == nil && iNode.typ == "value-comment" && !iNode.inline {
			allComments := true
			for _, g := range n.groups[:i] {
				if g.typ != "value-comment" {
					allComments = false
				}
			}
			if allComments {
				if isDedentedByParent {
					parts = append(parts, doc.LineD, "")
				} else {
					parts = append(parts, doc.Dedent(doc.LineD), "")
				}
				continue
			}
		}
		parts = append(parts, doc.LineD, "")
	}
	if hasInlineComment {
		parts = pushPop(parts, doc.BreakParent)
	}
	if didBreak {
		parts = append([]doc.Doc{"", doc.Hardline}, parts...)
	}
	if isControlDirective {
		return doc.GroupB(doc.IndentB(parts))
	}
	if pr.insideURLFunctionInImportAtRuleNode() {
		return doc.GroupB(doc.FillB(parts))
	}
	return doc.GroupB(doc.IndentB(doc.FillB(parts)))
}

func (pr *printer) insideURLFunctionInImportAtRuleNode() bool {
	n := pr.path.node()
	if len(n.groups) != 2 {
		return false
	}
	if v, ok := valueStr(n.groups[0]); !ok || v != "url" {
		return false
	}
	a := pr.path.findAncestor(func(x *node) bool { return x.typ == "css-atrule" })
	return a != nil && a.name == "import"
}

func (pr *printer) shouldBreakList() bool {
	return pr.path.match(
		func(x *node, _ string) bool {
			if x.typ != "value-paren_group" || x.open != nil {
				return false
			}
			for _, g := range x.groups {
				if g.typ == "value-comma_group" {
					return true
				}
			}
			return false
		},
		func(x *node, key string) bool { return key == "group" && x.typ == "value-value" },
		func(x *node, key string) bool { return key == "group" && x.typ == "value-root" },
		func(x *node, key string) bool {
			return key == "value" && ((x.typ == "css-decl" && !strings.HasPrefix(x.prop, "--")) || (x.typ == "css-atrule" && x.variable))
		})
}

func (pr *printer) shouldPrecededBySoftline() bool {
	return pr.path.match(
		func(x *node, _ string) bool { return x.typ == "value-paren_group" && x.open == nil },
		func(x *node, key string) bool { return key == "group" && x.typ == "value-value" },
		func(x *node, key string) bool { return key == "group" && x.typ == "value-root" },
		func(x *node, key string) bool { return key == "value" && x.typ == "css-decl" })
}

func (pr *printer) hasTrailingComma() bool {
	n := pr.path.node()
	parent := pr.path.parent()
	if parent.typ != "value-paren_group" {
		return false
	}
	nodes := []*node{n}
	if n.typ == "value-comma_group" {
		nodes = n.groups
	}
	var lastValue *node
	for i := len(nodes) - 1; i >= 0; i-- {
		if nodes[i].typ != "value-comment" {
			lastValue = nodes[i]
			break
		}
	}
	if lastValue == nil {
		return false
	}
	return getNextNonSpaceNonCommentCharacter(pr.o.originalText, locEnd(lastValue)) == ","
}

func (pr *printer) printTrailingComma() doc.Doc {
	n := pr.path.node()
	gp := pr.path.grandparent()
	parent := pr.path.parent()
	if gp == nil {
		unsupported("TypeError: grandparent")
	}
	if (isVarFunctionNode(gp) || (pr.o.parser == "scss" && gp.typ != "value-func" && len(parent.groups) == 1 && !isKeyValuePairNode(parent.groups[0]))) && pr.hasTrailingComma() {
		return ","
	}
	allComments := n.typ == "value-comma_group"
	if allComments {
		for _, g := range n.groups {
			if g.typ != "value-comment" {
				allComments = false
			}
		}
	}
	if n.typ != "value-comment" && !allComments && (pr.o.trailingComma == "es5" || pr.o.trailingComma == "all") &&
		pr.path.callParent(pr.isSCSSMapItemNode) {
		return doc.IfBreakB(",", "")
	}
	return ""
}

func (pr *printer) printParenthesizedValueGroup() doc.Doc {
	n := pr.path.node()
	parent := pr.path.parent()
	groupDocs := make([]doc.Doc, len(n.groups))
	for i, g := range n.groups {
		if g.isStr {
			groupDocs[i] = g.value
			continue
		}
		pr.path.pushIdx(g, "groups", n.groups, i)
		groupDocs[i] = pr.print()
		pr.path.pop()
	}
	printOpen := func() doc.Doc {
		if n.open == nil {
			return ""
		}
		return pr.call(n.open, "open")
	}
	printClose := func() doc.Doc {
		if n.close == nil {
			return ""
		}
		return pr.call(n.close, "close")
	}
	if parent != nil && isURLFunctionNode(parent) && (len(n.groups) == 1 ||
		(len(n.groups) > 0 && n.groups[0].typ == "value-comma_group" && len(n.groups[0].groups) > 0 &&
			n.groups[0].groups[0].typ == "value-word" && strings.HasPrefix(n.groups[0].groups[0].value, "data:"))) {
		return []doc.Doc{printOpen(), doc.Join(",", groupDocs), printClose()}
	}
	if n.open == nil {
		forceHardLine := pr.shouldBreakList()
		joined := doc.Join(",", groupDocs)
		var chunks []doc.Doc
		for i := 0; i < len(joined); i += 2 {
			end := min(i+2, len(joined))
			chunks = append(chunks, append([]doc.Doc(nil), joined[i:end]...))
		}
		var sep doc.Doc = doc.LineD
		if forceHardLine {
			sep = doc.Hardline
		}
		parts := doc.Join(sep, chunks)
		if forceHardLine {
			return doc.IndentB([]doc.Doc{doc.Hardline, parts})
		}
		var soft doc.Doc = ""
		if pr.shouldPrecededBySoftline() {
			soft = doc.Softline
		}
		return doc.IndentB(doc.GroupB([]doc.Doc{soft, doc.FillB(parts)}))
	}
	parts := make([]doc.Doc, len(n.groups))
	for i, child := range n.groups {
		pr.path.pushIdx(child, "groups", n.groups, i)
		d := groupDocs[i]
		if isDedentedMapEntryNode(child, n) {
			if g, ok := d.(*doc.Group); ok {
				if ind, ok := g.Contents.(*doc.Indent); ok {
					if _, ok := ind.Contents.(*doc.Fill); ok {
						d = doc.GroupB(doc.Dedent(d))
					}
				}
			}
		}
		isLast := i == len(n.groups)-1
		var tc doc.Doc = ","
		if isLast {
			tc = pr.printTrailingComma()
		}
		p := []doc.Doc{d, tc}
		if !isLast && child.typ == "value-comma_group" && len(child.groups) > 0 {
			last := child.groups[len(child.groups)-1]
			if !last.hasSource && last.close != nil {
				last = last.close
			}
			if last.hasSource && isNextLineEmpty(pr.o.originalText, locEnd(last)) {
				p = append(p, doc.Hardline)
			}
		}
		parts[i] = p
		pr.path.pop()
	}
	isKey := isKeyInValuePairNode(n, parent)
	isConfiguration := isConfigurationNode(n, parent)
	isSCSSMapItem := pr.isSCSSMapItemNode()
	shouldBreak := isConfiguration || (isSCSSMapItem && !isKey)
	shouldDedent := isConfiguration || isKey
	d := doc.GroupOpts([]doc.Doc{printOpen(), doc.IndentB([]doc.Doc{doc.Softline, doc.Join(doc.LineD, parts)}), doc.Softline, doc.LineSuffixBoundary, printClose()}, shouldBreak, nil)
	if shouldDedent {
		return doc.Dedent(d)
	}
	return d
}
