// Ports eslint/lib/rules/no-console.js (ESLint 10.15.0).

package globalrules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-console", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{}]`,
			Docs: rule.Docs{
				Description: "Disallow the use of `console`",
				URL:         "https://eslint.org/docs/latest/rules/no-console",
			},
			Schema: `[{
				"type": "object",
				"properties": {
					"allow": {"type": "array", "items": {"type": "string"}, "minItems": 1, "uniqueItems": true}
				},
				"additionalProperties": false
			}]`,
			HasSuggestions: true,
			Messages: map[string]string{
				"unexpected":       "Unexpected console statement.",
				"limited":          "Unexpected console statement. Only these console methods are allowed: {{ allowed }}.",
				"removeConsole":    "Remove the console.{{ propertyName }}().",
				"removeMethodCall": "Remove the console method call.",
			},
		},
		Create: noConsoleCreate,
	})
}

func noConsoleCreate(ctx *rule.Context) rule.Listeners {
	opt, _ := ctx.Option(0).(*jsval.Object)
	var allowed []string
	if v := opt.Value("allow"); !jsval.IsUndefined(v) {
		arr, ok := v.([]any)
		if !ok {
			rule.Bail("no-console: allow is not an array")
		}
		for _, e := range arr {
			s, ok := e.(string)
			if !ok {
				rule.Bail("no-console: allow holds a non-string")
			}
			allowed = append(allowed, s)
		}
	}
	sourceCode := ctx.SourceCode

	isConsole := func(reference *scope.Reference) bool {
		id := reference.Identifier
		return id != nil && id.Name == "console"
	}

	isAllowed := func(node *ast.Node) bool {
		propertyName, ok := getStaticPropertyName(node)
		if !ok || propertyName == "" {
			return false
		}
		for _, a := range allowed {
			if a == propertyName {
				return true
			}
		}
		return false
	}

	isMemberAccessExceptAllowed := func(reference *scope.Reference) bool {
		node := reference.Identifier
		parent := node.Parent
		return parent.Type == "MemberExpression" && parent.Object == node && !isAllowed(parent)
	}

	maybeAsiHazard := func(node *ast.Node) bool {
		tokenBefore := sourceCode.GetTokenBefore(node)
		tokenAfter := sourceCode.GetTokenAfter(node)
		return tokenAfter != nil && noConsoleUnsafeCharsAfter(tokenAfter.Value) &&
			tokenAfter.Value != "++" && tokenAfter.Value != "--" &&
			tokenBefore != nil && !noConsoleSafeTokenBefore(tokenBefore.Value)
	}

	canProvideSuggestions := func(node *ast.Node) bool {
		return node.Parent.Type == "CallExpression" &&
			node.Parent.Callee == node &&
			node.Parent.Parent.Type == "ExpressionStatement" &&
			statementListParents[node.Parent.Parent.Parent.Type] &&
			!maybeAsiHazard(node.Parent.Parent)
	}

	report := func(reference *scope.Reference) {
		node := reference.Identifier.Parent
		var suggest []rule.Suggestion
		if canProvideSuggestions(node) {
			stmt := node.Parent.Parent
			s := rule.Suggestion{
				Fix: func(f *rule.Fixer) []rule.Fix { return rule.One(f.Remove(stmt)) },
			}
			if node.Computed {
				s.MessageID = "removeMethodCall"
				s.Keys = []string{"fix", "messageId"}
			} else {
				s.MessageID = "removeConsole"
				s.Data = rule.D("propertyName", noConsolePropertyName(node.Property))
				s.Keys = []string{"fix", "messageId", "data"}
			}
			suggest = append(suggest, s)
		}
		messageID := "unexpected"
		if len(allowed) > 0 {
			messageID = "limited"
		}
		loc := node.Loc
		ctx.Report(rule.Descriptor{
			Node:      node,
			Loc:       &loc,
			MessageID: messageID,
			Data:      rule.D("allowed", strings.Join(allowed, ", ")),
			Suggest:   suggest,
		})
	}

	return rule.Listeners{
		"Program:exit": func(node *ast.Node) {
			sc := sourceCode.GetScope(node)
			consoleVar := getVariableByName(sc, "console")
			shadowed := consoleVar != nil && len(consoleVar.Defs) > 0
			var references []*scope.Reference
			if consoleVar != nil {
				references = consoleVar.References
			} else {
				for _, r := range sc.Through {
					if isConsole(r) {
						references = append(references, r)
					}
				}
			}
			if !shadowed {
				for _, r := range references {
					if isMemberAccessExceptAllowed(r) {
						report(r)
					}
				}
			}
		},
	}
}

// noConsolePropertyName is node.property.name: undefined for a property without a name.
func noConsolePropertyName(p *ast.Node) any {
	if p.Type == "Identifier" || p.Type == "PrivateIdentifier" {
		return p.Name
	}
	return jsval.Undefined
}

// noConsoleSafeTokenBefore is SAFE_TOKENS_BEFORE (/^[:;{]$/u).
func noConsoleSafeTokenBefore(v string) bool { return v == ":" || v == ";" || v == "{" }

// noConsoleUnsafeCharsAfter is UNSAFE_CHARS_AFTER (/^[-[(/+`]/u).
func noConsoleUnsafeCharsAfter(v string) bool {
	return v != "" && (v[0] == '-' || v[0] == '[' || v[0] == '(' || v[0] == '/' || v[0] == '+' || v[0] == '`')
}
