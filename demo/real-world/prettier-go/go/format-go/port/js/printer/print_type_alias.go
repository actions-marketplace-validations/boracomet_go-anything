// Port of Prettier 3.10.1 src/language-js/print/type-alias.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// printTypeAlias is type-alias.js printTypeAlias (TSTypeAliasDeclaration).
func (p *printer) printTypeAlias() D {
	n := p.path.Node()
	if n.Type != "TSTypeAliasDeclaration" {
		p.unsupported("flow type alias")
	}
	parts := []D{p.printDeclareToken(), "type ", p.print("id"), p.print("typeParameters")}
	return []D{p.printAssignment(parts, " =", "typeAnnotation"), p.printSemicolon()}
}
