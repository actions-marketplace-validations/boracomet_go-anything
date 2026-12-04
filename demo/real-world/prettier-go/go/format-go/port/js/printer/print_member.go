// Port of Prettier 3.10.1 src/language-js/print/member.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

func isCallExpressionWithArguments(n *ast.Node) bool {
	return isCallExpression(n) && len(getCallArguments(n)) > 0
}

func shouldInlineNewExpressionCallee(path *AstPath) bool {
	child := path.Node()
	for _, ancestor := range path.Ancestors() {
		if !((isMemberExpression(ancestor) && ancestor.N("object") == child) ||
			(isNonNullExpression(ancestor) && ancestor.N("expression") == child)) {
			return ancestor.Type == "NewExpression" && ancestor.N("callee") == child
		}
		child = ancestor
	}
	return false
}

func (p *printer) printMemberExpression() D {
	objectDoc := p.print("object")
	lookupDoc := p.printMemberLookup()
	n := p.path.Node()
	firstNonMemberParent := p.path.FindAncestor(func(n *ast.Node) bool {
		return !(isMemberExpression(n) || isNonNullExpression(n))
	})
	firstNonChainElementWrapperParent := p.path.FindAncestor(func(n *ast.Node) bool {
		return !isChainElementWrapper(n)
	})

	obj, prop := n.N("object"), n.N("property")
	shouldInline := firstNonMemberParent.Type == "BindExpression" ||
		(firstNonMemberParent.Type == "AssignmentExpression" && firstNonMemberParent.N("left").Type != "Identifier") ||
		shouldInlineNewExpressionCallee(p.path) ||
		n.B("computed") ||
		(obj.Type == "Identifier" && prop.Type == "Identifier" && !isMemberExpression(firstNonChainElementWrapperParent)) ||
		((firstNonChainElementWrapperParent.Type == "AssignmentExpression" ||
			firstNonChainElementWrapperParent.Type == "VariableDeclarator") &&
			(isCallExpressionWithArguments(stripChainElementWrappers(obj)) ||
				doc.LabelOf(objectDoc) == "member-chain"))

	var lookup D = lookupDoc
	if !shouldInline {
		lookup = doc.GroupB(doc.IndentB([]D{doc.Softline, lookupDoc}))
	}
	return doc.LabelB(doc.LabelOf(objectDoc), []D{objectDoc, doc.LineSuffixBoundary, lookup})
}

func (p *printer) printMemberLookup() D {
	property := p.print("property")
	n := p.path.Node()
	optional := p.printOptionalToken()

	if !n.B("computed") {
		return []D{optional, ".", property}
	}
	if n.N("property") == nil || isNumericLiteral(n.N("property")) {
		return []D{optional, "[", property, "]"}
	}
	return doc.GroupB([]D{optional, "[", doc.IndentB([]D{doc.Softline, property}), doc.Softline, "]"})
}
