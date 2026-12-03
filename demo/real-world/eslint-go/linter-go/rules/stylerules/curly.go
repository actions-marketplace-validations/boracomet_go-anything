// Ports eslint/lib/rules/curly.js (ESLint 10.15.0).

package stylerules

import (
	"regexp"

	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("curly", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Enforce consistent brace style for all control statements",
				URL:         "https://eslint.org/docs/latest/rules/curly",
			},
			Schema: `{"anyOf": [
				{"type": "array", "items": [{"enum": ["all"]}], "minItems": 0, "maxItems": 1},
				{"type": "array", "items": [{"enum": ["multi", "multi-line", "multi-or-nest"]}, {"enum": ["consistent"]}], "minItems": 0, "maxItems": 2}
			]}`,
			DefaultOptions: `["all"]`,
			Fixable:        "code",
			Messages: map[string]string{
				"missingCurlyAfter":             "Expected { after '{{name}}'.",
				"missingCurlyAfterCondition":    "Expected { after '{{name}}' condition.",
				"unexpectedCurlyAfter":          "Unnecessary { after '{{name}}'.",
				"unexpectedCurlyAfterCondition": "Unnecessary { after '{{name}}' condition.",
			},
		},
		Create: curlyCreate,
	})
}

// curlyAsiHazard is /^[([/`+-]/u.
var curlyAsiHazard = regexp.MustCompile("^[(\\[/`+-]")

// expected: 0 null, 1 true, 2 false.
type curlyCheck struct {
	actual   bool
	expected int
	check    func(c *curlyCheck)
}

