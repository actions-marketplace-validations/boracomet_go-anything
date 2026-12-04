// Ports eslint/lib/rules/no-duplicate-case.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-duplicate-case", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow duplicate case labels",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-duplicate-case",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Duplicate case label."},
		},
		Create: noDuplicateCaseCreate,
	})
}

func noDuplicateCaseCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	equal := func(a, b *ast.Node) bool {
		if a.Type != b.Type {
			return false
		}
		return equalTokens(a, b, sourceCode)
	}
	return rule.Listeners{
		"SwitchStatement": func(node *ast.Node) {
			var previousTests []*ast.Node
			for _, switchCase := range node.Cases {
				if switchCase.Test != nil {
					test := switchCase.Test
					dup := false
					for _, previousTest := range previousTests {
						if equal(previousTest, test) {
							dup = true
							break
						}
					}
					if dup {
						ctx.Report(rule.Descriptor{Node: switchCase, MessageID: "unexpected"})
					} else {
						previousTests = append(previousTests, test)
					}
				}
			}
		},
	}
}
