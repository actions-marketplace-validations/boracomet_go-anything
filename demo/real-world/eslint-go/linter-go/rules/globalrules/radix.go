// Ports eslint/lib/rules/radix.js (ESLint 10.15.0).

package globalrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
	"eslintgo/source"
)

// radixValid is validRadixValues.has(value) for a number.
func radixValid(v float64) bool { return v >= 2 && v <= 36 && v == float64(int(v)) }

// radixIsShadowed is isShadowed(variable).
func radixIsShadowed(variable *scope.Variable) bool { return len(variable.Defs) >= 1 }

// radixIsValidRadix is isValidRadix(radix, sourceCode).
func radixIsValidRadix(radix *ast.Node, sc *source.SourceCode) bool {
	if radix.Type == "UnaryExpression" && (radix.Operator == "-" || radix.Operator == "+") &&
		radix.Argument.Type == "Literal" && radix.Argument.LitKind == ast.LitNumber {
		value := radix.Argument.Num
		if radix.Operator == "-" {
			value = -value
		}
		return radixValid(value)
	}
	return !((radix.Type == "Literal" && !(radix.LitKind == ast.LitNumber && radixValid(radix.Num))) ||
		(radix.Type == "Identifier" && radix.Name == "undefined" && sc.IsGlobalReference(radix)))
}

func init() {
	rules.Register("radix", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Enforce the use of the radix argument when using `parseInt()`",
				URL:         "https://eslint.org/docs/latest/rules/radix",
			},
			HasSuggestions: true,
			Schema:         `[{"enum": ["always", "as-needed"]}]`,
			Messages: map[string]string{
				"missingParameters":   "Missing parameters.",
				"missingRadix":        "Missing radix parameter.",
				"invalidRadix":        "Invalid radix parameter, must be an integer between 2 and 36.",
				"addRadixParameter10": "Add radix parameter `10` for parsing decimal numbers.",
			},
		},
		Create: radixCreate,
	})
}

func radixCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	checkArguments := func(node *ast.Node) {
		args := node.Arguments
		spreadIndex := -1
		for i, a := range args {
			if a.Type == "SpreadElement" {
				spreadIndex = i
				break
			}
		}
		if spreadIndex != -1 && spreadIndex < 2 {
			return
		}
		switch {
		case len(args) == 0:
			ctx.Report(rule.Descriptor{Node: node, MessageID: "missingParameters"})
		case len(args) == 1:
			ctx.Report(rule.Descriptor{
				Node:      node,
				MessageID: "missingRadix",
				Suggest: []rule.Suggestion{{
					MessageID: "addRadixParameter10",
					Fix: func(f *rule.Fixer) []rule.Fix {
						lastToken := sourceCode.GetLastToken(node)
						prevToken := sourceCode.GetTokenBefore(lastToken)
						text := ", 10"
						if eslintutils.IsCommaToken(prevToken) {
							text = " 10,"
						}
						return rule.One(f.InsertTextBefore(lastToken, text))
					},
				}},
			})
		default:
			if !radixIsValidRadix(args[1], sourceCode) {
				ctx.Report(rule.Descriptor{Node: node, MessageID: "invalidRadix"})
			}
		}
	}

	return rule.Listeners{
		"Program:exit": func(node *ast.Node) {
			sc := sourceCode.GetScope(node)
			variable := getVariableByName(sc, "parseInt")
			if variable != nil && !radixIsShadowed(variable) {
				for _, reference := range variable.References {
					idNode := reference.Identifier
					if isCallee(idNode) {
						checkArguments(idNode.Parent)
					}
				}
			}
			variable = getVariableByName(sc, "Number")
			if variable != nil && !radixIsShadowed(variable) {
				for _, reference := range variable.References {
					parentNode := reference.Identifier.Parent
					maybeCallee := parentNode
					if parentNode.Parent.Type == "ChainExpression" {
						maybeCallee = parentNode.Parent
					}
					if isSpecificMemberAccess(parentNode, is("Number"), is("parseInt")) && isCallee(maybeCallee) {
						checkArguments(maybeCallee.Parent)
					}
				}
			}
		},
	}
}
