// Ports eslint/lib/rules/no-regex-spaces.js (ESLint 10.15.0).

package regexrules

import (
	"strconv"

	"eslintgo/ast"
	"eslintgo/regexpp"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-regex-spaces", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow multiple spaces in regular expressions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-regex-spaces",
			},
			Schema:  `[]`,
			Fixable: "code",
			Messages: map[string]string{
				"multipleSpaces": "Spaces are hard to count. Use {{{length}}}.",
			},
		},
		Create: noRegexSpacesCreate,
	})
}

// hasDoubleSpace is DOUBLE_SPACE.test(s): / {2}/u.
func hasDoubleSpace(s []uint16) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == ' ' && s[i+1] == ' ' {
			return true
		}
	}
	return false
}

func isQuantifierStart(c uint16) bool { return c == '+' || c == '*' || c == '{' || c == '?' }

// execSpacesPattern is spacesPattern.exec(pattern) for /( {2,})(?: [+*{?]|[^+*{?]|$)/gu from
// lastIndex: the index and length of group 1 and the new lastIndex; ok false when no match.
func execSpacesPattern(p []uint16, lastIndex int) (index, length, next int, ok bool) {
	for i := lastIndex; i < len(p); i++ {
		if p[i] != ' ' {
			continue
		}
		n := 0
		for i+n < len(p) && p[i+n] == ' ' {
			n++
		}
		if n < 2 {
			continue
		}
		// greedy: all n spaces, then [^+*{?] or $ (the next unit is not a space).
		if i+n == len(p) {
			return i, n, i + n, true
		}
		if !isQuantifierStart(p[i+n]) {
			end := i + n + 1
			if p[i+n] >= 0xD800 && p[i+n] <= 0xDBFF && end < len(p) && p[end] >= 0xDC00 && p[end] <= 0xDFFF {
				end++
			}
			return i, n, end, true
		}
		// backtrack one space: " " followed by [+*{?].
		if n-1 >= 2 {
			return i, n - 1, i + n + 1, true
		}
	}
	return 0, 0, 0, false
}

func noRegexSpacesCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	regExpParser := regexpp.NewParser(regexpp.Options{})

	checkRegex := func(nodeToReport *ast.Node, pattern string, rawPattern []uint16, rawPatternStartRange int, flags string) {
		// Skip if there are no consecutive spaces in the source code, to avoid reporting
		// e.g., RegExp(' \ ').
		if !hasDoubleSpace(rawPattern) {
			return
		}
		regExpAST, err := regExpParser.ParsePattern(pattern, 0, -1, regexpp.PatternFlags{
			Unicode:     containsFlag(flags, 'u'),
			UnicodeSets: containsFlag(flags, 'v'),
		})
		if err != nil {
			// Ignore regular expressions with syntax errors
			return
		}
		var characterClassNodes []*regexpp.Node
		regexpp.Visit(regExpAST, &regexpp.VisitHandlers{
			OnCharacterClassEnter: func(cc *regexpp.Node) { characterClassNodes = append(characterClassNodes, cc) },
		})

		p := ast.UTF16(pattern)
		sameAsRaw := unitsEqual(p, rawPattern)
		lastIndex := 0
		for {
			index, length, next, ok := execSpacesPattern(p, lastIndex)
			if !ok {
				return
			}
			lastIndex = next
			// Report only consecutive spaces that are not in character classes.
			outside := true
			for _, cc := range characterClassNodes {
				if !(index < cc.Start || cc.End <= index) {
					outside = false
					break
				}
			}
			if !outside {
				continue
			}
			ctx.Report(rule.Descriptor{
				Node:      nodeToReport,
				MessageID: "multipleSpaces",
				Data:      rule.D("length", float64(length)),
				Fix: func(f *rule.Fixer) []rule.Fix {
					if !sameAsRaw {
						return nil
					}
					return rule.One(f.ReplaceTextRange(
						[2]int{rawPatternStartRange + index, rawPatternStartRange + index + length},
						" {"+strconv.Itoa(length)+"}",
					))
				},
			})
			// Report only the first occurrence of consecutive spaces
			return
		}
	}

	checkLiteral := func(node *ast.Node) {
		if node.Regex == nil {
			return
		}
		raw := ast.UTF16(node.Raw)
		last := 0
		for i := len(raw) - 1; i >= 0; i-- {
			if raw[i] == '/' {
				last = i
				break
			}
		}
		checkRegex(node, node.Regex.Pattern, raw[1:last], node.Range[0]+1, node.Regex.Flags)
	}

	checkFunction := func(node *ast.Node) {
		scope := sourceCode.GetScope(node)
		regExpVar := getVariableByName(scope, "RegExp")
		shadowed := regExpVar != nil && len(regExpVar.Defs) > 0
		var patternNode *ast.Node
		if len(node.Arguments) > 0 {
			patternNode = node.Arguments[0]
		}
		if node.Callee.Type == "Identifier" && node.Callee.Name == "RegExp" && isStringLiteral(patternNode) && !shadowed {
			raw := ast.UTF16(patternNode.Raw)
			rawPattern := raw[1 : len(raw)-1]
			var flags string
			if len(node.Arguments) >= 2 {
				flagsNode := node.Arguments[1]
				if !isStringLiteral(flagsNode) {
					// The flags cannot be determined.
					return
				}
				flags = flagsNode.Str
			}
			checkRegex(node, patternNode.Str, rawPattern, patternNode.Range[0]+1, flags)
		}
	}

	return rule.Listeners{
		"Literal":        checkLiteral,
		"CallExpression": checkFunction,
		"NewExpression":  checkFunction,
	}
}
