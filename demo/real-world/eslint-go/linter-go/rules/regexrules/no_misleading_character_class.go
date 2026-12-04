// Ports eslint/lib/rules/no-misleading-character-class.js (ESLint 10.15.0).

package regexrules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/jsval"
	"eslintgo/regexpp"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

type character = *regexpp.Node

// iterateCharacterSequence returns the character sequences of the given class elements
// (CharacterClassRange syntax can steal a part of a sequence; this restores it).
func iterateCharacterSequence(nodes []*regexpp.Node) [][]character {
	var out [][]character
	var seq []character
	for _, node := range nodes {
		switch node.Type {
		case "Character":
			seq = append(seq, node)
		case "CharacterClassRange":
			seq = append(seq, node.MinChar)
			out = append(out, seq)
			seq = []character{node.MaxChar}
		case "CharacterSet", "CharacterClass", "ClassStringDisjunction", "ExpressionCharacterClass":
			if len(seq) > 0 {
				out = append(out, seq)
				seq = nil
			}
		}
	}
	if len(seq) > 0 {
		out = append(out, seq)
	}
	return out
}

// isUnicodeCodePointEscape is /^\\u\{[\da-f]+\}$/iu.test(char.raw).
func isUnicodeCodePointEscape(char character) bool {
	r := char.Raw
	if len(r) < 5 || r[0] != '\\' || (r[1] != 'u' && r[1] != 'U') || r[2] != '{' || r[len(r)-1] != '}' {
		return false
	}
	for i := 3; i < len(r)-1; i++ {
		if !isHexDigit(uint16(r[i])) {
			return false
		}
	}
	return true
}

func charAt(chars []character, i int) character {
	if i < 0 || i >= len(chars) {
		return nil
	}
	return chars[i]
}

var misleadingKinds = []string{
	"surrogatePairWithoutUFlag",
	"surrogatePair",
	"combiningClass",
	"emojiModifier",
	"regionalIndicatorSymbol",
	"zwj",
}

// findCharacterSequences runs findCharacterSequences[kind](chars, unfilteredChars).
func findCharacterSequences(kind string, chars, unfilteredChars []character) [][]character {
	var out [][]character
	switch kind {
	case "surrogatePairWithoutUFlag":
		for index, char := range chars {
			previous := charAt(chars, index-1)
			if previous != nil && char != nil && isSurrogatePair(previous.Value, char.Value) &&
				!isUnicodeCodePointEscape(previous) && !isUnicodeCodePointEscape(char) {
				out = append(out, []character{previous, char})
			}
		}
	case "surrogatePair":
		for index, char := range chars {
			previous := charAt(chars, index-1)
			if previous != nil && char != nil && isSurrogatePair(previous.Value, char.Value) &&
				(isUnicodeCodePointEscape(previous) || isUnicodeCodePointEscape(char)) {
				out = append(out, []character{previous, char})
			}
		}
	case "combiningClass":
		for index, char := range chars {
			previous := charAt(unfilteredChars, index-1)
			if previous != nil && char != nil && isCombiningCharacter(char.Value) && !isCombiningCharacter(previous.Value) {
				out = append(out, []character{previous, char})
			}
		}
	case "emojiModifier":
		for index, char := range chars {
			previous := charAt(chars, index-1)
			if previous != nil && char != nil && isEmojiModifier(char.Value) && !isEmojiModifier(previous.Value) {
				out = append(out, []character{previous, char})
			}
		}
	case "regionalIndicatorSymbol":
		for index, char := range chars {
			previous := charAt(chars, index-1)
			if previous != nil && char != nil && isRegionalIndicatorSymbol(char.Value) && isRegionalIndicatorSymbol(previous.Value) {
				out = append(out, []character{previous, char})
			}
		}
	case "zwj":
		var sequence []character
		for index, char := range chars {
			previous := charAt(chars, index-1)
			next := charAt(chars, index+1)
			if previous != nil && char != nil && next != nil &&
				char.Value == 0x200d && previous.Value != 0x200d && next.Value != 0x200d {
				if sequence != nil {
					if sequence[len(sequence)-1] == previous {
						sequence = append(sequence, char, next)
					} else {
						out = append(out, sequence)
						sequence = append([]character(nil), chars[index-1:index+2]...)
					}
				} else {
					sequence = append([]character(nil), chars[index-1:index+2]...)
				}
			}
		}
		if sequence != nil {
			out = append(out, sequence)
		}
	}
	return out
}

