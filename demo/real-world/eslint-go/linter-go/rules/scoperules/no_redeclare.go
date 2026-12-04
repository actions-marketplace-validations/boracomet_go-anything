// Ports eslint/lib/rules/no-redeclare.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-redeclare", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"builtinGlobals": true}]`,
			Docs: rule.Docs{
				Description: "Disallow variable redeclaration",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-redeclare",
			},
			Messages: map[string]string{
				"redeclared":          "'{{id}}' is already defined.",
				"redeclaredAsBuiltin": "'{{id}}' is already defined as a built-in global variable.",
				"redeclaredBySyntax":  "'{{id}}' is already defined by a variable declaration.",
			},
			Schema: `[{
				"type": "object",
				"properties": {"builtinGlobals": {"type": "boolean"}},
				"additionalProperties": false
			}]`,
		},
		Create: noRedeclareCreate,
	})
}

func noRedeclareCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	builtinGlobals := jsval.Truthy(opts.Value("builtinGlobals"))
	sourceCode := ctx.SourceCode

	type declaration struct {
		typ   string // "builtin", "syntax", "comment"
		node  *ast.Node
		token *ast.Token
		loc   ast.SourceLocation
	}

	// getDeclarations gets declarations of a given variable (nil if there are fewer than two).
	getDeclarations := func(variable *scope.Variable) []declaration {
		isBuiltin := builtinGlobals &&
			(variable.EslintImplicitGlobalSetting == "readonly" || variable.EslintImplicitGlobalSetting == "writable")
		count := len(variable.Identifiers) + len(variable.EslintExplicitGlobalComments)
		if isBuiltin {
			count++
		}
		if count < 2 {
			return nil
		}
		var declarations []declaration
		if isBuiltin {
			declarations = append(declarations, declaration{typ: "builtin"})
		}
		for _, id := range variable.Identifiers {
			declarations = append(declarations, declaration{typ: "syntax", node: id, loc: id.Loc})
		}
		for _, comment := range variable.EslintExplicitGlobalComments {
			declarations = append(declarations, declaration{
				typ:   "comment",
				token: comment,
				loc:   getNameLocationInGlobalDirectiveComment(sourceCode, comment, variable.Name),
			})
		}
		return declarations
	}

	findVariablesInScope := func(sc *scope.Scope) {
		for _, variable := range sc.Variables {
			declarations := getDeclarations(variable)
			if declarations == nil {
				continue
			}
			first := declarations[0]
			detailMessageID := "redeclaredBySyntax"
			if first.typ == "builtin" {
				detailMessageID = "redeclaredAsBuiltin"
			}
			for _, d := range declarations[1:] {
				messageID := detailMessageID
				if d.typ == first.typ {
					messageID = "redeclared"
				}
				loc := d.loc
				ctx.Report(rule.Descriptor{Node: d.node, Token: d.token, Loc: &loc, MessageID: messageID, Data: rule.D("id", variable.Name)})
			}
		}
	}

	checkForBlock := func(node *ast.Node) {
		sc := sourceCode.GetScope(node)
		// In ES5, some node types such as BlockStatement don't have that scope.
		if sc.Block == node {
			findVariablesInScope(sc)
		}
	}

	return rule.Listeners{
		"Program": func(node *ast.Node) {
			sc := sourceCode.GetScope(node)
			findVariablesInScope(sc)
			// Node.js or ES modules has a special scope.
			if sc.Type == "global" && len(sc.ChildScopes) > 0 && sc.Block == sc.ChildScopes[0].Block {
				findVariablesInScope(sc.ChildScopes[0])
			}
		},
		"FunctionDeclaration":     checkForBlock,
		"FunctionExpression":      checkForBlock,
		"ArrowFunctionExpression": checkForBlock,
		"StaticBlock":             checkForBlock,
		"BlockStatement":          checkForBlock,
		"ForStatement":            checkForBlock,
		"ForInStatement":          checkForBlock,
		"ForOfStatement":          checkForBlock,
		"SwitchStatement":         checkForBlock,
	}
}
