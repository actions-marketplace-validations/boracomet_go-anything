// Ports the part of Prettier 3.10.1's estree printer that the `json`, `json5` and `jsonc`
// parsers reach (their astFormat is "estree"): src/main/ast-to-doc.js (callPluginPrintFunction:
// prettier-ignore and printComments), src/main/print-ignored.js,
// src/language-js/print/index.js (print), estree.js (JsonRoot, UnaryExpression, Identifier,
// TemplateElement cases), object.js (printObject), property.js (printProperty), key.js
// (printKey), assignment.js (printAssignment / chooseLayout for an ObjectProperty under a
// JsonRoot), array.js (printArray, isConciselyPrintedArray), literal.js (printLiteral),
// template-literal.js (printTemplateLiteral without expressions), identifier.js,
// miscellaneous.js (printDanglingCommentsInList, printTrailingComma) and
// utilities/should-print-trailing-comma.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package json

import (
	"format_go/port/doc"
	"format_go/port/options"
)

type printer struct {
	text           []rune
	o              *options.Options
	ignoredPrinted map[*Comment]bool
	siblingsQuoted map[*Node]bool
	err            error
}

func (p *printer) fail(format string, args ...any) {
	if p.err == nil {
		p.err = options.Unsupported(format, args...)
	}
}

// print is mainPrint + callPluginPrintFunction for node n reached from parent by key.
func (p *printer) print(n, parent *Node, key string) doc.Doc {
	if n == nil {
		return ""
	}
	var d doc.Doc
	if hasComment(n, cfPrettierIgnore, nil) {
		// main/print-ignored.js, then language-js/print/ignored.js.
		p.allComments(n)
		d = string(p.text[n.Start:n.End])
	} else {
		d = p.printEstree(n, parent, key)
	}
	if len(n.Comments) > 0 {
		d = p.printComments(n, d)
	}
	return d
}

// allComments marks the comments inside n's range as printed (print-ignored.js).
func (p *printer) allComments(n *Node) []*Comment {
	var out []*Comment
	var walk func(x *Node)
	walk = func(x *Node) {
		if x == nil {
			return
		}
		for _, c := range x.Comments {
			if c.Start >= n.Start && c.End <= n.End {
				p.ignoredPrinted[c] = true
				out = append(out, c)
			}
		}
		for _, ch := range childNodes(x) {
			walk(ch)
		}
	}
	walk(n)
	return out
}

func (p *printer) printEstree(n, parent *Node, key string) doc.Doc {
	switch n.Type {
	case "JsonRoot":
		return []doc.Doc{p.printDanglingComments(n), p.print(n.Value, n, "node"), doc.Hardline}
	case "ObjectExpression":
		return p.printObject(n)
	case "ObjectProperty":
		return p.printAssignment(n, p.printKey(n, parent), ":")
	case "ArrayExpression":
		return p.printArray(n)
	case "UnaryExpression":
		parts := []doc.Doc{n.Operator}
		arg := p.print(n.Argument, n, "argument")
		if hasComment(n.Argument, 0, nil) {
			parts = append(parts, doc.GroupB([]doc.Doc{"(", doc.IndentB([]doc.Doc{doc.Softline, arg}), doc.Softline, ")"}))
		} else {
			parts = append(parts, arg)
		}
		return parts
	case "Identifier":
		return n.Name
	case "NullLiteral":
		return "null"
	case "BooleanLiteral":
		if n.Bool {
			return "true"
		}
		return "false"
	case "NumericLiteral":
		return printNumber(n.Raw)
	case "StringLiteral":
		return doc.ReplaceEndOfLine(printString(n.Raw, p.o), nil)
	case "TemplateLiteral":
		return []doc.Doc{doc.LineSuffixBoundary, "`", doc.ReplaceEndOfLine(n.Raw, nil), "`"}
	}
	p.fail("json: node %s", n.Type)
	return ""
}

func (p *printer) shouldPrintTrailingComma() bool {
	return p.o.TrailingComma == "es5" || p.o.TrailingComma == "all"
}

func (p *printer) printTrailingComma() doc.Doc {
	if p.shouldPrintTrailingComma() {
		return doc.IfBreakB(",", "")
	}
	return ""
}

func (p *printer) printDanglingCommentsInList(n *Node) doc.Doc {
	if !hasComment(n, cfDangling, nil) {
		return ""
	}
	var last doc.Doc = doc.Softline
	if hasComment(n, cfDangling|cfLine, nil) {
		last = doc.Hardline
	}
	return []doc.Doc{doc.IndentB([]doc.Doc{doc.Softline, p.printDanglingComments(n)}), last}
}

func (p *printer) isNextLineEmpty(n *Node) bool { return isNextLineEmptyAfterIndex(p.text, n.End) }