// checkForAcceptableEscape checks whether a character is represented as an acceptable escape
// sequence: /(?<=^\\+).$/su.exec(charSource)?.[0] !== String.fromCodePoint(char.value).
func checkForAcceptableEscape(char character, charSource []uint16) bool {
	if len(charSource) == 0 || charSource[0] != '\\' {
		return false
	}
	// the last code point (s flag: any; u flag: a pair counts as one)
	n := len(charSource)
	lastStart := n - 1
	if n >= 2 && charSource[n-1] >= 0xDC00 && charSource[n-1] <= 0xDFFF && charSource[n-2] >= 0xD800 && charSource[n-2] <= 0xDBFF {
		lastStart = n - 2
	}
	if lastStart < 1 {
		return true // no match: undefined !== ...
	}
	for _, c := range charSource[:lastStart] {
		if c != '\\' {
			return true
		}
	}
	return !unitsEqual(charSource[lastStart:], fromCodePoint(char.Value))
}

func checkForAcceptableEscapeInString(char character, nodeSource []uint16, codeUnits []codeUnit) bool {
	firstIndex := char.Start
	lastIndex := char.End - 1
	if firstIndex < 0 || lastIndex >= len(codeUnits) || lastIndex < 0 {
		rule.Bail("no-misleading-character-class: character outside the literal's code units")
	}
	start := codeUnits[firstIndex].start
	end := codeUnits[lastIndex].end()
	return checkForAcceptableEscape(char, nodeSource[start:end])
}

