// Ports eslint/lib/rules/no-use-before-define.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-use-before-define", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow the use of variables before they are defined",
				URL:         "https://eslint.org/docs/latest/rules/no-use-before-define",
			},
			Schema: `[{
				"oneOf": [
					{"enum": ["nofunc"]},
					{
						"type": "object",
						"properties": {
							"functions": {"type": "boolean"},
							"classes": {"type": "boolean"},
							"variables": {"type": "boolean"},
							"allowNamedExports": {"type": "boolean"},
							"enums": {"type": "boolean"},
							"typedefs": {"type": "boolean"},
							"ignoreTypeReferences": {"type": "boolean"}
						},
						"additionalProperties": false
					}
				]
			}]`,
			DefaultOptions: `[{"classes": true, "functions": true, "variables": true, "allowNamedExports": false, "enums": true, "typedefs": true, "ignoreTypeReferences": true}]`,
			Messages:       map[string]string{"usedBeforeDefined": "'{{name}}' was used before it was defined."},
		},
		Create: noUseBeforeDefineCreate,
	})
}

// isSentinelType is SENTINEL_TYPE (shared with no-shadow).
func isSentinelType(t string) bool {
	switch t {
	case "FunctionDeclaration", "FunctionExpression", "ClassDeclaration", "ClassExpression",
		"ArrowFunctionExpression", "CatchClause", "ImportDeclaration", "ExportNamedDeclaration":
		return true
	}
	return false
}

// isForInOfType is FOR_IN_OF_TYPE.
func isForInOfType(t string) bool { return t == "ForInStatement" || t == "ForOfStatement" }

// isInRange checks whether or not a given location is inside of the range of a given node.
func isInRange(node *ast.Node, location int) bool {
	return node != nil && node.Range[0] <= location && location <= node.Range[1]
}

// isInClassStaticInitializerRange checks whether a location is inside a class static
// initializer (static blocks and initializers of static fields).
func isInClassStaticInitializerRange(node *ast.Node, location int) bool {
	for _, m := range node.BodyList {
		if (m.Type == "StaticBlock" && isInRange(m, location)) ||
			(m.Type == "PropertyDefinition" && m.Static && m.Value != nil && isInRange(m.Value, location)) {
			return true
		}
	}
	return false
}

// isClassStaticInitializerScope checks whether a given scope is the scope of a class static
// initializer.
func isClassStaticInitializerScope(s *scope.Scope) bool {
	if s.Type == "class-static-block" {
		return true
	}
	if s.Type == "class-field-initializer" {
		// scope.block is PropertyDefinition#value
		return s.Block.Parent.Static
	}
	return false
}

// isImmediatelyInvokedFunctionScope checks whether a given scope is the scope of an
// immediately invoked (non-generator, non-async) function.
func isImmediatelyInvokedFunctionScope(s *scope.Scope) bool {
	if s.Type != "function" {
		return false
	}
	node := s.Block
	if node.Parent == nil || node.Parent.Type != "CallExpression" || node.Parent.Callee != node {
		return false
	}
	return !node.Generator && !node.Async
}

// isFromSeparateExecutionContext checks whether a given reference is evaluated in an execution
// context that isn't the one where the variable it refers to is defined.
func isFromSeparateExecutionContext(reference *scope.Reference) bool {
	variable := reference.Resolved
	s := reference.From
	for variable.Scope.VariableScope != s.VariableScope {
		if isClassStaticInitializerScope(s.VariableScope) || isImmediatelyInvokedFunctionScope(s.VariableScope) {
			s = s.VariableScope.Upper
		} else {
			return true
		}
	}
	return false
}

// isEvaluatedDuringInitialization checks whether or not a given reference is evaluated during
// the initialization of its variable.
func isEvaluatedDuringInitialization(reference *scope.Reference) bool {
	if isFromSeparateExecutionContext(reference) {
		return false
	}
	location := reference.Identifier.Range[1]
	definition := reference.Resolved.Defs[0]
	if definition.Type == "ClassName" {
		classDefinition := definition.Node
		return isInRange(classDefinition, location) && !isInClassStaticInitializerRange(classDefinition.Body, location)
	}
	for node := definition.Name.Parent; node != nil; node = node.Parent {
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

func noUseBeforeDefineCreate(ctx *rule.Context) rule.Listeners {
	// parseOptions
	functions, classes, variables, allowNamedExports := true, true, true, false
	switch o := ctx.Option(0).(type) {
	case *jsval.Object:
		functions = jsval.Truthy(o.Value("functions"))
		classes = jsval.Truthy(o.Value("classes"))
		variables = jsval.Truthy(o.Value("variables"))
		allowNamedExports = jsval.Truthy(o.Value("allowNamedExports"))
	case string:
		functions = o != "nofunc"
	}
	sourceCode := ctx.SourceCode

	// shouldCheck determines whether a given reference should be checked. The TypeScript
	// branches (TSEnumName, Type, TSTypeQuery, TSTypeReference, TSQualifiedName, decorators)
	// never apply to espree's trees.
	shouldCheck := func(reference *scope.Reference) bool {
		if reference.Init {
			return false
		}
		identifier := reference.Identifier
		if allowNamedExports && identifier.Parent.Type == "ExportSpecifier" && identifier.Parent.Local == identifier {
			return false
		}
		variable := reference.Resolved
		if variable == nil || len(variable.Defs) == 0 {
			return false
		}
		definitionType := variable.Defs[0].Type
		if !functions && definitionType == "FunctionName" {
			return false
		}
		if ((!variables && definitionType == "Variable") || (!classes && definitionType == "ClassName")) &&
			isFromSeparateExecutionContext(reference) {
			return false
		}
		return true
	}

	var checkReferencesInScope func(s *scope.Scope)
	checkReferencesInScope = func(s *scope.Scope) {
		var refs []*scope.Reference
		for _, r := range s.References {
			if shouldCheck(r) {
				refs = append(refs, r)
			}
		}
		for _, reference := range refs {
			definitionIdentifier := reference.Resolved.Defs[0].Name
			if reference.Identifier.Range[1] < definitionIdentifier.Range[1] || isEvaluatedDuringInitialization(reference) {
				ctx.Report(rule.Descriptor{
					Node:      reference.Identifier,
					MessageID: "usedBeforeDefined",
					Data:      rule.D("type", reference.Identifier.Type, "name", reference.Identifier.Name),
				})
			}
		}
		for _, c := range s.ChildScopes {
			checkReferencesInScope(c)
		}
	}

	return rule.Listeners{
		"Program": func(node *ast.Node) {
			checkReferencesInScope(sourceCode.GetScope(node))
		},
	}
}
