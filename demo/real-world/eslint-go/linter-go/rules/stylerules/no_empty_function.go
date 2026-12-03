// Ports eslint/lib/rules/no-empty-function.js (ESLint 10.15.0). The TypeScript-only parts
// (accessibility, decorators, override, TSParameterProperty) never match an espree tree.

package stylerules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("no-empty-function", &rule.Rule{
		Meta: rule.Meta{
			HasSuggestions: true,
			Type:           "suggestion",
			DefaultOptions: `[{"allow": []}]`,
			Docs: rule.Docs{
				Description: "Disallow empty functions",
				URL:         "https://eslint.org/docs/latest/rules/no-empty-function",
			},
			Schema: `[{"type": "object", "properties": {
				"allow": {"type": "array", "items": {"enum": ["functions", "arrowFunctions", "generatorFunctions", "methods", "generatorMethods", "getters", "setters", "constructors", "asyncFunctions", "asyncMethods", "privateConstructors", "protectedConstructors", "decoratedFunctions", "overrideMethods"]}, "uniqueItems": true}
			}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"unexpected":     "Unexpected empty {{name}}.",
				"suggestComment": "Add comment inside empty {{name}}.",
			},
		},
		Create: noEmptyFunctionCreate,
	})
}

func nefGetKind(node *ast.Node) string {
	parent := node.Parent
	var kind string
	if node.Type == "ArrowFunctionExpression" {
		return "arrowFunctions"
	}
	switch parent.Type {
	case "Property":
		if parent.Kind == "get" {
			return "getters"
		}
		if parent.Kind == "set" {
			return "setters"
		}
		kind = "functions"
		if parent.Method {
			kind = "methods"
		}
	case "MethodDefinition":
		switch parent.Kind {
		case "get":
			return "getters"
		case "set":
			return "setters"
		case "constructor":
			return "constructors"
		}
		kind = "methods"
	default:
		kind = "functions"
	}
	var prefix string
	if node.Generator {
		prefix = "generator"
	} else if node.Async {
		prefix = "async"
	} else {
		return kind
	}
	return prefix + string(kind[0]-'a'+'A') + kind[1:]
}

func noEmptyFunctionCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	allow := map[string]bool{}
	if list, ok := opts.Value("allow").([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				allow[s] = true
			}
		}
	}
	sourceCode := ctx.SourceCode

	isAllowedEmptyFunction := func(node *ast.Node) bool {
		return allow[nefGetKind(node)]
	}

	reportIfEmpty := func(node *ast.Node) {
		name := getFunctionNameWithKind(node)
		innerComments := sourceCode.GetTokensOpts(node.Body, &source.Opts{IncludeComments: true, Filter: isCommentToken})
		if !isAllowedEmptyFunction(node) && node.Body.Type == "BlockStatement" && len(node.Body.BodyList) == 0 && len(innerComments) == 0 {
			loc := node.Body.Loc
			ctx.Report(rule.Descriptor{
				Node:      node,
				Loc:       &loc,
				MessageID: "unexpected",
				Data:      rule.D("name", name),
				Suggest: []rule.Suggestion{{
					MessageID: "suggestComment",
					Data:      rule.D("name", name),
					Fix: func(f *rule.Fixer) []rule.Fix {
						return rule.One(f.ReplaceTextRange([2]int{node.Body.Range[0] + 1, node.Body.Range[1] - 1}, " /* empty */ "))
					},
				}},
			})
		}
	}

	return rule.Listeners{
		"ArrowFunctionExpression": reportIfEmpty,
		"FunctionDeclaration":     reportIfEmpty,
		"FunctionExpression":      reportIfEmpty,
	}
}
