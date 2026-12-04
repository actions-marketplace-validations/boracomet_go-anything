// Ports eslint/lib/rules/no-const-assign.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-const-assign", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow reassigning `const`, `using`, and `await using` variables",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-const-assign",
			},
			Schema:   `[]`,
			Messages: map[string]string{"const": "'{{name}}' is constant."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"VariableDeclaration": func(node *ast.Node) {
					// CONSTANT_BINDINGS
					if node.Kind != "const" && node.Kind != "using" && node.Kind != "await using" {
						return
					}
					for _, variable := range sourceCode.GetDeclaredVariables(node) {
						for _, reference := range getModifyingReferences(variable.References) {
							ctx.Report(rule.Descriptor{
								Node:      reference.Identifier,
								MessageID: "const",
								Data:      rule.D("name", reference.Identifier.Name),
							})
						}
					}
				},
			}
		},
	})
}
