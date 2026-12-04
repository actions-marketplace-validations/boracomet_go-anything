// Ports eslint/lib/rules/prefer-const.js (ESLint 10.15.0).

package globalrules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

// preferConstPatternType is PATTERN_TYPE
// (/^(?:.+?Pattern|RestElement|SpreadProperty|ExperimentalRestProperty|Property)$/u).
func preferConstPatternType(t string) bool {
	if len(t) > len("Pattern") && strings.HasSuffix(t, "Pattern") {
		return true
	}
	switch t {
	case "RestElement", "SpreadProperty", "ExperimentalRestProperty", "Property":
		return true
	}
	return false
}

// preferConstDeclarationHostType is DECLARATION_HOST_TYPE.
func preferConstDeclarationHostType(t string) bool {
	return t == "Program" || t == "BlockStatement" || t == "StaticBlock" || t == "SwitchCase"
}

// preferConstDestructuringHostType is DESTRUCTURING_HOST_TYPE.
func preferConstDestructuringHostType(t string) bool {
	return t == "VariableDeclarator" || t == "AssignmentExpression"
}

// isInitOfForStatement is isInitOfForStatement(node).
func isInitOfForStatement(node *ast.Node) bool {
	return node.Parent.Type == "ForStatement" && node.Parent.Init == node
}

// canBecomeVariableDeclaration is canBecomeVariableDeclaration(identifier).
func canBecomeVariableDeclaration(identifier *ast.Node) bool {
	node := identifier.Parent
	for preferConstPatternType(node.Type) {
		node = node.Parent
	}
	return node.Type == "VariableDeclarator" ||
		(node.Type == "AssignmentExpression" && node.Parent.Type == "ExpressionStatement" &&
			preferConstDeclarationHostType(node.Parent.Parent.Type))
}

// nodeName is node.name: a string for the node types that have one, undefined otherwise.
func nodeName(n *ast.Node) any {
	if n == nil {
		return jsval.Undefined
	}
	switch n.Type {
	case "Identifier", "PrivateIdentifier", "JSXIdentifier":
		return n.Name
	}
	return jsval.Undefined
}

// isOuterVariableInDestructing is isOuterVariableInDestructing(name, initScope); a name that
// is not a string (undefined, null) finds nothing.
func isOuterVariableInDestructing(name any, initScope *scope.Scope) bool {
	s, ok := name.(string)
	if !ok {
		return false
	}
	for _, ref := range initScope.Through {
		if ref.Resolved != nil && ref.Resolved.Name == s {
			return true
		}
	}
	if variable := getVariableByName(initScope, s); variable != nil {
		for _, def := range variable.Defs {
			if def.Type == "Parameter" {
				return true
			}
		}
	}
	return false
}

// getDestructuringHost is getDestructuringHost(reference).
func getDestructuringHost(reference *scope.Reference) *ast.Node {
	if !reference.IsWrite() {
		return nil
	}
	node := reference.Identifier.Parent
	for preferConstPatternType(node.Type) {
		node = node.Parent
	}
	if !preferConstDestructuringHostType(node.Type) {
		return nil
	}
	return node
}

// hasMemberExpressionAssignment is hasMemberExpressionAssignment(node).
func hasMemberExpressionAssignment(node *ast.Node) bool {
	switch node.Type {
	case "ObjectPattern":
		for _, prop := range node.Properties {
			if prop != nil {
				// prop.argument || prop.value
				next := prop.Argument
				if next == nil {
					next = prop.Value
				}
				if next != nil && hasMemberExpressionAssignment(next) {
					return true
				}
			}
		}
		return false
	case "ArrayPattern":
		for _, el := range node.Elements {
			if el != nil && hasMemberExpressionAssignment(el) {
				return true
			}
		}
		return false
	case "AssignmentPattern":
		return hasMemberExpressionAssignment(node.Left)
	case "MemberExpression":
		return true
	}
	return false
}

