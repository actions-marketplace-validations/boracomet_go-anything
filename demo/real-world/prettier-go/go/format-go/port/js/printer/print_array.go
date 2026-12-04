// Port of Prettier 3.10.1 src/language-js/print/array.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printArray is printArray (ArrayExpression, ArrayPattern, TSTupleType).
func (p *printer) printArray() D {
	n := p.path.Node()
	var parts []D

	if n.Type == "TupleTypeAnnotation" || n.B("inexact") {
		p.unsupported("flow inexact tuple")
	}
	elementsProperty := "elements"
	if isTupleType(n) {
		elementsProperty = "elementTypes"
	}
	elements := n.L(elementsProperty)
	if len(elements) == 0 {
		parts = append(parts, doc.GroupB([]D{"[", p.printDanglingCommentsInList(nil), "]"}))
	} else {
		lastElem := elements[len(elements)-1]
		canHaveTrailingComma := lastElem == nil || lastElem.Type != "RestElement"
		needsForcedTrailingComma := lastElem == nil

		groupID := doc.NewID("array")

		shouldBreak := false
		if len(elements) > 1 {
			shouldBreak = true
			for i, element := range elements {
				if !isArrayExpression(element) && !isObjectExpression(element) {
					shouldBreak = false
					break
				}
				if i+1 < len(elements) {
					next := elements[i+1]
					if next != nil && element.Type != next.Type {
						shouldBreak = false
						break
					}
				}
				itemsKey := "properties"
				if isArrayExpression(element) {
					itemsKey = "elements"
				}
				if len(element.L(itemsKey)) <= 1 {
					shouldBreak = false
					break
				}
			}
			if p.isInJestEach() {
				shouldBreak = false
			}
		}
		if !shouldBreak {
			shouldBreak = hasComment(n, cfDangling|cfLine)
		}

		shouldUseConciseFormatting := p.isConciselyPrintedArray(n)

		var trailingComma D
		switch {
		case !canHaveTrailingComma:
			trailingComma = ""
		case needsForcedTrailingComma:
			trailingComma = ","
		case !p.shouldPrintTrailingComma(""):
			trailingComma = ""
		case shouldUseConciseFormatting:
			trailingComma = doc.IfBreakID(",", "", groupID)
		default:
			trailingComma = doc.IfBreakB(",", "")
		}

		var elementsDoc D
		if shouldUseConciseFormatting {
			elementsDoc = p.printArrayElementsConcisely(trailingComma)
		} else {
			elementsDoc = []D{p.printArrayElements(elementsProperty), trailingComma}
		}

		parts = append(parts, doc.GroupOpts([]D{
			"[",
			doc.IndentB([]D{doc.Softline, elementsDoc, p.printDanglingComments(danglingOpts{})}),
			doc.Softline,
			"]",
		}, shouldBreak, groupID))
	}

	parts = append(parts, p.printOptionalToken(), p.printTypeAnnotationProperty(""))
	return parts
}

// isConciselyPrintedArray is isConciselyPrintedArray(node, options).
func (p *printer) isConciselyPrintedArray(n *ast.Node) bool {
	if !isArrayExpression(n) {
		return false
	}
	elements := n.L("elements")
	if len(elements) == 0 {
		return false
	}
	for _, e := range elements {
		if e == nil {
			return false
		}
		if !(isNumericLiteral(e) || (isSignedNumericLiteral(e) && !hasComment(e.N("argument"), 0))) {
			return false
		}
		if hasComment(e, cfTrailing|cfLine, func(c *ast.Node) bool {
			return !hasNewline(p.text, locStart(c), true)
		}) {
			return false
		}
	}
	return true
}

func (p *printer) isLineAfterElementEmpty() bool {
	n := p.path.Node()
	text := p.text
	currentIdx := locEnd(n)
	if currentIdx == locStart(n) {
		return false
	}
	for currentIdx < len(text) {
		if currentIdx == noIndex {
			p.unsupported("isLineAfterElementEmpty: index lost")
		}
		if text[currentIdx] == ',' {
			break
		}
		currentIdx = skipInlineComment(text, skipTrailingComment(text, currentIdx+1))
	}
	return isNextLineEmptyAfterIndex(text, currentIdx)
}

func (p *printer) printArrayElements(elementsProperty string) D {
	var parts []D
	p.path.Each(func(int) {
		n := p.path.Node()
		if n != nil {
			parts = append(parts, doc.GroupB(p.print()))
		} else {
			parts = append(parts, "")
		}
		if !p.path.IsLast() {
			var empty D = ""
			if n != nil && p.isLineAfterElementEmpty() {
				empty = doc.Softline
			}
			parts = append(parts, []D{",", doc.LineD, empty})
		}
	}, elementsProperty)
	return parts
}

func (p *printer) printArrayElementsConcisely(trailingComma D) D {
	var parts []D
	p.path.Each(func(int) {
		isLast := p.path.IsLast()
		var tail D = ","
		if isLast {
			tail = trailingComma
		}
		parts = append(parts, []D{p.print(), tail})
		if !isLast {
			switch {
			case p.isLineAfterElementEmpty():
				parts = append(parts, []D{doc.Hardline, doc.Hardline})
			case hasComment(p.path.Next(), cfLeading|cfLine):
				parts = append(parts, doc.Hardline)
			default:
				parts = append(parts, doc.LineD)
			}
		}
	}, "elements")
	return doc.FillB(parts)
}
