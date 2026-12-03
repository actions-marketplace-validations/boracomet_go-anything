// Ports eslint/lib/rules/no-empty.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-empty", &rule.Rule{
		Meta: rule.Meta{
			HasSuggestions: true,
			Type:           "suggestion",
			DefaultOptions: `[{"allowEmptyCatch": false}]`,
			Docs: rule.Docs{
				Description: "Disallow empty block statements",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-empty",
			},
			Schema: `[{"type": "object", "properties": {"allowEmptyCatch": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"unexpected":     "Empty {{type}} statement.",
				"suggestComment": "Add comment inside empty {{type}} statement.",
			},
		},
		Create: noEmptyCreate,
	})
}

func noEmptyCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	allowEmptyCatch := jsval.Truthy(opts.Value("allowEmptyCatch"))
	sourceCode := ctx.SourceCode

	return rule.Listeners{
		"BlockStatement": func(node *ast.Node) {
			if len(node.BodyList) != 0 {
				return
			}
			if isFunction(node.Parent) {
				return
			}
			if allowEmptyCatch && node.Parent.Type == "CatchClause" {
				return
			}
			if len(sourceCode.GetCommentsInside(node)) > 0 {
				return
			}
			ctx.Report(rule.Descriptor{
				Node:      node,
				MessageID: "unexpected",
				Data:      rule.D("type", "block"),
				Suggest: []rule.Suggestion{{
					MessageID: "suggestComment",
					Data:      rule.D("type", "block"),
					Fix: func(f *rule.Fixer) []rule.Fix {
						return rule.One(f.ReplaceTextRange([2]int{node.Range[0] + 1, node.Range[1] - 1}, " /* empty */ "))
					},
				}},
			})
		},
		"SwitchStatement": func(node *ast.Node) {
			if len(node.Cases) == 0 {
				openingBrace := sourceCode.GetTokenAfter(node.Discriminant, source.Filter(eslintutils.IsOpeningBraceToken))
				closingBrace := sourceCode.GetLastToken(node)
				if sourceCode.CommentsExistBetween(openingBrace, closingBrace) {
					return
				}
				ctx.Report(rule.Descriptor{
					Node:      node,
					Loc:       &ast.SourceLocation{Start: openingBrace.Loc.Start, End: closingBrace.Loc.End},
					MessageID: "unexpected",
					Data:      rule.D("type", "switch"),
					Suggest: []rule.Suggestion{{
						MessageID: "suggestComment",
						Data:      rule.D("type", "switch"),
						Fix: func(f *rule.Fixer) []rule.Fix {
							return rule.One(f.ReplaceTextRange([2]int{openingBrace.Range[1], closingBrace.Range[0]}, " /* empty */ "))
						},
					}},
				})
			}
		},
	}
}
