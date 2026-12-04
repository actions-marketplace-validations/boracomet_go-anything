// Ports eslint/lib/rules/no-class-assign.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-class-assign", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow reassigning class members",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-class-assign",
			},
			Schema:   `[]`,
			Messages: map[string]string{"class": "'{{name}}' is a class."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			checkVariable := func(variable *scope.Variable) {
				for _, reference := range getModifyingReferences(variable.References) {
					ctx.Report(rule.Descriptor{
						Node:      reference.Identifier,
						MessageID: "class",
						Data:      rule.D("name", reference.Identifier.Name),
					})
				}
			}
			checkForClass := func(node *ast.Node) {
				for _, v := range sourceCode.GetDeclaredVariables(node) {
					checkVariable(v)
				}
			}
			return rule.Listeners{
				"ClassDeclaration": checkForClass,
				"ClassExpression":  checkForClass,
			}
		},
	})
}
