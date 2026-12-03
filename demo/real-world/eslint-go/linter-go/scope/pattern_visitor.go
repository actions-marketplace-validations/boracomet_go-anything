// Ports eslint-scope 9.1.2 lib/pattern-visitor.js (dist/eslint-scope.cjs) and esrecurse
// 4.3.0's Visitor#visitChildren (esrecurse.js), which every visitor here falls back to.

package scope

import "eslintgo/ast"

// visitChildren is esrecurse's Visitor#visitChildren: the node's children under
// childVisitorKeys (the fallback adds nothing: a Go node holds no other children), each passed
// to visit.
func visitChildren(keys map[string][]string, node *ast.Node, visit func(*ast.Node)) {
	if node == nil {
		return
	}
	for _, k := range keys[node.Type] {
		one, many, isList := node.Field(k)
		if isList {
			for _, c := range many {
				if c != nil {
					visit(c)
				}
			}
		} else if one != nil {
			visit(one)
		}
	}
}

// isPattern is PatternVisitor.isPattern.
func isPattern(node *ast.Node) bool {
	switch node.Type {
	case "Identifier", "ObjectPattern", "ArrayPattern", "SpreadElement", "RestElement", "AssignmentPattern":
		return true
	}
	return false
}

// patternInfo is the second argument of a pattern callback.
type patternInfo struct {
	topLevel    bool
	rest        bool
	assignments []*ast.Node
}

type patternCallback func(pattern *ast.Node, info patternInfo)

// patternVisitor visits the identifiers of a pattern and collects its right hand nodes.
type patternVisitor struct {
	keys           map[string][]string
	rootPattern    *ast.Node
	callback       patternCallback
	assignments    []*ast.Node
	rightHandNodes []*ast.Node
	restElements   []*ast.Node
}

func newPatternVisitor(options Options, rootPattern *ast.Node, callback patternCallback) *patternVisitor {
	return &patternVisitor{keys: options.ChildVisitorKeys, rootPattern: rootPattern, callback: callback}
}

func (v *patternVisitor) visit(node *ast.Node) {
	if node == nil {
		return
	}
	switch node.Type {
	case "Identifier":
		var lastRestElement *ast.Node
		if n := len(v.restElements); n > 0 {
			lastRestElement = v.restElements[n-1]
		}
		v.callback(node, patternInfo{
			topLevel:    node == v.rootPattern,
			rest:        lastRestElement != nil && lastRestElement.Argument == node,
			assignments: v.assignments,
		})
	case "Property":
		// Computed property's key is a right hand node.
		if node.Computed {
			v.rightHandNodes = append(v.rightHandNodes, node.Key)
		}
		v.visit(node.Value)
	case "ArrayPattern":
		for _, element := range node.Elements {
			v.visit(element)
		}
	case "AssignmentPattern":
		v.assignments = append(v.assignments, node)
		v.visit(node.Left)
		v.rightHandNodes = append(v.rightHandNodes, node.Right)
		v.assignments = v.assignments[:len(v.assignments)-1]
	case "RestElement":
		v.restElements = append(v.restElements, node)
		v.visit(node.Argument)
		v.restElements = v.restElements[:len(v.restElements)-1]
	case "MemberExpression":
		// Computed property's key is a right hand node.
		if node.Computed {
			v.rightHandNodes = append(v.rightHandNodes, node.Property)
		}
		// the object is only read, write to its property.
		v.rightHandNodes = append(v.rightHandNodes, node.Object)
	case "SpreadElement":
		v.visit(node.Argument)
	case "ArrayExpression":
		for _, e := range node.Elements {
			v.visit(e)
		}
	case "AssignmentExpression":
		v.assignments = append(v.assignments, node)
		v.visit(node.Left)
		v.rightHandNodes = append(v.rightHandNodes, node.Right)
		v.assignments = v.assignments[:len(v.assignments)-1]
	case "CallExpression":
		// arguments are right hand nodes.
		v.rightHandNodes = append(v.rightHandNodes, node.Arguments...)
		v.visit(node.Callee)
	default:
		visitChildren(v.keys, node, v.visit)
	}
}
