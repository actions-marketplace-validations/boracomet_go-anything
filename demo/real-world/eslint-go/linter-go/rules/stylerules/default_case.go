// Ports eslint/lib/rules/default-case.js (ESLint 10.15.0).

package stylerules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("default-case", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{}]`,
			Docs: rule.Docs{
				Description: "Require `default` cases in `switch` statements",
				URL:         "https://eslint.org/docs/latest/rules/default-case",
			},
			Schema: `[{"type": "object", "properties": {
				"commentPattern": {"type": "string"}
			}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"missingDefaultCase": "Expected a default case.",
			},
		},
		Create: defaultCaseCreate,
	})
}

func defaultCaseCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	// DEFAULT_COMMENT_PATTERN is /^no default$/iu: none of its characters has a case
	// variant outside ASCII under simple case folding, so EqualFold is exact.
	commentPattern := func(s string) bool { return strings.EqualFold(s, "no default") }
	if p := opts.Value("commentPattern"); jsval.Truthy(p) {
		re := newJSRegExpU(jsval.ToString(p))
		commentPattern = re.test
	}
	sourceCode := ctx.SourceCode

	return rule.Listeners{
		"SwitchStatement": func(node *ast.Node) {
			if len(node.Cases) == 0 {
				return
			}
			for _, c := range node.Cases {
				if c.Test == nil {
					return
				}
			}
			lastCase := node.Cases[len(node.Cases)-1]
			var comment *ast.Token
			if comments := sourceCode.GetCommentsAfter(lastCase); len(comments) > 0 {
				comment = comments[len(comments)-1]
			}
			if comment == nil || !commentPattern(jsval.Trim(comment.Value)) {
				end := sourceCode.GetTokenBefore(node.Cases[0], source.Filter(isClosingParenToken)).Loc.End
				loc := ast.SourceLocation{Start: node.Loc.Start, End: end}
				ctx.Report(rule.Descriptor{Node: node, Loc: &loc, MessageID: "missingDefaultCase"})
			}
		},
	}
}
