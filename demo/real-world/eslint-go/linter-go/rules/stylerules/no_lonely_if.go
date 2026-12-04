// Ports eslint/lib/rules/no-lonely-if.js (ESLint 10.15.0).

package stylerules

import (
	"regexp"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-lonely-if", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow `if` statements as the only statement in `else` blocks",
				URL:         "https://eslint.org/docs/latest/rules/no-lonely-if",
			},
			Schema:  `[]`,
			Fixable: "code",
			Messages: map[string]string{
				"unexpectedLonelyIf": "Unexpected if as the only statement in an else block.",
			},
		},
		Create: noLonelyIfCreate,
	})
}

// noLonelyIfUnsafeStart is /^[([/+`-]/u.
var noLonelyIfUnsafeStart = regexp.MustCompile("^[(\\[/+`-]")

func noLonelyIfCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	return rule.Listeners{
		"IfStatement": func(node *ast.Node) {
			parent := node.Parent
			grandparent := parent.Parent
			if parent.Type == "BlockStatement" && len(parent.BodyList) == 1 &&
				!areBracesNecessary(parent, sourceCode) &&
				grandparent != nil && grandparent.Type == "IfStatement" && parent == grandparent.Alternate {
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "unexpectedLonelyIf",
					Fix: func(f *rule.Fixer) []rule.Fix {
						openingElseCurly := sourceCode.GetFirstToken(parent)
						closingElseCurly := sourceCode.GetLastToken(parent)
						elseKeyword := sourceCode.GetTokenBefore(openingElseCurly)
						tokenAfterElseBlock := sourceCode.GetTokenAfter(closingElseCurly)
						lastIfToken := sourceCode.GetLastToken(node.Consequent)
						if jsval.Trim(sourceCode.Slice(openingElseCurly.Range[1], node.Range[0])) != "" ||
							jsval.Trim(sourceCode.Slice(node.Range[1], closingElseCurly.Range[0])) != "" {
							return nil
						}
						if node.Consequent.Type != "BlockStatement" && lastIfToken.Value != ";" && tokenAfterElseBlock != nil &&
							(node.Consequent.Loc.End.Line == tokenAfterElseBlock.Loc.Start.Line ||
								noLonelyIfUnsafeStart.MatchString(tokenAfterElseBlock.Value) ||
								lastIfToken.Value == "++" || lastIfToken.Value == "--") {
							return nil
						}
						prefix := ""
						if elseKeyword.Range[1] == openingElseCurly.Range[0] {
							prefix = " "
						}
						return rule.One(f.ReplaceTextRange([2]int{openingElseCurly.Range[0], closingElseCurly.Range[1]},
							prefix+sourceCode.GetText(node)))
					},
				})
			}
		},
	}
}
