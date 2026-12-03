// Ports eslint/lib/rules/no-var.js (ESLint 10.15.0).

package globalrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
	"eslintgo/source"
)

// noVarIsGlobal is isGlobal(variable).
func noVarIsGlobal(variable *scope.Variable) bool {
	return variable.Scope != nil && variable.Scope.Type == "global"
}

// getEnclosingFunctionScope is getEnclosingFunctionScope(scope).
func getEnclosingFunctionScope(s *scope.Scope) *scope.Scope {
	cur := s
	for cur.Type != "function" && cur.Type != "global" {
		cur = cur.Upper
		if cur == nil {
			rule.Bail("no-var: no function or global scope above")
		}
	}
	return cur
}

// isReferencedInClosure is isReferencedInClosure(variable).
func isReferencedInClosure(variable *scope.Variable) bool {
	enclosing := getEnclosingFunctionScope(variable.Scope)
	for _, reference := range variable.References {
		if getEnclosingFunctionScope(reference.From) != enclosing {
			return true
		}
	}
	return false
}

// isLoopAssignee is isLoopAssignee(node).
func isLoopAssignee(node *ast.Node) bool {
	return (node.Parent.Type == "ForOfStatement" || node.Parent.Type == "ForInStatement") && node == node.Parent.Left
}

// isDeclarationInitialized is isDeclarationInitialized(node).
func isDeclarationInitialized(node *ast.Node) bool {
	for _, d := range node.Declarations {
		if d.Init == nil {
			return false
		}
	}
	return true
}

// noVarScopeNodeType is SCOPE_NODE_TYPE.
func noVarScopeNodeType(t string) bool {
	switch t {
	case "Program", "BlockStatement", "SwitchStatement", "ForStatement", "ForInStatement", "ForOfStatement":
		return true
	}
	return false
}

// getScopeNode is getScopeNode(node).
func getScopeNode(node *ast.Node) *ast.Node {
	for cur := node; cur != nil; cur = cur.Parent {
		if noVarScopeNodeType(cur.Type) {
			return cur
		}
	}
	return nil
}

// isRedeclared is isRedeclared(variable).
func isRedeclared(variable *scope.Variable) bool { return len(variable.Defs) >= 2 }

// isUsedFromOutsideOf is isUsedFromOutsideOf(scopeNode).
func isUsedFromOutsideOf(scopeNode *ast.Node) func(*scope.Variable) bool {
	return func(variable *scope.Variable) bool {
		for _, reference := range variable.References {
			id := reference.Identifier.Range
			if id[0] < scopeNode.Range[0] || id[1] > scopeNode.Range[1] {
				return true
			}
		}
		return false
	}
}

// hasReferenceInTDZ is hasReferenceInTDZ(node).
func hasReferenceInTDZ(node *ast.Node) func(*scope.Variable) bool {
	initStart, initEnd := node.Range[0], node.Range[1]
	return func(variable *scope.Variable) bool {
		id := variable.Defs[0].Name
		idStart := id.Range[0]
		var defaultValue *ast.Node
		if id.Parent.Type == "AssignmentPattern" {
			defaultValue = id.Parent.Right
		}
		for _, reference := range variable.References {
			start, end := reference.Identifier.Range[0], reference.Identifier.Range[1]
			if !reference.Init && (start < idStart ||
				(defaultValue != nil && start >= defaultValue.Range[0] && end <= defaultValue.Range[1]) ||
				(!isFunction(node) && start >= initStart && end <= initEnd)) {
				return true
			}
		}
		return false
	}
}

// hasNameDisallowedForLetDeclarations is hasNameDisallowedForLetDeclarations(variable).
func hasNameDisallowedForLetDeclarations(variable *scope.Variable) bool {
	return variable.Name == "let"
}

// hasReferenceBeforeDeclaration is hasReferenceBeforeDeclaration(variable).
func hasReferenceBeforeDeclaration(variable *scope.Variable) bool {
	declarationStart := variable.Defs[0].Node.Range[0]
	for _, reference := range variable.References {
		if !reference.Init && reference.Identifier.Range[0] < declarationStart {
			return true
		}
	}
	return false
}

