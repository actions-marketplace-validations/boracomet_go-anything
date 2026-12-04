// Ports eslint/lib/rules/require-yield.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("require-yield", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Require generator functions to contain `yield`",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/require-yield",
			},
			Schema:   `[]`,
			Messages: map[string]string{"missingYield": "This generator function does not have 'yield'."},
		},
		Create: requireYieldCreate,
	})
}

func requireYieldCreate(ctx *rule.Context) rule.Listeners {
	var stack []int
	sourceCode := ctx.SourceCode

	beginChecking := func(node *ast.Node) {
		if node.Generator {
			stack = append(stack, 0)
		}
	}
	endChecking := func(node *ast.Node) {
		if !node.Generator {
			return
		}
		countYield := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if countYield == 0 && len(node.Body.BodyList) > 0 {
			loc := getFunctionHeadLoc(node, sourceCode)
			ctx.Report(rule.Descriptor{Loc: &loc, MessageID: "missingYield"})
		}
	}
	return rule.Listeners{
		"FunctionDeclaration":      beginChecking,
		"FunctionDeclaration:exit": endChecking,
		"FunctionExpression":       beginChecking,
		"FunctionExpression:exit":  endChecking,
		"YieldExpression": func(*ast.Node) {
			if len(stack) > 0 {
				stack[len(stack)-1]++
			}
		},
	}
}
