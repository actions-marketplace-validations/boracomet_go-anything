// Port of Prettier 3.10.1 src/language-js/print/mapped-type.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"unicode/utf8"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printTypeScriptMappedTypeModifier is mapped-type.js printTypeScriptMappedTypeModifier.
func printTypeScriptMappedTypeModifier(tokenNode any, keyword string) string {
	if s, ok := tokenNode.(string); ok && (s == "+" || s == "-") {
		return s + keyword
	}
	return keyword
}

// jsTruthyField is JavaScript truthiness of a scalar field (true, a non-empty string, a
// non-zero number, or a node).
func jsTruthyField(n *ast.Node, key string) bool {
	v, _ := n.Get(key)
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	case *ast.Node:
		return v != nil
	}
	return true
}

// printTypeScriptMappedType is mapped-type.js printTypeScriptMappedType (TSMappedType).
func (p *printer) printTypeScriptMappedType() D {
	n := p.path.Node()
	// Break after `{` like `printObject`
	shouldBreak := false
	if p.o.ObjectWrap == "" || p.o.ObjectWrap == "preserve" {
		text := p.stripComments()
		// Skip `{`
		start := locStart(n) + 1
		nextTokenIndex := start - 1 // textAfter.search(/\S/) === -1
		for i := start; i < len(text); {
			r, size := utf8.DecodeRuneInString(text[i:])
			if !isJSWhitespaceRune(r) {
				nextTokenIndex = i
				break
			}
			i += size
		}
		if hasNewlineInRange(p.text, start, nextTokenIndex) {
			shouldBreak = true
		}
	}

	danglingCommentsDoc := []D{}
	danglingComments := getComments(n, cfDangling)
	if len(danglingComments) > 0 {
		lastComment := danglingComments[len(danglingComments)-1]
		parts, ok := p.printDanglingComments(danglingOpts{}).([]D)
		if !ok || len(parts) == 0 {
			p.unsupported("mapped type dangling comments")
		}
		var sep D = doc.LineD
		if isLineCommentNode(lastComment) || hasNewline(p.text, locEnd(lastComment), false) {
			sep = doc.Hardline
		}
		danglingCommentsDoc = append(danglingCommentsDoc, parts[:len(parts)-1]...)
		danglingCommentsDoc = append(danglingCommentsDoc, doc.GroupB([]D{parts[len(parts)-1], sep}))
	}

	var bracketLine D = doc.Softline
	if p.o.BracketSpacing {
		bracketLine = doc.LineD
	}
	var readonly D = ""
	if jsTruthyField(n, "readonly") {
		v, _ := n.Get("readonly")
		readonly = []D{printTypeScriptMappedTypeModifier(v, "readonly"), " "}
	}
	var nameType D = ""
	if n.N("nameType") != nil {
		nameType = []D{" as ", p.print("nameType")}
	}
	var optional D = ""
	if jsTruthyField(n, "optional") {
		v, _ := n.Get("optional")
		optional = printTypeScriptMappedTypeModifier(v, "?")
	}
	var colon D = ""
	if n.N("typeAnnotation") != nil {
		colon = ": "
	}
	var semi D = ""
	if p.o.Semi {
		semi = doc.IfBreakB(";", "")
	}
	inner := []D{bracketLine}
	inner = append(inner, danglingCommentsDoc...)
	inner = append(inner,
		doc.GroupB([]D{
			readonly,
			doc.GroupB([]D{
				"[",
				doc.IndentB([]D{doc.Softline, p.print("key"), " in ", p.print("constraint"), nameType}),
				doc.Softline,
				"]",
			}),
			optional,
			colon,
			p.print("typeAnnotation"),
		}),
		semi,
	)
	return doc.GroupOpts([]D{"{", doc.IndentB(inner), bracketLine, "}"}, shouldBreak, nil)
}
