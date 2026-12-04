// Ports eslint/lib/rules/no-unneeded-ternary.js (ESLint 10.15.0).

package stylerules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-unneeded-ternary", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"defaultAssignment": true}]`,
			Docs: rule.Docs{
				Description: "Disallow ternary operators when simpler alternatives exist",
				URL:         "https://eslint.org/docs/latest/rules/no-unneeded-ternary",
			},
			Schema: `[{"type": "object", "properties": {
				"defaultAssignment": {"type": "boolean"}
			}, "additionalProperties": false}]`,
			Fixable: "code",
			Messages: map[string]string{
				"unnecessaryConditionalExpression": "Unnecessary use of boolean literals in conditional expression.",
				"unnecessaryConditionalAssignment": "Unnecessary use of conditional expression for default assignment.",
			},
		},
		Create: noUnneededTernaryCreate,
	})
}

// nutBooleanOperators is BOOLEAN_OPERATORS.
var nutBooleanOperators = map[string]bool{
	"==": true, "===": true, "!=": true, "!==": true, ">": true, ">=": true, "<": true, "<=": true,
	"in": true, "instanceof": true,
}

// nutOperatorInverses is OPERATOR_INVERSES.
var nutOperatorInverses = map[string]string{"==": "!=", "!=": "==", "===": "!==", "!==": "==="}

// nutOrPrecedence is OR_PRECEDENCE.
var nutOrPrecedence = getPrecedence("LogicalExpression", "||")

func noUnneededTernaryCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	defaultAssignment := jsval.Truthy(opts.Value("defaultAssignment"))
	sourceCode := ctx.SourceCode

	isBooleanLiteral := func(node *ast.Node) bool { return node.Type == "Literal" && node.LitKind == ast.LitBool }

	invertExpression := func(node *ast.Node) string {
		if inv, ok := nutOperatorInverses[node.Operator]; ok && node.Type == "BinaryExpression" {
			operatorToken := sourceCode.GetFirstTokenBetween(node.Left, node.Right,
				source.Filter(func(t *ast.Token) bool { return t.Value == node.Operator }))
			leftToken := sourceCode.GetFirstToken(node)
			rightToken := sourceCode.GetLastToken(node)
			tokenBefore := sourceCode.GetTokenBefore(leftToken)
			tokenAfter := sourceCode.GetTokenAfter(rightToken)
			for tokenBefore != nil && isOpeningParenToken(tokenBefore) && tokenAfter != nil && isClosingParenToken(tokenAfter) {
				leftToken, rightToken = tokenBefore, tokenAfter
				tokenBefore = sourceCode.GetTokenBefore(leftToken)
				tokenAfter = sourceCode.GetTokenAfter(rightToken)
			}
			return sourceCode.Slice(leftToken.Range[0], operatorToken.Range[0]) + inv +
				sourceCode.Slice(operatorToken.Range[1], rightToken.Range[1])
		}
		if nodePrecedence(node) < getPrecedence("UnaryExpression", "") {
			return "!(" + getParenthesisedText(sourceCode, node) + ")"
		}
		return "!" + getParenthesisedText(sourceCode, node)
	}

	isBooleanExpression := func(node *ast.Node) bool {
		return (node.Type == "BinaryExpression" && nutBooleanOperators[node.Operator]) ||
			(node.Type == "UnaryExpression" && node.Operator == "!")
	}

	matchesDefaultAssignment := func(node *ast.Node) bool {
		return node.Test.Type == "Identifier" && node.Consequent.Type == "Identifier" && node.Test.Name == node.Consequent.Name
	}

	return rule.Listeners{
		"ConditionalExpression": func(node *ast.Node) {
			if isBooleanLiteral(node.Alternate) && isBooleanLiteral(node.Consequent) {
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "unnecessaryConditionalExpression",
					Fix: func(f *rule.Fixer) []rule.Fix {
						if node.Consequent.Bool == node.Alternate.Bool {
							if node.Test.Type != "Identifier" {
								return nil
							}
							replacement := literalString(node.Consequent)
							tokenBefore := sourceCode.GetTokenBefore(node)
							prefix := ""
							if tokenBefore != nil && tokenBefore.Range[1] == node.Range[0] &&
								!canTokensBeAdjacent(tokenBefore, wordToken(replacement)) {
								prefix = " "
							}
							return rule.One(f.ReplaceText(node, prefix+replacement))
						}
						if node.Alternate.Bool {
							return rule.One(f.ReplaceText(node, invertExpression(node.Test)))
						}
						text := "!" + invertExpression(node.Test)
						if isBooleanExpression(node.Test) {
							text = getParenthesisedText(sourceCode, node.Test)
						}
						return rule.One(f.ReplaceText(node, text))
					},
				})
			} else if !defaultAssignment && matchesDefaultAssignment(node) {
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "unnecessaryConditionalAssignment",
					Fix: func(f *rule.Fixer) []rule.Fix {
						shouldParenthesizeAlternate := (nodePrecedence(node.Alternate) < nutOrPrecedence ||
							isCoalesceExpression(node.Alternate)) && !isParenthesised(sourceCode, node.Alternate)
						alternateText := getParenthesisedText(sourceCode, node.Alternate)
						if shouldParenthesizeAlternate {
							alternateText = "(" + sourceCode.GetText(node.Alternate) + ")"
						}
						testText := getParenthesisedText(sourceCode, node.Test)
						return rule.One(f.ReplaceText(node, testText+" || "+alternateText))
					},
				})
			}
		},
	}
}
