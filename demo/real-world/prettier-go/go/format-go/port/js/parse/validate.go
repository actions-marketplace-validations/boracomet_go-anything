// Syntax checks typescript-estree 8.72.2 performs while converting (dist/check-syntax-errors.js)
// that the parser does not already make, run over the finished tree.
//
// typescript-estree is MIT licensed, Copyright (c) 2019 typescript-eslint and other
// contributors (LICENSE-typescript-estree).

package parse

import "format_go/port/js/ast"

func isEntityNameExpression(n *ast.Node) bool {
	switch n.Type {
	case "Identifier":
		return true
	case "MemberExpression":
		return !n.B("computed") && !n.B("optional") && n.N("property").Is("Identifier") && isEntityNameExpression(n.N("object"))
	}
	return false
}

func (p *parser) validate(n *ast.Node, parent *ast.Node) {
	switch n.Type {
	case "BinaryExpression":
		if n.N("left").Is("PrivateIdentifier") && n.S("operator") != "in" {
			fail("Private identifiers cannot appear here.")
		}
		if n.N("right").Is("PrivateIdentifier") {
			fail("Private identifiers are only allowed on the left-hand-side of an 'in' expression.")
		}
	case "TSEnumMember":
		if id := n.N("id"); !id.Is("Identifier") && !(id.Is("Literal") && isString(id)) {
			fail("Invalid enum member name.")
		}
	case "ImportAttribute":
		if v := n.N("value"); !v.Is("Literal") || !isString(v) {
			fail("String literal expected.")
		}
	case "TSExternalModuleReference":
		if v := n.N("expression"); !v.Is("Literal") || !isString(v) {
			fail("String literal expected.")
		}
	case "UpdateExpression":
		if !p.isValidAssignmentTarget(n.N("argument")) {
			fail("Invalid left-hand side expression in unary operation")
		}
	case "ImportDeclaration":
		specs := n.L("specifiers")
		hasDefault, hasNamed := false, false
		for _, s := range specs {
			if s.Type == "ImportDefaultSpecifier" {
				hasDefault = true
			} else {
				hasNamed = true
			}
		}
		if n.S("importKind") == "type" && hasDefault && hasNamed {
			fail("A type-only import can specify a default import or named bindings, but not both.")
		}
		if n.S("phase") == "defer" && (hasDefault || len(specs) > 0 && specs[0].Type == "ImportSpecifier") {
			fail("Only namespace imports are allowed in a deferred import.")
		}
		if src := n.N("source"); !src.Is("Literal") || !isString(src) || p.paren[src] {
			fail("Module specifier must be a string literal.")
		}
	case "ExportAllDeclaration", "ExportNamedDeclaration":
		src := n.N("source")
		if src != nil && (!src.Is("Literal") || !isString(src) || p.paren[src]) {
			fail("Module specifier must be a string literal.")
		}
		if n.Type == "ExportNamedDeclaration" && src == nil {
			for _, s := range n.L("specifiers") {
				if s.N("local").Is("Literal") {
					fail("A string literal cannot be used as a local exported binding without `from`.")
				}
			}
		}
	case "ClassDeclaration":
		if n.N("id") == nil && !parent.Is("ExportDefaultDeclaration") {
			fail("A class declaration without the 'default' modifier must have a name.")
		}
		fallthrough
	case "ClassExpression":
		for _, i := range n.L("implements") {
			if !isEntityNameExpression(i.N("expression")) {
				fail("A class can only implement an identifier/qualified-name with optional type arguments.")
			}
		}
	case "TSInterfaceDeclaration":
		for _, i := range n.L("extends") {
			if !isEntityNameExpression(i.N("expression")) {
				fail("Interface declaration can only extend an identifier/qualified name with optional type arguments.")
			}
		}
	case "TSAbstractMethodDefinition":
		if v := n.N("value"); v.Type == "FunctionExpression" && n.S("kind") != "constructor" {
			fail("An abstract method cannot have an implementation.")
		}
	case "MetaProperty":
		if n.N("meta").S("name") == "import" && n.N("property").S("name") != "meta" {
			fail("Invalid meta-property for 'import'.")
		}
	case "ObjectExpression":
		for _, pr := range n.L("properties") {
			if pr.Type == "Property" && pr.N("value").Is("TSEmptyBodyFunctionExpression") {
				fail("'{' expected.")
			}
		}
	case "TSImportEqualsDeclaration":
		if n.S("importKind") == "type" && !n.N("moduleReference").Is("TSExternalModuleReference") {
			fail("An import alias cannot use 'import type'")
		}
	case "TSModuleDeclaration":
		if n.S("kind") == "global" && n.N("body") == nil {
			fail("Expected a valid module body")
		}
	case "FunctionDeclaration", "TSDeclareFunction", "FunctionExpression", "TSEmptyBodyFunctionExpression", "ArrowFunctionExpression",
		"TSFunctionType", "TSConstructorType", "TSMethodSignature", "TSCallSignatureDeclaration", "TSConstructSignatureDeclaration":
		if !p.checkedFns[n] {
			p.checkFunctionParams(n, false, false)
		}
	}
	n.Children(func(_ string, _ int, c *ast.Node) {
		if c.Type != "" {
			p.validate(c, n)
		}
	})
}