func (p *printer) printObject(n *Node) doc.Doc {
	children := n.Properties
	shouldBreak := p.o.ObjectWrap == "preserve" && len(children) > 0 &&
		hasNewlineInRange(p.text, n.Start, children[0].Start)
	var separator []doc.Doc
	parts := make([]doc.Doc, 0, len(children))
	for _, prop := range children {
		part := append(append([]doc.Doc{}, separator...), p.print(prop, n, "properties"))
		parts = append(parts, part)
		separator = []doc.Doc{",", doc.LineD}
		if p.isNextLineEmpty(prop) {
			separator = append(separator, doc.Hardline)
		}
	}
	var content doc.Doc
	if len(parts) == 0 {
		content = doc.GroupB([]doc.Doc{"{", p.printDanglingCommentsInList(n), "}"})
	} else {
		var spacing doc.Doc = doc.Softline
		if p.o.BracketSpacing {
			spacing = doc.LineD
		}
		content = []doc.Doc{"{", doc.IndentB(append([]doc.Doc{spacing}, parts...)), p.printTrailingComma(), spacing, "}"}
	}
	return doc.GroupOpts(content, shouldBreak, nil)
}

// printAssignment for an ObjectProperty whose root is a JsonRoot: chooseLayout gives
// "break-after-operator" for a value with a leading own-line or indentable block comment, and
// "never-break-after-operator" otherwise.
func (p *printer) printAssignment(n *Node, leftDoc doc.Doc, operator string) doc.Doc {
	right := n.Value
	rightDoc := p.print(right, n, "value")
	if hasComment(right, cfLeading, func(c *Comment) bool { return hasNewline(p.text, c.End, false) }) ||
		hasComment(right, cfLeading, isIndentableBlockComment) {
		return doc.GroupB([]doc.Doc{doc.GroupB(leftDoc), operator, doc.GroupB(doc.IndentB([]doc.Doc{doc.LineD, rightDoc}))})
	}
	return doc.GroupB([]doc.Doc{doc.GroupB(leftDoc), operator, " ", rightDoc})
}

// ---- key.js ----

func (p *printer) isKeySafeToQuote(prop *Node) bool {
	key := prop.Key
	if key.Type == "Identifier" {
		return true
	}
	if key.Type != "NumericLiteral" {
		return false
	}
	printed := printNumber(key.Raw)
	v, ok := jsNumber(key.Raw)
	return ok && jsNumberString(v) == printed && isSimpleNumber(printed)
}

func (p *printer) isKeySafeToUnquote(prop *Node) bool {
	if p.o.Parser == "json" || p.o.Parser == "jsonc" {
		return false
	}
	key := prop.Key
	if key.Type != "StringLiteral" || key.BadStr {
		// A lone surrogate escape is in the raw text, so the raw content never equals the value.
		return false
	}
	printed := printString(key.Raw, p.o)
	if printed[1:len(printed)-1] != key.Str {
		return false
	}
	// The number branch only applies to the babel/acorn/espree/meriyah/oxc parsers.
	return isEs5IdentifierName(key.Str)
}

func (p *printer) hasSiblingsRequireQuoted(obj *Node) bool {
	if v, ok := p.siblingsQuoted[obj]; ok {
		return v
	}
	v := false
	for _, s := range obj.Properties {
		if s.Key.Type == "StringLiteral" && !p.isKeySafeToUnquote(s) {
			v = true
			break
		}
	}
	p.siblingsQuoted[obj] = v
	return v
}

func (p *printer) printKey(prop, obj *Node) doc.Doc {
	key := prop.Key
	if (p.o.Parser == "json" || p.o.Parser == "jsonc" ||
		(p.o.QuoteProps == "consistent" && p.hasSiblingsRequireQuoted(obj))) && p.isKeySafeToQuote(prop) {
		var s string
		if key.Type == "Identifier" {
			s = key.Name
		} else {
			v, _ := jsNumber(key.Raw)
			s = jsNumberString(v)
		}
		printed := printString(jsonStringify(s), p.o)
		if len(key.Comments) > 0 {
			return p.printComments(key, printed)
		}
		return printed
	}
	if (p.o.QuoteProps == "as-needed" || (p.o.QuoteProps == "consistent" && !p.hasSiblingsRequireQuoted(obj))) &&
		p.isKeySafeToUnquote(prop) {
		printed := key.Str
		if printed != "" && isDigit(rune(printed[0])) {
			printed = printNumber(printed)
		}
		if len(key.Comments) > 0 {
			return p.printComments(key, printed)
		}
		return printed
	}
	return p.print(key, prop, "key")
}

// ---- array.js ----

