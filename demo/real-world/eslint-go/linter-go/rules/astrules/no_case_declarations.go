// Ports eslint/lib/rules/no-case-declarations.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-case-declarations", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow lexical declarations in case clauses",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-case-declarations",
			},
			HasSuggestions: true,
			Schema:         `[]`,
			Messages: map[string]string{
				"addBrackets": "Add {} brackets around the case block.",
				"unexpected":  "Unexpected lexical declaration in case block.",
			},
		},
		Create: noCaseDeclarationsCreate,
	})
}

func noCaseDeclarationsCreate(ctx *rule.Context) rule.Listeners {
	isLexicalDeclaration := func(node *ast.Node) bool {
		switch node.Type {
		case "FunctionDeclaration", "ClassDeclaration":
			return true
		case "VariableDeclaration":
			return node.Kind != "var"
		}
		return false
	}
	return rule.Listeners{
		"SwitchCase": func(node *ast.Node) {
			for _, statement := range node.ConsequentList {
				if isLexicalDeclaration(statement) {
					ctx.Report(rule.Descriptor{
						Node:      statement,
						MessageID: "unexpected",
						Suggest: []rule.Suggestion{{
							MessageID: "addBrackets",
							Fix: func(f *rule.Fixer) []rule.Fix {
								return []rule.Fix{
									f.InsertTextBefore(node.ConsequentList[0], "{ "),
									f.InsertTextAfter(node.ConsequentList[len(node.ConsequentList)-1], " }"),
								}
							},
						}},
					})
				}
			}
		},
	}
}
