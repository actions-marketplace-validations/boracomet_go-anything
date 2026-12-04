// Ports eslint/lib/rules/no-new-wrappers.js (ESLint 10.15.0).

package stylerules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-new-wrappers", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow `new` operators with the `String`, `Number`, and `Boolean` objects",
				URL:         "https://eslint.org/docs/latest/rules/no-new-wrappers",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"noConstructor": "Do not use {{fn}} as a constructor.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"NewExpression": func(node *ast.Node) {
					if node.Callee.Type != "Identifier" {
						return // `name` is undefined (only identifiers have one here)
					}
					name := node.Callee.Name
					if name != "String" && name != "Number" && name != "Boolean" {
						return
					}
					variable := getVariableByName(sourceCode.GetScope(node), name)
					if variable != nil && len(variable.Identifiers) == 0 {
						ctx.Report(rule.Descriptor{Node: node, MessageID: "noConstructor", Data: rule.D("fn", name)})
					}
				},
			}
		},
	})
}
