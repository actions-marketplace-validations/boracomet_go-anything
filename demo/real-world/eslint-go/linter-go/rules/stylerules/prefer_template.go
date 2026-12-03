// Ports eslint/lib/rules/prefer-template.js (ESLint 10.15.0).

package stylerules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("prefer-template", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Require template literals instead of string concatenation",
				URL:         "https://eslint.org/docs/latest/rules/prefer-template",
			},
			Schema:  `[]`,
			Fixable: "code",
			Messages: map[string]string{
				"unexpectedStringConcatenation": "Unexpected string concatenation.",
			},
		},
		Create: preferTemplateCreate,
	})
}

func ptIsConcatenation(node *ast.Node) bool {
	return node != nil && node.Type == "BinaryExpression" && node.Operator == "+"
}

func ptGetTopConcatBinaryExpression(node *ast.Node) *ast.Node {
	cur := node
	for ptIsConcatenation(cur.Parent) {
		cur = cur.Parent
	}
	return cur
}

func ptHasOctalOrNonOctalDecimalEscapeSequence(node *ast.Node) bool {
	if ptIsConcatenation(node) {
		return ptHasOctalOrNonOctalDecimalEscapeSequence(node.Left) || ptHasOctalOrNonOctalDecimalEscapeSequence(node.Right)
	}
	if node.Type == "Literal" && node.LitKind == ast.LitString {
		return hasOctalOrNonOctalDecimalEscapeSequence(node.Raw)
	}
	return false
}

func ptHasStringLiteral(node *ast.Node) bool {
	if ptIsConcatenation(node) {
		return ptHasStringLiteral(node.Right) || ptHasStringLiteral(node.Left)
	}
	return isStringLiteral(node)
}

func ptHasNonStringLiteral(node *ast.Node) bool {
	if ptIsConcatenation(node) {
		return ptHasNonStringLiteral(node.Right) || ptHasNonStringLiteral(node.Left)
	}
	return !isStringLiteral(node)
}

func ptStartsWithTemplateCurly(node *ast.Node) bool {
	if node.Type == "BinaryExpression" {
		return ptStartsWithTemplateCurly(node.Left)
	}
	if node.Type == "TemplateLiteral" {
		return len(node.Expressions) > 0 && len(node.Quasis) > 0 && node.Quasis[0].Range[0] == node.Quasis[0].Range[1]
	}
	return node.Type != "Literal" || node.LitKind != ast.LitString
}

func ptEndsWithTemplateCurly(node *ast.Node) bool {
	if node.Type == "BinaryExpression" {
		return ptStartsWithTemplateCurly(node.Right)
	}
	if node.Type == "TemplateLiteral" {
		if len(node.Expressions) == 0 || len(node.Quasis) == 0 {
			return false
		}
		last := node.Quasis[len(node.Quasis)-1]
		return last.Range[0] == last.Range[1]
	}
	return node.Type != "Literal" || node.LitKind != ast.LitString
}

