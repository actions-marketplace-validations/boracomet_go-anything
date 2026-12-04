// Ports eslint/lib/rules/no-cond-assign.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-cond-assign", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `["except-parens"]`,
			Docs: rule.Docs{
				Description: "Disallow assignment operators in conditional expressions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-cond-assign",
			},
			Schema: `[{"enum": ["except-parens", "always"]}]`,
			Messages: map[string]string{
				"unexpected": "Unexpected assignment within {{type}}.",
				"missing":    "Expected a conditional expression and instead saw an assignment.",
			},
		},
		Create: noCondAssignCreate,
	})
}

var noCondAssignTestConditionParentTypes = map[string]bool{
	"IfStatement": true, "WhileStatement": true, "DoWhileStatement": true, "ForStatement": true, "ConditionalExpression": true,
}

var noCondAssignNodeDescriptions = map[string]string{
	"DoWhileStatement": "a 'do...while' statement",
	"ForStatement":     "a 'for' statement",
	"IfStatement":      "an 'if' statement",
	"WhileStatement":   "a 'while' statement",
}

func noCondAssignCreate(ctx *rule.Context) rule.Listeners {
	prohibitAssign := ctx.Option(0)
	sourceCode := ctx.SourceCode

	isConditionalTestExpression := func(node *ast.Node) bool {
		return node.Parent != nil && noCondAssignTestConditionParentTypes[node.Parent.Type] && node == node.Parent.Test
	}

	findConditionalAncestor := func(node *ast.Node) *ast.Node {
		currentAncestor := node
		for {
			if isConditionalTestExpression(currentAncestor) {
				return currentAncestor.Parent
			}
			currentAncestor = currentAncestor.Parent
			if currentAncestor == nil || isFunction(currentAncestor) {
				break
			}
		}
		return nil
	}

	isParenthesisedTwice := func(node *ast.Node) bool {
		previousToken := sourceCode.GetTokenBefore(node, source.Skip(1))
		nextToken := sourceCode.GetTokenAfter(node, source.Skip(1))
		if !isParenthesised(sourceCode, node) || previousToken == nil {
			return false
		}
		if !eslintutils.IsOpeningParenToken(previousToken) || !(previousToken.Range[1] <= node.Range[0]) {
			return false
		}
		if nextToken == nil {
			rule.Bail("no-cond-assign: isClosingParenToken(null) throws")
		}
		return eslintutils.IsClosingParenToken(nextToken) && nextToken.Range[0] >= node.Range[1]
	}

	testForAssign := func(node *ast.Node) {
		if node.Test != nil && node.Test.Type == "AssignmentExpression" {
			var bad bool
			if node.Type == "ForStatement" {
				bad = !isParenthesised(sourceCode, node.Test)
			} else {
				bad = !isParenthesisedTwice(node.Test)
			}
			if bad {
				ctx.Report(rule.Descriptor{Node: node.Test, MessageID: "missing"})
			}
		}
	}

	testForConditionalAncestor := func(node *ast.Node) {
		ancestor := findConditionalAncestor(node)
		if ancestor != nil {
			t, ok := noCondAssignNodeDescriptions[ancestor.Type]
			if !ok {
				t = ancestor.Type
			}
			ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected", Data: rule.D("type", t)})
		}
	}

	if prohibitAssign == "always" {
		return rule.Listeners{"AssignmentExpression": testForConditionalAncestor}
	}
	return rule.Listeners{
		"DoWhileStatement":      testForAssign,
		"ForStatement":          testForAssign,
		"IfStatement":           testForAssign,
		"WhileStatement":        testForAssign,
		"ConditionalExpression": testForAssign,
	}
}
