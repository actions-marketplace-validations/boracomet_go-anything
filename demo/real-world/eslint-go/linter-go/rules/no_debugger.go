// Ports eslint/lib/rules/no-debugger.js (ESLint 10.15.0).

package rules

import (
	"eslintgo/ast"
	"eslintgo/rule"
)

func init() {
	register("no-debugger", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow the use of `debugger`",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-debugger",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Unexpected 'debugger' statement."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			return rule.Listeners{
				"DebuggerStatement": func(node *ast.Node) {
					ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected"})
				},
			}
		},
	})
}