func isString(n *ast.Node) bool {
	_, ok := n.Get("value")
	v, _ := n.Get("value")
	_, s := v.(string)
	return ok && s && !n.Has("regex") && !n.Has("bigint") && (n.S("raw") != "" && (n.S("raw")[0] == '"' || n.S("raw")[0] == '\''))
}

// checkMods is check-modifiers.js' checkModifiers for a node of the given kind (property,
// method, get, set, ctor, indexSig, propSig, methodSig, param, class, classExpr, function,
// var, interface, typeAlias, enum, module, import, staticBlock). inClass tells whether the
// node is a class element; hasBody whether a method has an implementation.
func (p *parser) checkMods(m *mods, kind string, inClass, hasBody bool) {
	if m == nil {
		return
	}
	for _, x := range m.list {
		if x.dec == nil {
			continue
		}
		ok := false
		switch kind {
		case "class", "classExpr":
			ok = true
		case "property":
			ok = inClass && (p.inClassDecl || !m.has("abstract"))
		case "method", "get", "set":
			ok = inClass && hasBody
		case "param":
			ok = true // checked against the containing function in validate
		}
		if !ok {
			fail("Decorators are not valid here.")
		}
	}
	plain := m.plain()
	access := 0
	for i, x := range plain {
		k := x.kind
		if k != "readonly" {
			if kind == "propSig" || kind == "methodSig" {
				fail("Modifier cannot appear on a type member.")
			}
			if kind == "indexSig" && (k != "static" || !inClass) {
				fail("Modifier cannot appear on an index signature.")
			}
		}
		if kind == "typeParam" && k != "in" && k != "out" && k != "const" {
			fail("Modifier cannot appear on a type parameter.")
		}
		if (k == "in" || k == "out") && kind != "typeParam" {
			fail("'in'/'out' modifier misplaced.")
		}
		switch k {
		case "readonly":
			if kind != "property" && kind != "propSig" && kind != "indexSig" && kind != "param" {
				fail("'readonly' modifier can only appear on a property declaration or index signature.")
			}
		case "declare":
			if inClass && kind != "property" || kind == "param" {
				fail("'declare' modifier cannot appear here.")
			}
		case "abstract":
			if kind != "class" && kind != "method" && kind != "property" && kind != "get" && kind != "set" {
				fail("'abstract' modifier can only appear on a class, method, or property declaration.")
			}
		case "export", "default":
			for _, y := range plain[:i] {
				if y.kind == "abstract" {
					fail("'export' modifier must precede 'abstract' modifier.")
				}
			}
			if inClass || kind == "param" {
				fail("'export' modifier cannot appear here.")
			}
		case "static", "public", "protected", "private", "override":
			if !inClass && kind != "param" {
				fail("Modifier cannot appear on a module or namespace element.")
			}
			if k == "static" && kind == "param" {
				fail("'static' modifier cannot appear on a parameter.")
			}
		case "accessor":
			if kind != "property" {
				fail("'accessor' modifier can only appear on a property declaration.")
			}
		case "async":
			if kind != "method" && kind != "function" {
				fail("'async' modifier cannot be used here.")
			}
		case "const":
			if kind != "enum" && kind != "typeParam" {
				fail("'const' modifier cannot appear here.")
			}
		}
		if k == "public" || k == "protected" || k == "private" {
			access++
			if access > 1 {
				fail("Accessibility modifier already seen.")
			}
		}
	}
}

// checkFunctionParams checks parameter decorators and parameter properties of a function.
func (p *parser) checkFunctionParams(fn *ast.Node, decoratorsOK, isCtorWithBody bool) {
	for i, prm := range fn.L("params") {
		decs := prm.L("decorators")
		if len(decs) > 0 && (!decoratorsOK || i == 0 && prm.Is("Identifier") && prm.S("name") == "this") {
			fail("Decorators are not valid here.")
		}
		if prm.Type == "TSParameterProperty" {
			if !isCtorWithBody {
				fail("A parameter property is only allowed in a constructor implementation.")
			}
			inner := prm.N("parameter")
			if inner.Type == "AssignmentPattern" {
				inner = inner.N("left")
			}
			if inner.Is("RestElement", "ObjectPattern", "ArrayPattern") {
				fail("Invalid parameter property.")
			}
		}
	}
}
