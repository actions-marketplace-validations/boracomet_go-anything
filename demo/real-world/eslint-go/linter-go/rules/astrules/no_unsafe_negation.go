// Ports eslint/lib/rules/no-unsafe-negation.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-unsafe-negation", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"enforceForOrderingRelations": false}]`,
			Docs: rule.Docs{
				Description: "Disallow negating the left operand of relational operators",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unsafe-negation",
			},
			HasSuggestions: true,
			Schema:         `[{"type": "object", "properties": {"enforceForOrderingRelations": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"unexpected":                   "Unexpected negating the left operand of '{{operator}}' operator.",
				"suggestNegatedExpression":     "Negate '{{operator}}' expression instead of its left operand. This changes the current behavior.",
				"suggestParenthesisedNegation": "Wrap negation in '()' to make the intention explicit. This preserves the current behavior.",
			},
		},
		Create: noUnsafeNegationCreate,
	})
}

func noUnsafeNegationCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	enforceForOrderingRelations := jsval.Truthy(opts.Value("enforceForOrderingRelations"))

	isInOrInstanceOfOperator := func(op string) bool { return op == "in" || op == "instanceof" }
	isOrderingRelationalOperator := func(op string) bool { return op == "<" || op == ">" || op == ">=" || op == "<=" }
	isNegation := func(node *ast.Node) bool { return node.Type == "UnaryExpression" && node.Operator == "!" }

	return rule.Listeners{
		"BinaryExpression": func(node *ast.Node) {
			operator := node.Operator
			orderingRelationRuleApplies := enforceForOrderingRelations && isOrderingRelationalOperator(operator)
			if (isInOrInstanceOfOperator(operator) || orderingRelationRuleApplies) &&
				isNegation(node.Left) && !isParenthesised(sourceCode, node.Left) {
				loc := node.Left.Loc
				ctx.Report(rule.Descriptor{
					Node:      node,
					Loc:       &loc,
					MessageID: "unexpected",
					Data:      rule.D("operator", operator),
					Suggest: []rule.Suggestion{
						{
							MessageID: "suggestNegatedExpression",
							Data:      rule.D("operator", operator),
							Fix: func(f *rule.Fixer) []rule.Fix {
								negationToken := sourceCode.GetFirstToken(node.Left)
								fixRange := [2]int{negationToken.Range[1], node.Range[1]}
								text := sourceCode.Slice(fixRange[0], fixRange[1])
								return rule.One(f.ReplaceTextRange(fixRange, "("+text+")"))
							},
						},
						{
							MessageID: "suggestParenthesisedNegation",
							Fix: func(f *rule.Fixer) []rule.Fix {
								return rule.One(f.ReplaceText(node.Left, "("+sourceCode.GetText(node.Left)+")"))
							},
						},
					},
				})
			}
		},
	}
}
