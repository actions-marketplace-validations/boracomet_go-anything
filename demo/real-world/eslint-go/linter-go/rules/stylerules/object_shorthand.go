// Ports eslint/lib/rules/object-shorthand.js (ESLint 10.15.0), with containsLetter from
// utils/string-utils.js.

package stylerules

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("object-shorthand", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Require or disallow method and property shorthand syntax for object literals",
				URL:         "https://eslint.org/docs/latest/rules/object-shorthand",
			},
			Fixable: "code",
			Schema: `{"anyOf": [
				{"type": "array", "items": [{"enum": ["always", "methods", "properties", "never", "consistent", "consistent-as-needed"]}], "minItems": 0, "maxItems": 1},
				{"type": "array", "items": [
					{"enum": ["always", "methods", "properties"]},
					{"type": "object", "properties": {"avoidQuotes": {"type": "boolean"}}, "additionalProperties": false}
				], "minItems": 0, "maxItems": 2},
				{"type": "array", "items": [
					{"enum": ["always", "methods"]},
					{"type": "object", "properties": {
						"ignoreConstructors": {"type": "boolean"},
						"methodsIgnorePattern": {"type": "string"},
						"avoidQuotes": {"type": "boolean"},
						"avoidExplicitReturnArrows": {"type": "boolean"}
					}, "additionalProperties": false}
				], "minItems": 0, "maxItems": 2}
			]}`,
			DefaultOptions: `["always"]`,
			Messages: map[string]string{
				"expectedAllPropertiesShorthanded": "Expected shorthand for all properties.",
				"expectedLiteralMethodLongform":    "Expected longform method syntax for string literal keys.",
				"expectedPropertyShorthand":        "Expected property shorthand.",
				"expectedPropertyLongform":         "Expected longform property syntax.",
				"expectedMethodShorthand":          "Expected method shorthand.",
				"expectedMethodLongform":           "Expected longform method syntax.",
				"unexpectedMix":                    "Unexpected mix of shorthand and non-shorthand properties.",
			},
		},
		Create: objectShorthandCreate,
	})
}

// osIsConstructor is isConstructor: the first character that is not `_`, `$` or a digit
// (IDENTIFIER_PREFIX_END_REGEX = /[^_$0-9]/u) is a letter equal to its toUpperCase().
func osIsConstructor(name string) bool {
	i := strings.IndexFunc(name, func(r rune) bool { return !(r == '_' || r == '$' || (r >= '0' && r <= '9')) })
	if i < 0 {
		return false
	}
	r, _ := utf8.DecodeRuneInString(name[i:])
	if r == utf8.RuneError {
		rule.Bail("object-shorthand: property name with a lone surrogate")
	}
	if r < 0x80 {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
		return r >= 'A' && r <= 'Z'
	}
	// containsLetter is /\p{L}/u.
	if !unicode.IsLetter(r) {
		return false
	}
	// toUpperCase uses the full case mappings (SpecialCasing.txt); Go's unicode.ToUpper has
	// only the simple ones. The letters with an unconditional special upper case mapping
	// differ; they bail.
	switch {
	case r == 0xDF, r == 0x130, r == 0x149, r == 0x1F0, r == 0x390, r == 0x3B0, r == 0x587,
		r >= 0x1E96 && r <= 0x1E9A, r >= 0x1F50 && r <= 0x1FFF, r >= 0xFB00 && r <= 0xFB17:
		rule.Bail("object-shorthand: toUpperCase of %U", r)
	}
	return unicode.ToUpper(r) == r
}

func osCanHaveShorthand(p *ast.Node) bool {
	return p.Kind != "set" && p.Kind != "get" && p.Type != "SpreadElement" &&
		p.Type != "SpreadProperty" && p.Type != "ExperimentalSpreadProperty"
}

func osIsStringLiteral(node *ast.Node) bool {
	return node.Type == "Literal" && node.LitKind == ast.LitString
}

func osIsProtoKey(p *ast.Node) bool {
	if p.Computed {
		return false
	}
	name, ok := getStaticPropertyName(p)
	return ok && name == "__proto__"
}

func osIsShorthand(p *ast.Node) bool { return p.Shorthand || p.Method }

