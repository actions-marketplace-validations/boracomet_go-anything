// Ports eslint/lib/rules/no-invalid-regexp.js (ESLint 10.15.0).

package regexrules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/regexpp"
	"eslintgo/rule"
	"eslintgo/rules"
)

const validFlags = "dgimsuvy"

func init() {
	rules.Register("no-invalid-regexp", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{}]`,
			Docs: rule.Docs{
				Description: "Disallow invalid regular expression strings in `RegExp` constructors",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-invalid-regexp",
			},
			Schema: `[
				{
					"type": "object",
					"properties": {
						"allowConstructorFlags": {
							"type": "array",
							"items": {"type": "string"},
							"uniqueItems": true
						}
					},
					"additionalProperties": false
				}
			]`,
			Messages: map[string]string{"regexMessage": "{{message}}."},
		},
		Create: noInvalidRegexpCreate,
	})
}

// codePointStrings is [...s]: the string's code points (a lone surrogate on its own).
func codePointStrings(s string) []string {
	u := ast.UTF16(s)
	var out []string
	for i := 0; i < len(u); i++ {
		if u[i] >= 0xD800 && u[i] <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			out = append(out, unitsString(u[i:i+2]))
			i++
			continue
		}
		out = append(out, unitsString(u[i:i+1]))
	}
	return out
}

// hasSurrogates reports whether s holds any UTF-16 surrogate (paired or not).
func hasSurrogates(s string) bool {
	for _, c := range ast.UTF16(s) {
		if c >= 0xD800 && c <= 0xDFFF {
			return true
		}
	}
	return false
}

func noInvalidRegexpCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	validator := regexpp.NewValidator(regexpp.Options{}, nil)
	opts, _ := ctx.Option(0).(*jsval.Object)
	var allowedFlags []string

	if list, ok := opts.Value("allowConstructorFlags").([]any); ok {
		parts := make([]string, len(list))
		for i, v := range list {
			parts[i] = jsval.ToString(v)
		}
		joined := strings.Join(parts, "")
		if hasSurrogates(joined) {
			rule.Bail("no-invalid-regexp: allowConstructorFlags with surrogates")
		}
		temp := strings.Map(func(r rune) rune {
			if strings.ContainsRune(validFlags, r) {
				return -1
			}
			return r
		}, joined)
		if temp != "" {
			seen := map[string]bool{}
			for _, c := range codePointStrings(temp) {
				if !seen[c] {
					seen[c] = true
					allowedFlags = append(allowedFlags, c)
				}
			}
		}
	}

	report := func(node *ast.Node, message string) {
		ctx.Report(rule.Descriptor{Node: node, MessageID: "regexMessage", Data: rule.D("message", message)})
	}

	// getFlags returns the flags of the RegExp call; ok is false when they cannot be
	// determined (null).
	getFlags := func(node *ast.Node) (string, bool) {
		if len(node.Arguments) < 2 {
			return "", true
		}
		if isStringLiteral(node.Arguments[1]) {
			return node.Arguments[1].Str, true
		}
		return "", false
	}

	validateRegExpPattern := func(pattern string, flags regexpp.PatternFlags) string {
		if err := validator.ValidatePattern(pattern, 0, -1, flags); err != nil {
			return err.Error()
		}
		return ""
	}

	validateRegExpFlags := func(flags string, hasFlags bool, flagsToCheck string, allFlags []string) string {
		var duplicateFlags []string
		if hasFlags {
			for _, flag := range codePointStrings(flagsToCheck) {
				for _, f := range allFlags {
					if f == flag {
						duplicateFlags = append(duplicateFlags, flag)
						break
					}
				}
			}
		}
		if hasFlags && containsFlag(flags, 'u') && containsFlag(flags, 'v') {
			return "Regex 'u' and 'v' flags cannot be used together"
		}
		if len(duplicateFlags) > 0 {
			return "Duplicate flags ('" + strings.Join(duplicateFlags, "") + "') supplied to RegExp constructor"
		}
		if !hasFlags || flagsToCheck == "" {
			return ""
		}
		return "Invalid flags supplied to RegExp constructor '" + flagsToCheck + "'"
	}

	check := func(node *ast.Node) {
		if node.Callee.Type != "Identifier" || node.Callee.Name != "RegExp" || !sourceCode.IsGlobalReference(node.Callee) {
			return
		}
		flags, hasFlags := getFlags(node)
		flagsToCheck := flags
		allFlags := strings.Split(validFlags, "")
		allFlags = append(allFlags, allowedFlags...)

		if hasFlags && flags != "" {
			if hasSurrogates(flags) {
				rule.Bail("no-invalid-regexp: RegExp flags with surrogates")
			}
			for _, flag := range allFlags {
				flagsToCheck = strings.Replace(flagsToCheck, flag, "", 1)
			}
		}

		message := validateRegExpFlags(flags, hasFlags, flagsToCheck, allFlags)
		if message != "" {
			report(node, message)
			return
		}
		if len(node.Arguments) == 0 || !isStringLiteral(node.Arguments[0]) {
			return
		}
		pattern := node.Arguments[0].Str

		if !hasFlags {
			// If flags are unknown, report the regex only if its pattern is invalid both with
			// and without the "u" flag
			message = validateRegExpPattern(pattern, regexpp.PatternFlags{Unicode: true})
			if message != "" {
				message = validateRegExpPattern(pattern, regexpp.PatternFlags{UnicodeSets: true})
			}
			if message != "" {
				message = validateRegExpPattern(pattern, regexpp.PatternFlags{})
			}
		} else {
			message = validateRegExpPattern(pattern, regexpp.PatternFlags{
				Unicode:     containsFlag(flags, 'u'),
				UnicodeSets: containsFlag(flags, 'v'),
			})
		}
		if message != "" {
			report(node, message)
		}
	}

	return rule.Listeners{
		"CallExpression, NewExpression": check,
	}
}
