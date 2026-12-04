// Port of Prettier 3.10.1 src/language-js/print/module-declaration.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/doc"

// printModuleDeclaration is module-declaration.js printModuleDeclaration (TSModuleDeclaration).
func (p *printer) printModuleDeclaration() D {
	n := p.path.Node()
	if n.Type != "TSModuleDeclaration" {
		p.unsupported("flow module declaration")
	}
	kind := n.S("kind")
	if kind == "global" {
		kind = ""
	}
	var k D = ""
	if kind != "" {
		k = kind + " "
	}
	var body D
	if n.N("body") != nil {
		body = []D{" ", doc.GroupB(p.print("body"))}
	} else {
		body = p.printSemicolon()
	}
	return []D{p.printDeclareToken(), k, p.print("id"), body}
}
