// Ports eslint/lib/rules/no-useless-catch.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/rule"
)

func init() {
	register("no-useless-catch", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow unnecessary `catch` clauses",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-useless-catch",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unnecessaryCatchClause": "Unnecessary catch clause.",
				"unnecessaryCatch":       "Unnecessary try/catch wrapper.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			return rule.Listeners{
				"CatchClause": func(node *ast.Node) {
					if node.Param != nil &&
						node.Param.Type == "Identifier" &&
						len(node.Body.BodyList) > 0 &&
						node.Body.BodyList[0].Type == "ThrowStatement" &&
						node.Body.BodyList[0].Argument.Type == "Identifier" &&
						node.Body.BodyList[0].Argument.Name == node.Param.Name {
						if node.Parent.Finalizer != nil {
							ctx.Report(rule.Descriptor{Node: node, MessageID: "unnecessaryCatchClause"})
						} else {
							ctx.Report(rule.Descriptor{Node: node.Parent, MessageID: "unnecessaryCatch"})
						}
					}
				},
			}
		},
	})
}