func init() {
	rules.Register("no-misleading-character-class", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"allowEscape": false}]`,
			Docs: rule.Docs{
				Description: "Disallow characters which are made with multiple code points in character class syntax",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-misleading-character-class",
			},
			HasSuggestions: true,
			Schema: `[
				{
					"type": "object",
					"properties": {
						"allowEscape": {"type": "boolean"}
					},
					"additionalProperties": false
				}
			]`,
			Messages: map[string]string{
				"surrogatePairWithoutUFlag": "Unexpected surrogate pair in character class. Use 'u' flag.",
				"surrogatePair":             "Unexpected surrogate pair in character class.",
				"combiningClass":            "Unexpected combined character in character class.",
				"emojiModifier":             "Unexpected modified Emoji in character class.",
				"regionalIndicatorSymbol":   "Unexpected national flag in character class.",
				"zwj":                       "Unexpected joined character sequence in character class.",
				"suggestUnicodeFlag":        "Add unicode 'u' flag to regex.",
			},
		},
		Create: noMisleadingCharacterClassCreate,
	})
}

func noMisleadingCharacterClassCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	allowEscape := jsval.Truthy(opts.Value("allowEscape"))
	sourceCode := ctx.SourceCode
	parser := regexpp.NewParser(regexpp.Options{})
	checkedPatternNodes := map[*ast.Node]bool{}

	verify := func(node *ast.Node, pattern, flags string, unicodeFixer func(f *rule.Fixer) []rule.Fix) {
		patternNode, err := parser.ParsePattern(pattern, 0, -1, regexpp.PatternFlags{
			Unicode:     containsFlag(flags, 'u'),
			UnicodeSets: containsFlag(flags, 'v'),
		})
		if err != nil {
			// Ignore regular expressions with syntax errors
			return
		}

		var codeUnits []codeUnit
		codeUnitsSet := false
		stringCodeUnits := func() []codeUnit {
			if !codeUnitsSet {
				codeUnits = parseStringLiteral(ast.UTF16(node.Raw))
				codeUnitsSet = true
			}
			return codeUnits
		}
		templateCodeUnits := func(src []uint16) []codeUnit {
			if !codeUnitsSet {
				codeUnits = parseTemplateToken(src)
				codeUnitsSet = true
			}
			return codeUnits
		}

		isAcceptableEscapeSequence := func(char character) bool {
			if node.Type == "Literal" && node.Regex != nil {
				return checkForAcceptableEscape(char, ast.UTF16(char.Raw))
			}
			if node.Type == "Literal" && node.LitKind == ast.LitString {
				nodeSource := ast.UTF16(node.Raw)
				return checkForAcceptableEscapeInString(char, nodeSource, stringCodeUnits())
			}
			if isStaticTemplateLiteral(node) {
				nodeSource := ast.UTF16(sourceCode.GetText(node))
				return checkForAcceptableEscapeInString(char, nodeSource, templateCodeUnits(nodeSource))
			}
			return false
		}

		foundKindMatches := map[string][][]character{}
		var foundOrder []string

		regexpp.Visit(patternNode, &regexpp.VisitHandlers{
			OnCharacterClassEnter: func(ccNode *regexpp.Node) {
				for _, unfilteredChars := range iterateCharacterSequence(ccNode.Elements) {
					chars := unfilteredChars
					if allowEscape {
						// Replace escape sequences with null to avoid having them flagged.
						chars = make([]character, len(unfilteredChars))
						for i, char := range unfilteredChars {
							if !isAcceptableEscapeSequence(char) {
								chars[i] = char
							}
						}
					}
					for _, kind := range misleadingKinds {
						matches := findCharacterSequences(kind, chars, unfilteredChars)
						if _, ok := foundKindMatches[kind]; !ok {
							foundOrder = append(foundOrder, kind)
						}
						foundKindMatches[kind] = append(foundKindMatches[kind], matches...)
					}
				}
			},
		})

		getNodeReportLocations := func(matches [][]character) []ast.SourceLocation {
			if !isStaticTemplateLiteral(node) && node.Type != "Literal" {
				if len(matches) > 0 {
					return []ast.SourceLocation{node.Loc}
				}
				return nil
			}
			locs := make([]ast.SourceLocation, 0, len(matches))
			for _, chars := range matches {
				firstIndex := chars[0].Start
				lastIndex := chars[len(chars)-1].End - 1
				var start, end int
				switch {
				case node.Type == "TemplateLiteral":
					src := ast.UTF16(sourceCode.GetText(node))
					offset := node.Range[0]
					cu := templateCodeUnits(src)
					if firstIndex < 0 || lastIndex < 0 || firstIndex >= len(cu) || lastIndex >= len(cu) {
						rule.Bail("no-misleading-character-class: match outside the template's code units")
					}
					start = offset + cu[firstIndex].start
					end = offset + cu[lastIndex].end()
				case node.LitKind == ast.LitString:
					offset := node.Range[0]
					cu := stringCodeUnits()
					if firstIndex < 0 || lastIndex < 0 || firstIndex >= len(cu) || lastIndex >= len(cu) {
						rule.Bail("no-misleading-character-class: match outside the string's code units")
					}
					start = offset + cu[firstIndex].start
					end = offset + cu[lastIndex].end()
				default:
					// RegExp Literal
					offset := node.Range[0] + 1
					start = offset + firstIndex
					end = offset + lastIndex + 1
				}
				locs = append(locs, ast.SourceLocation{
					Start: sourceCode.GetLocFromIndex(start),
					End:   sourceCode.GetLocFromIndex(end),
				})
			}
			return locs
		}

		for _, kind := range foundOrder {
			matches := foundKindMatches[kind]
			var suggest []rule.Suggestion
			if kind == "surrogatePairWithoutUFlag" {
				suggest = []rule.Suggestion{{MessageID: "suggestUnicodeFlag", Fix: unicodeFixer}}
			}
			for _, loc := range getNodeReportLocations(matches) {
				loc := loc
				ctx.Report(rule.Descriptor{
					Node:      node,
					Loc:       &loc,
					MessageID: kind,
					Suggest:   suggest,
				})
			}
		}
	}

	return rule.Listeners{
		"Literal[regex]": func(node *ast.Node) {
			if checkedPatternNodes[node] {
				return
			}
			verify(node, node.Regex.Pattern, node.Regex.Flags, func(f *rule.Fixer) []rule.Fix {
				if !isValidWithUnicodeFlag(ctx.LanguageOptions.EcmaVersion, node.Regex.Pattern, "u") {
					return nil
				}
				return rule.One(f.InsertTextAfter(node, "u"))
			})
		},
		"Program": func(node *ast.Node) {
			scope := sourceCode.GetScope(node)
			tracker := eslintutils.NewReferenceTracker(scope, eslintutils.ReferenceTrackerOptions{})
			traceMap := &eslintutils.TraceMap{Props: map[string]*eslintutils.TraceMap{
				"RegExp": {Call: true, Construct: true},
			}}
			for _, ref := range tracker.IterateGlobalReferences(traceMap) {
				refNode := ref.Node
				var patternNode, flagsNode *ast.Node
				if len(refNode.Arguments) > 0 {
					patternNode = refNode.Arguments[0]
				}
				if len(refNode.Arguments) > 1 {
					flagsNode = refNode.Arguments[1]
				}

				// getStaticValueOrRegex(patternNode, scope)
				var regex *ast.Regex
				var value any
				if patternNode == nil {
					continue
				}
				if patternNode.Type == "Literal" && patternNode.Regex != nil {
					regex = patternNode.Regex
				} else {
					sv, err := eslintutils.GetStaticValue(patternNode, scope)
					if err != nil {
						rule.Bail("no-misleading-character-class: %v", err)
					}
					if sv == nil {
						continue
					}
					if _, isRegExp := sv.Value.(*eslintutils.RegExp); isRegExp {
						continue
					}
					value = sv.Value
				}

				var pattern, flags string
				toString := func(v any) string {
					s, ok, err := eslintutils.ValueToString(v)
					if err != nil {
						rule.Bail("no-misleading-character-class: %v", err)
					}
					if !ok {
						rule.Bail("no-misleading-character-class: String() of the pattern throws")
					}
					return s
				}
				if flagsNode != nil {
					if regex != nil {
						pattern = regex.Pattern
						checkedPatternNodes[patternNode] = true
					} else {
						pattern = toString(value)
					}
					s, ok, err := eslintutils.GetStringIfConstant(flagsNode, scope)
					if err != nil {
						rule.Bail("no-misleading-character-class: %v", err)
					}
					if !ok {
						continue
					}
					flags = s
				} else {
					if regex != nil {
						continue
					}
					pattern = toString(value)
					flags = ""
				}

				verify(patternNode, pattern, flags, func(f *rule.Fixer) []rule.Fix {
					if !isValidWithUnicodeFlag(ctx.LanguageOptions.EcmaVersion, pattern, "u") {
						return nil
					}
					if len(refNode.Arguments) == 1 {
						penultimateToken := sourceCode.GetLastToken(refNode, source.Skip(1)) // skip closing parenthesis
						if eslintutils.IsCommaToken(penultimateToken) {
							return rule.One(f.InsertTextAfter(penultimateToken, ` "u",`))
						}
						return rule.One(f.InsertTextAfter(penultimateToken, `, "u"`))
					}
					if isStringLiteral(flagsNode) || flagsNode.Type == "TemplateLiteral" {
						return rule.One(f.InsertTextAfterRange([2]int{flagsNode.Range[0], flagsNode.Range[1] - 1}, "u"))
					}
					return nil
				})
			}
		},
	}
}
