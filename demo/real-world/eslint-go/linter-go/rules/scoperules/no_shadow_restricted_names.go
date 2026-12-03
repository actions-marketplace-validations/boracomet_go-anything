// Ports eslint/lib/rules/no-shadow-restricted-names.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-shadow-restricted-names", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"reportGlobalThis": true}]`,
			Docs: rule.Docs{
				Description: "Disallow identifiers from shadowing restricted names",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-shadow-restricted-names",
			},
			Schema: `[{
				"type": "object",
				"properties": {"reportGlobalThis": {"type": "boolean"}},
				"additionalProperties": false
			}]`,
			Messages: map[string]string{"shadowingRestrictedName": "Shadowing of global property '{{name}}'."},
		},
		Create: noShadowRestrictedNamesCreate,
	})
}

// safelyShadowsUndefined determines if a variable safely shadows undefined.
func safelyShadowsUndefined(variable *scope.Variable) bool {
	if variable.Name != "undefined" {
		return false
	}
	for _, ref := range variable.References {
		if ref.IsWrite() {
			return false
		}
	}
	for _, def := range variable.Defs {
		if !(def.Node.Type == "VariableDeclarator" && def.Node.Init == nil) {
			return false
		}
	}
	return true
}

func noShadowRestrictedNamesCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	restricted := map[string]bool{"undefined": true, "NaN": true, "Infinity": true, "arguments": true, "eval": true}
	if jsval.Truthy(opts.Value("reportGlobalThis")) {
		restricted["globalThis"] = true
	}
	sourceCode := ctx.SourceCode
	reportedNodes := map[*ast.Node]bool{}
	check := func(node *ast.Node) {
		for _, variable := range sourceCode.GetDeclaredVariables(node) {
			if len(variable.Defs) > 0 && restricted[variable.Name] && !safelyShadowsUndefined(variable) {
				for _, def := range variable.Defs {
					nodeToReport := def.Name
					if !reportedNodes[nodeToReport] {
						reportedNodes[nodeToReport] = true
						ctx.Report(rule.Descriptor{Node: nodeToReport, MessageID: "shadowingRestrictedName", Data: rule.D("name", variable.Name)})
					}
				}
			}
		}
	}
	return rule.Listeners{
		"VariableDeclaration, :function, CatchClause, ImportDeclaration, ClassDeclaration, ClassExpression": check,
	}
}
