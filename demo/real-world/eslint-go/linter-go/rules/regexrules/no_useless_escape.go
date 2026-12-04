// Ports eslint/lib/rules/no-useless-escape.js (ESLint 10.15.0).

package regexrules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/regexpp"
	"eslintgo/rule"
	"eslintgo/rules"
)

// The escape sets hold single characters (LINEBREAKS' "\r\n" can never equal one character).
const (
	validStringEscapes                    = "\\nrvtbfux\r\n\u2028\u2029"
	regexGeneralEscapes                   = "\\bcdDfnpPrsStvwWxu0123456789]"
	regexNonCharclassEscapes              = regexGeneralEscapes + "^/.$*+?[{}|()Bk"
	regexClasssetCharacterEscapes         = regexGeneralEscapes + "q/[{}|()-"
	regexClassSetReservedDoublePunctuator = "!#$%&*+,.:;<=>?@^`~"
)

// setHas is set.has(s) for a set of single characters: s must be one UTF-16 code unit.
func setHas(set string, s []uint16) bool {
	if len(s) != 1 || s[0] >= 0xD800 && s[0] <= 0xDFFF {
		return false
	}
	return strings.ContainsRune(set, rune(s[0]))
}

func init() {
	rules.Register("no-useless-escape", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"allowRegexCharacters": []}]`,
			Docs: rule.Docs{
				Description: "Disallow unnecessary escape characters",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-useless-escape",
			},
			HasSuggestions: true,
			Messages: map[string]string{
				"unnecessaryEscape":              "Unnecessary escape character: \\{{character}}.",
				"removeEscape":                   "Remove the `\\`. This maintains the current functionality.",
				"removeEscapeDoNotKeepSemantics": "Remove the `\\` if it was inserted by mistake.",
				"escapeBackslash":                "Replace the `\\` with `\\\\` to include the actual backslash character.",
			},
			Schema: `[
				{
					"type": "object",
					"properties": {
						"allowRegexCharacters": {
							"type": "array",
							"items": {"type": "string"},
							"uniqueItems": true
						}
					},
					"additionalProperties": false
				}
			]`,
		},
		Create: noUselessEscapeCreate,
	})
}

func noUselessEscapeCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	var allowRegexCharacters []string
	if list, ok := opts.Value("allowRegexCharacters").([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				allowRegexCharacters = append(allowRegexCharacters, s)
			}
		}
	}
	parser := regexpp.NewParser(regexpp.Options{})

	report := func(node *ast.Node, startOffset int, character string, disableEscapeBackslashSuggest bool) {
		rangeStart := node.Range[0] + startOffset
		rng := [2]int{rangeStart, rangeStart + 1}
		start := sourceCode.GetLocFromIndex(rangeStart)
		removeID := "removeEscape"
		// Removing unnecessary `\` characters in a directive is not guaranteed to maintain
		// functionality.
		if isDirective(node.Parent) {
			removeID = "removeEscapeDoNotKeepSemantics"
		}
		suggest := []rule.Suggestion{{
			MessageID: removeID,
			Fix:       func(f *rule.Fixer) []rule.Fix { return rule.One(f.RemoveRange(rng)) },
		}}
		if !disableEscapeBackslashSuggest {
			suggest = append(suggest, rule.Suggestion{
				MessageID: "escapeBackslash",
				Fix:       func(f *rule.Fixer) []rule.Fix { return rule.One(f.InsertTextBeforeRange(rng, "\\")) },
			})
		}
		ctx.Report(rule.Descriptor{
			Node: node,
			Loc: &ast.SourceLocation{
				Start: start,
				End:   ast.Position{Line: start.Line, Column: start.Column + 1},
			},
			MessageID: "unnecessaryEscape",
			Data:      rule.D("character", character),
			Suggest:   suggest,
		})
	}

	// validateString checks one match of /\\\D/gu: input is the text, index the match's
	// index, matchLen its length in code units.
	validateString := func(node *ast.Node, input []uint16, index, matchLen int) {
		isTemplateElement := node.Type == "TemplateElement"
		escapedChar := input[index+1]
		isUnnecessaryEscape := !setHas(validStringEscapes, []uint16{escapedChar})
		var isQuoteEscape bool
		unitAt := func(i int) int {
			if i < 0 || i >= len(input) {
				return -1
			}
			return int(input[i])
		}
		if isTemplateElement {
			isQuoteEscape = escapedChar == '`'
			if escapedChar == '$' {
				// Warn if `\$` is not followed by `{`
				isUnnecessaryEscape = unitAt(index+2) != '{'
			} else if escapedChar == '{' {
				// Warn if `\{` is not preceded by `$`. If preceded by `$`, escaping is
				// needed because the `$` is not escaped.
				isUnnecessaryEscape = unitAt(index-1) != '$'
			}
		} else {
			raw := ast.UTF16(node.Raw)
			isQuoteEscape = len(raw) > 0 && escapedChar == raw[0]
		}
		if isUnnecessaryEscape && !isQuoteEscape {
			report(node, index, unitsString(input[index+1:index+matchLen]), false)
		}
	}

	validateRegExp := func(node *ast.Node) {
		pattern, flags := node.Regex.Pattern, node.Regex.Flags
		unicode := containsFlag(flags, 'u')
		unicodeSets := containsFlag(flags, 'v')
		patternNode, err := parser.ParsePattern(pattern, 0, -1, regexpp.PatternFlags{Unicode: unicode, UnicodeSets: unicodeSets})
		if err != nil {
			// Ignore regular expressions with syntax errors
			return
		}
		patternUnits := ast.UTF16(pattern)
		patternAt := func(i int) int {
			if i < 0 || i >= len(patternUnits) {
				return -1
			}
			return int(patternUnits[i])
		}
		var characterClassStack []*regexpp.Node // [0] is the innermost
		push := func(n *regexpp.Node) {
			characterClassStack = append([]*regexpp.Node{n}, characterClassStack...)
		}
		shift := func(*regexpp.Node) {
			if len(characterClassStack) > 0 {
				characterClassStack = characterClassStack[1:]
			}
		}

		regexpp.Visit(patternNode, &regexpp.VisitHandlers{
			OnCharacterClassEnter:           push,
			OnCharacterClassLeave:           shift,
			OnExpressionCharacterClassEnter: push,
			OnExpressionCharacterClassLeave: shift,
			OnCharacterEnter: func(characterNode *regexpp.Node) {
				raw := ast.UTF16(characterNode.Raw)
				if len(raw) == 0 || raw[0] != '\\' {
					// It's not an escaped character.
					return
				}
				escapedUnits := raw[1:]
				escapedChar := unitsString(escapedUnits)
				if !unitsEqual(escapedUnits, fromCodePoint(characterNode.Value)) {
					// It's a valid escape.
					return
				}
				for _, a := range allowRegexCharacters {
					if a == escapedChar {
						return
					}
				}
				var allowedEscapes string
				if len(characterClassStack) > 0 {
					if unicodeSets {
						allowedEscapes = regexClasssetCharacterEscapes
					} else {
						allowedEscapes = regexGeneralEscapes
					}
				} else {
					allowedEscapes = regexNonCharclassEscapes
				}
				if setHas(allowedEscapes, escapedUnits) {
					return
				}

				reportedIndex := characterNode.Start + 1
				disableEscapeBackslashSuggest := false

				if len(characterClassStack) > 0 {
					characterClassNode := characterClassStack[0]
					if escapedChar == "^" {
						// The '^' character is also a special case; it must always be escaped
						// outside of character classes, but it only needs to be escaped in
						// character classes if it's at the beginning of the character class.
						if characterClassNode.Start+1 == characterNode.Start {
							return
						}
					}
					if !unicodeSets {
						if escapedChar == "-" {
							// The '-' character is a special case, because it's only valid to
							// escape it if it's in a character class, and is not at either
							// edge of the character class.
							if characterClassNode.Start+1 != characterNode.Start && characterNode.End != characterClassNode.End-1 {
								return
							}
						}
					} else {
						// unicodeSets mode
						if setHas(regexClassSetReservedDoublePunctuator, escapedUnits) {
							c := int(escapedUnits[0])
							// Escaping is valid if it is a ClassSetReservedDoublePunctuator.
							if patternAt(characterNode.End) == c {
								return
							}
							if patternAt(characterNode.Start-1) == c {
								if escapedChar != "^" {
									return
								}
								// If the previous character is a `negate` caret(`^`), escape
								// to caret is unnecessary.
								if !characterClassNode.Negate {
									return
								}
								negateCaretIndex := characterClassNode.Start + 1
								if negateCaretIndex < characterNode.Start-1 {
									return
								}
							}
						}
						if characterNode.Parent.Type == "ClassIntersection" || characterNode.Parent.Type == "ClassSubtraction" {
							disableEscapeBackslashSuggest = true
						}
					}
				}
				report(node, reportedIndex, escapedChar, disableEscapeBackslashSuggest)
			},
		})
	}

	check := func(node *ast.Node) {
		isTemplateElement := node.Type == "TemplateElement"
		if isTemplateElement && node.Parent != nil && node.Parent.Parent != nil &&
			node.Parent.Parent.Type == "TaggedTemplateExpression" && node.Parent == node.Parent.Parent.Quasi {
			// Don't report tagged template literals, because the backslash character is
			// accessible to the tag function.
			return
		}
		if node.LitKind == ast.LitString || isTemplateElement {
			// JSXAttribute doesn't have any escape sequence: <foo bar="\a"></foo>
			// In addition, backticks are not allowed in JSX.
			if node.Parent.Type == "JSXAttribute" || node.Parent.Type == "JSXElement" || node.Parent.Type == "JSXFragment" {
				return
			}
			var value []uint16
			if isTemplateElement {
				value = ast.UTF16(sourceCode.GetText(node))
			} else {
				value = ast.UTF16(node.Raw)
			}
			// pattern /\\\D/gu
			for i := 0; i < len(value); i++ {
				if value[i] != '\\' || i+1 >= len(value) || value[i+1] >= '0' && value[i+1] <= '9' {
					continue
				}
				n := 2
				if value[i+1] >= 0xD800 && value[i+1] <= 0xDBFF && i+2 < len(value) && value[i+2] >= 0xDC00 && value[i+2] <= 0xDFFF {
					n = 3
				}
				validateString(node, value, i, n)
				i += n - 1
			}
		} else if node.Regex != nil {
			validateRegExp(node)
		}
	}

	return rule.Listeners{
		"Literal":         check,
		"TemplateElement": check,
	}
}
