// Ports eslint/lib/rules/constructor-super.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/rule"
)

func init() {
	register("constructor-super", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Require `super()` calls in constructors",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/constructor-super",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"missingSome": "Lacked a call of 'super()' in some code paths.",
				"missingAll":  "Expected to call 'super()'.",
				"duplicate":   "Unexpected duplicate 'super()'.",
				"badSuper":    "Unexpected 'super()' because 'super' is not a constructor.",
			},
		},
		Create: constructorSuperCreate,
	})
}

// isConstructorFunction is isConstructorFunction.
func isConstructorFunction(node *ast.Node) bool {
	return node.Type == "FunctionExpression" &&
		node.Parent.Type == "MethodDefinition" &&
		node.Parent.Kind == "constructor"
}

// isPossibleConstructor is isPossibleConstructor.
func isPossibleConstructor(node *ast.Node) bool {
	if node == nil {
		return false
	}
	switch node.Type {
	case "ClassExpression", "FunctionExpression", "ThisExpression", "MemberExpression",
		"CallExpression", "NewExpression", "ChainExpression", "YieldExpression",
		"TaggedTemplateExpression", "MetaProperty":
		return true
	case "Identifier":
		return node.Name != "undefined"
	case "AssignmentExpression":
		if node.Operator == "=" || node.Operator == "&&=" {
			return isPossibleConstructor(node.Right)
		}
		if node.Operator == "||=" || node.Operator == "??=" {
			return isPossibleConstructor(node.Left) || isPossibleConstructor(node.Right)
		}
		return false
	case "LogicalExpression":
		if node.Operator == "&&" {
			return isPossibleConstructor(node.Right)
		}
		return isPossibleConstructor(node.Left) || isPossibleConstructor(node.Right)
	case "ConditionalExpression":
		return isPossibleConstructor(node.Alternate) || isPossibleConstructor(node.Consequent)
	case "SequenceExpression":
		return isPossibleConstructor(node.Expressions[len(node.Expressions)-1])
	}
	return false
}

type csSegmentInfo struct {
	calledInEveryPaths bool
	calledInSomePaths  bool
	validNodes         []*ast.Node
}

type csFuncInfo struct {
	upper              *csFuncInfo
	isConstructor      bool
	hasExtends         bool
	superIsConstructor bool
	codePath           *codepath.CodePath
	currentSegments    *segSet
}

