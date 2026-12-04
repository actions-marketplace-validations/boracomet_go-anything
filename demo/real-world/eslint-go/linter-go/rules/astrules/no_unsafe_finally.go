// Ports eslint/lib/rules/no-unsafe-finally.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-unsafe-finally", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow control flow statements in `finally` blocks",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unsafe-finally",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unsafeUsage": "Unsafe usage of {{nodeType}}."},
		},
		Create: noUnsafeFinallyCreate,
	})
}

// sentinelNodeTypeReturnThrow is SENTINEL_NODE_TYPE_RETURN_THROW.
func sentinelNodeTypeReturnThrow(t string) bool {
	switch t {
	case "Program", "FunctionDeclaration", "FunctionExpression", "ClassDeclaration", "ClassExpression", "ArrowFunctionExpression":
		return true
	}
	return false
}

// sentinelNodeTypeBreak is SENTINEL_NODE_TYPE_BREAK.
func sentinelNodeTypeBreak(t string) bool {
	switch t {
	case "DoWhileStatement", "WhileStatement", "ForOfStatement", "ForInStatement", "ForStatement", "SwitchStatement":
		return true
	}
	return sentinelNodeTypeReturnThrow(t)
}

// sentinelNodeTypeContinue is SENTINEL_NODE_TYPE_CONTINUE.
func sentinelNodeTypeContinue(t string) bool {
	switch t {
	case "DoWhileStatement", "WhileStatement", "ForOfStatement", "ForInStatement", "ForStatement":
		return true
	}
	return sentinelNodeTypeReturnThrow(t)
}

func noUnsafeFinallyCreate(ctx *rule.Context) rule.Listeners {
	isFinallyBlock := func(node *ast.Node) bool {
		return node.Parent.Type == "TryStatement" && node.Parent.Finalizer == node
	}
	isInFinallyBlock := func(node, label *ast.Node) bool {
		labelInside := false
		var sentinelNodeType func(string) bool
		if node.Type == "BreakStatement" && node.Label == nil {
			sentinelNodeType = sentinelNodeTypeBreak
		} else if node.Type == "ContinueStatement" && node.Label == nil {
			sentinelNodeType = sentinelNodeTypeContinue
		} else {
			sentinelNodeType = sentinelNodeTypeReturnThrow
		}
		for currentNode := node; currentNode != nil && !sentinelNodeType(currentNode.Type); currentNode = currentNode.Parent {
			if currentNode.Parent.Label != nil && label != nil && currentNode.Parent.Label.Name == label.Name {
				labelInside = true
			}
			if isFinallyBlock(currentNode) {
				if label != nil && labelInside {
					return false
				}
				return true
			}
		}
		return false
	}
	check := func(node *ast.Node) {
		if isInFinallyBlock(node, node.Label) {
			ctx.Report(rule.Descriptor{MessageID: "unsafeUsage", Data: rule.D("nodeType", node.Type), Node: node})
		}
	}
	return rule.Listeners{
		"ReturnStatement":   check,
		"ThrowStatement":    check,
		"BreakStatement":    check,
		"ContinueStatement": check,
	}
}
