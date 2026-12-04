// Port of Prettier 3.10.1 src/language-js/print/return-statement.js,
// variable-declaration.js, sequence-expression.js, await-expression.js, rest-element.js,
// bind-expression.js, identifier.js and utilities/return-statement-has-leading-comment.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"fmt"
	"unicode/utf8"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

func (p *printer) returnArgumentHasLeadingComment(n *ast.Node) bool {
	if p.hasLeadingOwnLineComment(n) ||
		(hasComment(n, cfLeading, func(c *ast.Node) bool { return hasNewlineInRange(p.text, locStart(c), locEnd(c)) }) && !isJsxElement(n)) {
		return true
	}
	if hasNakedLeftSide(n) {
		left := n
		for {
			nl := getLeftSide(left)
			if nl == nil {
				break
			}
			left = nl
			if p.hasLeadingOwnLineComment(left) {
				return true
			}
		}
	}
	return false
}

func (p *printer) printReturnArgumentNode() D {
	n := p.path.Node()
	arg := p.print()
	if p.returnArgumentHasLeadingComment(n) {
		return []D{"(", doc.IndentB([]D{doc.Hardline, arg}), doc.Hardline, ")"}
	}
	if isBinaryish(n) {
		return doc.GroupB([]D{doc.IfBreakB("(", ""), doc.IndentB([]D{doc.Softline, arg}), doc.Softline, doc.IfBreakB(")", "")})
	}
	return arg
}

func (p *printer) printReturnArgument() D {
	if p.path.Node().N("argument") == nil {
		return ""
	}
	return []D{" ", p.path.Call(func() any { return p.printReturnArgumentNode() }, "argument")}
}

func (p *printer) printReturnStatement() D {
	return []D{"return", p.printReturnArgument(), p.printSemicolon()}
}

func (p *printer) printThrowStatement() D {
	return []D{"throw", p.printReturnArgument(), p.printSemicolon()}
}

func (p *printer) printYieldExpression() D {
	star := ""
	if p.path.Node().B("delegate") {
		star = "*"
	}
	return []D{"yield", star, p.printReturnArgument()}
}

// printVariableDeclaration is variable-declaration.js.
func (p *printer) printVariableDeclaration() D {
	n := p.path.Node()
	printed := p.mapPrint("declarations")
	isForX := isForXStatementInitializer(p.path)
	hasValue := false
	for _, d := range n.L("declarations") {
		if d.N("init") != nil {
			hasValue = true
		}
	}
	var first D
	if len(printed) == 1 && !hasComment(n.L("declarations")[0], 0) {
		first = printed[0]
	} else if len(printed) > 0 {
		first = doc.IndentB(printed[0])
	}
	var firstDoc D = ""
	if first != nil {
		firstDoc = []D{" ", first}
	}
	rest := []D{}
	for _, d := range printed[min(1, len(printed)):] {
		var sep D = doc.LineD
		if hasValue && !isForX {
			sep = doc.Hardline
		}
		rest = append(rest, []D{",", sep, d})
	}
	var semi D = ""
	if !isForX {
		semi = p.printSemicolon()
	}
	return doc.GroupB([]D{p.printDeclareToken(), n.S("kind"), firstDoc, doc.IndentB(rest), semi})
}

func (p *printer) shouldIndentSequenceExpression() bool {
	key, parent := p.path.Key(), p.path.Parent()
	if key == "argument" && isUnaryLikeNode(parent) && p.needsParens() {
		return true
	}
	return key == "body" && parent.Type == "ArrowFunctionExpression"
}

// printSequenceExpression is sequence-expression.js.
func (p *printer) printSequenceExpression() D {
	parent := p.path.Parent()
	if parent.Type == "ExpressionStatement" || parent.Type == "ForStatement" {
		var parts []D
		p.path.Each(func(i int) {
			if i == 0 {
				parts = append(parts, p.print())
			} else {
				parts = append(parts, ",", doc.IndentB([]D{doc.LineD, p.print()}))
			}
		}, "expressions")
		return doc.GroupB(parts)
	}
	parts := doc.Join([]D{",", doc.LineD}, p.mapPrint("expressions"))
	if p.shouldIndentSequenceExpression() {
		return doc.GroupB(doc.IfBreakB([]D{doc.IndentB([]D{doc.Softline, parts}), doc.Softline}, parts))
	}
	return doc.GroupB(parts)
}

// printAwaitExpression is await-expression.js.
func (p *printer) printAwaitExpression() D {
	n := p.path.Node()
	parts := []D{"await"}
	if n.N("argument") != nil {
		parts = append(parts, " ", p.print("argument"))
		parent := p.path.Parent()
		if (isCallExpression(parent) && parent.N("callee") == n) || (isMemberExpression(parent) && parent.N("object") == n) {
			parts = []D{doc.IndentB(append([]D{doc.Softline}, parts...)), doc.Softline}
			anc := p.path.FindAncestor(func(a *ast.Node) bool { return a.Is("AwaitExpression", "BlockStatement") })
			if anc == nil || anc.Type != "AwaitExpression" ||
				!startsWithNoLookaheadToken(anc.N("argument"), func(l *ast.Node) bool { return l == n }) {
				return doc.GroupB(parts)
			}
		}
	}
	return parts
}

// printRestOrSpreadElement is rest-element.js.
func (p *printer) printRestOrSpreadElement() D {
	return []D{"...", p.print("argument"), p.printTypeAnnotationProperty("")}
}

// printBindExpression is bind-expression.js.
func (p *printer) printBindExpression() D {
	return []D{p.print("object"), doc.GroupB(doc.IndentB([]D{doc.Softline, p.printBindExpressionCallee()}))}
}

func (p *printer) printBindExpressionCallee() D { return []D{"::", p.print("callee")} }

func (p *printer) shouldEscapeIdentifier() bool {
	return p.path.Match(
		func(n *ast.Node, _ string, _ int) bool { return n.S("name") == "of" },
		func(n *ast.Node, k string, _ int) bool { return n.Type == "VariableDeclarator" && k == "id" },
		func(n *ast.Node, k string, _ int) bool {
			return n.Type == "VariableDeclaration" && n.S("kind") == "using" && k == "declarations"
		},
		func(n *ast.Node, k string, _ int) bool { return n.Type == "ForOfStatement" && k == "left" },
	) || p.path.Match(
		func(n *ast.Node, _ string, _ int) bool { return n.S("name") == "async" },
		func(n *ast.Node, k string, _ int) bool { return n.Type == "ExportDefaultSpecifier" && k == "exported" },
		func(n *ast.Node, k string, _ int) bool {
			return n.Type == "ExportNamedDeclaration" && k == "specifiers"
		},
	)
}

// printIdentifier is identifier.js.
func (p *printer) printIdentifier() D {
	name := p.path.Node().S("name")
	if p.shouldEscapeIdentifier() {
		r, size := utf8.DecodeLastRuneInString(name)
		name = fmt.Sprintf(`%s\u{%x}`, name[:len(name)-size], r)
	}
	return []D{name, p.printOptionalToken(), p.printDefiniteToken(), p.printTypeAnnotationProperty("")}
}
