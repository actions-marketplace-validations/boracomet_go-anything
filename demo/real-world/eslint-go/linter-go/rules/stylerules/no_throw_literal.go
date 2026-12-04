// Ports eslint/lib/rules/no-throw-literal.js (ESLint 10.15.0).

package stylerules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-throw-literal", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow throwing literals as exceptions",
				URL:         "https://eslint.org/docs/latest/rules/no-throw-literal",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"object": "Expected an error object to be thrown.",
				"undef":  "Do not throw undefined.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"ThrowStatement": func(node *ast.Node) {
					if !couldBeError(node.Argument) {
						ctx.Report(rule.Descriptor{Node: node, MessageID: "object"})
					} else if node.Argument.Type == "Identifier" {
						if node.Argument.Name == "undefined" && sourceCode.IsGlobalReference(node.Argument) {
							ctx.Report(rule.Descriptor{Node: node, MessageID: "undef"})
						}
					}
				},
			}
		},
	})
}