func osGetContainingObjectMethod(node *ast.Node, sc *source.SourceCode) *ast.Node {
	for s := sc.GetScope(node).VariableScope; s != nil; {
		if s.Type == "class-field-initializer" || s.Type == "class-static-block" {
			return nil
		}
		fn := s.Block
		if fn.Type == "FunctionExpression" || fn.Type == "FunctionDeclaration" {
			if fn.Parent.Type == "Property" && fn.Parent.Method {
				return fn.Parent
			}
			return nil
		}
		if s.Upper == nil {
			break
		}
		s = s.Upper.VariableScope
	}
	return nil
}

func osIsRedundant(p *ast.Node) bool {
	value := p.Value
	if osIsProtoKey(p) {
		return false
	}
	if value.Type == "FunctionExpression" {
		return value.ID == nil
	}
	if value.Type == "Identifier" {
		name, ok := getStaticPropertyName(p)
		return ok && name == value.Name
	}
	return false
}

// osIsJSDocTypeComment is JSDOC_COMMENT_REGEX (/^\s*\*/u) and includes("@type").
func osIsJSDocTypeComment(value string) bool {
	return strings.HasPrefix(strings.TrimLeftFunc(value, jsval.IsJSSpace), "*") && strings.Contains(value, "@type")
}

func objectShorthandCreate(ctx *rule.Context) rule.Listeners {
	apply := ctx.Option(0)
	applyToMethods := apply == "methods" || apply == "always"
	applyToProps := apply == "properties" || apply == "always"
	applyNever := apply == "never"
	applyConsistent := apply == "consistent"
	applyConsistentAsNeeded := apply == "consistent-as-needed"

	params, _ := ctx.Option(1).(*jsval.Object)
	ignoreConstructors := jsval.Truthy(params.Value("ignoreConstructors"))
	var methodsIgnorePattern *jsRegExp
	if p := params.Value("methodsIgnorePattern"); jsval.Truthy(p) {
		methodsIgnorePattern = newJSRegExpU(jsval.ToString(p))
	}
	avoidQuotes := jsval.Truthy(params.Value("avoidQuotes"))
	avoidExplicitReturnArrows := jsval.Truthy(params.Value("avoidExplicitReturnArrows"))
	sourceCode := ctx.SourceCode

	checkConsistency := func(node *ast.Node, checkRedundancy bool) {
		var properties []*ast.Node
		for _, p := range node.Properties {
			if osCanHaveShorthand(p) {
				properties = append(properties, p)
			}
		}
		if len(properties) == 0 {
			return
		}
		shorthand := 0
		for _, p := range properties {
			if osIsShorthand(p) {
				shorthand++
			}
		}
		if shorthand == len(properties) {
			return
		}
		if shorthand > 0 {
			ctx.Report(rule.Descriptor{Node: node, MessageID: "unexpectedMix"})
		} else if checkRedundancy {
			for _, p := range properties {
				if !osIsRedundant(p) {
					return
				}
			}
			ctx.Report(rule.Descriptor{Node: node, MessageID: "expectedAllPropertiesShorthanded"})
		}
	}

	makeFunctionShorthand := func(f *rule.Fixer, node *ast.Node) []rule.Fix {
		var firstKeyToken, lastKeyToken *ast.Token
		if node.Computed {
			firstKeyToken = sourceCode.GetFirstToken(node, source.Filter(isOpeningBracketToken))
			lastKeyToken = sourceCode.GetFirstTokenBetween(node.Key, node.Value, source.Filter(isClosingBracketToken))
		} else {
			firstKeyToken = sourceCode.GetFirstToken(node.Key)
			lastKeyToken = sourceCode.GetLastToken(node.Key)
		}
		keyText := sourceCode.Slice(firstKeyToken.Range[0], lastKeyToken.Range[1])
		keyPrefix := ""
		if sourceCode.CommentsExistBetween(lastKeyToken, node.Value) {
			return nil
		}
		if node.Value.Async {
			keyPrefix += "async "
		}
		if node.Value.Generator {
			keyPrefix += "*"
		}
		fixRange := [2]int{firstKeyToken.Range[0], node.Range[1]}
		methodPrefix := keyPrefix + keyText

		if node.Value.Type == "FunctionExpression" {
			var functionToken *ast.Token
			for _, t := range sourceCode.GetTokens(node.Value) {
				if t.Type == "Keyword" && t.Value == "function" {
					functionToken = t
					break
				}
			}
			tokenBeforeParams := functionToken
			if node.Value.Generator {
				tokenBeforeParams = sourceCode.GetTokenAfter(functionToken)
			}
			return rule.One(f.ReplaceTextRange(fixRange, methodPrefix+sourceCode.Slice(tokenBeforeParams.Range[1], node.Value.Range[1])))
		}

		arrowToken := sourceCode.GetTokenBefore(node.Value.Body, source.Filter(isArrowToken))
		fnBody := sourceCode.Slice(arrowToken.Range[1], node.Value.Range[1])
		skip := 0
		if node.Value.Async {
			skip = 1
		}
		firstValueToken := sourceCode.GetFirstToken(node.Value, source.Skip(skip))
		sliceStart := firstValueToken.Range[0]
		sliceEnd := sourceCode.GetTokenBefore(arrowToken).Range[1]
		shouldAddParens := len(node.Value.Params) == 1 && node.Value.Params[0].Range[0] == sliceStart
		oldParamText := sourceCode.Slice(sliceStart, sliceEnd)
		newParamText := oldParamText
		if shouldAddParens {
			newParamText = "(" + oldParamText + ")"
		}
		return rule.One(f.ReplaceTextRange(fixRange, methodPrefix+newParamText+fnBody))
	}

	makeFunctionLongform := func(f *rule.Fixer, node *ast.Node) []rule.Fix {
		var firstKeyToken, lastKeyToken *ast.Token
		if node.Computed {
			for _, t := range sourceCode.GetTokens(node) {
				if t.Value == "[" {
					firstKeyToken = t
					break
				}
			}
			for _, t := range sourceCode.GetTokensBetween(node.Key, node.Value) {
				if t.Value == "]" {
					lastKeyToken = t
					break
				}
			}
		} else {
			firstKeyToken = sourceCode.GetFirstToken(node.Key)
			lastKeyToken = sourceCode.GetLastToken(node.Key)
		}
		keyText := sourceCode.Slice(firstKeyToken.Range[0], lastKeyToken.Range[1])
		functionHeader := "function"
		if node.Value.Async {
			functionHeader = "async " + functionHeader
		}
		if node.Value.Generator {
			functionHeader = functionHeader + "*"
		}
		return rule.One(f.ReplaceTextRange([2]int{node.Range[0], lastKeyToken.Range[1]}, keyText+": "+functionHeader))
	}

	// lexicalScopeStack[0] is the last element here.
	var lexicalScopeStack []map[*ast.Node]bool
	arrowsWithLexicalIdentifiers := map[*ast.Node]bool{}
	methodsWithSuper := map[*ast.Node]bool{}
	argumentsIdentifiers := map[*ast.Node]bool{}

	enterFunction := func(node *ast.Node) {
		lexicalScopeStack = append(lexicalScopeStack, map[*ast.Node]bool{})
		for _, v := range sourceCode.GetScope(node).Variables {
			if v.Name != "arguments" {
				continue
			}
			for _, ref := range v.References {
				argumentsIdentifiers[ref.Identifier] = true
			}
		}
	}
	exitFunction := func(*ast.Node) { lexicalScopeStack = lexicalScopeStack[:len(lexicalScopeStack)-1] }
	reportLexicalIdentifier := func() {
		for arrow := range lexicalScopeStack[len(lexicalScopeStack)-1] {
			arrowsWithLexicalIdentifiers[arrow] = true
		}
	}

	propertyExit := func(node *ast.Node) {
		isConciseProperty := node.Method || node.Shorthand
		if node.Parent.Type == "ObjectPattern" {
			return
		}
		if node.Kind == "get" || node.Kind == "set" {
			return
		}
		if osIsProtoKey(node) {
			return
		}
		if node.Computed && node.Value.Type != "FunctionExpression" && node.Value.Type != "ArrowFunctionExpression" {
			return
		}

		if isConciseProperty {
			if node.Method && !methodsWithSuper[node] && (applyNever || (avoidQuotes && osIsStringLiteral(node.Key))) {
				messageID := "expectedLiteralMethodLongform"
				if applyNever {
					messageID = "expectedMethodLongform"
				}
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: messageID,
					Fix:       func(f *rule.Fixer) []rule.Fix { return makeFunctionLongform(f, node) },
				})
			} else if applyNever && !node.Method {
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "expectedPropertyLongform",
					Fix: func(f *rule.Fixer) []rule.Fix {
						return rule.One(f.InsertTextAfter(node.Key, ": "+node.Key.Name))
					},
				})
			}
		} else if applyToMethods && node.Value.ID == nil &&
			(node.Value.Type == "FunctionExpression" || node.Value.Type == "ArrowFunctionExpression") {
			propertyName, hasName := getStaticPropertyName(node)
			if ignoreConstructors && hasName && osIsConstructor(propertyName) {
				return
			}
			if methodsIgnorePattern != nil && hasName && methodsIgnorePattern.test(propertyName) {
				return
			}
			if avoidQuotes && osIsStringLiteral(node.Key) {
				return
			}
			if node.Value.Type == "FunctionExpression" ||
				(node.Value.Type == "ArrowFunctionExpression" && node.Value.Body.Type == "BlockStatement" &&
					avoidExplicitReturnArrows && !arrowsWithLexicalIdentifiers[node.Value]) {
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "expectedMethodShorthand",
					Fix:       func(f *rule.Fixer) []rule.Fix { return makeFunctionShorthand(f, node) },
				})
			}
		} else if node.Value.Type == "Identifier" && node.Key.Type == "Identifier" && node.Key.Name == node.Value.Name && applyToProps {
			for _, c := range sourceCode.GetCommentsInside(node) {
				if c.Type == "Block" && osIsJSDocTypeComment(c.Value) {
					return
				}
			}
			ctx.Report(rule.Descriptor{
				Node:      node,
				MessageID: "expectedPropertyShorthand",
				Fix: func(f *rule.Fixer) []rule.Fix {
					if len(sourceCode.GetCommentsInside(node)) > 0 {
						return nil
					}
					return rule.One(f.ReplaceText(node, node.Value.Name))
				},
			})
		} else if node.Value.Type == "Identifier" && node.Key.Type == "Literal" && node.Key.LitKind == ast.LitString &&
			node.Key.Str == node.Value.Name && applyToProps {
			if avoidQuotes {
				return
			}
			for _, c := range sourceCode.GetCommentsInside(node) {
				if c.Type == "Block" && strings.HasPrefix(c.Value, "*") && strings.Contains(c.Value, "@type") {
					return
				}
			}
			ctx.Report(rule.Descriptor{
				Node:      node,
				MessageID: "expectedPropertyShorthand",
				Fix: func(f *rule.Fixer) []rule.Fix {
					if len(sourceCode.GetCommentsInside(node)) > 0 {
						return nil
					}
					return rule.One(f.ReplaceText(node, node.Value.Name))
				},
			})
		}
	}

	return rule.Listeners{
		"Program":                  enterFunction,
		"FunctionDeclaration":      enterFunction,
		"FunctionExpression":       enterFunction,
		"Program:exit":             exitFunction,
		"FunctionDeclaration:exit": exitFunction,
		"FunctionExpression:exit":  exitFunction,
		"ArrowFunctionExpression": func(node *ast.Node) {
			lexicalScopeStack[len(lexicalScopeStack)-1][node] = true
		},
		"ArrowFunctionExpression:exit": func(node *ast.Node) {
			delete(lexicalScopeStack[len(lexicalScopeStack)-1], node)
		},
		"ThisExpression": func(*ast.Node) { reportLexicalIdentifier() },
		"Super": func(node *ast.Node) {
			reportLexicalIdentifier()
			if method := osGetContainingObjectMethod(node, sourceCode); method != nil {
				methodsWithSuper[method] = true
			}
		},
		"MetaProperty": func(node *ast.Node) {
			if node.Meta.Name == "new" && node.Property.Name == "target" {
				reportLexicalIdentifier()
			}
		},
		"Identifier": func(node *ast.Node) {
			if argumentsIdentifiers[node] {
				reportLexicalIdentifier()
			}
		},
		"ObjectExpression": func(node *ast.Node) {
			if applyConsistent {
				checkConsistency(node, false)
			} else if applyConsistentAsNeeded {
				checkConsistency(node, true)
			}
		},
		"Property:exit": propertyExit,
	}
}
