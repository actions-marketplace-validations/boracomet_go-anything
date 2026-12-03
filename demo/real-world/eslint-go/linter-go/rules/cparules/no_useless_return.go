// Ports eslint/lib/rules/no-useless-return.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/rule"
)

func init() {
	register("no-useless-return", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow redundant return statements",
				Recommended: false,
				URL:         "https://eslint.org/docs/latest/rules/no-useless-return",
			},
			Fixable:  "code",
			Schema:   `[]`,
			Messages: map[string]string{"unnecessaryReturn": "Unnecessary return statement."},
		},
		Create: noUselessReturnCreate,
	})
}

// removeNode is remove(array, element).
func removeNode(array []*ast.Node, element *ast.Node) []*ast.Node {
	for i, x := range array {
		if x == element {
			return append(array[:i:i], array[i+1:]...)
		}
	}
	return array
}

// isRemovable is isRemovable.
func isRemovable(node *ast.Node) bool { return statementListParents[node.Parent.Type] }

// isInFinally is isInFinally.
func isInFinally(node *ast.Node) bool {
	for cur := node; cur != nil && cur.Parent != nil && !isFunction(cur); cur = cur.Parent {
		if cur.Parent.Type == "TryStatement" && cur.Parent.Finalizer == cur {
			return true
		}
	}
	return false
}

type nurSegmentInfo struct {
	uselessReturns []*ast.Node
	returned       bool
}

type nurScopeInfo struct {
	upper                       *nurScopeInfo
	uselessReturns              []*ast.Node
	traversedTryBlockStatements []*ast.Node
	codePath                    *codepath.CodePath
	currentSegments             *segSet
}

