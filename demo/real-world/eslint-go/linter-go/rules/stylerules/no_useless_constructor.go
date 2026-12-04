// Ports eslint/lib/rules/no-useless-constructor.js (ESLint 10.15.0). The TypeScript-only
// parts (decorators, TSParameterProperty, accessibility) never match an espree tree.

package stylerules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-useless-constructor", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow unnecessary constructors",
				URL:         "https://eslint.org/docs/latest/rules/no-useless-constructor",
			},
			HasSuggestions: true,
			Schema:         `[]`,
			Messages: map[string]string{
				"noUselessConstructor": "Useless constructor.",
				"removeConstructor":    "Remove the constructor.",
			},
		},
		Create: noUselessConstructorCreate,
	})
}

func nucIsSingleSuperCall(body []*ast.Node) bool {
	return len(body) == 1 && body[0].Type == "ExpressionStatement" &&
		body[0].Expression.Type == "CallExpression" && body[0].Expression.Callee.Type == "Super"
}

func nucIsSimple(node *ast.Node) bool { return node.Type == "Identifier" || node.Type == "RestElement" }

func nucIsSpreadArguments(superArgs []*ast.Node) bool {
	return len(superArgs) == 1 && superArgs[0].Type == "SpreadElement" &&
		superArgs[0].Argument.Type == "Identifier" && superArgs[0].Argument.Name == "arguments"
}

func nucIsValidIdentifierPair(ctorParam, superArg *ast.Node) bool {
	return ctorParam.Type == "Identifier" && superArg.Type == "Identifier" && ctorParam.Name == superArg.Name
}

func nucIsValidRestSpreadPair(ctorParam, superArg *ast.Node) bool {
	return ctorParam.Type == "RestElement" && superArg.Type == "SpreadElement" &&
		nucIsValidIdentifierPair(ctorParam.Argument, superArg.Argument)
}

func nucIsPassingThrough(ctorParams, superArgs []*ast.Node) bool {
	if len(ctorParams) != len(superArgs) {
		return false
	}
	for i := range ctorParams {
		if !nucIsValidIdentifierPair(ctorParams[i], superArgs[i]) && !nucIsValidRestSpreadPair(ctorParams[i], superArgs[i]) {
			return false
		}
	}
	return true
}

func nucIsRedundantSuperCall(body, ctorParams []*ast.Node) bool {
	if !nucIsSingleSuperCall(body) {
		return false
	}
	for _, p := range ctorParams {
		if !nucIsSimple(p) {
			return false
		}
	}
	args := body[0].Expression.Arguments
	return nucIsSpreadArguments(args) || nucIsPassingThrough(ctorParams, args)
}

func noUselessConstructorCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	return rule.Listeners{
		"MethodDefinition": func(node *ast.Node) {
			if node.Kind != "constructor" || node.Value.Type != "FunctionExpression" {
				return
			}
			if node.Value.Body == nil {
				return
			}
			body := node.Value.Body.BodyList
			ctorParams := node.Value.Params
			superClass := node.Parent.Parent.SuperClass
			parenToken := sourceCode.GetFirstToken(node, source.Filter(isOpeningParenToken))
			loc := ast.SourceLocation{Start: node.Loc.Start, End: sourceCode.GetTokenBefore(parenToken).Loc.End}
			useless := len(body) == 0
			if superClass != nil {
				useless = nucIsRedundantSuperCall(body, ctorParams)
			}
			if useless {
				ctx.Report(rule.Descriptor{
					Loc:       &loc,
					MessageID: "noUselessConstructor",
					Suggest: []rule.Suggestion{{
						MessageID: "removeConstructor",
						Fix: func(f *rule.Fixer) []rule.Fix {
							nextToken := sourceCode.GetTokenAfter(node)
							addSemiColon := canContinueExpressionInClassBody(nextToken) && needsPrecedingSemicolon(sourceCode, node)
							text := ""
							if addSemiColon {
								text = ";"
							}
							return rule.One(f.ReplaceText(node, text))
						},
					}},
				})
			}
		},
	}
}
