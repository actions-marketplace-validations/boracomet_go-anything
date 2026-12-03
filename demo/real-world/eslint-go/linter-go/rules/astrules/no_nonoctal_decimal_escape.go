// Ports eslint/lib/rules/no-nonoctal-decimal-escape.js (ESLint 10.15.0).

package astrules

import (
	"fmt"
	"strings"

	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-nonoctal-decimal-escape", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow `\\8` and `\\9` escape sequences in string literals",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-nonoctal-decimal-escape",
			},
			HasSuggestions: true,
			Schema:         `[]`,
			Messages: map[string]string{
				"decimalEscape":   "Don't use '{{decimalEscape}}' escape sequence.",
				"refactor":        "Replace '{{original}}' with '{{replacement}}'. This maintains the current functionality.",
				"escapeBackslash": "Replace '{{original}}' with '{{replacement}}' to include the actual backslash character.",
			},
		},
		Create: noNonoctalDecimalEscapeCreate,
	})
}

// getUnicodeEscape is getUnicodeEscape(character) for a one-unit character.
func getUnicodeEscape(c uint16) string { return fmt.Sprintf("\\u%04x", c) }

// nonoctalMatch is one match of
// /(?:[^\\]|(?<previousEscape>\\.))*?(?<decimalEscape>\\[89])/suy at lastIndex: the end of the
// match, the previous escape ("" when the group did not take part) and the decimal escape.
func nonoctalMatch(u []uint16, lastIndex int) (end int, previousEscape string, decimalEscape string, ok bool) {
	i := lastIndex
	for {
		// The lazy loop first tries the rest: (?<decimalEscape>\\[89]).
		if i+1 < len(u) && u[i] == '\\' && (u[i+1] == '8' || u[i+1] == '9') {
			return i + 2, previousEscape, "\\" + string(rune(u[i+1])), true
		}
		if i >= len(u) {
			return 0, "", "", false
		}
		if u[i] != '\\' {
			// [^\\] (one code point: a surrogate pair is two units).
			if isHighSurrogate(u[i]) && i+1 < len(u) && isLowSurrogate(u[i+1]) {
				i += 2
			} else {
				i++
			}
			previousEscape = ""
			continue
		}
		// \\. (with the s flag, any code point).
		if i+1 >= len(u) {
			return 0, "", "", false
		}
		n := 1
		if isHighSurrogate(u[i+1]) && i+2 < len(u) && isLowSurrogate(u[i+2]) {
			n = 2
		}
		previousEscape = string(ast.WTF8(nil, u[i:i+1+n]))
		i += 1 + n
	}
}

func isHighSurrogate(c uint16) bool { return c >= 0xd800 && c <= 0xdbff }
func isLowSurrogate(c uint16) bool  { return c >= 0xdc00 && c <= 0xdfff }

func noNonoctalDecimalEscapeCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	createSuggestion := func(messageID string, r [2]int, replacement string) rule.Suggestion {
		return rule.Suggestion{
			MessageID: messageID,
			Data:      rule.D("original", sourceCode.Slice(r[0], r[1]), "replacement", replacement),
			Fix: func(f *rule.Fixer) []rule.Fix {
				return rule.One(f.ReplaceTextRange(r, replacement))
			},
		}
	}

	return rule.Listeners{
		"Literal": func(node *ast.Node) {
			if node.LitKind != ast.LitString {
				return
			}
			if !strings.Contains(node.Raw, "\\8") && !strings.Contains(node.Raw, "\\9") {
				return
			}
			raw := ast.UTF16(node.Raw)
			lastIndex := 0
			for {
				end, previousEscape, decimalEscape, ok := nonoctalMatch(raw, lastIndex)
				if !ok {
					break
				}
				decimalEscapeRangeEnd := node.Range[0] + end
				decimalEscapeRangeStart := decimalEscapeRangeEnd - len(decimalEscape)
				decimalEscapeRange := [2]int{decimalEscapeRangeStart, decimalEscapeRangeEnd}
				var suggest []rule.Suggestion
				if previousEscape == "\\0" {
					suggest = append(suggest,
						createSuggestion("refactor",
							[2]int{decimalEscapeRangeStart - len(previousEscape), decimalEscapeRangeEnd},
							getUnicodeEscape(0)+decimalEscape[1:]),
						createSuggestion("refactor", decimalEscapeRange, getUnicodeEscape(uint16(decimalEscape[1]))),
					)
				} else {
					suggest = append(suggest, createSuggestion("refactor", decimalEscapeRange, decimalEscape[1:]))
				}
				suggest = append(suggest, createSuggestion("escapeBackslash", decimalEscapeRange, "\\"+decimalEscape))
				ctx.Report(rule.Descriptor{
					Node: node,
					Loc: &ast.SourceLocation{
						Start: sourceCode.GetLocFromIndex(decimalEscapeRangeStart),
						End:   sourceCode.GetLocFromIndex(decimalEscapeRangeEnd),
					},
					MessageID: "decimalEscape",
					Data:      rule.D("decimalEscape", decimalEscape),
					Suggest:   suggest,
				})
				lastIndex = end
			}
		},
	}
}
