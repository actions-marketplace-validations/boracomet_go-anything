// Ports eslint/lib/rules/no-implied-eval.js (ESLint 10.15.0).

package globalrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

// noImpliedEvalGlobalCandidates is GLOBAL_CANDIDATES.
var noImpliedEvalGlobalCandidates = []string{"global", "window", "globalThis", "self"}

// noImpliedEvalFuncPattern is EVAL_LIKE_FUNC_PATTERN (/^(?:set(?:Interval|Timeout)|execScript)$/u).
func noImpliedEvalFuncPattern(s string) bool {
	return s == "setInterval" || s == "setTimeout" || s == "execScript"
}

func init() {
	rules.Register("no-implied-eval", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow the use of `eval()`-like methods",
				URL:         "https://eslint.org/docs/latest/rules/no-implied-eval",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"impliedEval": "Implied eval. Consider passing a function instead of a string.",
				"execScript":  "Implied eval. Do not use execScript().",
			},
		},
		Create: noImpliedEvalCreate,
	})
}

func noImpliedEvalCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	var isEvaluatedString func(node *ast.Node) bool
	isEvaluatedString = func(node *ast.Node) bool {
		if (node.Type == "Literal" && node.LitKind == ast.LitString) || node.Type == "TemplateLiteral" {
			return true
		}
		if node.Type == "BinaryExpression" && node.Operator == "+" {
			return isEvaluatedString(node.Left) || isEvaluatedString(node.Right)
		}
		return false
	}

	reportImpliedEvalCallExpression := func(node *ast.Node) {
		if len(node.Arguments) == 0 {
			return
		}
		firstArgument := node.Arguments[0]
		staticValue, err := eslintutils.GetStaticValue(firstArgument, sourceCode.GetScope(node))
		if err != nil {
			rule.Bail("no-implied-eval: %v", err)
		}
		isStaticString := staticValue != nil && eslintutils.TypeOf(staticValue.Value) == "string"
		isString := isStaticString || isEvaluatedString(firstArgument)
		if isString {
			isExecScript := false
			if node.Callee.Type == "Identifier" {
				isExecScript = node.Callee.Name == "execScript"
			} else if name, ok := getStaticPropertyName(node.Callee); ok {
				isExecScript = name == "execScript"
			}
			messageID := "impliedEval"
			if isExecScript {
				messageID = "execScript"
			}
			ctx.Report(rule.Descriptor{Node: node, MessageID: messageID})
		}
	}

	reportImpliedEvalViaGlobal := func(globalVar *scope.Variable) {
		name := globalVar.Name
		for _, ref := range globalVar.References {
			node := ref.Identifier.Parent
			for isSpecificMemberAccess(node, nil, is(name)) {
				node = node.Parent
			}
			if isSpecificMemberAccess(node, nil, noImpliedEvalFuncPattern) {
				calleeNode := node
				if node.Parent.Type == "ChainExpression" {
					calleeNode = node.Parent
				}
				parent := calleeNode.Parent
				if parent.Type == "CallExpression" && parent.Callee == calleeNode {
					reportImpliedEvalCallExpression(parent)
				}
			}
		}
	}

	return rule.Listeners{
		"CallExpression": func(node *ast.Node) {
			if isSpecificId(node.Callee, noImpliedEvalFuncPattern) && sourceCode.IsGlobalReference(node.Callee) {
				reportImpliedEvalCallExpression(node)
			}
		},
		"Program:exit": func(node *ast.Node) {
			globalScope := sourceCode.GetScope(node)
			for _, candidate := range noImpliedEvalGlobalCandidates {
				globalVar := getVariableByName(globalScope, candidate)
				if globalVar != nil && len(globalVar.Defs) == 0 {
					reportImpliedEvalViaGlobal(globalVar)
				}
			}
		},
	}
}
