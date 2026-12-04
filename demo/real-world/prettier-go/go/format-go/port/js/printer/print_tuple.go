// Port of Prettier 3.10.1 src/language-js/print/tuple.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// printNamedTupleMember is tuple.js printNamedTupleMember (TSNamedTupleMember).
func (p *printer) printNamedTupleMember() D {
	n := p.path.Node()
	var variance, optional D = "", ""
	if n.N("variance") != nil {
		variance = p.print("variance")
	}
	if n.B("optional") {
		optional = "?"
	}
	return []D{variance, p.print("label"), optional, ": ", p.print("elementType")}
}
