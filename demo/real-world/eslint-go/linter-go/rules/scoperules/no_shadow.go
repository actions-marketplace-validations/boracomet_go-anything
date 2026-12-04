// Ports eslint/lib/rules/no-shadow.js (ESLint 10.15.0).

package scoperules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-shadow", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			DefaultOptions: `[{
				"allow": [],
				"builtinGlobals": false,
				"hoist": "functions",
				"ignoreOnInitialization": false,
				"ignoreTypeValueShadow": true,
				"ignoreFunctionTypeParameterNameValueShadow": true
			}]`,
			Docs: rule.Docs{
				Description: "Disallow variable declarations from shadowing variables declared in the outer scope",
				URL:         "https://eslint.org/docs/latest/rules/no-shadow",
			},
			Schema: `[{
				"type": "object",
				"properties": {
					"builtinGlobals": {"type": "boolean"},
					"hoist": {"enum": ["all", "functions", "never", "types", "functions-and-types"]},
					"allow": {"type": "array", "items": {"type": "string"}},
					"ignoreOnInitialization": {"type": "boolean"},
					"ignoreTypeValueShadow": {"type": "boolean"},
					"ignoreFunctionTypeParameterNameValueShadow": {"type": "boolean"}
				},
				"additionalProperties": false
			}]`,
			Messages: map[string]string{
				"noShadow":       "'{{name}}' is already declared in the upper scope on line {{shadowedLine}} column {{shadowedColumn}}.",
				"noShadowGlobal": "'{{name}}' is already a global variable.",
			},
		},
		Create: noShadowCreate,
	})
}

// isTypesHoistedNode is TYPES_HOISTED_NODES.
func isTypesHoistedNode(t string) bool {
	return t == "TSInterfaceDeclaration" || t == "TSTypeAliasDeclaration"
}

func noShadowCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	builtinGlobals := jsval.Truthy(opts.Value("builtinGlobals"))
	hoist, _ := opts.Value("hoist").(string)
	allowList, _ := opts.Value("allow").([]any)
	ignoreOnInitialization := jsval.Truthy(opts.Value("ignoreOnInitialization"))
	sourceCode := ctx.SourceCode
	_ = sourceCode

	// isGlobalAugmentation: scope.block.kind === "global" only for TypeScript's
	// `declare global` blocks; no espree scope block has that kind.

	// findSelfOrAncestor searches from the current node through its ancestry.
	findSelfOrAncestor := func(node *ast.Node, match func(*ast.Node) bool) *ast.Node {
		n := node
		for n != nil && !match(n) {
			n = n.Parent
		}
		return n
	}

	// getOuterScope finds a function's outer scope.
	getOuterScope := func(s *scope.Scope) *scope.Scope {
		upper := s.Upper
		if upper != nil && upper.Type == "function-expression-name" {
			return upper.Upper
		}
		return upper
	}

	// isInitPatternNode checks if a variable and a shadowedVariable have the same init
	// pattern ancestor.
	isInitPatternNode := func(variable, shadowedVariable *scope.Variable) bool {
		if len(shadowedVariable.Defs) == 0 {
			return false
		}
		outerDef := shadowedVariable.Defs[0]
		variableScope := variable.Scope.VariableScope
		bt := variableScope.Block.Type
		if !((bt == "ArrowFunctionExpression" || bt == "FunctionExpression") && getOuterScope(variableScope) == shadowedVariable.Scope) {
			return false
		}
		fun := variableScope.Block
		callExpression := findSelfOrAncestor(fun.Parent, func(n *ast.Node) bool { return n.Type == "CallExpression" })
		if callExpression == nil {
			return false
		}
		location := callExpression.Range[1]
		for node := outerDef.Name; node != nil; node = node.Parent {
			if node.Type == "VariableDeclarator" {
				if isInRange(node.Init, location) {
					return true
				}
				if isForInOfType(node.Parent.Parent.Type) && isInRange(node.Parent.Parent.Right, location) {
					return true
				}
				break
			} else if node.Type == "AssignmentPattern" {
				if isInRange(node.Right, location) {
					return true
				}
			} else if isSentinelType(node.Type) {
				break
			}
		}
		return false
	}

	isAllowed := func(variable *scope.Variable) bool {
		for _, a := range allowList {
			if s, ok := a.(string); ok && s == variable.Name {
				return true
			}
		}
		return false
	}

	// isDuplicatedClassNameVariable: the class name variable in the class scope of a
	// ClassDeclaration.
	isDuplicatedClassNameVariable := func(variable *scope.Variable) bool {
		block := variable.Scope.Block
		return block.Type == "ClassDeclaration" && len(variable.Identifiers) > 0 && block.ID == variable.Identifiers[0]
	}

	// unwrapExpression finds the uppermost expression node that can evaluate to the given one.
	var unwrapExpression func(expression *ast.Node) *ast.Node
	unwrapExpression = func(expression *ast.Node) *ast.Node {
		parent := expression.Parent
		if parent.Type == "LogicalExpression" || (parent.Type == "ConditionalExpression" && parent.Test != expression) {
			return unwrapExpression(parent)
		}
		return expression
	}

	// isFunctionNameInitializerException checks if inner variable is the name of a function or
	// class that is assigned to outer variable as its initializer.
	isFunctionNameInitializerException := func(innerVariable, outerVariable *scope.Variable) bool {
		if len(outerVariable.Defs) == 0 || len(innerVariable.Defs) == 0 {
			return false
		}
		outerDef, innerDef := outerVariable.Defs[0], innerVariable.Defs[0]
		if !((innerDef.Type == "FunctionName" && innerDef.Node.Type == "FunctionExpression") ||
			(innerDef.Type == "ClassName" && innerDef.Node.Type == "ClassExpression")) {
			return false
		}
		outerIdentifier := outerDef.Name
		var initializerNode *ast.Node
		if outerIdentifier.Parent.Type == "VariableDeclarator" {
			initializerNode = outerIdentifier.Parent.Init
		} else if outerIdentifier.Parent.Type == "AssignmentPattern" {
			initializerNode = outerIdentifier.Parent.Right
		}
		if initializerNode == nil {
			return false
		}
		nodeToCheck := innerDef.Node
		if !(initializerNode.Range[0] <= nodeToCheck.Range[0] && nodeToCheck.Range[1] <= initializerNode.Range[1]) {
			return false
		}
		return initializerNode == unwrapExpression(nodeToCheck)
	}

	// isInTdz checks if a variable is in TDZ of scopeVar.
	isInTdz := func(variable, scopeVar *scope.Variable) bool {
		if len(scopeVar.Defs) == 0 {
			return false // outer (getNameRange) is undefined
		}
		outerDef := scopeVar.Defs[0]
		outer := outerDef.Name.Range
		// variable has identifiers, so a definition.
		inner := variable.Defs[0].Name.Range
		if inner[1] >= outer[0] {
			return false
		}
		if hoist == "types" {
			return !isTypesHoistedNode(outerDef.Node.Type)
		}
		if hoist == "functions-and-types" {
			return outerDef.Node.Type != "FunctionDeclaration" && !isTypesHoistedNode(outerDef.Node.Type)
		}
		return hoist != "functions" || outerDef.Node.Type != "FunctionDeclaration"
	}

	// isDeclareInDTSFile: only `declare` definitions in .d.ts files, which espree's trees
	// never have.
	filename := ctx.Filename
	isDTS := strings.HasSuffix(filename, ".d.ts") || strings.HasSuffix(filename, ".d.cts") || strings.HasSuffix(filename, ".d.mts")
	_ = isDTS

	checkForShadows := func(s *scope.Scope) {
		for _, variable := range s.Variables {
			// isDuplicatedEnumNameVariable, isDeclareInDTSFile and isThisParam apply to
			// TypeScript only (no espree variable is named `this`).
			if len(variable.Identifiers) == 0 || isDuplicatedClassNameVariable(variable) || isAllowed(variable) {
				continue
			}
			shadowed := getVariableByName(s.Upper, variable.Name)
			// isTypeValueShadow, isFunctionTypeParameterNameValueShadow,
			// isGenericOfAStaticMethodShadow and isExternalDeclarationMerging are false for
			// eslint-scope's variables and espree's nodes.
			if shadowed != nil &&
				(len(shadowed.Identifiers) > 0 || (builtinGlobals && shadowed.Writeable != nil)) &&
				!isFunctionNameInitializerException(variable, shadowed) &&
				!(ignoreOnInitialization && isInitPatternNode(variable, shadowed)) &&
				!(hoist != "all" && isInTdz(variable, shadowed)) {
				if len(shadowed.Identifiers) == 0 {
					ctx.Report(rule.Descriptor{Node: variable.Identifiers[0], MessageID: "noShadowGlobal", Data: rule.D("name", variable.Name)})
				} else {
					id := shadowed.Identifiers[0]
					ctx.Report(rule.Descriptor{
						Node:      variable.Identifiers[0],
						MessageID: "noShadow",
						Data:      rule.D("name", variable.Name, "shadowedLine", float64(id.Loc.Start.Line), "shadowedColumn", float64(id.Loc.Start.Column+1)),
					})
				}
			}
		}
	}

	return rule.Listeners{
		"Program:exit": func(node *ast.Node) {
			globalScope := ctx.SourceCode.GetScope(node)
			stack := append([]*scope.Scope(nil), globalScope.ChildScopes...)
			for len(stack) > 0 {
				s := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				stack = append(stack, s.ChildScopes...)
				checkForShadows(s)
			}
		},
	}
}
