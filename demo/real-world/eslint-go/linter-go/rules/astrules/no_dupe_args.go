// Ports eslint/lib/rules/no-dupe-args.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-dupe-args", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow duplicate arguments in `function` definitions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-dupe-args",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Duplicate param '{{name}}'."},
		},
		Create: noDupeArgsCreate,
	})
}

func noDupeArgsCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	checkParams := func(node *ast.Node) {
		variables := sourceCode.GetDeclaredVariables(node)
		for _, variable := range variables {
			n := 0
			for _, def := range variable.Defs {
				if def.Type == "Parameter" {
					n++
				}
			}
			loc := ast.SourceLocation{
				Start: getOpeningParenOfParams(node, sourceCode).Loc.Start,
				End:   sourceCode.GetTokenBefore(node.Body).Loc.End,
			}
			if n >= 2 {
				ctx.Report(rule.Descriptor{Loc: &loc, MessageID: "unexpected", Data: rule.D("name", variable.Name)})
			}
		}
	}
	return rule.Listeners{
		"FunctionDeclaration": checkParams,
		"FunctionExpression":  checkParams,
	}
}