// getIdentifierIfShouldBeConst is getIdentifierIfShouldBeConst(variable, ignoreReadBeforeAssign).
func getIdentifierIfShouldBeConst(variable *scope.Variable, ignoreReadBeforeAssign bool) *ast.Node {
	if variable.EslintUsed && variable.Scope.Type == "global" {
		return nil
	}
	var writer *scope.Reference
	isReadBeforeInit := false
	for _, reference := range variable.References {
		if reference.IsWrite() {
			isReassigned := writer != nil && writer.Identifier != reference.Identifier
			if isReassigned {
				return nil
			}
			destructuringHost := getDestructuringHost(reference)
			if destructuringHost != nil && destructuringHost.Type == "AssignmentExpression" {
				leftNode := destructuringHost.Left
				hasOuterVariables, hasNonIdentifiers := false, false
				if leftNode.Type == "ObjectPattern" {
					for _, prop := range leftNode.Properties {
						if prop.Value != nil && isOuterVariableInDestructing(nodeName(prop.Value), variable.Scope) {
							hasOuterVariables = true
							break
						}
					}
					hasNonIdentifiers = hasMemberExpressionAssignment(leftNode)
				} else if leftNode.Type == "ArrayPattern" {
					for _, el := range leftNode.Elements {
						if el != nil && isOuterVariableInDestructing(nodeName(el), variable.Scope) {
							hasOuterVariables = true
							break
						}
					}
					hasNonIdentifiers = hasMemberExpressionAssignment(leftNode)
				}
				if hasOuterVariables || hasNonIdentifiers {
					return nil
				}
			}
			writer = reference
		} else if reference.IsRead() && writer == nil {
			if ignoreReadBeforeAssign {
				return nil
			}
			isReadBeforeInit = true
		}
	}
	shouldBeConst := writer != nil && writer.From == variable.Scope && canBecomeVariableDeclaration(writer.Identifier)
	if !shouldBeConst {
		return nil
	}
	if isReadBeforeInit {
		return variable.Defs[0].Name
	}
	return writer.Identifier
}

// preferConstGroup is one entry of groupByDestructuring's Map.
type preferConstGroup struct {
	host  *ast.Node
	nodes []*ast.Node // nil entries are the JavaScript's null
}

// groupByDestructuring is groupByDestructuring(variables, ignoreReadBeforeAssign), in the
// Map's insertion order.
func groupByDestructuring(variables []*scope.Variable, ignoreReadBeforeAssign bool) []*preferConstGroup {
	var groups []*preferConstGroup
	index := map[*ast.Node]*preferConstGroup{}
	for _, variable := range variables {
		identifier := getIdentifierIfShouldBeConst(variable, ignoreReadBeforeAssign)
		var prevID *ast.Node
		for _, reference := range variable.References {
			id := reference.Identifier
			if id == prevID {
				continue
			}
			prevID = id
			if group := getDestructuringHost(reference); group != nil {
				if g := index[group]; g != nil {
					g.nodes = append(g.nodes, identifier)
				} else {
					g := &preferConstGroup{host: group, nodes: []*ast.Node{identifier}}
					index[group] = g
					groups = append(groups, g)
				}
			}
		}
	}
	return groups
}

// findUp is findUp(node, type, shouldStop).
func findUp(node *ast.Node, typ string, shouldStop func(*ast.Node) bool) *ast.Node {
	for ; node != nil; node = node.Parent {
		if shouldStop(node) {
			return nil
		}
		if node.Type == typ {
			return node
		}
	}
	return nil
}

