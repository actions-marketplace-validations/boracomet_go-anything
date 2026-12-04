// Port of Prettier 3.10.1 src/language-js/print/function-parameters.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// functionParameterDanglingCommentFilter: arrow functions can have dangling comments outside
// their parameter list.
func functionParameterDanglingCommentFilter(c *ast.Node) bool {
	return commentMarker(c) != "commentBeforeArrow"
}

// printFunctionParameters is printFunctionParameters(path, options, print,
// shouldExpandParameters, shouldPrintTypeParameters).
func (p *printer) printFunctionParameters(expandArg bool, printTypeParams bool) D {
	functionNode := p.path.Node()
	parameters := getFunctionParameters(functionNode)
	var typeParametersDoc D = ""
	if printTypeParams && functionNode.N("typeParameters") != nil {
		typeParametersDoc = p.print("typeParameters")
	}

	if len(parameters) == 0 {
		return []D{
			typeParametersDoc,
			"(",
			p.printDanglingCommentsInList(functionParameterDanglingCommentFilter),
			")",
		}
	}

	parent := p.path.Parent()
	isParametersInTestCall := isTestCall(parent, nil)
	shouldHugParameters := p.shouldHugTheOnlyFunctionParameter(functionNode)
	var printed []D
	iterateFunctionParametersPath(p.path, func(index int) {
		isLastParameter := index == len(parameters)-1
		if isLastParameter && functionNode.N("rest") != nil {
			printed = append(printed, "...")
		}
		printed = append(printed, p.print())
		if isLastParameter {
			return
		}
		printed = append(printed, ",")
		if isParametersInTestCall || shouldHugParameters {
			printed = append(printed, " ")
		} else if p.isNextLineEmpty(parameters[index]) {
			printed = append(printed, doc.Hardline, doc.Hardline)
		} else {
			printed = append(printed, doc.LineD)
		}
	})

	// If the parent is a call with the first/last argument expansion and this is the
	// params of the first/last argument, we don't want the arguments to break and instead
	// want the whole expression to be on a new line.
	if expandArg && !isDecoratedFunction(p.path) {
		if doc.WillBreak(typeParametersDoc) || doc.WillBreak(printed) {
			// Removing lines in this case leads to broken or ugly output
			panic(argExpansionBailout{})
		}
		return doc.GroupB([]D{
			doc.RemoveLines(typeParametersDoc),
			"(",
			doc.RemoveLines(printed),
			")",
		})
	}

	// Single object destructuring should hug
	//
	// function({
	//   a,
	//   b,
	//   c
	// }) {}
	hasNotParameterDecorator := true
	for _, param := range parameters {
		if isNonEmptyArray(param.L("decorators")) {
			hasNotParameterDecorator = false
			break
		}
	}
	if shouldHugParameters && hasNotParameterDecorator {
		return append(append([]D{typeParametersDoc, "("}, printed...), ")")
	}

	// don't break in specs, eg; `it("should maintain parens around done even when long", (done) => {})`
	if isParametersInTestCall {
		return append(append([]D{typeParametersDoc, "("}, printed...), ")")
	}

	// isFlowShorthandWithOneArg needs a parameter whose `name` is null (Flow's
	// FunctionTypeParam) under a Flow parent; it never holds for the typescript-estree AST.
	if isFlowShorthandParent(functionNode, parent) {
		p.unsupported("flow function type shorthand")
	}

	var trailingComma D = ""
	if !hasRestParameter(functionNode) && p.path.Root().Type != "NGRoot" {
		trailingComma = p.printTrailingComma("all")
	}
	return []D{
		typeParametersDoc,
		"(",
		doc.IndentB(append([]D{doc.Softline}, printed...)),
		trailingComma,
		doc.Softline,
		")",
	}
}

// isFlowShorthandParent reports the Flow parents of isFlowShorthandWithOneArg (refused).
func isFlowShorthandParent(functionNode, parent *ast.Node) bool {
	if functionNode.Type == "ConstructorTypeAnnotation" || parent == nil {
		return false
	}
	switch parent.Type {
	case "ObjectTypeProperty", "TypeAlias", "UnionTypeAnnotation", "IntersectionTypeAnnotation", "FunctionTypeAnnotation":
		return true
	case "TypeAnnotation":
		return true
	}
	return false
}

