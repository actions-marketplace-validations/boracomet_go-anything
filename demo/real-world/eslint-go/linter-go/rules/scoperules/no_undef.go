// Ports eslint/lib/rules/no-undef.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-undef", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"typeof": false}]`,
			Docs: rule.Docs{
				Description: "Disallow the use of undeclared variables unless mentioned in `/*global */` comments",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-undef",
			},
			Schema: `[{
				"type": "object",
				"properties": {"typeof": {"type": "boolean"}},
				"additionalProperties": false
			}]`,
			Messages: map[string]string{"undef": "'{{name}}' is not defined."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			opts, _ := ctx.Option(0).(*jsval.Object)
			considerTypeOf := jsval.Truthy(opts.Value("typeof"))
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"Program:exit": func(node *ast.Node) {
					globalScope := sourceCode.GetScope(node)
					for _, ref := range globalScope.Through {
						identifier := ref.Identifier
						if !considerTypeOf && hasTypeOfOperator(identifier) {
							continue
						}
						// data: identifier (its name fills the message).
						ctx.Report(rule.Descriptor{Node: identifier, MessageID: "undef", Data: rule.D("type", identifier.Type, "name", identifier.Name)})
					}
				},
			}
		},
	})
}

// hasTypeOfOperator checks if the given node is the argument of a typeof operator.
func hasTypeOfOperator(node *ast.Node) bool {
	parent := node.Parent
	return parent.Type == "UnaryExpression" && parent.Operator == "typeof"
}
