// Ports eslint/lib/rules/no-nested-ternary.js (ESLint 10.15.0).

package stylerules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-nested-ternary", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow nested ternary expressions",
				URL:         "https://eslint.org/docs/latest/rules/no-nested-ternary",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"noNestedTernary": "Do not nest ternary expressions.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			return rule.Listeners{
				"ConditionalExpression": func(node *ast.Node) {
					if node.Alternate.Type == "ConditionalExpression" || node.Consequent.Type == "ConditionalExpression" {
						ctx.Report(rule.Descriptor{Node: node, MessageID: "noNestedTernary"})
					}
				},
			}
		},
	})
}
