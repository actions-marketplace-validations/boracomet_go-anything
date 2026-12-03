// Ports eslint/lib/rules/no-constant-condition.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-constant-condition", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"checkLoops": "allExceptWhileTrue"}]`,
			Docs: rule.Docs{
				Description: "Disallow constant expressions in conditions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-constant-condition",
			},
			Schema: `[{"type": "object", "properties": {"checkLoops": {"enum": ["all", "allExceptWhileTrue", "none", true, false]}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"unexpected": "Unexpected constant condition.",
			},
		},
		Create: noConstantConditionCreate,
	})
}

func noConstantConditionCreate(ctx *rule.Context) rule.Listeners {
	var loopSetStack []map[*ast.Node]bool
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	checkLoops := opts.Value("checkLoops")
	if checkLoops == true {
		checkLoops = "all"
	} else if checkLoops == false {
		checkLoops = "none"
	}

	loopsInCurrentScope := map[*ast.Node]bool{}

	trackConstantConditionLoop := func(node *ast.Node) {
		if node.Test != nil && isConstant(sourceCode.GetScope(node), node.Test, true) {
			loopsInCurrentScope[node] = true
		}
	}
	checkConstantConditionLoopInSet := func(node *ast.Node) {
		if loopsInCurrentScope[node] {
			delete(loopsInCurrentScope, node)
			ctx.Report(rule.Descriptor{Node: node.Test, MessageID: "unexpected"})
		}
	}
	reportIfConstant := func(node *ast.Node) {
		if node.Test != nil && isConstant(sourceCode.GetScope(node), node.Test, true) {
			ctx.Report(rule.Descriptor{Node: node.Test, MessageID: "unexpected"})
		}
	}
	enterFunction := func(*ast.Node) {
		loopSetStack = append(loopSetStack, loopsInCurrentScope)
		loopsInCurrentScope = map[*ast.Node]bool{}
	}
	exitFunction := func(*ast.Node) {
		loopsInCurrentScope = loopSetStack[len(loopSetStack)-1]
		loopSetStack = loopSetStack[:len(loopSetStack)-1]
	}
	checkLoop := func(node *ast.Node) {
		if checkLoops == "all" || checkLoops == "allExceptWhileTrue" {
			trackConstantConditionLoop(node)
		}
	}

	return rule.Listeners{
		"ConditionalExpression": reportIfConstant,
		"IfStatement":           reportIfConstant,
		"WhileStatement": func(node *ast.Node) {
			if node.Test.Type == "Literal" && node.Test.LitKind == ast.LitBool && node.Test.Bool && checkLoops == "allExceptWhileTrue" {
				return
			}
			checkLoop(node)
		},
		"WhileStatement:exit":      checkConstantConditionLoopInSet,
		"DoWhileStatement":         checkLoop,
		"DoWhileStatement:exit":    checkConstantConditionLoopInSet,
		"ForStatement":             checkLoop,
		"ForStatement > .test":     func(node *ast.Node) { checkLoop(node.Parent) },
		"ForStatement:exit":        checkConstantConditionLoopInSet,
		"FunctionDeclaration":      enterFunction,
		"FunctionDeclaration:exit": exitFunction,
		"FunctionExpression":       enterFunction,
		"FunctionExpression:exit":  exitFunction,
		"YieldExpression":          func(*ast.Node) { clear(loopsInCurrentScope) },
	}
}