func curlyCreate(ctx *rule.Context) rule.Listeners {
	multiOnly := ctx.Option(0) == "multi"
	multiLine := ctx.Option(0) == "multi-line"
	multiOrNest := ctx.Option(0) == "multi-or-nest"
	consistent := ctx.Option(1) == "consistent"
	sourceCode := ctx.SourceCode

	isCollapsedOneLiner := func(node *ast.Node) bool {
		before := sourceCode.GetTokenBefore(node)
		last := sourceCode.GetLastToken(node)
		lastExcludingSemicolon := last
		if isSemicolonToken(last) {
			lastExcludingSemicolon = sourceCode.GetTokenBefore(last)
		}
		return before.Loc.Start.Line == lastExcludingSemicolon.Loc.End.Line
	}

	isOneLiner := func(node *ast.Node) bool {
		if node.Type == "EmptyStatement" {
			return true
		}
		first := sourceCode.GetFirstToken(node)
		last := sourceCode.GetLastToken(node)
		lastExcludingSemicolon := last
		if isSemicolonToken(last) {
			lastExcludingSemicolon = sourceCode.GetTokenBefore(last)
		}
		return first.Loc.Start.Line == lastExcludingSemicolon.Loc.End.Line
	}

	needsSemicolon := func(closingBracket *ast.Token) bool {
		tokenBefore := sourceCode.GetTokenBefore(closingBracket)
		tokenAfter := sourceCode.GetTokenAfter(closingBracket)
		lastBlockNode := sourceCode.GetNodeByRangeIndex(tokenBefore.Range[0])
		if isSemicolonToken(tokenBefore) {
			return false
		}
		if tokenAfter == nil {
			return false
		}
		if lastBlockNode.Type == "BlockStatement" &&
			lastBlockNode.Parent.Type != "FunctionExpression" &&
			lastBlockNode.Parent.Type != "ArrowFunctionExpression" {
			return false
		}
		if tokenBefore.Loc.End.Line == tokenAfter.Loc.Start.Line {
			return true
		}
		if curlyAsiHazard.MatchString(tokenAfter.Value) {
			return true
		}
		if tokenBefore.Type == "Punctuator" && (tokenBefore.Value == "++" || tokenBefore.Value == "--") {
			return true
		}
		return false
	}

	prepareCheck := func(node, body *ast.Node, name string, condition bool) *curlyCheck {
		hasBlock := body.Type == "BlockStatement"
		expected := 0
		if hasBlock && (len(body.BodyList) != 1 || areBracesNecessary(body, sourceCode)) {
			expected = 1
		} else if multiOnly {
			expected = 2
		} else if multiLine {
			if !isCollapsedOneLiner(body) {
				expected = 1
			}
		} else if multiOrNest {
			var b bool
			if hasBlock {
				statement := body.BodyList[0]
				leadingCommentsInBlock := sourceCode.GetCommentsBefore(statement)
				b = !isOneLiner(statement) || len(leadingCommentsInBlock) > 0
			} else {
				b = !isOneLiner(body)
			}
			if b {
				expected = 1
			} else {
				expected = 2
			}
		} else {
			expected = 1
		}

		return &curlyCheck{
			actual:   hasBlock,
			expected: expected,
			check: func(c *curlyCheck) {
				if c.expected == 0 || (c.expected == 1) == c.actual {
					return
				}
				loc := body.Loc
				if c.expected == 1 {
					messageID := "missingCurlyAfter"
					if condition {
						messageID = "missingCurlyAfterCondition"
					}
					ctx.Report(rule.Descriptor{
						Node:      node,
						Loc:       &loc,
						MessageID: messageID,
						Data:      rule.D("name", name),
						Fix: func(f *rule.Fixer) []rule.Fix {
							return rule.One(f.ReplaceText(body, "{"+sourceCode.GetText(body)+"}"))
						},
					})
					return
				}
				messageID := "unexpectedCurlyAfter"
				if condition {
					messageID = "unexpectedCurlyAfterCondition"
				}
				ctx.Report(rule.Descriptor{
					Node:      node,
					Loc:       &loc,
					MessageID: messageID,
					Data:      rule.D("name", name),
					Fix: func(f *rule.Fixer) []rule.Fix {
						tokenBeforeBody := sourceCode.GetTokenBefore(body)
						needsPrecedingSpace := tokenBeforeBody.Range[1] == body.Range[0] &&
							!canTokensBeAdjacent(tokenBeforeBody, sourceCode.GetFirstToken(body, source.Skip(1)))
						openingBracket := sourceCode.GetFirstToken(body)
						closingBracket := sourceCode.GetLastToken(body)
						lastTokenInBlock := sourceCode.GetTokenBefore(closingBracket)
						if needsSemicolon(closingBracket) {
							return nil
						}
						resultingBodyText := sourceCode.Slice(openingBracket.Range[1], lastTokenInBlock.Range[0]) +
							sourceCode.GetText(lastTokenInBlock) +
							sourceCode.Slice(lastTokenInBlock.Range[1], closingBracket.Range[0])
						prefix := ""
						if needsPrecedingSpace {
							prefix = " "
						}
						return rule.One(f.ReplaceText(body, prefix+resultingBodyText))
					},
				})
			},
		}
	}

	prepareIfChecks := func(node *ast.Node) []*curlyCheck {
		var preparedChecks []*curlyCheck
		for currentNode := node; currentNode != nil; currentNode = currentNode.Alternate {
			preparedChecks = append(preparedChecks, prepareCheck(currentNode, currentNode.Consequent, "if", true))
			if currentNode.Alternate != nil && currentNode.Alternate.Type != "IfStatement" {
				preparedChecks = append(preparedChecks, prepareCheck(currentNode, currentNode.Alternate, "else", false))
				break
			}
		}
		if consistent {
			expected := false
			for _, pc := range preparedChecks {
				if pc.expected != 0 {
					if pc.expected == 1 {
						expected = true
						break
					}
				} else if pc.actual {
					expected = true
					break
				}
			}
			for _, pc := range preparedChecks {
				if expected {
					pc.expected = 1
				} else {
					pc.expected = 2
				}
			}
		}
		return preparedChecks
	}

	run := func(c *curlyCheck) { c.check(c) }

	return rule.Listeners{
		"IfStatement": func(node *ast.Node) {
			parent := node.Parent
			isElseIf := parent.Type == "IfStatement" && parent.Alternate == node
			if !isElseIf {
				for _, pc := range prepareIfChecks(node) {
					run(pc)
				}
			}
		},
		"WhileStatement": func(node *ast.Node) { run(prepareCheck(node, node.Body, "while", true)) },
		"DoWhileStatement": func(node *ast.Node) {
			run(prepareCheck(node, node.Body, "do", false))
		},
		"ForStatement":   func(node *ast.Node) { run(prepareCheck(node, node.Body, "for", true)) },
		"ForInStatement": func(node *ast.Node) { run(prepareCheck(node, node.Body, "for-in", false)) },
		"ForOfStatement": func(node *ast.Node) { run(prepareCheck(node, node.Body, "for-of", false)) },
	}
}
