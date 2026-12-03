// Ports eslint/lib/rules/no-unassigned-vars.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-unassigned-vars", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow `let` or `var` variables that are read but never assigned",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unassigned-vars",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unassigned": "'{{name}}' is always 'undefined' because it's never assigned."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			// The TSModuleDeclaration[declare=true] listeners never run on espree's trees, and
			// VariableDeclaration#declare is always undefined there.
			return rule.Listeners{
				"VariableDeclarator": func(node *ast.Node) {
					declaration := node.Parent
					if node.Init != nil || node.ID.Type != "Identifier" || declaration.Kind == "const" {
						return
					}
					vars := sourceCode.GetDeclaredVariables(node)
					if len(vars) == 0 {
						return
					}
					hasRead := false
					for _, reference := range vars[0].References {
						if reference.IsWrite() {
							return
						}
						if reference.IsRead() {
							hasRead = true
						}
					}
					if !hasRead {
						// Variables that are never read should be flagged by no-unused-vars instead.
						return
					}
					ctx.Report(rule.Descriptor{Node: node, MessageID: "unassigned", Data: rule.D("name", node.ID.Name)})
				},
			}
		},
	})
}
