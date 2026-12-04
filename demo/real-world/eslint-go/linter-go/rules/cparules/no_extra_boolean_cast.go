// Ports eslint/lib/rules/no-extra-boolean-cast.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/jsval"
	"eslintgo/rule"
)

func init() {
	register("no-extra-boolean-cast", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{}]`,
			Docs: rule.Docs{
				Description: "Disallow unnecessary boolean casts",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-extra-boolean-cast",
			},
			Schema:  `[{"anyOf": [{"type": "object", "properties": {"enforceForInnerExpressions": {"type": "boolean"}}, "additionalProperties": false}, {"type": "object", "properties": {"enforceForLogicalOperands": {"type": "boolean"}}, "additionalProperties": false}]}]`,
			Fixable: "code",
			Messages: map[string]string{
				"unexpectedCall":     "Redundant Boolean call.",
				"unexpectedNegation": "Redundant double negation.",
			},
		},
		Create: noExtraBooleanCastCreate,
	})
}

// booleanTrueToken is the token espree.tokenize("true") gives (canTokensBeAdjacent's string
// argument).
var booleanTrueToken = &ast.Token{Type: "Boolean", Value: "true"}

func noExtraBooleanCastCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	enforceForLogicalOperands := jsval.Truthy(opts.Value("enforceForLogicalOperands"))
	enforceForInnerExpressions := jsval.Truthy(opts.Value("enforceForInnerExpressions"))

	isBooleanFunctionOrConstructorCall := func(node *ast.Node) bool {
		return (node.Type == "CallExpression" || node.Type == "NewExpression") &&
			node.Callee.Type == "Identifier" && node.Callee.Name == "Boolean" &&
			sourceCode.IsGlobalReference(node.Callee)
	}
	isInBooleanContext := func(node *ast.Node) bool {
		p := node.Parent
		if isBooleanFunctionOrConstructorCall(p) && len(p.Arguments) > 0 && node == p.Arguments[0] {
			return true
		}
		switch p.Type {
		case "IfStatement", "DoWhileStatement", "WhileStatement", "ConditionalExpression", "ForStatement":
			if node == p.Test {
				return true
			}
		}
		return p.Type == "UnaryExpression" && p.Operator == "!"
	}
	var isInFlaggedContext func(node *ast.Node) bool
	isInFlaggedContext = func(node *ast.Node) bool {
		p := node.Parent
		if p.Type == "ChainExpression" {
			return isInFlaggedContext(p)
		}
		if enforceForLogicalOperands || enforceForInnerExpressions {
			if p.Type == "LogicalExpression" {
				if p.Operator == "||" || p.Operator == "&&" {
					return isInFlaggedContext(p)
				}
				if enforceForInnerExpressions && p.Operator == "??" && p.Right == node {
					return isInFlaggedContext(p)
				}
			}
		}
		if enforceForInnerExpressions {
			if p.Type == "ConditionalExpression" && (p.Consequent == node || p.Alternate == node) {
				return isInFlaggedContext(p)
			}
			if p.Type == "SequenceExpression" && lastExpression(p) == node {
				return isInFlaggedContext(p)
			}
		}
		return isInBooleanContext(node)
	}
	hasCommentsInside := func(node *ast.Node) bool { return len(sourceCode.GetCommentsInside(node)) > 0 }
	isParenthesized := func(node *ast.Node) bool { return eslintutils.IsParenthesizedTimes(1, node, sourceCode) }
	precedence := getPrecedence

	var needsParens func(previousNode, node *ast.Node) bool
	needsParens = func(previousNode, node *ast.Node) bool {
		if previousNode.Parent.Type == "ChainExpression" {
			return needsParens(previousNode.Parent, node)
		}
		if isParenthesized(previousNode) {
			return false
		}
		parent := previousNode.Parent
		switch parent.Type {
		case "CallExpression", "NewExpression":
			return node.Type == "SequenceExpression"
		case "IfStatement", "DoWhileStatement", "WhileStatement", "ForStatement", "SequenceExpression":
			return false
		case "ConditionalExpression":
			if previousNode == parent.Test {
				return precedence(node) <= precedence(parent)
			}
			if previousNode == parent.Consequent || previousNode == parent.Alternate {
				return precedence(node) < 1 // precedence({ type: "AssignmentExpression" })
			}
			rule.Bail("no-extra-boolean-cast: Ternary child must be test, consequent, or alternate.")
		case "UnaryExpression":
			return precedence(node) < precedence(parent)
		case "LogicalExpression":
			if isMixedLogicalAndCoalesceExpressions(node, parent) {
				return true
			}
			if previousNode == parent.Left {
				return precedence(node) < precedence(parent)
			}
			return precedence(node) <= precedence(parent)
		}
		rule.Bail("no-extra-boolean-cast: Unexpected parent type: %s", parent.Type)
		return false
	}

	return rule.Listeners{
		"UnaryExpression": func(node *ast.Node) {
			parent := node.Parent
			if node.Operator != "!" || parent.Type != "UnaryExpression" || parent.Operator != "!" {
				return
			}
			if isInFlaggedContext(parent) {
				ctx.Report(rule.Descriptor{
					Node:      parent,
					MessageID: "unexpectedNegation",
					Fix: func(f *rule.Fixer) []rule.Fix {
						if hasCommentsInside(parent) {
							return nil
						}
						if needsParens(parent, node.Argument) {
							return rule.One(f.ReplaceText(parent, "("+sourceCode.GetText(node.Argument)+")"))
						}
						prefix := ""
						tokenBefore := sourceCode.GetTokenBefore(parent)
						firstReplacementToken := sourceCode.GetFirstToken(node.Argument)
						if tokenBefore != nil && tokenBefore.Range[1] == parent.Range[0] &&
							!canTokensBeAdjacent(tokenBefore, firstReplacementToken) {
							prefix = " "
						}
						return rule.One(f.ReplaceText(parent, prefix+sourceCode.GetText(node.Argument)))
					},
				})
			}
		},
		"CallExpression": func(node *ast.Node) {
			if node.Callee.Type != "Identifier" || node.Callee.Name != "Boolean" || !sourceCode.IsGlobalReference(node.Callee) {
				return
			}
			if isInFlaggedContext(node) {
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "unexpectedCall",
					Fix: func(f *rule.Fixer) []rule.Fix {
						parent := node.Parent
						if len(node.Arguments) == 0 {
							if parent.Type == "UnaryExpression" && parent.Operator == "!" {
								if hasCommentsInside(parent) {
									return nil
								}
								replacement := "true"
								prefix := ""
								tokenBefore := sourceCode.GetTokenBefore(parent)
								if tokenBefore != nil && tokenBefore.Range[1] == parent.Range[0] &&
									!canTokensBeAdjacent(tokenBefore, booleanTrueToken) {
									prefix = " "
								}
								return rule.One(f.ReplaceText(parent, prefix+replacement))
							}
							if hasCommentsInside(node) {
								return nil
							}
							return rule.One(f.ReplaceText(node, "false"))
						}
						if len(node.Arguments) == 1 {
							argument := node.Arguments[0]
							if argument.Type == "SpreadElement" || hasCommentsInside(node) {
								return nil
							}
							if needsParens(node, argument) {
								return rule.One(f.ReplaceText(node, "("+sourceCode.GetText(argument)+")"))
							}
							return rule.One(f.ReplaceText(node, sourceCode.GetText(argument)))
						}
						return nil
					},
				})
			}
		},
	}
}