func (p *printer) shouldHugTheOnlyFunctionParameter(n *ast.Node) bool {
	if n == nil {
		return false
	}
	parameters := getFunctionParameters(n)
	if len(parameters) != 1 {
		return false
	}
	parameter := parameters[0]
	if hasComment(parameter, 0) {
		return false
	}
	switch {
	case parameter.Type == "ObjectPattern" || parameter.Type == "ArrayPattern":
		return true
	case parameter.Type == "Identifier":
		ta := parameter.N("typeAnnotation")
		return isTypeAnnotation(ta) && isObjectType(ta.N("typeAnnotation"))
	case parameter.Type == "FunctionTypeParam":
		return isObjectType(parameter.N("typeAnnotation")) && parameter != n.N("rest")
	case parameter.Type == "AssignmentPattern":
		left, right := parameter.N("left"), parameter.N("right")
		return (left.Type == "ObjectPattern" || left.Type == "ArrayPattern") &&
			(right.Type == "Identifier" ||
				(isObjectExpression(right) && len(right.L("properties")) == 0) ||
				(isArrayExpression(right) && len(right.L("elements")) == 0))
	}
	return false
}

func getReturnTypeNode(functionNode *ast.Node) *ast.Node {
	var returnTypeNode *ast.Node
	if rt := functionNode.N("returnType"); rt != nil {
		returnTypeNode = rt
		if t := returnTypeNode.N("typeAnnotation"); t != nil {
			returnTypeNode = t
		}
	} else if t := functionNode.N("typeAnnotation"); t != nil {
		returnTypeNode = t
	}
	return returnTypeNode
}

// shouldGroupFunctionParameters: when parameters are grouped, the return type annotation
// breaks first.
func (p *printer) shouldGroupFunctionParameters(fn *ast.Node, returnTypeDoc D) bool {
	returnTypeNode := getReturnTypeNode(fn)
	if returnTypeNode == nil {
		return false
	}

	if tp := fn.N("typeParameters"); tp != nil {
		if typeParameters, ok := tp.Get("params"); ok && typeParameters != nil {
			params := tp.L("params")
			if len(params) > 1 {
				return false
			}
			if len(params) == 1 {
				typeParameter := params[0]
				if typeParameter.N("constraint") != nil || typeParameter.N("default") != nil {
					return false
				}
			}
		}
	}

	return len(getFunctionParameters(fn)) == 1 &&
		(isObjectType(returnTypeNode) || doc.WillBreak(returnTypeDoc))
}

// isDecoratedFunction: the arrow function should be kept hugged even if its signature breaks.
//
//	const decoratedFn = decorator(param1, param2)((
//	  ...
//	) => {
//	  ...
//	});
func isDecoratedFunction(path *AstPath) bool {
	return path.Match(
		func(n *ast.Node, _ string, _ int) bool {
			return n.Type == "ArrowFunctionExpression" && n.N("body").Type == "BlockStatement"
		},
		func(n *ast.Node, name string, _ int) bool {
			if n.Type == "CallExpression" && name == "arguments" && len(n.L("arguments")) == 1 &&
				n.N("callee").Type == "CallExpression" {
				decorator := n.N("callee").N("callee")
				return decorator.Type == "Identifier" ||
					(decorator.Type == "MemberExpression" && !decorator.B("computed") &&
						decorator.N("object").Type == "Identifier" &&
						decorator.N("property").Type == "Identifier")
			}
			return false
		},
		func(n *ast.Node, name string, _ int) bool {
			if n.Type == "VariableDeclarator" && name == "init" {
				return true
			}
			if n.Type == "ExportDefaultDeclaration" && name == "declaration" {
				return true
			}
			if isExportAssignment(n) && name == "expression" {
				return true
			}
			if n.Type == "AssignmentExpression" && name == "right" {
				left := n.N("left")
				return left.Type == "MemberExpression" &&
					left.N("object").Type == "Identifier" && left.N("object").S("name") == "module" &&
					left.N("property").Type == "Identifier" && left.N("property").S("name") == "exports"
			}
			return false
		},
		func(n *ast.Node, _ string, _ int) bool {
			return n.Type != "VariableDeclaration" ||
				(n.S("kind") == "const" && len(n.L("declarations")) == 1)
		},
	)
}

func (p *printer) shouldBreakFunctionParameters(n *ast.Node) bool {
	parameters := getFunctionParameters(n)
	if len(parameters) <= 1 {
		return false
	}
	for _, param := range parameters {
		if isParameterProperty(param) {
			return true
		}
	}
	return false
}

func (p *printer) shouldHugTheOnlyParameter(n *ast.Node, name string) bool {
	return (name == "params" || name == "this" || name == "rest") &&
		p.shouldHugTheOnlyFunctionParameter(n)
}
