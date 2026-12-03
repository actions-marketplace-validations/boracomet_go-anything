// Ports eslint/lib/rules/no-eval.js (ESLint 10.15.0).

package globalrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

var candidatesOfGlobalObject = []string{"global", "window", "globalThis"}

// noEvalIsMember is isMember(node, name).
func noEvalIsMember(node *ast.Node, name string) bool {
	return isSpecificMemberAccess(node, nil, is(name))
}

func init() {
	rules.Register("no-eval", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"allowIndirect": false}]`,
			Docs: rule.Docs{
				Description: "Disallow the use of `eval()`",
				URL:         "https://eslint.org/docs/latest/rules/no-eval",
			},
			Schema: `[{
				"type": "object",
				"properties": {"allowIndirect": {"type": "boolean"}},
				"additionalProperties": false
			}]`,
			Messages: map[string]string{
				"unexpected": "`eval` can be harmful.",
			},
		},
		Create: noEvalCreate,
	})
}

type noEvalFuncInfo struct {
	upper              *noEvalFuncInfo
	node               *ast.Node
	strict             bool
	isTopLevelOfScript bool
	defaultThis        bool
	initialized        bool
}

func noEvalCreate(ctx *rule.Context) rule.Listeners {
	opt, _ := ctx.Option(0).(*jsval.Object)
	allowIndirect := jsval.Truthy(opt.Value("allowIndirect"))
	sourceCode := ctx.SourceCode
	var funcInfo *noEvalFuncInfo

	enterThisScope := func(node *ast.Node) {
		strict := sourceCode.GetScope(node).IsStrict
		funcInfo = &noEvalFuncInfo{upper: funcInfo, node: node, strict: strict, initialized: strict}
	}
	exitThisScope := func(*ast.Node) { funcInfo = funcInfo.upper }

	report := func(node *ast.Node) {
		parent := node.Parent
		locationNode := node
		if node.Type == "MemberExpression" {
			locationNode = node.Property
		}
		reportNode := node
		if parent.Type == "CallExpression" && parent.Callee == node {
			reportNode = parent
		}
		loc := locationNode.Loc
		ctx.Report(rule.Descriptor{Node: reportNode, Loc: &loc, MessageID: "unexpected"})
	}

	reportAccessingEvalViaGlobalObject := func(globalScope *scope.Scope) {
		for _, name := range candidatesOfGlobalObject {
			variable := getVariableByName(globalScope, name)
			if variable == nil {
				continue
			}
			for _, ref := range variable.References {
				node := ref.Identifier.Parent
				for noEvalIsMember(node, name) {
					node = node.Parent
				}
				if noEvalIsMember(node, "eval") {
					report(node)
				}
			}
		}
	}

	reportAccessingEval := func(globalScope *scope.Scope) {
		variable := getVariableByName(globalScope, "eval")
		if variable == nil {
			return
		}
		for _, reference := range variable.References {
			id := reference.Identifier
			if id.Name == "eval" && !isCallee(id) {
				report(id)
			}
		}
	}

	if allowIndirect {
		return rule.Listeners{
			"CallExpression:exit": func(node *ast.Node) {
				callee := node.Callee
				if !node.Optional && isSpecificId(callee, is("eval")) {
					report(callee)
				}
			},
		}
	}

	return rule.Listeners{
		"CallExpression:exit": func(node *ast.Node) {
			callee := node.Callee
			if isSpecificId(callee, is("eval")) {
				report(callee)
			}
		},
		"Program": func(node *ast.Node) {
			sc := sourceCode.GetScope(node)
			features, _ := ctx.LanguageOptions.ParserOptions.Value("ecmaFeatures").(*jsval.Object)
			globalReturn := jsval.Truthy(features.Value("globalReturn"))
			strict := sc.IsStrict || node.SourceType == "module" || (globalReturn && sc.ChildScopes[0].IsStrict)
			isTopLevelOfScript := node.SourceType != "module" && !globalReturn
			funcInfo = &noEvalFuncInfo{node: node, strict: strict, isTopLevelOfScript: isTopLevelOfScript, defaultThis: true, initialized: true}
		},
		"Program:exit": func(node *ast.Node) {
			globalScope := sourceCode.GetScope(node)
			exitThisScope(node)
			reportAccessingEval(globalScope)
			reportAccessingEvalViaGlobalObject(globalScope)
		},
		"FunctionDeclaration":               enterThisScope,
		"FunctionDeclaration:exit":          exitThisScope,
		"FunctionExpression":                enterThisScope,
		"FunctionExpression:exit":           exitThisScope,
		"PropertyDefinition > *.value":      enterThisScope,
		"PropertyDefinition > *.value:exit": exitThisScope,
		"StaticBlock":                       enterThisScope,
		"StaticBlock:exit":                  exitThisScope,
		"ThisExpression": func(node *ast.Node) {
			if !noEvalIsMember(node.Parent, "eval") {
				return
			}
			if !funcInfo.initialized {
				funcInfo.initialized = true
				funcInfo.defaultThis = isDefaultThisBinding(funcInfo.node, sourceCode)
			}
			if funcInfo.isTopLevelOfScript || (!funcInfo.strict && funcInfo.defaultThis) {
				report(node.Parent)
			}
		},
	}
}
