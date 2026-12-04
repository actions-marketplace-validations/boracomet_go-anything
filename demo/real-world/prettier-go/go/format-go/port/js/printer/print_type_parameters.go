// Port of Prettier 3.10.1 src/language-js/print/type-parameters.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

// shouldForceTrailingComma is type-parameters.js shouldForceTrailingComma.
func (p *printer) shouldForceTrailingComma(paramsKey string) bool {
	n := p.path.Node()
	return len(getFunctionParameters(n)) == 1 &&
		strings.HasPrefix(n.Type, "TS") &&
		n.L(paramsKey)[0].N("constraint") == nil &&
		p.path.Parent().Type == "ArrowFunctionExpression" &&
		!(p.o.Filepath != "" && strings.HasSuffix(p.o.Filepath, ".ts"))
}

// printTypeParameters is type-parameters.js printTypeParameters(path, options, print, paramsKey).
func (p *printer) printTypeParameters(paramsKey string) D {
	n := p.path.Node()
	v, _ := n.Get(paramsKey)
	if v == nil {
		return ""
	}
	parameters, isArray := v.([]*ast.Node)
	if !isArray {
		if _, ok := v.(*ast.Node); !ok {
			return ""
		}
		return p.print(paramsKey)
	}

	isParameterInTestCall := isTestCall(p.path.Grandparent(), nil)

	isArrowFunctionVariable := p.path.Match(
		func(n *ast.Node, _ string, _ int) bool {
			l := n.L(paramsKey)
			return !(len(l) == 1 && isObjectType(l[0]))
		},
		nil,
		func(_ *ast.Node, name string, _ int) bool { return name == "typeAnnotation" },
		func(n *ast.Node, _ string, _ int) bool { return n.Type == "Identifier" },
		func(n *ast.Node, _ string, _ int) bool { return p.isArrowFunctionVariableDeclarator(n) },
	)

	shouldInline := len(parameters) == 0
	if !shouldInline && !isArrowFunctionVariable &&
		(isParameterInTestCall || (len(parameters) == 1 && (parameters[0].Type == "NullableTypeAnnotation" || p.shouldHugType(parameters[0])))) {
		shouldInline = true
		for _, param := range parameters {
			comments := getComments(param, 0, func(c *ast.Node) bool { return c.Leading || c.Trailing })
			if len(comments) > 0 {
				hasLine := false
				for _, c := range comments {
					if isLineCommentNode(c) {
						hasLine = true
					}
				}
				if hasLine || hasNewline(p.text, locEnd(comments[len(comments)-1]), false) {
					shouldInline = false
					break
				}
			}
		}
	}

	if shouldInline {
		return []D{"<", doc.Join(", ", p.mapPrint(paramsKey)), p.printDanglingCommentsForInline(), ">"}
	}

	var trailingComma D
	if n.Type == "TSTypeParameterInstantiation" {
		trailingComma = ""
	} else if p.shouldForceTrailingComma(paramsKey) {
		trailingComma = ","
	} else {
		trailingComma = p.printTrailingComma("")
	}

	return doc.GroupB([]D{
		"<",
		doc.IndentB([]D{doc.Softline, doc.Join([]D{",", doc.LineD}, p.mapPrint(paramsKey))}),
		trailingComma,
		doc.Softline,
		">",
	})
}

// printDanglingCommentsForInline is type-parameters.js printDanglingCommentsForInline.
func (p *printer) printDanglingCommentsForInline() D {
	n := p.path.Node()
	if !hasComment(n, cfDangling) {
		return ""
	}
	hasOnlyBlockComments := !hasComment(n, cfLine)
	printed := p.printDanglingComments(danglingOpts{indent: !hasOnlyBlockComments})
	if hasOnlyBlockComments {
		return printed
	}
	return []D{printed, doc.Hardline}
}

// printTypeParameter is type-parameters.js printTypeParameter (TSTypeParameter).
func (p *printer) printTypeParameter() D {
	n := p.path.Node()
	if n.Type != "TSTypeParameter" {
		p.unsupported("flow TypeParameter")
	}
	parts := []D{""}
	if n.B("const") {
		parts[0] = "const "
	}
	name := p.print("name")
	if n.N("variance") != nil {
		parts = append(parts, p.print("variance"))
	}
	if n.B("in") {
		parts = append(parts, "in ")
	}
	if n.B("out") {
		parts = append(parts, "out ")
	}
	parts = append(parts, name)
	if n.N("bound") != nil {
		if n.B("usesExtendsBound") {
			parts = append(parts, " extends ")
		} else {
			parts = append(parts, ": ")
		}
		parts = append(parts, p.printTypeAnnotationProperty("bound"))
	}
	if n.N("constraint") != nil {
		groupID := doc.NewID("constraint")
		parts = append(parts, " extends", doc.GroupOpts(doc.IndentB(doc.LineD), false, groupID),
			doc.LineSuffixBoundary, doc.IndentIfBreakB(p.print("constraint"), groupID, false))
	}
	if n.N("default") != nil {
		groupID := doc.NewID("default")
		parts = append(parts, " =", doc.GroupOpts(doc.IndentB(doc.LineD), false, groupID),
			doc.LineSuffixBoundary, doc.IndentIfBreakB(p.print("default"), groupID, false))
	}
	return doc.GroupB(parts)
}
