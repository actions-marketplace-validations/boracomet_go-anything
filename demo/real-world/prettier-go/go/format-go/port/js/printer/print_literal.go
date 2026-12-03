// Port of Prettier 3.10.1 src/language-js/print/literal.js.
//
// The AST is typescript-estree's, so literals are `Literal` nodes; Babel's literal node types
// (StringLiteral, NumericLiteral, ...) never occur and are refused.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"sort"
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

func (p *printer) printLiteral() D {
	n := p.path.Node()
	switch n.Type {
	case "RegExpLiteral", "BigIntLiteral", "NumericLiteral", "StringLiteral", "NullLiteral",
		"BooleanLiteral", "DirectiveLiteral":
		p.unsupported("babel literal %s", n.Type)
	case "Literal":
		if r := n.N("regex"); r != nil {
			return printRegex(r.S("pattern"), r.S("flags"))
		}
		if n.S("bigint") != "" {
			return printBigInt(n.S("raw"))
		}
		v, _ := n.Get("value")
		switch v := v.(type) {
		case float64:
			return printNumber(n.S("raw"))
		case string:
			if p.isDirective() {
				return p.printDirective(n.S("raw"))
			}
			return doc.ReplaceEndOfLine(printString(n.S("raw"), p.o.SingleQuote), doc.Literalline)
		case bool:
			if v {
				return "true"
			}
			return "false"
		case nil:
			return "null"
		}
		p.unsupported("literal value %T", v)
	}
	return nil
}

// isDirective is literal.js isDirective(path).
func (p *printer) isDirective() bool {
	if p.path.Key() != "expression" {
		return false
	}
	parent := p.path.Parent()
	return parent != nil && parent.Type == "ExpressionStatement" && hasStringDirective(parent)
}

func printBigInt(raw string) string { return strings.ToLower(raw) }

// printRegex sorts the flags by UTF-16 code unit (they are ASCII letters).
func printRegex(pattern, flags string) string {
	b := []byte(flags)
	sort.Slice(b, func(i, j int) bool { return b[i] < b[j] })
	return "/" + pattern + "/" + string(b)
}

const directiveUseStrict = "use strict"

func (p *printer) printDirective(rawText string) string {
	rawContent := rawText[1 : len(rawText)-1]
	// Check for the alternate quote, to determine if we're allowed to swap the quotes.
	if rawContent == directiveUseStrict || !(strings.Contains(rawContent, `"`) || strings.Contains(rawContent, "'")) {
		q := `"`
		if p.o.SingleQuote {
			q = "'"
		}
		// Directives are exact code unit sequences: the escapes are kept.
		return q + rawContent + q
	}
	return rawText
}

var _ *ast.Node
