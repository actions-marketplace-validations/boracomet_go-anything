// Ports eslint/lib/rules/no-compare-neg-zero.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-compare-neg-zero", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow comparing against `-0`",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-compare-neg-zero",
			},
			HasSuggestions: true,
			Schema:         `[]`,
			Messages: map[string]string{
				"unexpected":         "Do not use the '{{operator}}' operator to compare against -0.",
				"suggestRemoveMinus": "Replace '-0' with '0' (keeps the current comparison behavior).",
				"suggestObjectIs":    "Replace with 'Object.is()' (changes the comparison to distinguish -0 from +0).",
				"suggestNotObjectIs": "Replace with '!Object.is()' (changes the comparison to distinguish -0 from +0).",
			},
		},
		Create: noCompareNegZeroCreate,
	})
}

func noCompareNegZeroCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	isNegZero := func(node *ast.Node) bool {
		return node.Type == "UnaryExpression" && node.Operator == "-" &&
			node.Argument.Type == "Literal" && node.Argument.LitKind == ast.LitNumber && node.Argument.Num == 0
	}
	getOperandText := func(operand *ast.Node) string {
		text := sourceCode.GetText(operand)
		if operand.Type == "SequenceExpression" {
			return "(" + text + ")"
		}
		return text
	}
	operatorsToCheck := map[string]bool{">": true, ">=": true, "<": true, "<=": true, "==": true, "===": true, "!=": true, "!==": true}

	return rule.Listeners{
		"BinaryExpression": func(node *ast.Node) {
			if !operatorsToCheck[node.Operator] {
				return
			}
			leftIsNegZero := isNegZero(node.Left)
			rightIsNegZero := isNegZero(node.Right)
			if !leftIsNegZero && !rightIsNegZero {
				return
			}
			second := "suggestNotObjectIs"
			if node.Operator == "===" {
				second = "suggestObjectIs"
			}
			ctx.Report(rule.Descriptor{
				Node:      node,
				MessageID: "unexpected",
				Data:      rule.D("operator", node.Operator),
				Suggest: []rule.Suggestion{
					{
						MessageID: "suggestRemoveMinus",
						Fix: func(f *rule.Fixer) []rule.Fix {
							var out []rule.Fix
							if leftIsNegZero {
								out = append(out, f.ReplaceText(node.Left, "0"))
							}
							if rightIsNegZero {
								out = append(out, f.ReplaceText(node.Right, "0"))
							}
							return out
						},
					},
					{
						MessageID: second,
						Fix: func(f *rule.Fixer) []rule.Fix {
							if (node.Operator != "===" && node.Operator != "!==") || len(sourceCode.GetCommentsInside(node)) > 0 {
								return nil
							}
							objectVariable := getVariableByName(sourceCode.GetScope(node), "Object")
							if objectVariable == nil || len(objectVariable.Identifiers) > 0 {
								return nil
							}
							negation := ""
							if node.Operator != "===" {
								negation = "!"
							}
							return rule.One(f.ReplaceText(node, negation+"Object.is("+getOperandText(node.Left)+", "+getOperandText(node.Right)+")"))
						},
					},
				},
			})
		},
	}
}