func constructorSuperCreate(ctx *rule.Context) rule.Listeners {
	var funcInfo *csFuncInfo
	segInfoMap := map[*codepath.CodePathSegment]*csSegmentInfo{}

	info := func(segment *codepath.CodePathSegment) *csSegmentInfo {
		i := segInfoMap[segment]
		if i == nil {
			rule.Bail("constructor-super: segment without info (TypeError in the JavaScript)")
		}
		return i
	}
	isCalledInSomePath := func(segment *codepath.CodePathSegment) bool {
		return segment.Reachable && info(segment).calledInSomePaths
	}
	hasSegmentBeenSeen := func(segment *codepath.CodePathSegment) bool {
		return segInfoMap[segment] != nil
	}
	isCalledInEveryPath := func(segment *codepath.CodePathSegment) bool {
		return segment.Reachable && info(segment).calledInEveryPaths
	}
	some := func(list []*codepath.CodePathSegment, f func(*codepath.CodePathSegment) bool) bool {
		for _, s := range list {
			if f(s) {
				return true
			}
		}
		return false
	}
	every := func(list []*codepath.CodePathSegment, f func(*codepath.CodePathSegment) bool) bool {
		for _, s := range list {
			if !f(s) {
				return false
			}
		}
		return true
	}
	filter := func(list []*codepath.CodePathSegment, f func(*codepath.CodePathSegment) bool) []*codepath.CodePathSegment {
		var out []*codepath.CodePathSegment
		for _, s := range list {
			if f(s) {
				out = append(out, s)
			}
		}
		return out
	}

	return rule.Listeners{
		"onCodePathStart": func(codePath *codepath.CodePath, node *ast.Node) {
			if isConstructorFunction(node) {
				classNode := node.Parent.Parent.Parent
				superClass := classNode.SuperClass
				funcInfo = &csFuncInfo{
					upper:              funcInfo,
					isConstructor:      true,
					hasExtends:         superClass != nil,
					superIsConstructor: isPossibleConstructor(superClass),
					codePath:           codePath,
					currentSegments:    newSegSet(),
				}
			} else {
				funcInfo = &csFuncInfo{upper: funcInfo, codePath: codePath, currentSegments: newSegSet()}
			}
		},
		"onCodePathEnd": func(codePath *codepath.CodePath, node *ast.Node) {
			hasExtends := funcInfo.hasExtends
			funcInfo = funcInfo.upper
			if !hasExtends {
				return
			}
			returnedSegments := codePath.ReturnedSegments()
			calledInEveryPaths := every(returnedSegments, isCalledInEveryPath)
			calledInSomePaths := some(returnedSegments, isCalledInSomePath)
			if !calledInEveryPaths {
				id := "missingAll"
				if calledInSomePaths {
					id = "missingSome"
				}
				ctx.Report(rule.Descriptor{MessageID: id, Node: node.Parent})
			}
		},
		"onCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.add(segment)
			if !(funcInfo.isConstructor && funcInfo.hasExtends) {
				return
			}
			i := &csSegmentInfo{}
			segInfoMap[segment] = i
			seenPrevSegments := filter(segment.PrevSegments, hasSegmentBeenSeen)
			if len(seenPrevSegments) > 0 {
				i.calledInSomePaths = some(seenPrevSegments, isCalledInSomePath)
				i.calledInEveryPaths = every(seenPrevSegments, isCalledInEveryPath)
			}
			if node.Parent != nil && node.Parent.Type == "ForStatement" && node.Parent.Update == node {
				i.calledInEveryPaths = true
			}
		},
		"onUnreachableCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.add(segment)
		},
		"onUnreachableCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.delete(segment)
		},
		"onCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.delete(segment)
		},
		"onCodePathSegmentLoop": func(fromSegment, toSegment *codepath.CodePathSegment, node *ast.Node) {
			if !(funcInfo.isConstructor && funcInfo.hasExtends) {
				return
			}
			funcInfo.codePath.TraverseSegments(&codepath.TraverseOptions{First: toSegment, Last: fromSegment},
				func(segment *codepath.CodePathSegment, controller *codepath.TraverseController) {
					i := segInfoMap[segment]
					if i == nil {
						controller.Skip()
						return
					}
					seenPrevSegments := filter(segment.PrevSegments, hasSegmentBeenSeen)
					calledInSomePreviousPaths := some(seenPrevSegments, isCalledInSomePath)
					calledInEveryPreviousPaths := every(seenPrevSegments, isCalledInEveryPath)
					i.calledInSomePaths = i.calledInSomePaths || calledInSomePreviousPaths
					i.calledInEveryPaths = i.calledInEveryPaths || calledInEveryPreviousPaths
					if calledInSomePreviousPaths {
						nodes := i.validNodes
						i.validNodes = nil
						for _, n := range nodes {
							ctx.Report(rule.Descriptor{MessageID: "duplicate", Node: n})
						}
					}
				})
		},
		"CallExpression:exit": func(node *ast.Node) {
			if !(funcInfo.isConstructor && funcInfo.hasExtends) {
				return
			}
			if node.Callee.Type != "Super" {
				return
			}
			duplicate := false
			var i *csSegmentInfo
			for _, segment := range funcInfo.currentSegments.items() {
				if segment.Reachable {
					i = info(segment)
					duplicate = duplicate || i.calledInSomePaths
					i.calledInSomePaths = true
					i.calledInEveryPaths = true
				}
			}
			if i != nil {
				if duplicate {
					ctx.Report(rule.Descriptor{MessageID: "duplicate", Node: node})
				} else if !funcInfo.superIsConstructor {
					ctx.Report(rule.Descriptor{MessageID: "badSuper", Node: node})
				} else {
					i.validNodes = append(i.validNodes, node)
				}
			}
		},
		"ReturnStatement": func(node *ast.Node) {
			if !(funcInfo.isConstructor && funcInfo.hasExtends) {
				return
			}
			if node.Argument == nil {
				return
			}
			for _, segment := range funcInfo.currentSegments.items() {
				if segment.Reachable {
					i := info(segment)
					i.calledInSomePaths = true
					i.calledInEveryPaths = true
				}
			}
		},
	}
}