func isSignedNumericLiteral(n *Node) bool {
	return n.Type == "UnaryExpression" && (n.Operator == "+" || n.Operator == "-") && n.Argument.Type == "NumericLiteral"
}

func (p *printer) isConciselyPrintedArray(n *Node) bool {
	if len(n.Elements) == 0 {
		return false
	}
	for _, e := range n.Elements {
		if e == nil {
			return false
		}
		if !(e.Type == "NumericLiteral" || (isSignedNumericLiteral(e) && !hasComment(e.Argument, 0, nil))) {
			return false
		}
		if hasComment(e, cfTrailing|cfLine, func(c *Comment) bool { return !hasNewline(p.text, c.Start, true) }) {
			return false
		}
	}
	return true
}

func (p *printer) isLineAfterElementEmpty(n *Node) bool {
	idx := n.End
	if idx == n.Start {
		return false
	}
	for idx < len(p.text) {
		if p.text[idx] == ',' {
			break
		}
		idx = skipInlineComment(p.text, skipTrailingComment(p.text, idx+1))
	}
	return isNextLineEmptyAfterIndex(p.text, idx)
}

func (p *printer) printArray(n *Node) doc.Doc {
	elements := n.Elements
	if len(elements) == 0 {
		return []doc.Doc{doc.GroupB([]doc.Doc{"[", p.printDanglingCommentsInList(n), "]"})}
	}
	last := elements[len(elements)-1]
	needsForcedTrailingComma := last == nil
	groupID := doc.NewID("array")
	shouldBreak := false
	if len(elements) > 1 {
		shouldBreak = true
		for i, e := range elements {
			if e == nil || (e.Type != "ArrayExpression" && e.Type != "ObjectExpression") {
				shouldBreak = false
				break
			}
			if i+1 < len(elements) {
				next := elements[i+1]
				if next != nil && next.Type != e.Type {
					shouldBreak = false
					break
				}
			}
			count := len(e.Elements)
			if e.Type == "ObjectExpression" {
				count = len(e.Properties)
			}
			if count <= 1 {
				shouldBreak = false
				break
			}
		}
	}
	shouldBreak = shouldBreak || hasComment(n, cfDangling|cfLine, nil)
	concise := p.isConciselyPrintedArray(n)
	var trailingComma doc.Doc = ""
	switch {
	case needsForcedTrailingComma:
		trailingComma = ","
	case !p.shouldPrintTrailingComma():
	case concise:
		trailingComma = doc.IfBreakID(",", "", groupID)
	default:
		trailingComma = doc.IfBreakB(",", "")
	}
	var body doc.Doc
	if concise {
		body = p.printArrayElementsConcisely(n, trailingComma)
	} else {
		body = []doc.Doc{p.printArrayElements(n), trailingComma}
	}
	return []doc.Doc{doc.GroupOpts([]doc.Doc{
		"[",
		doc.IndentB([]doc.Doc{doc.Softline, body, p.printDanglingComments(n)}),
		doc.Softline,
		"]",
	}, shouldBreak, groupID)}
}

func (p *printer) printArrayElements(n *Node) doc.Doc {
	var parts []doc.Doc
	for i, e := range n.Elements {
		if e != nil {
			parts = append(parts, doc.GroupB(p.print(e, n, "elements")))
		} else {
			parts = append(parts, "")
		}
		if i < len(n.Elements)-1 {
			var extra doc.Doc = ""
			if e != nil && p.isLineAfterElementEmpty(e) {
				extra = doc.Softline
			}
			parts = append(parts, []doc.Doc{",", doc.LineD, extra})
		}
	}
	return parts
}

func (p *printer) printArrayElementsConcisely(n *Node, trailingComma doc.Doc) doc.Doc {
	var parts []doc.Doc
	for i, e := range n.Elements {
		isLast := i == len(n.Elements)-1
		var comma doc.Doc = ","
		if isLast {
			comma = trailingComma
		}
		parts = append(parts, []doc.Doc{p.print(e, n, "elements"), comma})
		if !isLast {
			switch {
			case p.isLineAfterElementEmpty(e):
				parts = append(parts, []doc.Doc{doc.Hardline, doc.Hardline})
			case hasComment(n.Elements[i+1], cfLeading|cfLine, nil):
				parts = append(parts, doc.Hardline)
			default:
				parts = append(parts, doc.LineD)
			}
		}
	}
	return doc.FillB(parts)
}

// hasTemplateLiteral reports whether the tree has a TemplateLiteral (see Doc: the estree embed
// step looks at template literals and their comments).
func hasTemplateLiteral(n *Node) bool {
	if n == nil {
		return false
	}
	if n.Type == "TemplateLiteral" {
		return true
	}
	for _, c := range childNodes(n) {
		if hasTemplateLiteral(c) {
			return true
		}
	}
	return false
}
