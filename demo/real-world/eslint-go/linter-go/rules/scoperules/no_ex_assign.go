// Ports eslint/lib/rules/no-ex-assign.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-ex-assign", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow reassigning exceptions in `catch` clauses",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-ex-assign",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Do not assign to the exception parameter."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"CatchClause": func(node *ast.Node) {
					for _, variable := range sourceCode.GetDeclaredVariables(node) {
						for _, reference := range getModifyingReferences(variable.References) {
							ctx.Report(rule.Descriptor{Node: reference.Identifier, MessageID: "unexpected"})
						}
					}
				},
			}
		},
	})
}
