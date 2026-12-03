// Ports eslint/lib/rules/no-global-assign.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-global-assign", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"exceptions": []}]`,
			Docs: rule.Docs{
				Description: "Disallow assignments to native objects or read-only global variables",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-global-assign",
			},
			Schema: `[{
				"type": "object",
				"properties": {"exceptions": {"type": "array", "items": {"type": "string"}, "uniqueItems": true}},
				"additionalProperties": false
			}]`,
			Messages: map[string]string{
				"globalShouldNotBeModified": "Read-only global '{{name}}' should not be modified.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			opts, _ := ctx.Option(0).(*jsval.Object)
			exceptions, _ := opts.Value("exceptions").([]any)
			isException := func(name string) bool {
				for _, e := range exceptions {
					if s, ok := e.(string); ok && s == name {
						return true
					}
				}
				return false
			}
			return rule.Listeners{
				"Program": func(node *ast.Node) {
					globalScope := sourceCode.GetScope(node)
					for _, variable := range globalScope.Variables {
						if variable.Writeable == nil || *variable.Writeable || isException(variable.Name) {
							continue
						}
						refs := variable.References
						for index, reference := range refs {
							identifier := reference.Identifier
							if reference.InitSet && !reference.Init && reference.IsWrite() &&
								(index == 0 || refs[index-1].Identifier != identifier) {
								ctx.Report(rule.Descriptor{
									Node:      identifier,
									MessageID: "globalShouldNotBeModified",
									Data:      rule.D("name", identifier.Name),
								})
							}
						}
					}
				},
			}
		},
	})
}
