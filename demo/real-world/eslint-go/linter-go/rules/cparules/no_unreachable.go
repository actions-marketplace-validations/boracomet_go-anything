// Ports eslint/lib/rules/no-unreachable.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/rule"
	"eslintgo/source"
)

func init() {
	register("no-unreachable", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow unreachable code after `return`, `throw`, `continue`, and `break` statements",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unreachable",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unreachableCode": "Unreachable code."},
		},
		Create: noUnreachableCreate,
	})
}

// consecutiveRange is ConsecutiveRange.
type consecutiveRange struct {
	sc        *source.SourceCode
	startNode *ast.Node
	endNode   *ast.Node
}

func (r *consecutiveRange) location() ast.SourceLocation {
	return ast.SourceLocation{Start: r.startNode.Loc.Start, End: r.endNode.Loc.End}
}

func (r *consecutiveRange) isEmpty() bool { return !(r.startNode != nil && r.endNode != nil) }

func (r *consecutiveRange) contains(n source.Ranged) bool {
	return n.Start() >= r.startNode.Range[0] && n.End() <= r.endNode.Range[1]
}

func (r *consecutiveRange) isConsecutive(node *ast.Node) bool {
	t := r.sc.GetTokenBefore(node)
	if t == nil {
		rule.Bail("no-unreachable: no token before the node (TypeError in the JavaScript)")
	}
	return r.contains(t)
}

func (r *consecutiveRange) merge(node *ast.Node) { r.endNode = node }

func (r *consecutiveRange) reset(node *ast.Node) { r.startNode, r.endNode = node, node }

func noUnreachableCreate(ctx *rule.Context) rule.Listeners {
	type constructorInfo struct {
		upper        *constructorInfo
		hasSuperCall bool
	}
	var ctorInfo *constructorInfo
	rng := &consecutiveRange{sc: ctx.SourceCode}
	var codePathSegments []*segSet
	currentCodePathSegments := newSegSet()

	reportIfUnreachable := func(node *ast.Node) {
		var nextNode *ast.Node
		if node != nil && (node.Type == "PropertyDefinition" || !isAnySegmentReachable(currentCodePathSegments.items())) {
			if rng.isEmpty() {
				rng.reset(node)
				return
			}
			if rng.contains(node) {
				return
			}
			if rng.isConsecutive(node) {
				rng.merge(node)
				return
			}
			nextNode = node
		}
		if !rng.isEmpty() {
			loc := rng.location()
			ctx.Report(rule.Descriptor{MessageID: "unreachableCode", Loc: &loc, Node: rng.startNode})
		}
		rng.reset(nextNode)
	}

	l := rule.Listeners{
		"onCodePathStart": func(codePath *codepath.CodePath, node *ast.Node) {
			codePathSegments = append(codePathSegments, currentCodePathSegments)
			currentCodePathSegments = newSegSet()
		},
		"onCodePathEnd": func(codePath *codepath.CodePath, node *ast.Node) {
			currentCodePathSegments = codePathSegments[len(codePathSegments)-1]
			codePathSegments = codePathSegments[:len(codePathSegments)-1]
		},
		"onUnreachableCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.add(segment)
		},
		"onUnreachableCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.delete(segment)
		},
		"onCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.delete(segment)
		},
		"onCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.add(segment)
		},
		"VariableDeclaration": func(node *ast.Node) {
			initialized := false
			for _, d := range node.Declarations {
				if d.Init != nil {
					initialized = true
					break
				}
			}
			if node.Kind != "var" || initialized {
				reportIfUnreachable(node)
			}
		},
		"Program:exit": func(node *ast.Node) { reportIfUnreachable(nil) },
		"MethodDefinition[kind='constructor']": func(node *ast.Node) {
			ctorInfo = &constructorInfo{upper: ctorInfo}
		},
		"MethodDefinition[kind='constructor']:exit": func(node *ast.Node) {
			hasSuperCall := ctorInfo.hasSuperCall
			ctorInfo = ctorInfo.upper
			if node.Value.Body == nil {
				return
			}
			classDefinition := node.Parent.Parent
			if classDefinition.SuperClass != nil && !hasSuperCall {
				for _, element := range classDefinition.Body.BodyList {
					if element.Type == "PropertyDefinition" && !element.Static {
						reportIfUnreachable(element)
					}
				}
			}
		},
		"CallExpression > Super.callee": func(node *ast.Node) {
			if ctorInfo != nil {
				ctorInfo.hasSuperCall = true
			}
		},
	}
	for _, t := range []string{
		"BlockStatement", "BreakStatement", "ClassDeclaration", "ContinueStatement", "DebuggerStatement",
		"DoWhileStatement", "ExpressionStatement", "ForInStatement", "ForOfStatement", "ForStatement",
		"IfStatement", "LabeledStatement", "ReturnStatement", "SwitchStatement", "ThrowStatement",
		"TryStatement", "WhileStatement", "WithStatement", "ExportNamedDeclaration",
		"ExportDefaultDeclaration", "ExportAllDeclaration",
	} {
		l[t] = reportIfUnreachable
	}
	return l
}
