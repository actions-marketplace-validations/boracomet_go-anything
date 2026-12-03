// Ports eslint/lib/rules/no-this-before-super.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/rule"
)

func init() {
	register("no-this-before-super", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow `this`/`super` before calling `super()` in constructors",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-this-before-super",
			},
			Schema:   `[]`,
			Messages: map[string]string{"noBeforeSuper": "'{{kind}}' is not allowed before 'super()'."},
		},
		Create: noThisBeforeSuperCreate,
	})
}

type ntbsSegmentInfo struct {
	superCalled  bool
	invalidNodes []*ast.Node
}

type ntbsFuncInfo struct {
	upper           *ntbsFuncInfo
	isConstructor   bool
	hasExtends      bool
	codePath        *codepath.CodePath
	currentSegments *segSet
}

func noThisBeforeSuperCreate(ctx *rule.Context) rule.Listeners {
	var funcInfo *ntbsFuncInfo
	segInfoMap := map[*codepath.CodePathSegment]*ntbsSegmentInfo{}

	isCalled := func(segment *codepath.CodePathSegment) bool {
		if !segment.Reachable {
			return true
		}
		i := segInfoMap[segment]
		return i != nil && i.superCalled
	}
	isInConstructorOfDerivedClass := func() bool {
		return funcInfo != nil && funcInfo.isConstructor && funcInfo.hasExtends
	}
	isEverySegmentCalled := func(segments []*codepath.CodePathSegment) bool {
		for _, s := range segments {
			if !isCalled(s) {
				return false
			}
		}
		return true
	}
	isBeforeCallOfSuper := func() bool {
		return isInConstructorOfDerivedClass() && !isEverySegmentCalled(funcInfo.currentSegments.items())
	}
	mustInfo := func(segment *codepath.CodePathSegment) *ntbsSegmentInfo {
		i := segInfoMap[segment]
		if i == nil {
			rule.Bail("no-this-before-super: segment without info (TypeError in the JavaScript)")
		}
		return i
	}
	setInvalid := func(node *ast.Node) {
		for _, segment := range funcInfo.currentSegments.items() {
			if segment.Reachable {
				i := mustInfo(segment)
				i.invalidNodes = append(i.invalidNodes, node)
			}
		}
	}
	setSuperCalled := func() {
		for _, segment := range funcInfo.currentSegments.items() {
			if segment.Reachable {
				mustInfo(segment).superCalled = true
			}
		}
	}
	prevAllCalled := func(segment *codepath.CodePathSegment) bool {
		return len(segment.PrevSegments) > 0 && isEverySegmentCalled(segment.PrevSegments)
	}

	return rule.Listeners{
		"onCodePathStart": func(codePath *codepath.CodePath, node *ast.Node) {
			if isConstructorFunction(node) {
				classNode := node.Parent.Parent.Parent
				funcInfo = &ntbsFuncInfo{
					upper:           funcInfo,
					isConstructor:   true,
					hasExtends:      classNode.SuperClass != nil && !isNullOrUndefined(classNode.SuperClass),
					codePath:        codePath,
					currentSegments: newSegSet(),
				}
			} else {
				funcInfo = &ntbsFuncInfo{upper: funcInfo, codePath: codePath, currentSegments: newSegSet()}
			}
		},
		"onCodePathEnd": func(codePath *codepath.CodePath, node *ast.Node) {
			isDerivedClass := funcInfo.hasExtends
			funcInfo = funcInfo.upper
			if !isDerivedClass {
				return
			}
			reported := map[*ast.Node]bool{}
			codePath.TraverseSegments(nil, func(segment *codepath.CodePathSegment, controller *codepath.TraverseController) {
				i := mustInfo(segment)
				var invalidNodes []*ast.Node
				for _, n := range i.invalidNodes {
					if !reported[n] {
						invalidNodes = append(invalidNodes, n)
					}
				}
				for _, invalidNode := range invalidNodes {
					reported[invalidNode] = true
					kind := "this"
					if invalidNode.Type == "Super" {
						kind = "super"
					}
					ctx.Report(rule.Descriptor{MessageID: "noBeforeSuper", Node: invalidNode, Data: rule.D("kind", kind)})
				}
				if i.superCalled {
					controller.Skip()
				}
			})
		},
		"onCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.add(segment)
			if !isInConstructorOfDerivedClass() {
				return
			}
			segInfoMap[segment] = &ntbsSegmentInfo{superCalled: prevAllCalled(segment)}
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
			if !isInConstructorOfDerivedClass() {
				return
			}
			funcInfo.codePath.TraverseSegments(&codepath.TraverseOptions{First: toSegment, Last: fromSegment},
				func(segment *codepath.CodePathSegment, controller *codepath.TraverseController) {
					i := segInfoMap[segment]
					if i == nil {
						i = &ntbsSegmentInfo{}
					}
					if i.superCalled {
						controller.Skip()
					} else if prevAllCalled(segment) {
						i.superCalled = true
					}
					segInfoMap[segment] = i
				})
		},
		"ThisExpression": func(node *ast.Node) {
			if isBeforeCallOfSuper() {
				setInvalid(node)
			}
		},
		"Super": func(node *ast.Node) {
			if !isCallee(node) && isBeforeCallOfSuper() {
				setInvalid(node)
			}
		},
		"CallExpression:exit": func(node *ast.Node) {
			if node.Callee.Type == "Super" && isBeforeCallOfSuper() {
				setSuperCalled()
			}
		},
		"Program:exit": func(node *ast.Node) {
			segInfoMap = map[*codepath.CodePathSegment]*ntbsSegmentInfo{}
		},
	}
}
