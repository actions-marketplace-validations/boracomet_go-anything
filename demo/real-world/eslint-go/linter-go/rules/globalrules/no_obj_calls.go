// Ports eslint/lib/rules/no-obj-calls.js (ESLint 10.15.0).

package globalrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

var nonCallableGlobals = []string{"Atomics", "JSON", "Math", "Reflect", "Intl", "Temporal", "globalThis"}

// noObjCallsReportNodeName is getReportNodeName(node): a string, null (nil) or undefined.
func noObjCallsReportNodeName(node *ast.Node) any {
	if node.Type == "ChainExpression" {
		return noObjCallsReportNodeName(node.Expression)
	}
	if node.Type == "MemberExpression" {
		if name, ok := getStaticPropertyName(node); ok {
			return name
		}
		return nil
	}
	switch node.Type {
	case "Identifier", "PrivateIdentifier", "JSXIdentifier":
		return node.Name
	}
	return jsval.Undefined
}

func init() {
	rules.Register("no-obj-calls", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow calling global object properties as functions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-obj-calls",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unexpectedCall":    "'{{name}}' is not a function.",
				"unexpectedRefCall": "'{{name}}' is reference to '{{ref}}', which is not a function.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			sourceCode := ctx.SourceCode
			return rule.Listeners{
				"Program": func(node *ast.Node) {
					sc := sourceCode.GetScope(node)
					tracker := eslintutils.NewReferenceTracker(sc, eslintutils.ReferenceTrackerOptions{})
					traceMap := &eslintutils.TraceMap{Props: map[string]*eslintutils.TraceMap{}, Order: nonCallableGlobals}
					for _, g := range nonCallableGlobals {
						traceMap.Props[g] = &eslintutils.TraceMap{Call: true, Construct: true}
					}
					for _, r := range tracker.IterateGlobalReferences(traceMap) {
						name := noObjCallsReportNodeName(r.Node.Callee)
						ref := r.Path[0]
						messageID := "unexpectedRefCall"
						if s, ok := name.(string); ok && s == ref {
							messageID = "unexpectedCall"
						}
						ctx.Report(rule.Descriptor{
							Node:      r.Node,
							MessageID: messageID,
							Data:      rule.D("name", name, "ref", ref),
						})
					}
				},
			}
		},
	})
}
