// Ports Prettier 3.10.1's src/language-json/print/json.js (printJson, the `estree-json`
// printer of the `json-stringify` parser) and src/language-json/utilities.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package json

import (
	"format_go/port/doc"
	"format_go/port/options"
)

func printJSONStringify(root *Node, o *options.Options) doc.Doc {
	var print func(n *Node, isKey bool) doc.Doc
	print = func(n *Node, isKey bool) doc.Doc {
		switch n.Type {
		case "ArrayExpression":
			if len(n.Elements) == 0 {
				return "[]"
			}
			printed := make([]doc.Doc, len(n.Elements))
			for i, e := range n.Elements {
				if e == nil {
					printed[i] = "null"
				} else {
					printed[i] = print(e, false)
				}
			}
			return []doc.Doc{"[", doc.IndentB([]doc.Doc{doc.Hardline, doc.Join([]doc.Doc{",", doc.Hardline}, printed)}), doc.Hardline, "]"}
		case "ObjectExpression":
			if len(n.Properties) == 0 {
				return "{}"
			}
			printed := make([]doc.Doc, len(n.Properties))
			for i, prop := range n.Properties {
				printed[i] = print(prop, false)
			}
			return []doc.Doc{"{", doc.IndentB([]doc.Doc{doc.Hardline, doc.Join([]doc.Doc{",", doc.Hardline}, printed)}), doc.Hardline, "}"}
		case "ObjectProperty":
			return []doc.Doc{print(n.Key, true), ": ", print(n.Value, false)}
		case "UnaryExpression":
			op := n.Operator
			if op == "+" {
				op = ""
			}
			return []doc.Doc{op, print(n.Argument, false)}
		case "NullLiteral":
			return "null"
		case "BooleanLiteral":
			if n.Bool {
				return "true"
			}
			return "false"
		case "StringLiteral":
			return printString(n.Raw, o)
		case "NumericLiteral":
			if isKey {
				if v, ok := jsNumber(n.Raw); ok && jsNumberString(v) == n.Raw {
					return `"` + n.Raw + `"`
				}
			}
			return n.Raw
		case "Identifier":
			if isKey {
				return jsonStringify(n.Name)
			}
			return n.Name
		case "TemplateLiteral":
			return jsonStringify(n.Str)
		}
		panic("unexpected node " + n.Type)
	}
	return []doc.Doc{print(root, false), doc.Hardline}
}
