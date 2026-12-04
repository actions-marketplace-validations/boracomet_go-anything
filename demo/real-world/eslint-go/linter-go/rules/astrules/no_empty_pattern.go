// Ports eslint/lib/rules/no-empty-pattern.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-empty-pattern", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"allowObjectPatternsAsParameters": false}]`,
			Docs: rule.Docs{
				Description: "Disallow empty destructuring patterns",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-empty-pattern",
			},
			Schema:   `[{"type": "object", "properties": {"allowObjectPatternsAsParameters": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{"unexpected": "Unexpected empty {{type}} pattern."},
		},
		Create: noEmptyPatternCreate,
	})
}

func noEmptyPatternCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	allowObjectPatternsAsParameters := jsval.Truthy(opts.Value("allowObjectPatternsAsParameters"))
	return rule.Listeners{
		"ObjectPattern": func(node *ast.Node) {
			if len(node.Properties) > 0 {
				return
			}
			if allowObjectPatternsAsParameters &&
				(isFunction(node.Parent) ||
					(node.Parent.Type == "AssignmentPattern" && isFunction(node.Parent.Parent) &&
						node.Parent.Right.Type == "ObjectExpression" && len(node.Parent.Right.Properties) == 0)) {
				return
			}
			ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected", Data: rule.D("type", "object")})
		},
		"ArrayPattern": func(node *ast.Node) {
			if len(node.Elements) == 0 {
				ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected", Data: rule.D("type", "array")})
			}
		},
	}
}
