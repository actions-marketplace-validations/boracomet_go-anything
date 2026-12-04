// Port of Prettier 3.10.1 src/language-js/print/property.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// printProperty prints `Property`, `ObjectProperty` and `ImportAttribute`.
func (p *printer) printProperty() D {
	n := p.path.Node()
	if n.B("shorthand") {
		return p.print("value")
	}
	return p.printAssignment(p.printKey(), ":", "value")
}
