// Ports eslint/lib/rules/use-isnan.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("use-isnan", &rule.Rule{
		Meta: rule.Meta{
			HasSuggestions: true,
			Type:           "problem",
			Docs: rule.Docs{
				Description: "Require calls to `isNaN()` when checking for `NaN`",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/use-isnan",
			},
			Schema:         `[{"type": "object", "properties": {"enforceForSwitchCase": {"type": "boolean"}, "enforceForIndexOf": {"type": "boolean"}}, "additionalProperties": false}]`,
			DefaultOptions: `[{"enforceForIndexOf": false, "enforceForSwitchCase": true}]`,
			Messages: map[string]string{
				"comparisonWithNaN":          "Use the isNaN function to compare with NaN.",
				"switchNaN":                  "'switch(NaN)' can never match a case clause. Use Number.isNaN instead of the switch.",
				"caseNaN":                    "'case NaN' can never match. Use Number.isNaN before the switch.",
				"indexOfNaN":                 "Array prototype method '{{ methodName }}' cannot find NaN.",
				"replaceWithIsNaN":           "Replace with Number.isNaN.",
				"replaceWithCastingAndIsNaN": "Replace with Number.isNaN and cast to a Number.",
				"replaceWithFindIndex":       "Replace with Array.prototype.{{ methodName }}.",
			},
		},
		Create: useIsNaNCreate,
	})
}

// isNaNIdentifier is isNaNIdentifier(node, sourceCode).
func isNaNIdentifier(node *ast.Node, sc *source.SourceCode) bool {
	if node == nil {
		return false
	}
	nodeToCheck := node
	if node.Type == "SequenceExpression" {
		nodeToCheck = node.Expressions[len(node.Expressions)-1]
	}
	if isSpecificId(nodeToCheck, "NaN") {
		return sc.IsGlobalReference(nodeToCheck)
	}
	if isSpecificMemberAccess(nodeToCheck, "Number", "NaN") {
		return sc.IsGlobalReference(skipChainExpression(nodeToCheck).Object)
	}
	return false
}

// isNaNComparisonOperator is /^(?:[<>]|[!=]=)=?$/u.
func isNaNComparisonOperator(op string) bool {
	switch op {
	case "<", ">", "<=", ">=", "!=", "==", "!==", "===":
		return true
	}
	return false
}

func useIsNaNCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	enforceForIndexOf := jsval.Truthy(opts.Value("enforceForIndexOf"))
	enforceForSwitchCase := jsval.Truthy(opts.Value("enforceForSwitchCase"))
	sourceCode := ctx.SourceCode

	fixableOperators := map[string]bool{"==": true, "===": true, "!=": true, "!==": true}
	castableOperators := map[string]bool{"==": true, "!=": true}

	getBinaryExpressionFixer := func(node *ast.Node, wrapValue func(string) string) func(f *rule.Fixer) []rule.Fix {
		return func(f *rule.Fixer) []rule.Fix {
			comparedValue := node.Left
			if isNaNIdentifier(node.Left, sourceCode) {
				comparedValue = node.Right
			}
			shouldWrap := comparedValue.Type == "SequenceExpression"
			negation := ""
			if node.Operator[0] == '!' {
				negation = "!"
			}
			comparedValueText := sourceCode.GetText(comparedValue)
			if shouldWrap {
				comparedValueText = "(" + comparedValueText + ")"
			}
			return rule.One(f.ReplaceText(node, negation+wrapValue(comparedValueText)))
		}
	}

	checkBinaryExpression := func(node *ast.Node) {
		if isNaNComparisonOperator(node.Operator) &&
			(isNaNIdentifier(node.Left, sourceCode) || isNaNIdentifier(node.Right, sourceCode)) {
			var suggestedFixes []rule.Suggestion
			nanNode := node.Right
			if isNaNIdentifier(node.Left, sourceCode) {
				nanNode = node.Left
			}
			isSequenceExpression := nanNode.Type == "SequenceExpression"
			isSuggestable := fixableOperators[node.Operator] && !isSequenceExpression
			isCastable := castableOperators[node.Operator]
			if isSuggestable {
				suggestedFixes = append(suggestedFixes, rule.Suggestion{
					MessageID: "replaceWithIsNaN",
					Fix:       getBinaryExpressionFixer(node, func(v string) string { return "Number.isNaN(" + v + ")" }),
				})
				if isCastable {
					suggestedFixes = append(suggestedFixes, rule.Suggestion{
						MessageID: "replaceWithCastingAndIsNaN",
						Fix:       getBinaryExpressionFixer(node, func(v string) string { return "Number.isNaN(Number(" + v + "))" }),
					})
				}
			}
			ctx.Report(rule.Descriptor{Node: node, MessageID: "comparisonWithNaN", Suggest: suggestedFixes})
		}
	}

	checkSwitchStatement := func(node *ast.Node) {
		if isNaNIdentifier(node.Discriminant, sourceCode) {
			ctx.Report(rule.Descriptor{Node: node, MessageID: "switchNaN"})
		}
		for _, switchCase := range node.Cases {
			if isNaNIdentifier(switchCase.Test, sourceCode) {
				ctx.Report(rule.Descriptor{Node: switchCase, MessageID: "caseNaN"})
			}
		}
	}

	checkCallExpression := func(node *ast.Node) {
		callee := skipChainExpression(node.Callee)
		if callee.Type != "MemberExpression" {
			return
		}
		methodName, ok := getStaticPropertyName(callee)
		var arg0 *ast.Node
		if len(node.Arguments) > 0 {
			arg0 = node.Arguments[0]
		}
		if ok && (methodName == "indexOf" || methodName == "lastIndexOf") && len(node.Arguments) <= 2 && isNaNIdentifier(arg0, sourceCode) {
			isSuggestable := arg0.Type != "SequenceExpression" && len(node.Arguments) < 2
			var suggestedFixes []rule.Suggestion
			if isSuggestable {
				shouldWrap := callee.Computed
				findIndexMethod := "findLastIndex"
				if methodName == "indexOf" {
					findIndexMethod = "findIndex"
				}
				propertyName := findIndexMethod
				if shouldWrap {
					propertyName = `"` + findIndexMethod + `"`
				}
				suggestedFixes = append(suggestedFixes, rule.Suggestion{
					MessageID: "replaceWithFindIndex",
					Data:      rule.D("methodName", findIndexMethod),
					Fix: func(f *rule.Fixer) []rule.Fix {
						return []rule.Fix{
							f.ReplaceText(callee.Property, propertyName),
							f.ReplaceText(arg0, "Number.isNaN"),
						}
					},
				})
			}
			ctx.Report(rule.Descriptor{Node: node, MessageID: "indexOfNaN", Data: rule.D("methodName", methodName), Suggest: suggestedFixes})
		}
	}

	listeners := rule.Listeners{"BinaryExpression": checkBinaryExpression}
	if enforceForSwitchCase {
		listeners["SwitchStatement"] = checkSwitchStatement
	}
	if enforceForIndexOf {
		listeners["CallExpression"] = checkCallExpression
	}
	return listeners
}
