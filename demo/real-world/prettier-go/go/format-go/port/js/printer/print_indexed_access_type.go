// Port of Prettier 3.10.1 src/language-js/print/indexed-access-type.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// printIndexedAccessType is indexed-access-type.js printIndexedAccessType.
func (p *printer) printIndexedAccessType() D {
	return []D{p.print("objectType"), p.printOptionalToken(), "[", p.print("indexType"), "]"}
}
