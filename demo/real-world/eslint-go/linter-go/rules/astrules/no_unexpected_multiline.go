// Ports eslint/lib/rules/no-unexpected-multiline.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-unexpected-multiline", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow confusing multiline expressions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unexpected-multiline",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"function":       "Unexpected newline between function and ( of function call.",
				"property":       "Unexpected newline between object and [ of property access.",
				"taggedTemplate": "Unexpected newline between template tag and template literal.",
				"division":       "Unexpected newline between numerator and division operator.",
			},
		},
		Create: noUnexpectedMultilineCreate,
	})
}

// isRegexFlags is REGEX_FLAG_MATCHER (/^[dgimsuvy]+$/u).
func isRegexFlags(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case 'd', 'g', 'i', 'm', 's', 'u', 'v', 'y':
		default:
			return false
		}
	}
	return true
}

func noUnexpectedMultilineCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	checkForBreakAfter := func(node *ast.Node, messageID string) {
		openParen := sourceCode.GetTokenAfter(node, source.Filter(eslintutils.IsNotClosingParenToken))
		nodeExpressionEnd := sourceCode.GetTokenBefore(openParen)
		if openParen.Loc.Start.Line != nodeExpressionEnd.Loc.End.Line {
			loc := openParen.Loc
			ctx.Report(rule.Descriptor{Node: node, Loc: &loc, MessageID: messageID})
		}
	}

	return rule.Listeners{
		"MemberExpression": func(node *ast.Node) {
			if !node.Computed || node.Optional {
				return
			}
			checkForBreakAfter(node.Object, "property")
		},
		"TaggedTemplateExpression": func(node *ast.Node) {
			quasi := node.Quasi
			tokenBefore := sourceCode.GetTokenBefore(quasi)
			if tokenBefore.Loc.End.Line != quasi.Loc.Start.Line {
				ctx.Report(rule.Descriptor{
					Node: node,
					Loc: &ast.SourceLocation{
						Start: quasi.Loc.Start,
						End:   ast.Position{Line: quasi.Loc.Start.Line, Column: quasi.Loc.Start.Column + 1},
					},
					MessageID: "taggedTemplate",
				})
			}
		},
		"CallExpression": func(node *ast.Node) {
			if len(node.Arguments) == 0 || node.Optional {
				return
			}
			checkForBreakAfter(node.Callee, "function")
		},
		"BinaryExpression[operator='/'] > BinaryExpression[operator='/'].left": func(node *ast.Node) {
			secondSlash := sourceCode.GetTokenAfter(node, source.Filter(func(t *ast.Token) bool { return t.Value == "/" }))
			tokenAfterOperator := sourceCode.GetTokenAfter(secondSlash)
			if tokenAfterOperator.Type == "Identifier" && isRegexFlags(tokenAfterOperator.Value) &&
				secondSlash.Range[1] == tokenAfterOperator.Range[0] {
				checkForBreakAfter(node.Left, "division")
			}
		},
	}
}
