// Ports eslint/lib/rules/no-delete-var.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-delete-var", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow deleting variables",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-delete-var",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Variables should not be deleted."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			return rule.Listeners{
				"UnaryExpression": func(node *ast.Node) {
					if node.Operator == "delete" && node.Argument.Type == "Identifier" {
						ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected"})
					}
				},
			}
		},
	})
}
