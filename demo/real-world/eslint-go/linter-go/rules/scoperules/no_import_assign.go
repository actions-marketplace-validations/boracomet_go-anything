// Ports eslint/lib/rules/no-import-assign.js (ESLint 10.15.0).

package scoperules

import (
	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-import-assign", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow assigning to imported bindings",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-import-assign",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"readonly":       "'{{name}}' is read-only.",
				"readonlyMember": "The members of '{{name}}' are read-only.",
			},
		},
		Create: noImportAssignCreate,
	})
}

// wellKnownObjectMutation and wellKnownReflectMutation are the names WellKnownMutationFunctions'
// patterns match: /^(?:assign|definePropert(?:y|ies)|freeze|setPrototypeOf)$/u and
// /^(?:(?:define|delete)Property|set(?:PrototypeOf)?)$/u.
var (
	wellKnownObjectMutation  = map[string]bool{"assign": true, "defineProperty": true, "defineProperties": true, "freeze": true, "setPrototypeOf": true}
	wellKnownReflectMutation = map[string]bool{"defineProperty": true, "deleteProperty": true, "set": true, "setPrototypeOf": true}
)

// isAssignmentLeft checks if a given node is LHS of an assignment node.
func isAssignmentLeft(node *ast.Node) bool {
	parent := node.Parent
	return (parent.Type == "AssignmentExpression" && parent.Left == node) ||
		parent.Type == "ArrayPattern" ||
		(parent.Type == "Property" && parent.Value == node && parent.Parent.Type == "ObjectPattern") ||
		parent.Type == "RestElement" ||
		(parent.Type == "AssignmentPattern" && parent.Left == node)
}

// isOperandOfMutationUnaryOperator checks if a given node is the operand of mutation unary
// operator.
func isOperandOfMutationUnaryOperator(node *ast.Node) bool {
	argumentNode := node
	if node.Parent.Type == "ChainExpression" {
		argumentNode = node.Parent
	}
	parent := argumentNode.Parent
	return (parent.Type == "UpdateExpression" && parent.Argument == argumentNode) ||
		(parent.Type == "UnaryExpression" && parent.Operator == "delete" && parent.Argument == argumentNode)
}

// isIterationVariable checks if a given node is the iteration variable of for-in/for-of.
func isIterationVariable(node *ast.Node) bool {
	parent := node.Parent
	return (parent.Type == "ForInStatement" && parent.Left == node) ||
		(parent.Type == "ForOfStatement" && parent.Left == node)
}

// staticPropertyNameOfMember is astUtils.getStaticPropertyName for a MemberExpression, as far
// as the mutation function names need it: ok is false when the name is not a string that
// could be one of them.
func staticPropertyNameOfMember(node *ast.Node) (string, bool) {
	prop := node.Property
	if prop.Type == "Identifier" && !node.Computed {
		return prop.Name, true
	}
	switch prop.Type {
	case "Literal":
		if prop.LitKind == ast.LitString {
			return prop.Str, true
		}
	case "TemplateLiteral":
		if len(prop.Expressions) == 0 && len(prop.Quasis) == 1 && !prop.Quasis[0].CookedNull {
			return prop.Quasis[0].Cooked, true
		}
	}
	return "", false
}

// isSpecificMutationAccess is astUtils.isSpecificMemberAccess(node, objectName, pattern).
func isSpecificMutationAccess(node *ast.Node, objectName string, names map[string]bool) bool {
	checkNode := skipChainExpression(node)
	if checkNode.Type != "MemberExpression" {
		return false
	}
	if checkNode.Object.Type != "Identifier" || checkNode.Object.Name != objectName {
		return false
	}
	name, ok := staticPropertyNameOfMember(checkNode)
	return ok && names[name]
}

// isArgumentOfWellKnownMutationFunction checks if a given node is at the first argument of a
// well-known mutation function.
func isArgumentOfWellKnownMutationFunction(node *ast.Node, sc *scope.Scope) bool {
	parent := node.Parent
	if parent.Type != "CallExpression" || len(parent.Arguments) == 0 || parent.Arguments[0] != node {
		return false
	}
	callee := skipChainExpression(parent.Callee)
	if !isSpecificMutationAccess(callee, "Object", wellKnownObjectMutation) &&
		!isSpecificMutationAccess(callee, "Reflect", wellKnownReflectMutation) {
		return false
	}
	variable := eslintutils.FindVariable(sc, callee.Object)
	return variable != nil && variable.Scope.Type == "global"
}

// isMemberWrite checks if the identifier node is placed at to update members.
func isMemberWrite(id *ast.Node, sc *scope.Scope) bool {
	parent := id.Parent
	return (parent.Type == "MemberExpression" && parent.Object == id &&
		(isAssignmentLeft(parent) || isOperandOfMutationUnaryOperator(parent) || isIterationVariable(parent))) ||
		isArgumentOfWellKnownMutationFunction(id, sc)
}

// getWriteNode gets the mutation node.
func getWriteNode(id *ast.Node) *ast.Node {
	node := id.Parent
	for node != nil {
		switch node.Type {
		case "AssignmentExpression", "UpdateExpression", "UnaryExpression", "CallExpression", "ForInStatement", "ForOfStatement":
			return node
		}
		node = node.Parent
	}
	return id
}

func noImportAssignCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	return rule.Listeners{
		"ImportDeclaration": func(node *ast.Node) {
			sc := sourceCode.GetScope(node)
			for _, variable := range sourceCode.GetDeclaredVariables(node) {
				shouldCheckMembers := false
				for _, d := range variable.Defs {
					if d.Node.Type == "ImportNamespaceSpecifier" {
						shouldCheckMembers = true
						break
					}
				}
				var prevIDNode *ast.Node
				for _, reference := range variable.References {
					idNode := reference.Identifier
					// AssignmentPattern (e.g. `[a = 0] = b`) makes two write references for
					// the same identifier.
					if idNode == prevIDNode {
						continue
					}
					prevIDNode = idNode
					if reference.IsWrite() {
						ctx.Report(rule.Descriptor{Node: getWriteNode(idNode), MessageID: "readonly", Data: rule.D("name", idNode.Name)})
					} else if shouldCheckMembers && isMemberWrite(idNode, sc) {
						ctx.Report(rule.Descriptor{Node: getWriteNode(idNode), MessageID: "readonlyMember", Data: rule.D("name", idNode.Name)})
					}
				}
			}
		},
	}
}
