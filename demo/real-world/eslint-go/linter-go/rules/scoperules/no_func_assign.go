// Ports eslint/lib/rules/no-func-assign.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-func-assign", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow reassigning `function` declarations",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-func-assign",
			},
			Schema:   `[]`,
			Messages: map[string]string{"isAFunction": "'{{name}}' is a function."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			checkForFunction := func(node *ast.Node) {
				for _, variable := range sourceCode.GetDeclaredVariables(node) {
					if variable.Defs[0].Type != "FunctionName" {
						continue
					}
					for _, reference := range getModifyingReferences(variable.References) {
						ctx.Report(rule.Descriptor{
							Node:      reference.Identifier,
							MessageID: "isAFunction",
							Data:      rule.D("name", reference.Identifier.Name),
						})
					}
				}
			}
			return rule.Listeners{
				"FunctionDeclaration": checkForFunction,
				"FunctionExpression":  checkForFunction,
			}
		},
	})
}
