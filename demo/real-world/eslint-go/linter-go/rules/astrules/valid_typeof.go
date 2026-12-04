// Ports eslint/lib/rules/valid-typeof.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("valid-typeof", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"requireStringLiterals": false}]`,
			Docs: rule.Docs{
				Description: "Enforce comparing `typeof` expressions against valid strings",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/valid-typeof",
			},
			HasSuggestions: true,
			Schema:         `[{"type": "object", "properties": {"requireStringLiterals": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"invalidValue":  "Invalid typeof comparison value.",
				"notString":     "Typeof comparisons should be to string literals.",
				"suggestString": "Use `\"{{type}}\"` instead of `{{type}}`.",
			},
		},
		Create: validTypeofCreate,
	})
}

var validTypeofTypes = map[string]bool{
	"symbol": true, "undefined": true, "object": true, "boolean": true, "number": true, "string": true, "function": true, "bigint": true,
}

func validTypeofCreate(ctx *rule.Context) rule.Listeners {
	operators := map[string]bool{"==": true, "===": true, "!=": true, "!==": true}
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	requireStringLiterals := jsval.Truthy(opts.Value("requireStringLiterals"))

	var globalScope *scope.Scope

	isReferenceToGlobalVariable := func(node *ast.Node) bool {
		variable := globalScope.Set[node.Name]
		if variable == nil || len(variable.Defs) != 0 {
			return false
		}
		for _, ref := range variable.References {
			if ref.Identifier == node {
				return true
			}
		}
		return false
	}
	isTypeofExpression := func(node *ast.Node) bool {
		return node.Type == "UnaryExpression" && node.Operator == "typeof"
	}

	return rule.Listeners{
		"Program": func(node *ast.Node) { globalScope = sourceCode.GetScope(node) },
		"UnaryExpression": func(node *ast.Node) {
			if !isTypeofExpression(node) {
				return
			}
			parent := node.Parent
			if parent.Type != "BinaryExpression" || !operators[parent.Operator] {
				return
			}
			sibling := parent.Left
			if parent.Left == node {
				sibling = parent.Right
			}
			switch {
			case sibling.Type == "Literal" || isStaticTemplateLiteral(sibling):
				valid := false
				if sibling.Type == "Literal" {
					valid = sibling.LitKind == ast.LitString && validTypeofTypes[sibling.Str]
				} else {
					q := sibling.Quasis[0]
					valid = !q.CookedNull && validTypeofTypes[q.Cooked]
				}
				if !valid {
					ctx.Report(rule.Descriptor{Node: sibling, MessageID: "invalidValue"})
				}
			case sibling.Type == "Identifier" && sibling.Name == "undefined" && isReferenceToGlobalVariable(sibling):
				messageID := "invalidValue"
				if requireStringLiterals {
					messageID = "notString"
				}
				ctx.Report(rule.Descriptor{
					Node:      sibling,
					MessageID: messageID,
					Suggest: []rule.Suggestion{{
						MessageID: "suggestString",
						Data:      rule.D("type", "undefined"),
						Fix: func(f *rule.Fixer) []rule.Fix {
							return rule.One(f.ReplaceText(sibling, `"undefined"`))
						},
					}},
				})
			case requireStringLiterals && !isTypeofExpression(sibling):
				ctx.Report(rule.Descriptor{Node: sibling, MessageID: "notString"})
			}
		},
	}
}
