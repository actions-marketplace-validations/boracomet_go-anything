// Port of Prettier 3.10.1 src/language-js/print/intersection-type.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/doc"

// printIntersectionType is intersection-type.js printIntersectionType (TSIntersectionType).
func (p *printer) printIntersectionType() D {
	wasIndented := false
	return doc.GroupB(p.path.Map(func(index int) any {
		d := p.print()
		if p.path.IsFirst() {
			return d
		}
		node, previous := p.path.Node(), p.path.Previous()
		currentIsObjectType := isObjectType(node)
		previousIsObjectType := isObjectType(previous)

		// If both are objects, don't indent
		if previousIsObjectType && currentIsObjectType {
			if wasIndented {
				return []D{" & ", doc.IndentB(d)}
			}
			return []D{" & ", d}
		}

		// If no object is involved, go to the next line if it breaks
		if (!previousIsObjectType && !currentIsObjectType) || p.hasLeadingOwnLineComment(node) {
			if p.o.ExperimentalOperatorPosition == "start" {
				return doc.IndentB([]D{doc.LineD, "& ", d})
			}
			return doc.IndentB([]D{" &", doc.LineD, d})
		}

		// If you go from object to non-object or vis-versa, then inline it
		if index > 1 {
			wasIndented = true
		}
		if index > 1 {
			return []D{" & ", doc.IndentB(d)}
		}
		return []D{" & ", d}
	}, "types"))
}
