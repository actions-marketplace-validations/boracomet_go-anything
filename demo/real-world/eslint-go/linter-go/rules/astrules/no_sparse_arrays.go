// Ports eslint/lib/rules/no-sparse-arrays.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-sparse-arrays", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow sparse arrays",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-sparse-arrays",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpectedSparseArray": "Unexpected comma in middle of array."},
		},
		Create: noSparseArraysCreate,
	})
}

func noSparseArraysCreate(ctx *rule.Context) rule.Listeners {
	return rule.Listeners{
		"ArrayExpression": func(node *ast.Node) {
			hasHole := false
			for _, e := range node.Elements {
				if e == nil {
					hasHole = true
					break
				}
			}
			if !hasHole {
				return
			}
			sourceCode := ctx.SourceCode
			var commaToken *ast.Token
			for index, element := range node.Elements {
				if index == len(node.Elements)-1 && element != nil {
					return
				}
				var from source.Ranged
				switch {
				case element != nil:
					from = element
				case commaToken != nil:
					from = commaToken
				default:
					from = sourceCode.GetFirstToken(node)
				}
				commaToken = sourceCode.GetTokenAfter(from, source.Filter(eslintutils.IsCommaToken))
				if element != nil {
					continue
				}
				loc := commaToken.Loc
				ctx.Report(rule.Descriptor{Node: node, Loc: &loc, MessageID: "unexpectedSparseArray"})
			}
		},
	}
}