func noUselessReturnCreate(ctx *rule.Context) rule.Listeners {
	segmentInfoMap := map[*codepath.CodePathSegment]*nurSegmentInfo{}
	sourceCode := ctx.SourceCode
	var scopeInfo *nurScopeInfo

	isReturned := func(segment *codepath.CodePathSegment) bool {
		info := segmentInfoMap[segment]
		return info == nil || info.returned
	}

	var getUselessReturns func(uselessReturns []*ast.Node, prevSegments []*codepath.CodePathSegment, traversed map[*codepath.CodePathSegment]bool) []*ast.Node
	getUselessReturns = func(uselessReturns []*ast.Node, prevSegments []*codepath.CodePathSegment, traversed map[*codepath.CodePathSegment]bool) []*ast.Node {
		if traversed == nil {
			traversed = map[*codepath.CodePathSegment]bool{}
		}
		for _, segment := range prevSegments {
			if !segment.Reachable {
				if !traversed[segment] {
					traversed[segment] = true
					var prev []*codepath.CodePathSegment
					for _, p := range segment.AllPrevSegments {
						if isReturned(p) {
							prev = append(prev, p)
						}
					}
					uselessReturns = getUselessReturns(uselessReturns, prev, traversed)
				}
				continue
			}
			if info, ok := segmentInfoMap[segment]; ok {
				uselessReturns = append(uselessReturns, info.uselessReturns...)
			}
		}
		return uselessReturns
	}

	var markReturnStatementsOnSegmentAsUsed func(segment *codepath.CodePathSegment, used map[*codepath.CodePathSegment]bool)
	markReturnStatementsOnSegmentAsUsed = func(segment *codepath.CodePathSegment, used map[*codepath.CodePathSegment]bool) {
		if !segment.Reachable {
			used[segment] = true
			var prev []*codepath.CodePathSegment
			for _, p := range segment.AllPrevSegments {
				if isReturned(p) && !used[p] {
					prev = append(prev, p)
				}
			}
			for _, p := range prev {
				markReturnStatementsOnSegmentAsUsed(p, used)
			}
			return
		}
		info := segmentInfoMap[segment]
		if info == nil {
			return
		}
		var kept []*ast.Node
		for _, node := range info.uselessReturns {
			if len(scopeInfo.traversedTryBlockStatements) > 0 {
				inRange := false
				for _, b := range scopeInfo.traversedTryBlockStatements {
					if node.Range[0] >= b.Range[0] && node.Range[1] <= b.Range[1] {
						inRange = true
						break
					}
				}
				if inRange {
					kept = append(kept, node)
					continue
				}
			}
			scopeInfo.uselessReturns = removeNode(scopeInfo.uselessReturns, node)
		}
		info.uselessReturns = kept
	}

	markReturnStatementsOnCurrentSegmentsAsUsed := func(node *ast.Node) {
		for _, segment := range scopeInfo.currentSegments.items() {
			markReturnStatementsOnSegmentAsUsed(segment, map[*codepath.CodePathSegment]bool{})
		}
	}

	l := rule.Listeners{
		"onCodePathStart": func(codePath *codepath.CodePath, node *ast.Node) {
			scopeInfo = &nurScopeInfo{upper: scopeInfo, codePath: codePath, currentSegments: newSegSet()}
		},
		"onCodePathEnd": func(codePath *codepath.CodePath, node *ast.Node) {
			for _, n := range scopeInfo.uselessReturns {
				n := n
				ctx.Report(rule.Descriptor{
					Node:      n,
					Loc:       &n.Loc,
					MessageID: "unnecessaryReturn",
					Fix: func(f *rule.Fixer) []rule.Fix {
						if isRemovable(n) && len(sourceCode.GetCommentsInside(n)) == 0 {
							return rule.One(newFixTracker(f, sourceCode).retainEnclosingFunction(n).remove(n))
						}
						return nil
					},
				})
			}
			scopeInfo = scopeInfo.upper
		},
		"onCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			scopeInfo.currentSegments.add(segment)
			segmentInfoMap[segment] = &nurSegmentInfo{
				uselessReturns: getUselessReturns(nil, segment.AllPrevSegments, nil),
			}
		},
		"onUnreachableCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			scopeInfo.currentSegments.add(segment)
		},
		"onUnreachableCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			scopeInfo.currentSegments.delete(segment)
		},
		"onCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			scopeInfo.currentSegments.delete(segment)
		},
		"ReturnStatement": func(node *ast.Node) {
			if node.Argument != nil {
				markReturnStatementsOnCurrentSegmentsAsUsed(node)
			}
			if node.Argument != nil || isInLoop(node) || isInFinally(node) ||
				!isAnySegmentReachable(scopeInfo.currentSegments.items()) {
				return
			}
			for _, segment := range scopeInfo.currentSegments.items() {
				if info := segmentInfoMap[segment]; info != nil {
					info.uselessReturns = append(info.uselessReturns, node)
					info.returned = true
				}
			}
			scopeInfo.uselessReturns = append(scopeInfo.uselessReturns, node)
		},
		"TryStatement > BlockStatement.block:exit": func(node *ast.Node) {
			scopeInfo.traversedTryBlockStatements = append(scopeInfo.traversedTryBlockStatements, node)
		},
		"TryStatement:exit": func(node *ast.Node) {
			if n := len(scopeInfo.traversedTryBlockStatements); n > 0 {
				scopeInfo.traversedTryBlockStatements = scopeInfo.traversedTryBlockStatements[:n-1]
			}
		},
	}
	for _, t := range []string{
		"ClassDeclaration", "ContinueStatement", "DebuggerStatement", "DoWhileStatement", "EmptyStatement",
		"ExpressionStatement", "ForInStatement", "ForOfStatement", "ForStatement", "IfStatement",
		"ImportDeclaration", "LabeledStatement", "SwitchStatement", "ThrowStatement", "TryStatement",
		"VariableDeclaration", "WhileStatement", "WithStatement", "ExportNamedDeclaration",
		"ExportDefaultDeclaration", "ExportAllDeclaration",
	} {
		l[t] = markReturnStatementsOnCurrentSegmentsAsUsed
	}
	return l
}
