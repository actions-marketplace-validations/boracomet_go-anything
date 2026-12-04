// Port of Prettier 3.10.1 src/language-js/print/decorators.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printClassMemberDecorators is printClassMemberDecorators.
func (p *printer) printClassMemberDecorators() D {
	n := p.path.Node()
	var sep D = doc.LineD
	if p.hasNewlineBetweenOrAfterDecorators(n) {
		sep = doc.Hardline
	}
	return doc.GroupB([]D{doc.Join(doc.LineD, p.mapPrint("decorators")), sep})
}

// printDecoratorsBeforeExport is printDecoratorsBeforeExport.
func (p *printer) printDecoratorsBeforeExport() D {
	if !hasDecoratorsBeforeExport(p.path.Node()) {
		return ""
	}
	return []D{doc.Join(doc.Hardline, p.mapPrint("declaration", "decorators")), doc.Hardline}
}

// printDecorators is printDecorators.
func (p *printer) printDecorators() D {
	n, parent := p.path.Node(), p.path.Parent()
	decorators := n.L("decorators")
	if len(decorators) == 0 || (parent != nil && hasDecoratorsBeforeExport(parent)) || isIgnored(p.path) {
		return ""
	}
	var parts []D
	if p.path.Key() == "declaration" && isExportDeclaration(parent) {
		if !hasComment(n, cfLeading) {
			parts = append(parts, doc.Hardline)
		}
	} else if isClass(n) || p.hasNewlineBetweenOrAfterDecorators(n) {
		parts = append(parts, doc.BreakParent)
	}
	parts = append(parts, doc.Join(doc.LineD, p.mapPrint("decorators")), doc.LineD)
	return parts
}

func (p *printer) hasNewlineBetweenOrAfterDecorators(n *ast.Node) bool {
	for _, d := range n.L("decorators") {
		if hasNewline(p.text, locEnd(d), false) {
			return true
		}
	}
	return false
}

func hasDecoratorsBeforeExport(n *ast.Node) bool {
	if n.Type != "ExportDefaultDeclaration" && n.Type != "ExportNamedDeclaration" && n.Type != "DeclareExportDeclaration" {
		return false
	}
	decl := n.N("declaration")
	if decl == nil {
		return false
	}
	decorators := decl.L("decorators")
	return len(decorators) > 0 && hasSameLocStart(n, decorators[0])
}