// ptEscapeTemplateChars is
// `.replace(/(?<!\\)\\*(\$\{|`)/gu, matched => matched.lastIndexOf("\\") % 2 ? `\\${matched}` : matched)`.
func ptEscapeTemplateChars(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if i == 0 || s[i-1] != '\\' {
			j := i
			for j < len(s) && s[j] == '\\' {
				j++
			}
			end := -1
			if j < len(s) && s[j] == '`' {
				end = j + 1
			} else if j+1 < len(s) && s[j] == '$' && s[j+1] == '{' {
				end = j + 2
			}
			if end >= 0 {
				// lastIndexOf("\\") is the backslash count - 1 (-1 without one): odd or -1 is truthy.
				if (j-i)%2 == 0 {
					b.WriteByte('\\')
				}
				b.WriteString(s[i:end])
				i = end
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// ptUnescapeQuote is `.replace(new RegExp(`\\\\${q}`, "gu"), q)`.
func ptUnescapeQuote(s string, q byte) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == q {
			b.WriteByte(q)
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func preferTemplateCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	done := map[int]bool{}

	getTextBetween := func(node1, node2 source.Ranged) string {
		all := []source.Ranged{node1}
		for _, t := range sourceCode.GetTokensBetween(node1, node2) {
			all = append(all, t)
		}
		all = append(all, node2)
		var b strings.Builder
		for i := 0; i < len(all)-1; i++ {
			b.WriteString(sourceCode.Slice(all[i].End(), all[i+1].Start()))
		}
		return b.String()
	}

	var getTemplateLiteral func(currentNode *ast.Node, textBeforeNode, textAfterNode string) string
	getTemplateLiteral = func(currentNode *ast.Node, textBeforeNode, textAfterNode string) string {
		if currentNode.Type == "Literal" && currentNode.LitKind == ast.LitString {
			raw := currentNode.Raw
			return "`" + ptUnescapeQuote(ptEscapeTemplateChars(raw[1:len(raw)-1]), raw[0]) + "`"
		}
		if currentNode.Type == "TemplateLiteral" {
			return sourceCode.GetText(currentNode)
		}
		if ptIsConcatenation(currentNode) && ptHasStringLiteral(currentNode) {
			plusSign := sourceCode.GetFirstTokenBetween(currentNode.Left, currentNode.Right,
				source.Filter(func(t *ast.Token) bool { return t.Value == "+" }))
			textBeforePlus := getTextBetween(currentNode.Left, plusSign)
			textAfterPlus := getTextBetween(plusSign, currentNode.Right)
			leftEndsWithCurly := ptEndsWithTemplateCurly(currentNode.Left)
			rightStartsWithCurly := ptStartsWithTemplateCurly(currentNode.Right)
			if leftEndsWithCurly {
				l := getTemplateLiteral(currentNode.Left, textBeforeNode, textBeforePlus+textAfterPlus)
				r := getTemplateLiteral(currentNode.Right, "", textAfterNode)
				return l[:len(l)-1] + r[1:]
			}
			if rightStartsWithCurly {
				l := getTemplateLiteral(currentNode.Left, textBeforeNode, "")
				r := getTemplateLiteral(currentNode.Right, textBeforePlus+textAfterPlus, textAfterNode)
				return l[:len(l)-1] + r[1:]
			}
			return getTemplateLiteral(currentNode.Left, textBeforeNode, "") + textBeforePlus + "+" + textAfterPlus +
				getTemplateLiteral(currentNode.Right, textAfterNode, "")
		}
		return "`${" + textBeforeNode + sourceCode.GetText(currentNode) + textAfterNode + "}`"
	}

	fixNonStringBinaryExpression := func(f *rule.Fixer, node *ast.Node) []rule.Fix {
		topBinaryExpr := ptGetTopConcatBinaryExpression(node.Parent)
		if ptHasOctalOrNonOctalDecimalEscapeSequence(topBinaryExpr) {
			return nil
		}
		prefix := ""
		if isStartOfExpressionStatement(topBinaryExpr) && needsPrecedingSemicolon(sourceCode, topBinaryExpr) {
			prefix = ";"
		}
		return rule.One(f.ReplaceText(topBinaryExpr, prefix+getTemplateLiteral(topBinaryExpr, "", "")))
	}

	checkForStringConcat := func(node *ast.Node) {
		if !isStringLiteral(node) || !ptIsConcatenation(node.Parent) {
			return
		}
		topBinaryExpr := ptGetTopConcatBinaryExpression(node.Parent)
		if done[topBinaryExpr.Range[0]] {
			return
		}
		done[topBinaryExpr.Range[0]] = true
		if ptHasNonStringLiteral(topBinaryExpr) {
			ctx.Report(rule.Descriptor{
				Node:      topBinaryExpr,
				MessageID: "unexpectedStringConcatenation",
				Fix:       func(f *rule.Fixer) []rule.Fix { return fixNonStringBinaryExpression(f, node) },
			})
		}
	}

	return rule.Listeners{
		"Program":         func(*ast.Node) { done = map[int]bool{} },
		"Literal":         checkForStringConcat,
		"TemplateLiteral": checkForStringConcat,
	}
}