func init() {
	rules.Register("prefer-const", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"destructuring": "any", "ignoreReadBeforeAssign": false}]`,
			Docs: rule.Docs{
				Description: "Require `const` declarations for variables that are never reassigned after declared",
				URL:         "https://eslint.org/docs/latest/rules/prefer-const",
			},
			Fixable: "code",
			Schema: `[{
				"type": "object",
				"properties": {
					"destructuring": {"enum": ["any", "all"]},
					"ignoreReadBeforeAssign": {"type": "boolean"}
				},
				"additionalProperties": false
			}]`,
			Messages: map[string]string{
				"useConst": "'{{name}}' is never reassigned. Use 'const' instead.",
			},
		},
		Create: preferConstCreate,
	})
}

func preferConstCreate(ctx *rule.Context) rule.Listeners {
	opt, _ := ctx.Option(0).(*jsval.Object)
	destructuring := opt.Value("destructuring")
	ignoreReadBeforeAssign := jsval.Truthy(opt.Value("ignoreReadBeforeAssign"))
	shouldMatchAnyDestructuredVariable := !jsval.StrictEquals(destructuring, "all")
	sourceCode := ctx.SourceCode
	var variables []*scope.Variable
	reportCount := 0
	var checkedID *ast.Node
	var checkedName any = ""

	checkGroup := func(nodes []*ast.Node) {
		var nodesToReport []*ast.Node
		for _, n := range nodes {
			if n != nil {
				nodesToReport = append(nodesToReport, n)
			}
		}
		if !(len(nodes) > 0 && (shouldMatchAnyDestructuredVariable || len(nodesToReport) == len(nodes))) {
			return
		}
		varDeclParent := findUp(nodes[0], "VariableDeclaration", func(p *ast.Node) bool {
			return strings.HasSuffix(p.Type, "Statement")
		})
		isVarDecParentNull := varDeclParent == nil

		if !isVarDecParentNull && len(varDeclParent.Declarations) > 0 {
			firstDeclaration := varDeclParent.Declarations[0]
			if firstDeclaration.Init != nil {
				firstDecParent := firstDeclaration.Init.Parent
				if firstDecParent.Type == "VariableDeclarator" {
					if name := nodeName(firstDecParent.ID); !jsval.StrictEquals(name, checkedName) {
						checkedName = name
						reportCount = 0
					}
					if firstDecParent.ID.Type == "ObjectPattern" {
						if name := nodeName(firstDecParent.Init); !jsval.StrictEquals(name, checkedName) {
							checkedName = name
							reportCount = 0
						}
					}
					if firstDecParent.ID != checkedID {
						checkedID = firstDecParent.ID
						reportCount = 0
					}
				}
			}
		}

		shouldFix := false
		if varDeclParent != nil {
			everyInit := true
			for _, d := range varDeclParent.Declarations {
				if d.Init == nil {
					everyInit = false
					break
				}
			}
			shouldFix = (varDeclParent.Parent.Type == "ForInStatement" || varDeclParent.Parent.Type == "ForOfStatement" || everyInit) &&
				len(nodesToReport) == len(nodes)
		}

		if !isVarDecParentNull && len(varDeclParent.Declarations) != 1 {
			if len(varDeclParent.Declarations) >= 1 {
				reportCount += len(nodesToReport)
				totalDeclarationsCount := 0
				for _, declaration := range varDeclParent.Declarations {
					switch declaration.ID.Type {
					case "ObjectPattern":
						totalDeclarationsCount += len(declaration.ID.Properties)
					case "ArrayPattern":
						totalDeclarationsCount += len(declaration.ID.Elements)
					default:
						totalDeclarationsCount++
					}
				}
				shouldFix = shouldFix && reportCount == totalDeclarationsCount
			}
		}

		for _, node := range nodesToReport {
			d := rule.Descriptor{
				Node:      node,
				MessageID: "useConst",
				Data:      rule.D("type", node.Type, "name", node.Name),
			}
			if shouldFix {
				vdp := varDeclParent
				d.Fix = func(f *rule.Fixer) []rule.Fix {
					letKeywordToken := sourceCode.GetFirstToken(vdp, filterValue(vdp.Kind))
					if letKeywordToken == nil {
						rule.Bail("prefer-const: no %q token in the declaration", vdp.Kind)
					}
					return rule.One(fixTrackerReplaceTextRange(f, sourceCode, vdp.Range, letKeywordToken.Range, "const"))
				}
			}
			ctx.Report(d)
		}
	}

	return rule.Listeners{
		"Program:exit": func(*ast.Node) {
			for _, g := range groupByDestructuring(variables, ignoreReadBeforeAssign) {
				checkGroup(g.nodes)
			}
		},
		"VariableDeclaration": func(node *ast.Node) {
			if node.Kind == "let" && !isInitOfForStatement(node) {
				variables = append(variables, sourceCode.GetDeclaredVariables(node)...)
			}
		},
	}
}
