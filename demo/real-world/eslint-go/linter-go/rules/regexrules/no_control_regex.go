// Ports eslint/lib/rules/no-control-regex.js (ESLint 10.15.0).

package regexrules

import (
	"strconv"
	"strings"

	"eslintgo/ast"
	"eslintgo/regexpp"
	"eslintgo/rule"
	"eslintgo/rules"
)

// controlCharCollector is the module's `collector`: a RegExpValidator whose onCharacter
// collects control characters.
type controlCharCollector struct {
	source       []uint16
	controlChars []string
	validator    *regexpp.Validator
}

func newControlCharCollector() *controlCharCollector {
	c := &controlCharCollector{}
	c.validator = regexpp.NewValidator(regexpp.Options{}, &regexpp.Handlers{
		OnPatternEnter: func(int) { c.onPatternEnter() },
		OnCharacter:    c.onCharacter,
	})
	return c
}

func (c *controlCharCollector) onPatternEnter() {
	// RegExpValidator may parse the pattern twice in one validatePattern (a GroupName
	// without the u flag, Annex B), so the list is cleared here as well.
	c.controlChars = nil
}

func (c *controlCharCollector) onCharacter(start, end, cp int) {
	if cp >= 0x00 && cp <= 0x1f {
		raw := c.source[start:end]
		if codePointAt(c.source, start) == cp || hasPrefixASCII(raw, `\x`) || hasPrefixASCII(raw, `\u`) {
			h := "0" + strconv.FormatInt(int64(cp), 16)
			c.controlChars = append(c.controlChars, `\x`+h[len(h)-2:])
		}
	}
}

func (c *controlCharCollector) collectControlChars(regexpStr string, flags string, hasFlags bool) []string {
	uFlag := hasFlags && containsFlag(flags, 'u')
	vFlag := hasFlags && containsFlag(flags, 'v')
	c.controlChars = nil
	c.source = ast.UTF16(regexpStr)
	// Syntax errors are ignored.
	_ = c.validator.ValidatePattern(regexpStr, 0, -1, regexpp.PatternFlags{Unicode: uFlag, UnicodeSets: vFlag})
	return c.controlChars
}

// codePointAt is String.prototype.codePointAt (-1 for undefined).
func codePointAt(s []uint16, i int) int {
	if i < 0 || i >= len(s) {
		return -1
	}
	u := int(s[i])
	if u >= 0xD800 && u <= 0xDBFF && i+1 < len(s) && s[i+1] >= 0xDC00 && s[i+1] <= 0xDFFF {
		return 0x10000 + (u-0xD800)<<10 + (int(s[i+1]) - 0xDC00)
	}
	return u
}

func hasPrefixASCII(s []uint16, p string) bool {
	if len(s) < len(p) {
		return false
	}
	for i := 0; i < len(p); i++ {
		if s[i] != uint16(p[i]) {
			return false
		}
	}
	return true
}

func init() {
	rules.Register("no-control-regex", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow control characters in regular expressions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-control-regex",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unexpected": "Unexpected control character(s) in regular expression: {{controlChars}}.",
			},
		},
		Create: noControlRegexCreate,
	})
}

func noControlRegexCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	collector := newControlCharCollector()

	// getRegExp returns the pattern and flags (hasFlags false for null) of a regex literal or
	// of a string literal that is the pattern argument of a RegExp constructor call.
	getRegExp := func(node *ast.Node) (pattern, flags string, hasFlags, ok bool) {
		if node.Regex != nil {
			return node.Regex.Pattern, node.Regex.Flags, true, true
		}
		parent := node.Parent
		if node.LitKind == ast.LitString &&
			(parent.Type == "NewExpression" || parent.Type == "CallExpression") &&
			parent.Callee.Type == "Identifier" &&
			parent.Callee.Name == "RegExp" &&
			sourceCode.IsGlobalReference(parent.Callee) &&
			len(parent.Arguments) > 0 && parent.Arguments[0] == node {
			if len(parent.Arguments) > 1 && isStringLiteral(parent.Arguments[1]) {
				return node.Str, parent.Arguments[1].Str, true, true
			}
			return node.Str, "", false, true
		}
		return "", "", false, false
	}

	return rule.Listeners{
		"Literal": func(node *ast.Node) {
			pattern, flags, hasFlags, ok := getRegExp(node)
			if !ok {
				return
			}
			controlCharacters := collector.collectControlChars(pattern, flags, hasFlags)
			if len(controlCharacters) > 0 {
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "unexpected",
					Data:      rule.D("controlChars", strings.Join(controlCharacters, ", ")),
				})
			}
		},
	}
}
