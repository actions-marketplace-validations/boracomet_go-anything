// Ports eslint/lib/rules/no-empty-character-class.js (ESLint 10.15.0).

package regexrules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/regexpp"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-empty-character-class", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow empty character classes in regular expressions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-empty-character-class",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Empty class."},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			parser := regexpp.NewParser(regexpp.Options{})
			return rule.Listeners{
				"Literal[regex]": func(node *ast.Node) {
					pattern, flags := node.Regex.Pattern, node.Regex.Flags
					// QUICK_TEST_REGEX: /\[\]/u
					if !strings.Contains(pattern, "[]") {
						return
					}
					regExpAST, err := parser.ParsePattern(pattern, 0, -1, regexpp.PatternFlags{
						Unicode:     containsFlag(flags, 'u'),
						UnicodeSets: containsFlag(flags, 'v'),
					})
					if err != nil {
						// Ignore regular expressions that regexpp cannot parse
						return
					}
					regexpp.Visit(regExpAST, &regexpp.VisitHandlers{
						OnCharacterClassEnter: func(characterClass *regexpp.Node) {
							if !characterClass.Negate && len(characterClass.Elements) == 0 {
								ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpected"})
							}
						},
					})
				},
			}
		},
	})
}