// hasUnsafeHoistedFunctionReference is hasUnsafeHoistedFunctionReference(variable).
func hasUnsafeHoistedFunctionReference(variable *scope.Variable) bool {
	declarationStart := variable.Defs[0].Node.Range[0]
	for _, reference := range variable.References {
		if reference.Init {
			continue
		}
		if reference.Identifier.Range[0] < declarationStart {
			continue
		}
		currentScope := reference.From.VariableScope
		for currentScope != variable.Scope {
			if currentScope == nil || currentScope.Block == nil {
				rule.Bail("no-var: TypeError walking up the scopes")
			}
			if currentScope.Block.Type == "FunctionDeclaration" && currentScope.Block.ID != nil {
				funcName := currentScope.Block.ID.Name
				if currentScope.Upper == nil {
					rule.Bail("no-var: TypeError (no upper scope)")
				}
				funcVariable := currentScope.Upper.Set[funcName]
				if funcVariable == nil {
					rule.Bail("no-var: TypeError (function variable not in the upper scope)")
				}
				for _, funcRef := range funcVariable.References {
					refID := funcRef.Identifier
					if refID.Parent.Type == "CallExpression" && refID.Parent.Callee == refID && refID.Range[0] < declarationStart {
						return true
					}
				}
			}
			if currentScope.Upper == nil {
				rule.Bail("no-var: TypeError (no upper scope)")
			}
			currentScope = currentScope.Upper.VariableScope
		}
	}
	return false
}

// isShadowedByCatchParameter is isShadowedByCatchParameter(node, sourceCode).
func isShadowedByCatchParameter(node *ast.Node, sc *source.SourceCode) func(*scope.Variable) bool {
	return func(variable *scope.Variable) bool {
		return getVariableByName(sc.GetScope(node), variable.Name) != variable
	}
}

func someVar(vars []*scope.Variable, pred func(*scope.Variable) bool) bool {
	for _, v := range vars {
		if pred(v) {
			return true
		}
	}
	return false
}

func init() {
	rules.Register("no-var", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Require `let` or `const` instead of `var`",
				URL:         "https://eslint.org/docs/latest/rules/no-var",
			},
			Schema:  `[]`,
			Fixable: "code",
			Messages: map[string]string{
				"unexpectedVar": "Unexpected var, use let or const instead.",
			},
		},
		Create: noVarCreate,
	})
}

func noVarCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	hasSelfReferenceInTDZ := func(declarator *ast.Node) bool {
		if declarator.Init == nil {
			return false
		}
		return someVar(sourceCode.GetDeclaredVariables(declarator), hasReferenceInTDZ(declarator.Init))
	}

	canFix := func(node *ast.Node) bool {
		variables := sourceCode.GetDeclaredVariables(node)
		scopeNode := getScopeNode(node)
		parentStatementList := func(t string) bool { return statementListParents[t] || t == "TSModuleBlock" }

		someDecl := false
		for _, d := range node.Declarations {
			if hasSelfReferenceInTDZ(d) {
				someDecl = true
				break
			}
		}
		if node.Parent.Type == "SwitchCase" ||
			someDecl ||
			someVar(variables, noVarIsGlobal) ||
			someVar(variables, isRedeclared) ||
			someVar(variables, func(v *scope.Variable) bool {
				if scopeNode == nil {
					rule.Bail("no-var: no scope node")
				}
				return isUsedFromOutsideOf(scopeNode)(v)
			}) ||
			someVar(variables, hasNameDisallowedForLetDeclarations) ||
			someVar(variables, hasReferenceBeforeDeclaration) ||
			someVar(variables, hasUnsafeHoistedFunctionReference) ||
			someVar(variables, isShadowedByCatchParameter(node, sourceCode)) {
			return false
		}
		if isInLoop(node) {
			if someVar(variables, isReferencedInClosure) {
				return false
			}
			if !isLoopAssignee(node) && !isDeclarationInitialized(node) {
				return false
			}
		}
		if !isLoopAssignee(node) &&
			!(node.Parent.Type == "ForStatement" && node.Parent.Init == node) &&
			!parentStatementList(node.Parent.Type) {
			return false
		}
		return true
	}

	report := func(node *ast.Node) {
		ctx.Report(rule.Descriptor{
			Node:      node,
			MessageID: "unexpectedVar",
			Fix: func(f *rule.Fixer) []rule.Fix {
				varToken := sourceCode.GetFirstToken(node, filterValue("var"))
				if !canFix(node) {
					return nil
				}
				if varToken == nil {
					rule.Bail("no-var: no var token")
				}
				return rule.One(fixTrackerReplaceTextRange(f, sourceCode, node.Range, varToken.Range, "let"))
			},
		})
	}

	return rule.Listeners{
		"VariableDeclaration:exit": func(node *ast.Node) {
			if node.Kind != "var" {
				return
			}
			if node.Parent.Type == "TSModuleBlock" {
				rule.Bail("no-var: TSModuleBlock")
			}
			report(node)
		},
	}
}
