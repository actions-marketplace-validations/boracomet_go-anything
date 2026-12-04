// Port of Prettier 3.10.1 src/language-js/print/type-predicate.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// printTypePredicate is type-predicate.js printTypePredicate (TSTypePredicate).
func (p *printer) printTypePredicate() D {
	n := p.path.Node()
	var prefix D = ""
	if n.Type == "TSTypePredicate" && n.B("asserts") {
		prefix = "asserts "
	} else if n.Type == "TypePredicate" {
		p.unsupported("flow type predicate")
	}
	var ta D = ""
	if n.N("typeAnnotation") != nil {
		ta = []D{" is ", p.printTypeAnnotationProperty("")}
	}
	return []D{prefix, p.print("parameterName"), ta}
}
