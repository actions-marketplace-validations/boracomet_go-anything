// Ports eslint/lib/rules/no-empty-static-block.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-empty-static-block", &rule.Rule{
		Meta: rule.Meta{
			HasSuggestions: true,
			Type:           "suggestion",
			Docs: rule.Docs{
				Description: "Disallow empty static blocks",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-empty-static-block",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unexpected":     "Unexpected empty static block.",
				"suggestComment": "Add comment inside empty static block.",
			},
		},
		Create: noEmptyStaticBlockCreate,
	})
}

func noEmptyStaticBlockCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	return rule.Listeners{
		"StaticBlock": func(node *ast.Node) {
			if len(node.BodyList) == 0 {
				openingBrace := sourceCode.GetFirstToken(node, source.Skip(1))
				closingBrace := sourceCode.GetLastToken(node)
				if len(sourceCode.GetCommentsBefore(closingBrace)) == 0 {
					ctx.Report(rule.Descriptor{
						Loc:       &ast.SourceLocation{Start: openingBrace.Loc.Start, End: closingBrace.Loc.End},
						MessageID: "unexpected",
						Suggest: []rule.Suggestion{{
							MessageID: "suggestComment",
							Fix: func(f *rule.Fixer) []rule.Fix {
								return rule.One(f.ReplaceTextRange([2]int{openingBrace.Range[1], closingBrace.Range[0]}, " /* empty */ "))
							},
						}},
					})
				}
			}
		},
	}
}
