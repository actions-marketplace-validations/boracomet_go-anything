// Ports eslint/lib/rules/no-new-native-nonconstructor.js (ESLint 10.15.0).

package globalrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

var nonConstructorGlobalFunctionNames = []string{"Symbol", "BigInt"}

func init() {
	rules.Register("no-new-native-nonconstructor", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow `new` operators with global non-constructor functions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-new-native-nonconstructor",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"noNewNonconstructor": "`{{name}}` cannot be called as a constructor.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"Program:exit": func(node *ast.Node) {
					globalScope := sourceCode.GetScope(node)
					for _, nonConstructorName := range nonConstructorGlobalFunctionNames {
						variable := globalScope.Set[nonConstructorName]
						if variable != nil && len(variable.Defs) == 0 {
							for _, ref := range variable.References {
								idNode := ref.Identifier
								parent := idNode.Parent
								if parent != nil && parent.Type == "NewExpression" && parent.Callee == idNode {
									ctx.Report(rule.Descriptor{
										Node:      idNode,
										MessageID: "noNewNonconstructor",
										Data:      rule.D("name", nonConstructorName),
									})
								}
							}
						}
					}
				},
			}
		},
	})
}
