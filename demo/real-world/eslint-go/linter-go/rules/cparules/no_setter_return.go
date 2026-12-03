// Ports eslint/lib/rules/no-setter-return.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/source"
)

func init() {
	register("no-setter-return", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow returning values from setters",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-setter-return",
			},
			Schema:   `[]`,
			Messages: map[string]string{"returnsValue": "Setter cannot return a value."},
		},
		Create: noSetterReturnCreate,
	})
}

// isSetter is isSetter.
func isSetter(node *ast.Node, sc *source.SourceCode) bool {
	parent := node.Parent
	if (parent.Type == "Property" || parent.Type == "MethodDefinition") && parent.Kind == "set" && parent.Value == node {
		return true
	}
	if parent.Type == "Property" && parent.Value == node {
		if name, ok := getStaticPropertyName(parent); ok && name == "set" &&
			parent.Parent.Type == "ObjectExpression" && isPropertyDescriptor(parent.Parent, sc) {
			return true
		}
	}
	return false
}

func noSetterReturnCreate(ctx *rule.Context) rule.Listeners {
	type info struct {
		upper    *info
		isSetter bool
	}
	var funcInfo *info
	sourceCode := ctx.SourceCode

	enterFunction := func(node *ast.Node) {
		funcInfo = &info{upper: funcInfo, isSetter: isSetter(node, sourceCode)}
	}
	exitFunction := func(node *ast.Node) { funcInfo = funcInfo.upper }
	report := func(node *ast.Node) { ctx.Report(rule.Descriptor{Node: node, MessageID: "returnsValue"}) }

	return rule.Listeners{
		"FunctionDeclaration": enterFunction,
		"FunctionExpression":  enterFunction,
		"ArrowFunctionExpression": func(node *ast.Node) {
			enterFunction(node)
			if funcInfo.isSetter && node.ExpressionBody {
				report(node.Body)
			}
		},
		"FunctionDeclaration:exit":     exitFunction,
		"FunctionExpression:exit":      exitFunction,
		"ArrowFunctionExpression:exit": exitFunction,
		"ReturnStatement": func(node *ast.Node) {
			if funcInfo != nil && funcInfo.isSetter && node.Argument != nil {
				report(node)
			}
		},
	}
}
