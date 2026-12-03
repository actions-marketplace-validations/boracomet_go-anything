// Port of Prettier 3.10.1 src/language-js/print/function.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

func isMethodValue(path *AstPath) bool {
	n, key, parent := path.Node(), path.Key(), path.Parent()
	if key != "value" || n.Type != "FunctionExpression" || parent == nil {
		return false
	}
	switch parent.Type {
	case "ObjectMethod", "ClassMethod", "ClassPrivateMethod", "MethodDefinition",
		"TSAbstractMethodDefinition", "TSDeclareMethod":
		return true
	}
	return parent.Type == "Property" && isMethod(parent)
}

// printFunction prints FunctionDeclaration, FunctionExpression and TSDeclareFunction
// (HookDeclaration is Flow only).
func (p *printer) printFunction(args *printArgs) D {
	if isMethodValue(p.path) {
		return p.printMethodValue()
	}

	n := p.path.Node()
	if n.Type == "HookDeclaration" {
		p.unsupported("HookDeclaration")
	}

	shouldExpandParameters := false
	if n.Type == "FunctionExpression" && args != nil && args.expandLastArg {
		parent := p.path.Parent()
		if isCallExpression(parent) {
			if len(getCallArguments(parent)) > 1 {
				shouldExpandParameters = true
			} else {
				all := true
				for _, param := range getFunctionParameters(n) {
					if !(param.Type == "Identifier" && param.N("typeAnnotation") == nil) {
						all = false
						break
					}
				}
				shouldExpandParameters = all
			}
		}
	}

	parametersDoc := p.printFunctionParameters(shouldExpandParameters, false)
	returnTypeDoc := p.printReturnType()
	shouldGroupParameters := p.shouldGroupFunctionParameters(n, returnTypeDoc)

	var async, gen, id, bodySpace, semi D = "", "", "", "", ""
	if n.B("async") {
		async = "async "
	}
	if n.B("generator") {
		gen = "*"
	}
	if n.N("id") != nil {
		id = p.print("id")
	}
	var params D = parametersDoc
	if shouldGroupParameters {
		params = doc.GroupB(parametersDoc)
	}
	if n.N("body") != nil {
		bodySpace = " "
	}
	typeParams := p.print("typeParameters")
	group := doc.GroupB([]D{params, returnTypeDoc})
	body := p.print("body")
	if n.B("declare") || n.N("body") == nil {
		semi = p.printSemicolon()
	}
	return []D{
		p.printDeclareToken(),
		async,
		"function",
		gen,
		" ",
		id,
		typeParams,
		group,
		bodySpace,
		body,
		semi,
	}
}

// printMethod prints object and class methods (Property with method/get/set,
// MethodDefinition, TSAbstractMethodDefinition, TSDeclareMethod).
func (p *printer) printMethod() D {
	n := p.path.Node()
	kind := n.S("kind")
	value := n.N("value")
	if value == nil {
		value = n
	}
	var parts []D

	if kind == "" || kind == "init" || kind == "method" || kind == "constructor" {
		if value.B("async") {
			parts = append(parts, "async ")
		}
	} else {
		if kind != "get" && kind != "set" {
			p.unsupported("method kind %s", kind)
		}
		parts = append(parts, kind, " ")
	}

	// A `getter`/`setter` can't be a generator, but it's recoverable
	if value.B("generator") {
		parts = append(parts, "*")
	}

	key := p.printKey()
	var opt D = ""
	if n.B("optional") {
		opt = "?"
	}
	var v D
	if n == value {
		v = p.printMethodValue()
	} else {
		v = p.print("value")
	}
	parts = append(parts, key, opt, v)

	return parts
}

// printMethodValue prints the function part of a method (its value FunctionExpression or
// TSEmptyBodyFunctionExpression).
func (p *printer) printMethodValue() D {
	n := p.path.Node()
	parametersDoc := p.printFunctionParameters(false, false)
	returnTypeDoc := p.printReturnType()
	shouldBreakParameters := p.shouldBreakFunctionParameters(n)
	shouldGroupParameters := p.shouldGroupFunctionParameters(n, returnTypeDoc)
	var params D
	switch {
	case shouldBreakParameters:
		params = doc.GroupOpts(parametersDoc, true, nil)
	case shouldGroupParameters:
		params = doc.GroupB(parametersDoc)
	default:
		params = parametersDoc
	}
	parts := []D{
		p.print("typeParameters"),
		doc.GroupB([]D{params, returnTypeDoc}),
	}

	if n.N("body") != nil {
		parts = append(parts, " ", p.print("body"))
	} else {
		parts = append(parts, p.printSemicolon())
	}

	return parts
}

func canPrintParamsWithoutParens(n *ast.Node) bool {
	parameters := getFunctionParameters(n)
	return len(parameters) == 1 &&
		n.N("typeParameters") == nil &&
		!hasComment(n, cfDangling) &&
		parameters[0].Type == "Identifier" &&
		parameters[0].N("typeAnnotation") == nil &&
		!hasComment(parameters[0], 0) &&
		!parameters[0].B("optional") &&
		n.N("predicate") == nil &&
		n.N("returnType") == nil
}

func (p *printer) shouldPrintParamsWithoutParens() bool {
	if p.o.ArrowParens == "always" || p.o.ArrowParens == "" {
		return false
	}
	if p.o.ArrowParens == "avoid" {
		return canPrintParamsWithoutParens(p.path.Node())
	}
	// Fallback default; should be unreachable
	return false
}

func (p *printer) printReturnType() D {
	n := p.path.Node()
	returnType := p.printTypeAnnotationProperty("returnType")

	parts := []D{returnType}

	if n.N("predicate") != nil {
		parts = append(parts, p.print("predicate"))
	}

	return parts
}
