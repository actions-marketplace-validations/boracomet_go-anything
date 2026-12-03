// Ports eslint/lib/rules/no-with.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-with", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow `with` statements",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-with",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpectedWith": "Unexpected use of 'with' statement."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"WithStatement": func(node *ast.Node) {
					loc := sourceCode.GetFirstToken(node).Loc
					ctx.Report(rule.Descriptor{Node: node, Loc: &loc, MessageID: "unexpectedWith"})
				},
			}
		},
	})
}
