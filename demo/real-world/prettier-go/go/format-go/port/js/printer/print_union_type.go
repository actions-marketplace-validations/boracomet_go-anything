// Port of Prettier 3.10.1 src/language-js/print/union-type.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printUnionType is union-type.js printUnionType (TSUnionType).
func (p *printer) printUnionType(args *printArgs) D {
	n := p.path.Node()

	// {
	//   a: string
	// } | null | void
	// should be inlined and not be printed in the multi-line variant
	if shouldHugUnionType(n) {
		return doc.Join(" | ", p.mapPrint("types"))
	}

	// We want to align the children but without its comment, so it looks like
	// | child1
	// // comment
	// | child2
	var printed D = doc.GroupB(p.path.Map(func(int) any {
		var bar D
		if p.path.IsFirst() {
			bar = doc.IfBreakB("| ", "")
		} else {
			bar = []D{doc.LineD, "| "}
		}
		typeDoc := p.print()
		if hasComment(p.path.Node(), cfLeading) {
			return []D{bar, doc.AlignN(2, p.printComments(typeDoc))}
		}
		return []D{bar, p.printComments(doc.AlignN(2, typeDoc))}
	}, "types"))

	if shouldUnionTypePrintOwnComments(p.path) {
		printed = p.printComments(printed)
	}

	if p.needsParens() {
		return doc.GroupB([]D{doc.IndentB([]D{doc.Softline, printed}), doc.Softline})
	}

	if isMultipleTupleTypeElement(p.path) {
		return doc.GroupB([]D{
			doc.IndentB([]D{doc.IfBreakB([]D{"(", doc.Softline}, ""), printed}),
			doc.Softline,
			doc.IfBreakB(")", ""),
		})
	}

	// Already indent in parent
	if (args != nil && args.assignmentLayout == "break-after-operator") || !p.shouldIndentUnionType() {
		return printed
	}

	return doc.GroupB(doc.IndentB([]D{doc.Softline, printed}))
}

// shouldIndentUnionType is union-type.js shouldIndentUnionType (Flow branches never match
// the typescript-estree AST).
func (p *printer) shouldIndentUnionType() bool {
	key, parent := p.path.Key(), p.path.Parent()
	if (key == "typeAnnotation" && parent.Type == "TSTypeAssertion") ||
		(key == "elementTypes" && isTupleType(parent)) ||
		((key == "trueType" || key == "falseType") && isConditionalType(parent)) ||
		(key == "params" && isTypeParameterInst(parent)) ||
		(key == "typeAnnotation" && parent.Type == "FunctionTypeParam" && parent.N("name") == nil && p.path.Grandparent().N("this") != parent) {
		return false
	}
	if p.path.Match(nil,
		func(n *ast.Node, key string, _ int) bool {
			return key == "typeAnnotation" && n.Type == "FunctionTypeParam"
		},
		func(n *ast.Node, key string, _ int) bool {
			return key == "params" && n.Type == "FunctionTypeAnnotation"
		},
		func(n *ast.Node, key string, _ int) bool { return key == "value" && n.Type == "ObjectTypeProperty" },
	) {
		p.unsupported("flow union type in object type property")
	}
	return true
}
