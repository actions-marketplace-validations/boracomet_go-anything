// Ports eslint/lib/rules/getter-return.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/jsval"
	"eslintgo/rule"
)

func init() {
	register("getter-return", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"allowImplicit": false}]`,
			Docs: rule.Docs{
				Description: "Enforce `return` statements in getters",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/getter-return",
			},
			Schema: `[{"type": "object", "properties": {"allowImplicit": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"expected":       "Expected to return a value in {{name}}.",
				"expectedAlways": "Expected {{name}} to always return a value.",
			},
		},
		Create: getterReturnCreate,
	})
}

type grFuncInfo struct {
	upper           *grFuncInfo
	codePath        *codepath.CodePath
	hasReturn       bool
	shouldCheck     bool
	node            *ast.Node
	currentSegments *segSet
}

func getterReturnCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	allowImplicit := jsval.Truthy(opts.Value("allowImplicit"))
	sourceCode := ctx.SourceCode

	funcInfo := &grFuncInfo{currentSegments: newSegSet()}

	checkLastSegment := func(node *ast.Node) {
		if funcInfo.shouldCheck && isAnySegmentReachable(funcInfo.currentSegments.items()) {
			loc := getFunctionHeadLoc(node, sourceCode)
			id := "expected"
			if funcInfo.hasReturn {
				id = "expectedAlways"
			}
			ctx.Report(rule.Descriptor{
				Node:      node,
				Loc:       &loc,
				MessageID: id,
				Data:      rule.D("name", getFunctionNameWithKind(funcInfo.node)),
			})
		}
	}

	isGetter := func(node *ast.Node) bool {
		parent := node.Parent
		if (node.Type == "FunctionExpression" || node.Type == "ArrowFunctionExpression") &&
			node.Body.Type == "BlockStatement" {
			if parent.Kind == "get" {
				return true
			}
			if parent.Type == "Property" {
				if name, ok := getStaticPropertyName(parent); ok && name == "get" &&
					parent.Parent.Type == "ObjectExpression" &&
					isPropertyDescriptor(parent.Parent, sourceCode) {
					return true
				}
			}
		}
		return false
	}

	return rule.Listeners{
		"onCodePathStart": func(codePath *codepath.CodePath, node *ast.Node) {
			funcInfo = &grFuncInfo{
				upper:           funcInfo,
				codePath:        codePath,
				shouldCheck:     isGetter(node),
				node:            node,
				currentSegments: newSegSet(),
			}
		},
		"onCodePathEnd": func(codePath *codepath.CodePath, node *ast.Node) {
			funcInfo = funcInfo.upper
		},
		"onUnreachableCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.add(segment)
		},
		"onUnreachableCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.delete(segment)
		},
		"onCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.add(segment)
		},
		"onCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			funcInfo.currentSegments.delete(segment)
		},
		"ReturnStatement": func(node *ast.Node) {
			if funcInfo.shouldCheck {
				funcInfo.hasReturn = true
				if !allowImplicit && node.Argument == nil {
					ctx.Report(rule.Descriptor{
						Node:      node,
						MessageID: "expected",
						Data:      rule.D("name", getFunctionNameWithKind(funcInfo.node)),
					})
				}
			}
		},
		"FunctionExpression:exit":      checkLastSegment,
		"ArrowFunctionExpression:exit": checkLastSegment,
	}
}
