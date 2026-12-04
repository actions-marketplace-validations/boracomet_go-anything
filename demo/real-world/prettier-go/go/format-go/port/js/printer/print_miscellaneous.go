// Port of Prettier 3.10.1 src/language-js/print/miscellaneous.js and
// utilities/should-print-trailing-comma.js, left-side.js, is-for-x-statement-initializer.js,
// needs-hardline-after-dangling-comment.js, is-next-line-empty.js, is-previous-line-empty.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

func (p *printer) printOptionalToken() D {
	n := p.path.Node()
	if !n.B("optional") || (n.Type == "Identifier" && p.path.Parent() != nil && n == p.path.Parent().N("key")) {
		return ""
	}
	if isCallExpression(n) || (isMemberExpression(n) && n.B("computed")) || n.Type == "OptionalIndexedAccessType" {
		return "?."
	}
	return "?"
}

func (p *printer) printDefiniteToken() D {
	if p.path.Node().B("definite") || p.path.Match(nil, func(n *ast.Node, name string, _ int) bool {
		return name == "id" && n != nil && n.Type == "VariableDeclarator" && n.B("definite")
	}) {
		return "!"
	}
	return ""
}

// printDeclareToken: Flow declare nodes are not supported, so only node.declare counts.
func (p *printer) printDeclareToken() D {
	if p.path.Node().B("declare") {
		return "declare "
	}
	return ""
}

var isAbstractMemberNode = typeCheck("AbstractMethodDefinition", "AbstractPropertyDefinition", "TSAbstractMethodDefinition", "TSAbstractPropertyDefinition", "TSAbstractAccessorProperty")

func printAbstractToken(n *ast.Node) D {
	if n.B("abstract") || isAbstractMemberNode(n) {
		return "abstract "
	}
	return ""
}

func printTypeScriptAccessibilityToken(n *ast.Node) D {
	a := n.S("accessibility")
	if a == "" {
		a = n.S("tsAccessibility")
	}
	if a != "" {
		return a + " "
	}
	return ""
}

func isLogicalNot(n *ast.Node) bool { return n.Type == "UnaryExpression" && n.S("operator") == "!" }

func shouldInlineCondition(n *ast.Node) bool {
	if hasComment(n, 0) || !isLogicalNot(n) {
		return false
	}
	n = n.N("argument")
	if isLogicalNot(n) {
		n = n.N("argument")
	}
	return n.Type == "LogicalExpression"
}

// printIfOrWhileConditionOrWithStatementObject is printIfStatementCondition,
// printWhileStatementCondition and printDoWhileStatementCondition.
func (p *printer) printIfOrWhileConditionOrWithStatementObject() D {
	n := p.path.Node()
	prop := "test"
	if n.Type == "WithStatement" {
		prop = "object"
	}
	cond := p.print(prop)
	if shouldInlineCondition(n.N(prop)) {
		return cond
	}
	return doc.GroupB([]D{doc.IndentB([]D{doc.Softline, cond}), doc.Softline})
}

// printDanglingCommentsInList is printDanglingCommentsInList(path, options, filter).
func (p *printer) printDanglingCommentsInList(filter func(*ast.Node) bool) D {
	n := p.path.Node()
	if !hasComment(n, cfDangling, filter) {
		return ""
	}
	var last D = doc.Softline
	if hasComment(n, cfDangling|cfLine, filter) {
		last = doc.Hardline
	}
	return []D{doc.IndentB([]D{doc.Softline, p.printDanglingComments(danglingOpts{filter: filter})}), last}
}

// shouldPrintTrailingComma is should-print-trailing-comma.js ("" level is "es5").
func (p *printer) shouldPrintTrailingComma(level string) bool {
	if level == "" {
		level = "es5"
	}
	tc := p.o.TrailingComma
	return (tc == "es5" && level == "es5") || (tc == "all" && (level == "all" || level == "es5"))
}

// printTrailingComma is printTrailingComma(options, level) ("" level is "es5").
func (p *printer) printTrailingComma(level string) D {
	if p.shouldPrintTrailingComma(level) {
		return doc.IfBreakB(",", "")
	}
	return ""
}

func (p *printer) printSemicolon() D {
	if p.o.Semi {
		return ";"
	}
	return ""
}

func hasNakedLeftSide(n *ast.Node) bool {
	switch n.Type {
	case "AssignmentExpression", "BinaryExpression", "LogicalExpression", "NGPipeExpression",
		"ConditionalExpression", "SequenceExpression", "TaggedTemplateExpression", "BindExpression",
		"TSInstantiationExpression":
		return true
	case "UpdateExpression":
		return !n.B("prefix")
	}
	return isCallExpression(n) || isMemberExpression(n) || isBinaryCastExpression(n) || isChainElementWrapper(n)
}

func getLeftSide(n *ast.Node) *ast.Node {
	if n.Has("expressions") && n.L("expressions") != nil {
		return n.L("expressions")[0]
	}
	for _, k := range []string{"left", "test", "callee", "object", "tag", "argument", "expression"} {
		if c := n.N(k); c != nil {
			return c
		}
	}
	return nil
}

func getLeftSidePathName(n *ast.Node) []any {
	if n.Has("expressions") && n.L("expressions") != nil {
		return []any{"expressions", 0}
	}
	for _, k := range []string{"left", "test", "object", "callee", "tag", "argument", "expression"} {
		if n.N(k) != nil {
			return []any{k}
		}
	}
	panic(unsupportedPanic{errNoLeftSide})
}

var errNoLeftSide = errorf("unexpected node has no left side")

func isForXStatementInitializer(path *AstPath) bool {
	key, parent := path.Key(), path.Parent()
	if parent == nil {
		return false
	}
	return (key == "init" && parent.Type == "ForStatement") || (key == "left" && (parent.Type == "ForInStatement" || parent.Type == "ForOfStatement"))
}

func needsHardlineAfterDanglingComment(n *ast.Node) bool {
	d := getComments(n, cfDangling)
	return len(d) > 0 && isLineCommentNode(d[len(d)-1])
}

// isNextLineEmpty is utilities/is-next-line-empty.js.
func (p *printer) isNextLineEmpty(n *ast.Node) bool {
	end := locEnd(n)
	if isNextLineEmptyAfterIndex(p.text, end) {
		return true
	}
	full := locEndWithFullText(n)
	if full == end {
		return false
	}
	return isNextLineEmptyAfterIndex(p.text, full)
}

// isPreviousLineEmpty is utilities/is-previous-line-empty.js.
func (p *printer) isPreviousLineEmpty(n *ast.Node) bool {
	return isPreviousLineEmptyBeforeIndex(p.text, locStart(n))
}
