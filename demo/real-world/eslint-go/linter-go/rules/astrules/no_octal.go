// Ports eslint/lib/rules/no-octal.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-octal", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow octal literals",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-octal",
			},
			Schema:   `[]`,
			Messages: map[string]string{"noOctal": "Octal literals should not be used."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			return rule.Listeners{
				"Literal": func(node *ast.Node) {
					// /^0\d/u on the raw text.
					if node.LitKind == ast.LitNumber && len(node.Raw) >= 2 && node.Raw[0] == '0' && node.Raw[1] >= '0' && node.Raw[1] <= '9' {
						ctx.Report(rule.Descriptor{Node: node, MessageID: "noOctal"})
					}
				},
			}
		},
	})
}
