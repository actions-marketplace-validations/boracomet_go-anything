// Port of Prettier 3.10.1 src/language-js/print/enum.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// printEnumMember is enum.js printEnumMember (TSEnumMember).
func (p *printer) printEnumMember() D {
	n := p.path.Node()
	if n.Type != "TSEnumMember" {
		p.unsupported("flow enum member")
	}
	idDoc := p.printKey()
	if n.N("initializer") == nil {
		return idDoc
	}
	return []D{idDoc, " = ", p.print("initializer")}
}

// printEnumDeclaration is enum.js printEnumDeclaration (TSEnumDeclaration).
func (p *printer) printEnumDeclaration() D {
	n := p.path.Node()
	var c D = ""
	if n.B("const") {
		c = "const "
	}
	return []D{p.printDeclareToken(), c, "enum ", p.print("id"), " ", p.print("body")}
}
