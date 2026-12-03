// Ports eslint/lib/rules/no-unsafe-optional-chaining.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-unsafe-optional-chaining", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"disallowArithmeticOperators": false}]`,
			Docs: rule.Docs{
				Description: "Disallow use of optional chaining in contexts where the `undefined` value is not allowed",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unsafe-optional-chaining",
			},
			Schema: `[{"type": "object", "properties": {"disallowArithmeticOperators": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"unsafeOptionalChain": "Unsafe usage of optional chaining. If it short-circuits with 'undefined' the evaluation will throw TypeError.",
				"unsafeArithmetic":    "Unsafe arithmetic operation on optional chaining. It can result in NaN.",
			},
		},
		Create: noUnsafeOptionalChainingCreate,
	})
}

var (
	unsafeArithmeticOperators = map[string]bool{"+": true, "-": true, "/": true, "*": true, "%": true, "**": true}
	unsafeAssignmentOperators = map[string]bool{"+=": true, "-=": true, "/=": true, "*=": true, "%=": true, "**=": true}
	unsafeRelationalOperators = map[string]bool{"in": true, "instanceof": true}
)

func isDestructuringPattern(node *ast.Node) bool {
	return node.Type == "ObjectPattern" || node.Type == "ArrayPattern"
}

func noUnsafeOptionalChainingCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	disallowArithmeticOperators := jsval.Truthy(opts.Value("disallowArithmeticOperators"))

	reportUnsafeUsage := func(node *ast.Node) {
		ctx.Report(rule.Descriptor{MessageID: "unsafeOptionalChain", Node: node})
	}
	reportUnsafeArithmetic := func(node *ast.Node) {
		ctx.Report(rule.Descriptor{MessageID: "unsafeArithmetic", Node: node})
	}

	var checkUndefinedShortCircuit func(node *ast.Node, reportFunc func(*ast.Node))
	checkUndefinedShortCircuit = func(node *ast.Node, reportFunc func(*ast.Node)) {
		if node == nil {
			return
		}
		switch node.Type {
		case "LogicalExpression":
			if node.Operator == "||" || node.Operator == "??" {
				checkUndefinedShortCircuit(node.Right, reportFunc)
			} else if node.Operator == "&&" {
				checkUndefinedShortCircuit(node.Left, reportFunc)
				checkUndefinedShortCircuit(node.Right, reportFunc)
			}
		case "SequenceExpression":
			checkUndefinedShortCircuit(node.Expressions[len(node.Expressions)-1], reportFunc)
		case "ConditionalExpression":
			checkUndefinedShortCircuit(node.Consequent, reportFunc)
			checkUndefinedShortCircuit(node.Alternate, reportFunc)
		case "AwaitExpression":
			checkUndefinedShortCircuit(node.Argument, reportFunc)
		case "ChainExpression":
			reportFunc(node)
		}
	}
	checkUnsafeUsage := func(node *ast.Node) { checkUndefinedShortCircuit(node, reportUnsafeUsage) }
	checkUnsafeArithmetic := func(node *ast.Node) { checkUndefinedShortCircuit(node, reportUnsafeArithmetic) }

	return rule.Listeners{
		"AssignmentExpression, AssignmentPattern": func(node *ast.Node) {
			if isDestructuringPattern(node.Left) {
				checkUnsafeUsage(node.Right)
			}
		},
		"ClassDeclaration, ClassExpression": func(node *ast.Node) { checkUnsafeUsage(node.SuperClass) },
		"CallExpression": func(node *ast.Node) {
			if !node.Optional {
				checkUnsafeUsage(node.Callee)
			}
		},
		"NewExpression": func(node *ast.Node) { checkUnsafeUsage(node.Callee) },
		"VariableDeclarator": func(node *ast.Node) {
			if isDestructuringPattern(node.ID) {
				checkUnsafeUsage(node.Init)
			}
		},
		"MemberExpression": func(node *ast.Node) {
			if !node.Optional {
				checkUnsafeUsage(node.Object)
			}
		},
		"TaggedTemplateExpression": func(node *ast.Node) { checkUnsafeUsage(node.Tag) },
		"ForOfStatement":           func(node *ast.Node) { checkUnsafeUsage(node.Right) },
		"SpreadElement": func(node *ast.Node) {
			if node.Parent != nil && node.Parent.Type != "ObjectExpression" {
				checkUnsafeUsage(node.Argument)
			}
		},
		"YieldExpression": func(node *ast.Node) {
			if node.Delegate {
				checkUnsafeUsage(node.Argument)
			}
		},
		"BinaryExpression": func(node *ast.Node) {
			if unsafeRelationalOperators[node.Operator] {
				checkUnsafeUsage(node.Right)
			}
			if disallowArithmeticOperators && unsafeArithmeticOperators[node.Operator] {
				checkUnsafeArithmetic(node.Right)
				checkUnsafeArithmetic(node.Left)
			}
		},
		"WithStatement": func(node *ast.Node) { checkUnsafeUsage(node.Object) },
		"UnaryExpression": func(node *ast.Node) {
			if disallowArithmeticOperators && unsafeArithmeticOperators[node.Operator] {
				checkUnsafeArithmetic(node.Argument)
			}
		},
		"AssignmentExpression": func(node *ast.Node) {
			if disallowArithmeticOperators && unsafeAssignmentOperators[node.Operator] {
				checkUnsafeArithmetic(node.Right)
			}
		},
	}
}
