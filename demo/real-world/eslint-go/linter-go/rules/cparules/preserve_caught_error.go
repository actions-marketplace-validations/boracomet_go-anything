// Ports eslint/lib/rules/preserve-caught-error.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/source"
)

func init() {
	register("preserve-caught-error", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"requireCatchParameter": false, "errorClassNames": []}]`,
			Docs: rule.Docs{
				Description: "Disallow losing originally caught error when re-throwing custom errors",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/preserve-caught-error",
			},
			Schema: `[{"type": "object", "properties": {"requireCatchParameter": {"type": "boolean", "description": "Requires the catch blocks to always have the caught error parameter so it is not discarded."}, "errorClassNames": {"type": "array", "description": "Additional error class names to check for cause preservation.", "items": {"oneOf": [{"type": "string"}, {"type": "object", "required": ["name", "argumentPosition"], "properties": {"name": {"type": "string"}, "argumentPosition": {"type": "integer", "minimum": 1}}, "additionalProperties": false}]}, "uniqueItems": true}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"missingCause":           "There is no `cause` attached to the symptom error being thrown.",
				"incorrectCause":         "The symptom error is being thrown with an incorrect `cause`.",
				"includeCause":           "Include the original caught error as the `cause` of the symptom error.",
				"missingCatchErrorParam": "The caught error is not accessible because the catch clause lacks the error parameter. Start referencing the caught error using the catch parameter.",
				"partiallyLostError":     "Re-throws cannot preserve the caught error as a part of it is being lost due to destructuring.",
				"caughtErrorShadowed":    "The caught error is being attached as `cause`, but is shadowed by a closer scoped redeclaration.",
			},
			HasSuggestions: true,
		},
		Create: preserveCaughtErrorCreate,
	})
}

// builtInErrorTypes is BUILT_IN_ERROR_TYPES.
var builtInErrorTypes = map[string]bool{
	"Error": true, "EvalError": true, "RangeError": true, "ReferenceError": true,
	"SyntaxError": true, "TypeError": true, "URIError": true, "AggregateError": true,
}

// errorCause is getErrorCause's result: nil is null, unknown is UNKNOWN_CAUSE.
type errorCause struct {
	unknown             bool
	value               *ast.Node
	multipleDefinitions bool
}

// getErrorCause is getErrorCause.
func getErrorCause(throwStatement *ast.Node, optionsIndex int) *errorCause {
	throwExpression := throwStatement.Argument
	spreadExpressionIndex := -1
	for i, arg := range throwExpression.Arguments {
		if arg.Type == "SpreadElement" {
			spreadExpressionIndex = i
			break
		}
	}
	if spreadExpressionIndex >= 0 && spreadExpressionIndex <= optionsIndex {
		return &errorCause{unknown: true}
	}
	var errorOptions *ast.Node
	if optionsIndex >= 0 && optionsIndex < len(throwExpression.Arguments) {
		errorOptions = throwExpression.Arguments[optionsIndex]
	}
	if errorOptions != nil {
		if errorOptions.Type == "ObjectExpression" {
			for _, prop := range errorOptions.Properties {
				if prop.Type == "SpreadElement" {
					return &errorCause{unknown: true}
				}
			}
			var causeProperties []*ast.Node
			for _, prop := range errorOptions.Properties {
				if name, ok := getStaticPropertyName(prop); ok && name == "cause" {
					causeProperties = append(causeProperties, prop)
				}
			}
			if len(causeProperties) == 0 {
				return nil
			}
			return &errorCause{
				value:               causeProperties[len(causeProperties)-1].Value,
				multipleDefinitions: len(causeProperties) > 1,
			}
		}
		return &errorCause{unknown: true}
	}
	return nil
}

// findParentCatch is findParentCatch.
func findParentCatch(node *ast.Node) *ast.Node {
	cur := node
	for cur != nil && cur.Type != "CatchClause" {
		switch cur.Type {
		case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression", "StaticBlock":
			return nil
		}
		cur = cur.Parent
	}
	return cur
}

func preserveCaughtErrorCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	requireCatchParameter := jsval.Truthy(opts.Value("requireCatchParameter"))
	errorClassNames, _ := opts.Value("errorClassNames").([]any)

	errorClassNamesMap := map[string]int{}
	for _, item := range errorClassNames {
		switch x := item.(type) {
		case string:
			errorClassNamesMap[x] = 2
		case *jsval.Object:
			name, _ := x.Value("name").(string)
			pos, _ := x.Value("argumentPosition").(float64)
			if pos != float64(int(pos)) {
				rule.Bail("preserve-caught-error: argumentPosition %v", pos)
			}
			errorClassNamesMap[name] = int(pos)
		default:
			rule.Bail("preserve-caught-error: errorClassNames item %T", item)
		}
	}

	isBuiltInGlobalError := func(callee *ast.Node) bool {
		return callee.Type == "Identifier" && builtInErrorTypes[callee.Name] && sourceCode.IsGlobalReference(callee)
	}
	isThrowingNewError := func(throwStatement *ast.Node) bool {
		arg := throwStatement.Argument
		if !(arg.Type == "NewExpression" || arg.Type == "CallExpression") {
			return false
		}
		callee := arg.Callee
		if isBuiltInGlobalError(callee) {
			return true
		}
		target := callee
		if callee.Type == "MemberExpression" && !callee.Computed {
			target = callee.Property
		}
		if target.Type != "Identifier" {
			return false
		}
		_, ok := errorClassNamesMap[target.Name]
		return ok
	}
	insertCauseIntoOptions := func(f *rule.Fixer, optionsNode *ast.Node, caughtErrorName string) rule.Fix {
		properties := optionsNode.Properties
		if len(properties) == 0 {
			return f.InsertTextAfter(sourceCode.GetFirstToken(optionsNode), "cause: "+caughtErrorName)
		}
		return f.InsertTextAfter(properties[len(properties)-1], ", cause: "+caughtErrorName)
	}
	findInsertionTokenAfterParens := func(firstToken, lastToken *ast.Token) *ast.Token {
		lastIndex := lastToken.Range[1]
		token := firstToken
		nextToken := mustToken(sourceCode.GetTokenAfter(token))
		for nextToken.Range[1] <= lastIndex && isClosingParenToken(nextToken) {
			token = nextToken
			nextToken = mustToken(sourceCode.GetTokenAfter(token))
		}
		return token
	}
	addArgumentsToEmptyCall := func(f *rule.Fixer, throwExpression *ast.Node, text string) rule.Fix {
		callClosingParenToken := sourceCode.GetLastToken(throwExpression)
		lastCalleeToken := sourceCode.GetLastToken(throwExpression.Callee)
		parenToken := sourceCode.GetFirstTokenBetween(lastCalleeToken, callClosingParenToken, source.Filter(isOpeningParenToken))
		if parenToken != nil {
			return f.InsertTextAfter(parenToken, text)
		}
		insertionToken := findInsertionTokenAfterParens(lastCalleeToken, callClosingParenToken)
		return f.InsertTextAfter(insertionToken, "("+text+")")
	}
	appendArguments := func(f *rule.Fixer, throwExpression *ast.Node, text string) rule.Fix {
		lastArgument := throwExpression.Arguments[len(throwExpression.Arguments)-1]
		lastArgumentToken := sourceCode.GetLastToken(lastArgument)
		lastTokenBeforeArgListParen := mustToken(sourceCode.GetLastToken(throwExpression, source.Skip(1)))
		insertionToken := findInsertionTokenAfterParens(lastArgumentToken, lastTokenBeforeArgListParen)
		return f.InsertTextAfter(insertionToken, text)
	}

	return rule.Listeners{
		"ThrowStatement": func(node *ast.Node) {
			parentCatch := findParentCatch(node)
			throwStatement := node
			if parentCatch == nil || !isThrowingNewError(throwStatement) {
				return
			}
			if parentCatch.Param != nil && parentCatch.Param.Type != "Identifier" {
				ctx.Report(rule.Descriptor{MessageID: "partiallyLostError", Node: parentCatch})
				return
			}
			caughtError := parentCatch.Param
			if caughtError == nil {
				if requireCatchParameter {
					ctx.Report(rule.Descriptor{Node: throwStatement, MessageID: "missingCatchErrorParam"})
				}
				return
			}

			callee := throwStatement.Argument.Callee
			var errorClassName string
			if callee.Type == "Identifier" {
				errorClassName = callee.Name
			} else {
				errorClassName = callee.Property.Name
			}
			builtInGlobalError := isBuiltInGlobalError(callee)
			var optionsIndex int
			if builtInGlobalError {
				optionsIndex = 1
				if errorClassName == "AggregateError" {
					optionsIndex = 2
				}
			} else {
				optionsIndex = errorClassNamesMap[errorClassName] - 1
			}

			errorCauseInfo := getErrorCause(throwStatement, optionsIndex)
			if errorCauseInfo != nil && errorCauseInfo.unknown {
				return
			}
			name := caughtError.Name

			if errorCauseInfo == nil {
				ctx.Report(rule.Descriptor{
					MessageID: "missingCause",
					Node:      throwStatement,
					Suggest: []rule.Suggestion{{
						MessageID: "includeCause",
						Fix: func(f *rule.Fixer) []rule.Fix {
							throwExpression := throwStatement.Argument
							args := throwExpression.Arguments
							arg := func(i int) *ast.Node {
								if i >= 0 && i < len(args) {
									return args[i]
								}
								return nil
							}
							fixExistingOptions := func(optionsArg *ast.Node) []rule.Fix {
								if optionsArg.Type == "ObjectExpression" {
									return rule.One(insertCauseIntoOptions(f, optionsArg, name))
								}
								return nil
							}
							if builtInGlobalError && errorClassName == "AggregateError" {
								errorsArg, messageArg, optionsArg := arg(0), arg(1), arg(2)
								if errorsArg == nil {
									return rule.One(addArgumentsToEmptyCall(f, throwExpression, `[], "", { cause: `+name+` }`))
								}
								if messageArg == nil {
									return rule.One(appendArguments(f, throwExpression, `, "", { cause: `+name+` }`))
								}
								if optionsArg == nil {
									return rule.One(appendArguments(f, throwExpression, `, { cause: `+name+` }`))
								}
								return fixExistingOptions(optionsArg)
							}
							if builtInGlobalError {
								messageArg, optionsArg := arg(0), arg(1)
								if messageArg == nil {
									return rule.One(addArgumentsToEmptyCall(f, throwExpression, `"", { cause: `+name+` }`))
								}
								if optionsArg == nil {
									return rule.One(appendArguments(f, throwExpression, `, { cause: `+name+` }`))
								}
								return fixExistingOptions(optionsArg)
							}
							optionsArg := arg(optionsIndex)
							if len(args) < optionsIndex {
								return nil
							}
							if optionsArg == nil {
								if len(args) > 0 {
									return rule.One(appendArguments(f, throwExpression, `, { cause: `+name+` }`))
								}
								return rule.One(addArgumentsToEmptyCall(f, throwExpression, `{ cause: `+name+` }`))
							}
							return fixExistingOptions(optionsArg)
						},
					}},
				})
				return
			}

			thrownErrorCause := errorCauseInfo.value
			if !(thrownErrorCause.Type == "Identifier" && thrownErrorCause.Name == name) {
				var suggest []rule.Suggestion
				if !errorCauseInfo.multipleDefinitions {
					suggest = []rule.Suggestion{{
						MessageID: "includeCause",
						Fix: func(f *rule.Fixer) []rule.Fix {
							p := thrownErrorCause.Parent
							if p.Method || p.Shorthand || p.Kind != "init" {
								return rule.One(f.ReplaceText(p, "cause: "+name))
							}
							return rule.One(f.ReplaceText(thrownErrorCause, name))
						},
					}}
				}
				ctx.Report(rule.Descriptor{MessageID: "incorrectCause", Node: thrownErrorCause, Suggest: suggest})
				return
			}

			sc := sourceCode.GetScope(throwStatement)
			for sc != nil {
				if sc.Set[name] != nil {
					break
				}
				sc = sc.Upper
			}
			if sc == nil || sc.Block != parentCatch {
				ctx.Report(rule.Descriptor{MessageID: "caughtErrorShadowed", Node: throwStatement})
			}
		},
	}
}
