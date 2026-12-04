// Port of Prettier 3.10.1 src/language-js/print/member-chain.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"regexp"
	"unicode/utf16"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printedNode is member-chain.js's PrintedNode.
type printedNode struct {
	node                 *ast.Node
	printed              D
	hasTrailingEmptyLine bool
}

var memberChainFactoryRe = regexp.MustCompile(`^[A-Z]|^[$_]+$`)

// printMemberChain detects calls on member expressions specially to format a common pattern
// better:
//
//	arr
//	  .map(x => x + 1)
//	  .filter(x => x > 10)
//	  .some(x => x % 2)
func (p *printer) printMemberChain() D {
	path := p.path
	parent := path.Parent()
	if parent.Type == "ChainExpression" {
		parent = path.Grandparent()
	}
	isExpressionStatement := parent.Type == "ExpressionStatement"

	// The first phase is to linearize the AST by traversing it down. printedNodes is built
	// in reverse (JS unshifts) and reversed below.
	var rev []printedNode

	// Here we try to retain one typed empty line after each call expression or the first
	// group whether it is in parentheses or not.
	shouldInsertEmptyLineAfter := func(n *ast.Node) bool {
		nextCharIndex := getNextNonSpaceNonCommentCharacterIndex(p.text, locEnd(n))
		nextChar := byte(0)
		if nextCharIndex != noIndex {
			nextChar = charAt(p.text, nextCharIndex)
		}
		// if it is cut off by a parenthesis, we only account for one typed empty line after
		// that parenthesis
		if nextChar == ')' {
			return nextCharIndex != noIndex && isNextLineEmptyAfterIndex(p.text, nextCharIndex+1)
		}
		return p.isNextLineEmpty(n)
	}

	var rec func()
	rec = func() {
		n := path.Node()
		switch {
		case isCallExpression(n) && (isMemberish(n.N("callee")) || isCallExpression(n.N("callee"))) && !p.needsParens():
			hasTrailingEmptyLine := shouldInsertEmptyLineAfter(n)
			var hl D = ""
			if hasTrailingEmptyLine {
				hl = doc.Hardline
			}
			rev = append(rev, printedNode{
				node:                 n,
				hasTrailingEmptyLine: hasTrailingEmptyLine,
				printed: []D{
					p.printComments([]D{p.printOptionalToken(), p.print("typeArguments"), p.printCallArguments()}),
					hl,
				},
			})
			path.Do(rec, "callee")
		case isMemberish(n) && !p.needsParens():
			var d D
			if isMemberExpression(n) {
				d = p.printMemberLookup()
			} else {
				d = p.printBindExpressionCallee()
			}
			rev = append(rev, printedNode{node: n, printed: p.printComments(d)})
			path.Do(rec, "object")
		case n.Type == "ChainExpression" && !p.needsParens():
			path.Do(rec, "expression")
		case isNonNullExpression(n) && !p.needsParens():
			rev = append(rev, printedNode{node: n, printed: p.printComments("!")})
			path.Do(rec, "expression")
		default:
			rev = append(rev, printedNode{node: n, printed: p.print()})
		}
	}

	// Note: the comments of the root node have already been printed, so we need to extract
	// this first call without printing them as they would if handled inside of the
	// recursive call.
	node := path.Node()
	rev = append(rev, printedNode{
		node:    node,
		printed: []D{p.printOptionalToken(), p.print("typeArguments"), p.printCallArguments()},
	})
	if node.N("callee") != nil {
		path.Do(rec, "callee")
	}
	printedNodes := make([]printedNode, len(rev))
	for i := range rev {
		printedNodes[i] = rev[len(rev)-1-i]
	}

	isComputedNumeric := func(n *ast.Node) bool {
		return n.B("computed") && isNumericLiteral(n.N("property"))
	}

	// Once we have a linear list of printed nodes, we want to create groups out of it.
	//
	// The first group is the first node followed by
	//   - as many CallExpression as possible
	//   - as many array accessors as possible
	//   - then, as many MemberExpression as possible but the last one
	var groups [][]printedNode
	currentGroup := []printedNode{printedNodes[0]}
	i := 1
	for ; i < len(printedNodes); i++ {
		pn := printedNodes[i].node
		if isNonNullExpression(pn) || pn.Type == "ChainExpression" || isCallExpression(pn) ||
			(isMemberExpression(pn) && isComputedNumeric(pn)) {
			currentGroup = append(currentGroup, printedNodes[i])
		} else {
			break
		}
	}
	if !isCallExpression(printedNodes[0].node) {
		for ; i+1 < len(printedNodes); i++ {
			if isMemberish(printedNodes[i].node) && isMemberish(printedNodes[i+1].node) {
				currentGroup = append(currentGroup, printedNodes[i])
			} else {
				break
			}
		}
	}
	groups = append(groups, currentGroup)
	currentGroup = nil

	// Then, each following group is a sequence of MemberExpression followed by a sequence of
	// CallExpression.
	hasSeenCallExpression := false
	for ; i < len(printedNodes); i++ {
		pn := printedNodes[i].node
		if hasSeenCallExpression && isMemberish(pn) {
			// [0] should be appended at the end of the group instead of the beginning of the
			// next one
			if isComputedNumeric(pn) {
				currentGroup = append(currentGroup, printedNodes[i])
				continue
			}
			groups = append(groups, currentGroup)
			currentGroup = nil
			hasSeenCallExpression = false
		}

		if isCallExpression(pn) || pn.Type == "ImportExpression" {
			hasSeenCallExpression = true
		}
		currentGroup = append(currentGroup, printedNodes[i])

		var nextNode *ast.Node
		if i+1 < len(printedNodes) {
			nextNode = printedNodes[i+1].node
		}
		if hasComment(pn, cfTrailing) && !isNonNullExpression(nextNode) {
			groups = append(groups, currentGroup)
			currentGroup = nil
			hasSeenCallExpression = false
		}
	}
	if len(currentGroup) > 0 {
		groups = append(groups, currentGroup)
	}

	// There are cases like Object.keys(), Observable.of(), _.values() where they are the
	// subject of all the chained calls and therefore should be kept on the same line.
	isFactory := func(name string) bool { return memberChainFactoryRe.MatchString(name) }

	// In case the Identifier is shorter than tab width, we can keep the first call in a
	// single line, if it's an ExpressionStatement.
	isShort := func(name string) bool { return len(utf16.Encode([]rune(name))) <= p.o.TabWidth }

	shouldNotWrap := func(groups [][]printedNode) bool {
		hasComputed := len(groups[1]) > 0 && groups[1][0].node.B("computed")

		if len(groups[0]) == 1 {
			firstNode := groups[0][0].node
			return (firstNode.Type == "ThisExpression" ||
				(firstNode.Type == "Identifier" &&
					(isFactory(firstNode.S("name")) ||
						(isExpressionStatement && isShort(firstNode.S("name"))) ||
						hasComputed))) &&
				!hasComment(firstNode, cfTrailing)
		}

		lastNode := groups[0][len(groups[0])-1].node
		return isMemberExpression(lastNode) &&
			lastNode.N("property").Type == "Identifier" &&
			(isFactory(lastNode.N("property").S("name")) || hasComputed)
	}

	shouldMerge := len(groups) >= 2 && !hasComment(groups[1][0].node, 0) && shouldNotWrap(groups)

	printGroup := func(printedGroup []printedNode) D {
		out := make([]D, len(printedGroup))
		for i, t := range printedGroup {
			out[i] = t.printed
		}
		return out
	}

	printIndentedGroup := func(groups [][]printedNode) D {
		if len(groups) == 0 {
			return ""
		}
		gs := make([]D, len(groups))
		for i, g := range groups {
			gs[i] = printGroup(g)
		}
		return doc.IndentB([]D{doc.Hardline, doc.Join(doc.Hardline, gs)})
	}

	printedGroups := make([]D, len(groups))
	for i, g := range groups {
		printedGroups[i] = printGroup(g)
	}
	var oneLine D = printedGroups

	cutoff := 2
	if shouldMerge {
		cutoff = 3
	}
	var flatGroups []printedNode
	for _, g := range groups {
		flatGroups = append(flatGroups, g...)
	}

	nodeHasComment := false
	for i := 1; i < len(flatGroups)-1; i++ {
		if hasComment(flatGroups[i].node, cfLeading) {
			nodeHasComment = true
		}
	}
	for i := 0; i < len(flatGroups)-1; i++ {
		if hasComment(flatGroups[i].node, cfTrailing) {
			nodeHasComment = true
		}
	}
	if len(groups) > cutoff && hasComment(groups[cutoff][0].node, cfLeading) {
		nodeHasComment = true
	}

	// If we only have a single `.`, we shouldn't do anything fancy and just render everything
	// concatenated together.
	if len(groups) <= cutoff && !nodeHasComment {
		noTrailingEmptyLine := true
		for _, g := range groups {
			if g[len(g)-1].hasTrailingEmptyLine {
				noTrailingEmptyLine = false
			}
		}
		if noTrailingEmptyLine {
			if isLongCurriedCallExpression(path) {
				return oneLine
			}
			return doc.GroupB(oneLine)
		}
	}

	// Find out the last node in the first group and check if it has an empty line after
	gi := 0
	if shouldMerge {
		gi = 1
	}
	lastNodeBeforeIndent := groups[gi][len(groups[gi])-1].node
	shouldHaveEmptyLineBeforeIndent := !isCallExpression(lastNodeBeforeIndent) &&
		shouldInsertEmptyLineAfter(lastNodeBeforeIndent)

	var merged D = ""
	rest := groups[1:]
	if shouldMerge {
		merged = []D{printGroup(groups[1])}
		rest = groups[2:]
	}
	var emptyLine D = ""
	if shouldHaveEmptyLineBeforeIndent {
		emptyLine = doc.Hardline
	}
	expanded := []D{printGroup(groups[0]), merged, emptyLine, printIndentedGroup(rest)}

	var callExpressions []*ast.Node
	for _, pn := range printedNodes {
		if isCallExpression(pn.node) {
			callExpressions = append(callExpressions, pn.node)
		}
	}

	lastGroupWillBreakAndOtherCallsHaveFunctionArguments := func() bool {
		lastGroup := groups[len(groups)-1]
		lastGroupNode := lastGroup[len(lastGroup)-1].node
		lastGroupDoc := printedGroups[len(printedGroups)-1]
		if !(isCallExpression(lastGroupNode) && doc.WillBreak(lastGroupDoc)) {
			return false
		}
		for _, c := range callExpressions[:max(len(callExpressions)-1, 0)] {
			for _, a := range c.L("arguments") {
				if isFunctionOrArrowExpr(a) {
					return true
				}
			}
		}
		return false
	}

	complexArgs := func() bool {
		if len(callExpressions) <= 2 {
			return false
		}
		for _, c := range callExpressions {
			for _, a := range c.L("arguments") {
				if !isSimpleCallArgument(a) {
					return true
				}
			}
		}
		return false
	}

	nonLastGroupWillBreak := func() bool {
		for _, g := range printedGroups[:len(printedGroups)-1] {
			if doc.WillBreak(g) {
				return true
			}
		}
		return false
	}

	var result D
	// We don't want to print in one line if at least one of these conditions occurs:
	//  * the chain has comments,
	//  * the chain is an expression statement and all the arguments are literal-like ("fluent configuration" pattern),
	//  * the chain is longer than 2 calls and has non-trivial arguments or more than 2 arguments in any call but the first one,
	//  * any group but the last one has a hard line,
	//  * the last call's arguments have a hard line and other calls have non-trivial arguments.
	if nodeHasComment || complexArgs() || nonLastGroupWillBreak() ||
		lastGroupWillBreakAndOtherCallsHaveFunctionArguments() {
		result = doc.GroupB(expanded)
	} else {
		var bp D = ""
		// We only need to check `oneLine` because if `expanded` is chosen that means that the
		// parent group has already been broken naturally
		if doc.WillBreak(oneLine) || shouldHaveEmptyLineBeforeIndent {
			bp = doc.BreakParent
		}
		result = []D{bp, doc.ConditionalGroup([]D{oneLine, expanded}, false)}
	}

	return doc.LabelB("member-chain", result)
}
