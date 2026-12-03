// Port of Prettier 3.10.1 src/document/utilities (addAlignmentToDoc).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/doc"

// addAlignmentToDoc is addAlignmentToDoc(doc, size, tabWidth).
func addAlignmentToDoc(d D, size, tabWidth int) D {
	aligned := d
	if size > 0 {
		for i := 0; i < size/tabWidth; i++ {
			aligned = doc.IndentB(aligned)
		}
		aligned = doc.AlignN(size%tabWidth, aligned)
		aligned = doc.DedentToRoot(aligned)
	}
	return aligned
}
