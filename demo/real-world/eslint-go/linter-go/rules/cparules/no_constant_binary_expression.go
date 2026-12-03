// Ports eslint/lib/rules/no-constant-binary-expression.js (ESLint 10.15.0).

package cparules

import (
	"sync"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/scope"
	"eslintgo/source"
)

func init() {
	register("no-constant-binary-expression", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow expressions where the operation doesn't affect the value",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-constant-binary-expression",
			},
			DefaultOptions: `[{"checkRelationalComparisons": false}]`,
			Schema:         `[{"type": "object", "properties": {"checkRelationalComparisons": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"constantBinaryOperand":        "Unexpected constant binary expression. Compares constantly with the {{otherSide}}-hand side of the `{{operator}}`.",
				"constantShortCircuit":         "Unexpected constant {{property}} on the left-hand side of a `{{operator}}` expression.",
				"alwaysNew":                    "Unexpected comparison to newly constructed object. These two values can never be equal.",
				"bothAlwaysNew":                "Unexpected comparison of two newly constructed objects. These two values can never be equal.",
				"constantRelationalComparison": "Unexpected constant relational comparison. Both sides of the `{{operator}}` are literal values.",
			},
		},
		Create: noConstantBinaryExpressionCreate,
	})
}

var (
	ecmascriptGlobalsOnce sync.Once
	ecmascriptGlobals     map[string]bool
)

// hasECMAScriptGlobal is Object.hasOwn(ECMASCRIPT_GLOBALS, name) (globals.es2026).
func hasECMAScriptGlobal(name string) bool {
	ecmascriptGlobalsOnce.Do(func() {
		ecmascriptGlobals = map[string]bool{}
		for _, g := range source.GetGlobalsForEcmaVersion(2026) {
			ecmascriptGlobals[g.Name] = true
		}
	})
	return ecmascriptGlobals[name]
}

func lastExpression(node *ast.Node) *ast.Node { return node.Expressions[len(node.Expressions)-1] }

// ncbeIsNullOrUndefined is the rule's isNullOrUndefined(scope, node).
func ncbeIsNullOrUndefined(sc *scope.Scope, node *ast.Node) bool {
	return isNullLiteral(node) ||
		(node.Type == "Identifier" && node.Name == "undefined" && isReferenceToGlobalVariable(sc, node)) ||
		(node.Type == "UnaryExpression" && node.Operator == "void")
}

// hasConstantNullishness is hasConstantNullishness.
func hasConstantNullishness(sc *scope.Scope, node *ast.Node, nonNullish bool) bool {
	if nonNullish && ncbeIsNullOrUndefined(sc, node) {
		return false
	}
	switch node.Type {
	case "ObjectExpression", "ArrayExpression", "ArrowFunctionExpression", "FunctionExpression",
		"ClassExpression", "NewExpression", "Literal", "TemplateLiteral", "UpdateExpression", "BinaryExpression":
		return true
	case "CallExpression":
		if node.Callee.Type != "Identifier" {
			return false
		}
		switch node.Callee.Name {
		case "Boolean", "String", "Number", "Symbol", "BigInt":
			return isReferenceToGlobalVariable(sc, node.Callee)
		}
		return false
	case "LogicalExpression":
		return node.Operator == "??" && hasConstantNullishness(sc, node.Right, true)
	case "AssignmentExpression":
		if node.Operator == "=" {
			return hasConstantNullishness(sc, node.Right, nonNullish)
		}
		if isLogicalAssignmentOperator(node.Operator) {
			return false
		}
		return true
	case "UnaryExpression":
		return true
	case "SequenceExpression":
		return hasConstantNullishness(sc, lastExpression(node), nonNullish)
	case "Identifier":
		return node.Name == "undefined" && isReferenceToGlobalVariable(sc, node)
	}
	return false
}

// isStaticBoolean is isStaticBoolean.
func isStaticBoolean(sc *scope.Scope, node *ast.Node) bool {
	switch node.Type {
	case "Literal":
		return node.LitKind == ast.LitBool
	case "CallExpression":
		return node.Callee.Type == "Identifier" && node.Callee.Name == "Boolean" &&
			isReferenceToGlobalVariable(sc, node.Callee) &&
			(len(node.Arguments) == 0 || isConstant(sc, node.Arguments[0], true))
	case "UnaryExpression":
		return node.Operator == "!" && isConstant(sc, node.Argument, true)
	}
	return false
}

// hasConstantLooseBooleanComparison is hasConstantLooseBooleanComparison.
func hasConstantLooseBooleanComparison(sc *scope.Scope, node *ast.Node) bool {
	switch node.Type {
	case "ObjectExpression", "ClassExpression":
		return true
	case "ArrayExpression":
		nonSpread := 0
		for _, e := range node.Elements {
			if e != nil && e.Type != "SpreadElement" {
				nonSpread++
			}
		}
		return len(node.Elements) == 0 || nonSpread > 1
	case "ArrowFunctionExpression", "FunctionExpression":
		return true
	case "UnaryExpression":
		if node.Operator == "void" || node.Operator == "typeof" {
			return true
		}
		if node.Operator == "!" {
			return isConstant(sc, node.Argument, true)
		}
		return false
	case "NewExpression":
		return false
	case "CallExpression":
		if node.Callee.Type == "Identifier" && node.Callee.Name == "Boolean" && isReferenceToGlobalVariable(sc, node.Callee) {
			return len(node.Arguments) == 0 || isConstant(sc, node.Arguments[0], true)
		}
		return false
	case "Literal":
		return true
	case "Identifier":
		return node.Name == "undefined" && isReferenceToGlobalVariable(sc, node)
	case "TemplateLiteral":
		return len(node.Expressions) == 0
	case "AssignmentExpression":
		if node.Operator == "=" {
			return hasConstantLooseBooleanComparison(sc, node.Right)
		}
		return false
	case "SequenceExpression":
		return hasConstantLooseBooleanComparison(sc, lastExpression(node))
	}
	return false
}

// numericOrStringBinaryOperators is NUMERIC_OR_STRING_BINARY_OPERATORS.
var numericOrStringBinaryOperators = map[string]bool{
	"+": true, "-": true, "*": true, "/": true, "%": true, "|": true, "^": true, "&": true,
	"**": true, "<<": true, ">>": true, ">>>": true,
}

// hasConstantStrictBooleanComparison is hasConstantStrictBooleanComparison.
func hasConstantStrictBooleanComparison(sc *scope.Scope, node *ast.Node) bool {
	switch node.Type {
	case "ObjectExpression", "ArrayExpression", "ArrowFunctionExpression", "FunctionExpression",
		"ClassExpression", "NewExpression", "TemplateLiteral", "Literal", "UpdateExpression":
		return true
	case "BinaryExpression":
		return numericOrStringBinaryOperators[node.Operator]
	case "UnaryExpression":
		if node.Operator == "delete" {
			return false
		}
		if node.Operator == "!" {
			return isConstant(sc, node.Argument, true)
		}
		return true
	case "SequenceExpression":
		return hasConstantStrictBooleanComparison(sc, lastExpression(node))
	case "Identifier":
		return node.Name == "undefined" && isReferenceToGlobalVariable(sc, node)
	case "AssignmentExpression":
		if node.Operator == "=" {
			return hasConstantStrictBooleanComparison(sc, node.Right)
		}
		if isLogicalAssignmentOperator(node.Operator) {
			return false
		}
		return true
	case "CallExpression":
		if node.Callee.Type != "Identifier" {
			return false
		}
		switch node.Callee.Name {
		case "String", "Number", "BigInt", "Symbol":
			if isReferenceToGlobalVariable(sc, node.Callee) {
				return true
			}
		}
		if node.Callee.Name == "Boolean" && isReferenceToGlobalVariable(sc, node.Callee) {
			return len(node.Arguments) == 0 || isConstant(sc, node.Arguments[0], true)
		}
		return false
	}
	return false
}

// isAlwaysNew is isAlwaysNew.
func isAlwaysNew(sc *scope.Scope, node *ast.Node) bool {
	switch node.Type {
	case "ObjectExpression", "ArrayExpression", "ArrowFunctionExpression", "FunctionExpression", "ClassExpression":
		return true
	case "NewExpression":
		if node.Callee.Type != "Identifier" {
			return false
		}
		return hasECMAScriptGlobal(node.Callee.Name) && isReferenceToGlobalVariable(sc, node.Callee)
	case "Literal":
		return node.Regex != nil
	case "SequenceExpression":
		return isAlwaysNew(sc, lastExpression(node))
	case "AssignmentExpression":
		if node.Operator == "=" {
			return isAlwaysNew(sc, node.Right)
		}
		return false
	case "ConditionalExpression":
		return isAlwaysNew(sc, node.Consequent) && isAlwaysNew(sc, node.Alternate)
	}
	return false
}

// findBinaryExpressionConstantOperand is findBinaryExpressionConstantOperand.
func findBinaryExpressionConstantOperand(sc *scope.Scope, a, b *ast.Node, operator string) *ast.Node {
	if operator == "==" || operator == "!=" {
		if (ncbeIsNullOrUndefined(sc, a) && hasConstantNullishness(sc, b, false)) ||
			(isStaticBoolean(sc, a) && hasConstantLooseBooleanComparison(sc, b)) {
			return b
		}
	} else if operator == "===" || operator == "!==" {
		if (ncbeIsNullOrUndefined(sc, a) && hasConstantNullishness(sc, b, false)) ||
			(isStaticBoolean(sc, a) && hasConstantStrictBooleanComparison(sc, b)) {
			return b
		}
	}
	return nil
}

// isStaticLiteral is isStaticLiteral.
func isStaticLiteral(sc *scope.Scope, node *ast.Node) bool {
	switch node.Type {
	case "Literal":
		return true
	case "UnaryExpression":
		return (node.Operator == "-" || node.Operator == "+" || node.Operator == "~") && node.Argument.Type == "Literal"
	case "Identifier":
		return node.Name == "undefined" && isReferenceToGlobalVariable(sc, node)
	case "TemplateLiteral":
		return len(node.Expressions) == 0
	}
	return false
}

func noConstantBinaryExpressionCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	checkRelationalComparisons := jsval.Truthy(opts.Value("checkRelationalComparisons"))

	return rule.Listeners{
		"LogicalExpression": func(node *ast.Node) {
			operator, left := node.Operator, node.Left
			sc := sourceCode.GetScope(node)
			if (operator == "&&" || operator == "||") && isConstant(sc, left, true) {
				ctx.Report(rule.Descriptor{Node: left, MessageID: "constantShortCircuit",
					Data: rule.D("property", "truthiness", "operator", operator)})
			} else if operator == "??" && hasConstantNullishness(sc, left, false) {
				ctx.Report(rule.Descriptor{Node: left, MessageID: "constantShortCircuit",
					Data: rule.D("property", "nullishness", "operator", operator)})
			}
		},
		"BinaryExpression": func(node *ast.Node) {
			sc := sourceCode.GetScope(node)
			right, left, operator := node.Right, node.Left, node.Operator
			rightConstantOperand := findBinaryExpressionConstantOperand(sc, left, right, operator)
			leftConstantOperand := findBinaryExpressionConstantOperand(sc, right, left, operator)
			if rightConstantOperand != nil {
				ctx.Report(rule.Descriptor{Node: rightConstantOperand, MessageID: "constantBinaryOperand",
					Data: rule.D("operator", operator, "otherSide", "left")})
			} else if leftConstantOperand != nil {
				ctx.Report(rule.Descriptor{Node: leftConstantOperand, MessageID: "constantBinaryOperand",
					Data: rule.D("operator", operator, "otherSide", "right")})
			} else if operator == "===" || operator == "!==" {
				if isAlwaysNew(sc, left) {
					ctx.Report(rule.Descriptor{Node: left, MessageID: "alwaysNew"})
				} else if isAlwaysNew(sc, right) {
					ctx.Report(rule.Descriptor{Node: right, MessageID: "alwaysNew"})
				}
			} else if operator == "==" || operator == "!=" {
				if isAlwaysNew(sc, left) && isAlwaysNew(sc, right) {
					ctx.Report(rule.Descriptor{Node: left, MessageID: "bothAlwaysNew"})
				}
			} else if checkRelationalComparisons && (operator == "<" || operator == "<=" || operator == ">" || operator == ">=") {
				if isStaticLiteral(sc, left) && isStaticLiteral(sc, right) {
					ctx.Report(rule.Descriptor{Node: node, MessageID: "constantRelationalComparison",
						Data: rule.D("operator", operator)})
				}
			}
		},
	}
}
