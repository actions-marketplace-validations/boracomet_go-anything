// Ports eslint/lib/rules/no-async-promise-executor.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-async-promise-executor", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow using an async function as a Promise executor",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-async-promise-executor",
			},
			Schema:   `[]`,
			Messages: map[string]string{"async": "Promise executor functions should not be async."},
		},
		Create: noAsyncPromiseExecutorCreate,
	})
}

func noAsyncPromiseExecutorCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	return rule.Listeners{
		"NewExpression[callee.name='Promise'][arguments.0.async=true]": func(node *ast.Node) {
			if !sourceCode.IsGlobalReference(node.Callee) {
				return
			}
			ctx.Report(rule.Descriptor{
				Token:     sourceCode.GetFirstToken(node.Arguments[0], source.Filter(func(t *ast.Token) bool { return t.Value == "async" })),
				MessageID: "async",
			})
		},
	}
}
