// Ports eslint/lib/rules/no-alert.js (ESLint 10.15.0).

package globalrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

// noAlertIsProhibitedIdentifier is isProhibitedIdentifier(name) (/^(?:alert|confirm|prompt)$/u).
func noAlertIsProhibitedIdentifier(name string) bool {
	return name == "alert" || name == "confirm" || name == "prompt"
}

// noAlertFindReference is findReference(scope, node).
func noAlertFindReference(s *scope.Scope, node *ast.Node) *scope.Reference {
	var found *scope.Reference
	n := 0
	for _, r := range s.References {
		if r.Identifier.Range[0] == node.Range[0] && r.Identifier.Range[1] == node.Range[1] {
			found = r
			n++
		}
	}
	if n == 1 {
		return found
	}
	return nil
}

// noAlertIsShadowed is isShadowed(scope, node).
func noAlertIsShadowed(s *scope.Scope, node *ast.Node) bool {
	reference := noAlertFindReference(s, node)
	return reference != nil && reference.Resolved != nil && len(reference.Resolved.Defs) > 0
}

// noAlertIsGlobalThisReferenceOrGlobalWindow is isGlobalThisReferenceOrGlobalWindow(scope, node).
func noAlertIsGlobalThisReferenceOrGlobalWindow(s *scope.Scope, node *ast.Node) bool {
	if s.Type == "global" && node.Type == "ThisExpression" {
		return true
	}
	if node.Type == "Identifier" && (node.Name == "window" ||
		(node.Name == "globalThis" && getVariableByName(s, "globalThis") != nil)) {
		return !noAlertIsShadowed(s, node)
	}
	return false
}

func init() {
	rules.Register("no-alert", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow the use of `alert`, `confirm`, and `prompt`",
				URL:         "https://eslint.org/docs/latest/rules/no-alert",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unexpected": "Unexpected {{name}}.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"CallExpression": func(node *ast.Node) {
					callee := skipChainExpression(node.Callee)
					currentScope := sourceCode.GetScope(node)
					if callee.Type == "Identifier" {
						name := callee.Name
						if !noAlertIsShadowed(currentScope, callee) && noAlertIsProhibitedIdentifier(callee.Name) {
							ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected", Data: rule.D("name", name)})
						}
					} else if callee.Type == "MemberExpression" &&
						noAlertIsGlobalThisReferenceOrGlobalWindow(currentScope, callee.Object) {
						// isProhibitedIdentifier(null) tests "null".
						name, ok := getStaticPropertyName(callee)
						if ok && noAlertIsProhibitedIdentifier(name) {
							ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected", Data: rule.D("name", name)})
						}
					}
				},
			}
		},
	})
}
