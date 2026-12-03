// Port of Prettier 3.10.1 src/language-js/print/type-assertion.js and binary-cast-expression.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/doc"

// printTypeAssertion is type-assertion.js printTypeAssertion (TSTypeAssertion).
func (p *printer) printTypeAssertion() D {
	n := p.path.Node()
	e := n.N("expression")
	shouldBreakAfterCast := !(isArrayExpression(e) || isObjectExpression(e))
	castGroup := doc.GroupB([]D{"<", doc.IndentB([]D{doc.Softline, p.print("typeAnnotation")}), doc.Softline, ">"})
	exprContents := []D{
		doc.IfBreakB("(", ""),
		doc.IndentB([]D{doc.Softline, p.print("expression")}),
		doc.Softline,
		doc.IfBreakB(")", ""),
	}
	if shouldBreakAfterCast {
		return doc.ConditionalGroup([]D{
			[]D{castGroup, p.print("expression")},
			[]D{castGroup, doc.GroupOpts(exprContents, true, nil)},
			[]D{castGroup, p.print("expression")},
		}, false)
	}
	return doc.GroupB([]D{castGroup, p.print("expression")})
}

// printBinaryCastExpression is binary-cast-expression.js printBinaryCastExpression
// (TSAsExpression, TSSatisfiesExpression).
func (p *printer) printBinaryCastExpression() D {
	n, parent, key := p.path.Node(), p.path.Parent(), p.path.Key()
	if n.Type == "AsConstExpression" {
		p.unsupported("flow as const")
	}
	typeAnnotationDoc := p.print("typeAnnotation")
	op := "as"
	if isSatisfiesExpression(n) {
		op = "satisfies"
	}
	parts := []D{p.print("expression"), " ", op}
	if !isUnionType(n.N("typeAnnotation")) && p.hasLeadingOwnLineComment(n.N("typeAnnotation")) {
		parts = append(parts, doc.IndentB([]D{doc.Hardline, typeAnnotationDoc}))
	} else {
		parts = append(parts, " ", typeAnnotationDoc)
	}
	if (key == "callee" && isCallOrNewExpression(parent)) || (key == "object" && isMemberExpression(parent)) {
		return doc.GroupB([]D{doc.IndentB(append([]D{doc.Softline}, parts...)), doc.Softline})
	}
	return parts
}
