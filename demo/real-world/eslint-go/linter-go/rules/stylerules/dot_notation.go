// Ports eslint/lib/rules/dot-notation.js (ESLint 10.15.0).

package stylerules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("dot-notation", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"allowKeywords": true, "allowPattern": ""}]`,
			Docs: rule.Docs{
				Description: "Enforce dot notation whenever possible",
				URL:         "https://eslint.org/docs/latest/rules/dot-notation",
			},
			Schema: `[{"type": "object", "properties": {
				"allowKeywords": {"type": "boolean"},
				"allowPattern": {"type": "string"}
			}, "additionalProperties": false}]`,
			Fixable: "code",
			Messages: map[string]string{
				"useDot":      "[{{key}}] is better written in dot notation.",
				"useBrackets": ".{{key}} is a syntax error.",
			},
		},
		Create: dotNotationCreate,
	})
}

// validIdentifier is /^[a-zA-Z_$][\w$]*$/u.
func dotNotationValidIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func dotNotationCreate(ctx *rule.Context) rule.Listeners {
	options, _ := ctx.Option(0).(*jsval.Object)
	allowKeywords := jsval.Truthy(options.Value("allowKeywords"))
	sourceCode := ctx.SourceCode

	var allowPattern *jsRegExp
	if ap := options.Value("allowPattern"); jsval.Truthy(ap) {
		allowPattern = newJSRegExpU(jsval.ToString(ap))
	}

	// checkComputedProperty: value is the string form (String(value)); formatted is the
	// report's key (JSON.stringify(value) for a Literal, `value` in backticks otherwise).
	checkComputedProperty := func(node *ast.Node, value string, formatted string) {
		if dotNotationValidIdentifier(value) &&
			(allowKeywords || !keywords[value]) &&
			!(allowPattern != nil && allowPattern.test(value)) {
			ctx.Report(rule.Descriptor{
				Node:      node.Property,
				MessageID: "useDot",
				Data:      rule.D("key", formatted),
				Fix: func(f *rule.Fixer) []rule.Fix {
					leftBracket := sourceCode.GetTokenAfter(node.Object, source.Filter(isOpeningBracketToken))
					rightBracket := sourceCode.GetLastToken(node)
					nextToken := sourceCode.GetTokenAfter(node)
					if sourceCode.CommentsExistBetween(leftBracket, rightBracket) {
						return nil
					}
					var fixes []rule.Fix
					if !node.Optional {
						dot := "."
						if isDecimalInteger(node.Object) {
							dot = " ."
						}
						fixes = append(fixes, f.InsertTextBefore(leftBracket, dot))
					}
					fixes = append(fixes, f.ReplaceTextRange([2]int{leftBracket.Range[0], rightBracket.Range[1]}, value))
					if nextToken != nil && rightBracket.Range[1] == nextToken.Range[0] &&
						!canTokensBeAdjacent(wordToken(value), nextToken) {
						fixes = append(fixes, f.InsertTextAfter(node, " "))
					}
					return fixes
				},
			})
		}
	}

	return rule.Listeners{
		"MemberExpression": func(node *ast.Node) {
			prop := node.Property
			if node.Computed && prop.Type == "Literal" &&
				(prop.LitKind == ast.LitString || prop.LitKind == ast.LitBool || isNullLiteral(prop)) {
				var value, formatted string
				switch prop.LitKind {
				case ast.LitString:
					value = prop.Str
					formatted = jsval.QuoteJSON(prop.Str)
				case ast.LitBool:
					value = literalString(prop)
					formatted = value
				default:
					value, formatted = "null", "null"
				}
				checkComputedProperty(node, value, formatted)
			}
			if node.Computed && isStaticTemplateLiteral(prop) {
				q := prop.Quasis[0]
				if q.CookedNull {
					// cooked is null only in a tagged template, which a property is not.
					rule.Bail("dot-notation: template with a null cooked value")
				}
				checkComputedProperty(node, q.Cooked, "`"+q.Cooked+"`")
			}
			if !allowKeywords && !node.Computed && prop.Type == "Identifier" && keywords[prop.Name] {
				ctx.Report(rule.Descriptor{
					Node:      prop,
					MessageID: "useBrackets",
					Data:      rule.D("key", prop.Name),
					Fix: func(f *rule.Fixer) []rule.Fix {
						dotToken := sourceCode.GetTokenBefore(prop)
						if node.Object.Type == "Identifier" && node.Object.Name == "let" && !node.Optional {
							return nil
						}
						if sourceCode.CommentsExistBetween(dotToken, prop) {
							return nil
						}
						var fixes []rule.Fix
						if !node.Optional {
							fixes = append(fixes, f.Remove(dotToken))
						}
						fixes = append(fixes, f.ReplaceText(prop, `["`+prop.Name+`"]`))
						return fixes
					},
				})
			}
		},
	}
}
