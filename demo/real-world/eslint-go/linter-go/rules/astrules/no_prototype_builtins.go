// Ports eslint/lib/rules/no-prototype-builtins.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-prototype-builtins", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow calling some `Object.prototype` methods directly on objects",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-prototype-builtins",
			},
			HasSuggestions: true,
			Schema:         `[]`,
			Messages: map[string]string{
				"prototypeBuildIn":    "Do not access Object.prototype method '{{prop}}' from target object.",
				"callObjectPrototype": "Call Object.prototype.{{prop}} explicitly.",
			},
		},
		Create: noPrototypeBuiltinsCreate,
	})
}

// isAfterOptional is isAfterOptional(node).
func isAfterOptional(node *ast.Node) bool {
	var leftNode *ast.Node
	switch node.Type {
	case "MemberExpression":
		leftNode = node.Object
	case "CallExpression":
		leftNode = node.Callee
	default:
		return false
	}
	if node.Optional {
		return true
	}
	return isAfterOptional(leftNode)
}

func noPrototypeBuiltinsCreate(ctx *rule.Context) rule.Listeners {
	disallowedProps := map[string]bool{"hasOwnProperty": true, "isPrototypeOf": true, "propertyIsEnumerable": true}

	disallowBuiltIns := func(node *ast.Node) {
		callee := skipChainExpression(node.Callee)
		if callee.Type != "MemberExpression" {
			return
		}
		propName, ok := getStaticPropertyName(callee)
		if !ok || !disallowedProps[propName] {
			return
		}
		loc := callee.Property.Loc
		ctx.Report(rule.Descriptor{
			MessageID: "prototypeBuildIn",
			Loc:       &loc,
			Data:      rule.D("prop", propName),
			Node:      node,
			Suggest: []rule.Suggestion{{
				MessageID: "callObjectPrototype",
				Data:      rule.D("prop", propName),
				Fix: func(f *rule.Fixer) []rule.Fix {
					sourceCode := ctx.SourceCode
					if isAfterOptional(node) {
						return nil
					}
					if node.Callee.Type == "ChainExpression" {
						return nil
					}
					if callee.Object.Type == "Super" {
						return nil
					}
					objectVariable := getVariableByName(sourceCode.GetScope(node), "Object")
					if objectVariable == nil || objectVariable.Scope.Type != "global" || len(objectVariable.Defs) > 0 {
						return nil
					}
					objectText := sourceCode.GetText(callee.Object)
					if getPrecedence(callee.Object) <= getPrecedence(&ast.Node{Type: "SequenceExpression"}) {
						objectText = "(" + objectText + ")"
					}
					openParenToken := sourceCode.GetTokenAfter(node.Callee, source.Filter(eslintutils.IsOpeningParenToken))
					delim := ", "
					if len(node.Arguments) == 0 {
						delim = ""
					}
					return []rule.Fix{
						f.ReplaceText(callee, "Object.prototype."+propName+".call"),
						f.InsertTextAfter(openParenToken, objectText+delim),
					}
				},
			}},
		})
	}
	return rule.Listeners{"CallExpression": disallowBuiltIns}
}
