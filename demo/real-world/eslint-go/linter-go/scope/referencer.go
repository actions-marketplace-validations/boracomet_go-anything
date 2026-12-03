// Ports eslint-scope 9.1.2 lib/referencer.js (Referencer, Importer, traverseIdentifierInPattern)
// (dist/eslint-scope.cjs), dispatching as esrecurse 4.3.0's Visitor#visit does.

package scope

import (
	"unicode"
	"unicode/utf16"

	"eslintgo/ast"
)

// traverseIdentifierInPattern calls the callback at left hand identifier nodes and visits the
// right hand nodes with the referencer (when given).
func traverseIdentifierInPattern(options Options, rootPattern *ast.Node, referencer *referencer, callback patternCallback) {
	visitor := newPatternVisitor(options, rootPattern, callback)
	visitor.visit(rootPattern)
	if referencer != nil {
		for _, n := range visitor.rightHandNodes {
			referencer.visit(n)
		}
	}
}

// importer visits an ImportDeclaration's specifiers.
type importer struct {
	declaration *ast.Node
	referencer  *referencer
}

func (im *importer) visitImport(id, specifier *ast.Node) {
	im.referencer.visitPattern(id, false, func(pattern *ast.Node, _ patternInfo) {
		im.referencer.currentScope().define(pattern,
			newDefinition(ImportBinding, pattern, specifier, im.declaration, -1, ""))
	})
}

func (im *importer) visit(node *ast.Node) {
	if node == nil {
		return
	}
	switch node.Type {
	case "ImportNamespaceSpecifier":
		if node.Local != nil {
			im.visitImport(node.Local, node)
		}
	case "ImportDefaultSpecifier":
		im.visitImport(node.Local, node)
	case "ImportSpecifier":
		im.visitImport(node.Local, node)
	default:
		visitChildren(im.referencer.options.ChildVisitorKeys, node, im.visit)
	}
}

type referencer struct {
	options                 Options
	scopeManager            *ScopeManager
	isInnerMethodDefinition bool
}

func newReferencer(options Options, sm *ScopeManager) *referencer {
	return &referencer{options: options, scopeManager: sm}
}

func (r *referencer) currentScope() *Scope {
	return r.scopeManager.currentScope
}

func (r *referencer) close(node *ast.Node) {
	for r.currentScope() != nil && node == r.currentScope().Block {
		r.scopeManager.currentScope = r.currentScope().close(r.scopeManager)
	}
}

func (r *referencer) pushInnerMethodDefinition(isInnerMethodDefinition bool) bool {
	previous := r.isInnerMethodDefinition
	r.isInnerMethodDefinition = isInnerMethodDefinition
	return previous
}

func (r *referencer) popInnerMethodDefinition(isInnerMethodDefinition bool) {
	r.isInnerMethodDefinition = isInnerMethodDefinition
}

func (r *referencer) referencingDefaultValue(pattern *ast.Node, assignments []*ast.Node, maybeImplicitGlobal *implicitGlobal, init bool) {
	scope := r.currentScope()
	for _, assignment := range assignments {
		scope.referencing(pattern, WRITE, assignment.Right, maybeImplicitGlobal, pattern != assignment.Left, init)
	}
}

func (r *referencer) visitPattern(node *ast.Node, processRightHandNodes bool, callback patternCallback) {
	var ref *referencer
	if processRightHandNodes {
		ref = r
	}
	traverseIdentifierInPattern(r.options, node, ref, callback)
}

func (r *referencer) visitChildren(node *ast.Node) {
	visitChildren(r.options.ChildVisitorKeys, node, r.visit)
}

func (r *referencer) visitFunction(node *ast.Node) {
	// FunctionDeclaration name is defined in upper scope
	if node.Type == "FunctionDeclaration" {
		r.currentScope().define(node.ID, newDefinition(FunctionName, node.ID, node, nil, -1, ""))
	}
	// FunctionExpression with name creates its special scope; FunctionExpressionNameScope.
	if node.Type == "FunctionExpression" && node.ID != nil {
		r.scopeManager.nestFunctionExpressionNameScope(node)
	}
	// Consider this function is in the MethodDefinition.
	r.scopeManager.nestFunctionScope(node, r.isInnerMethodDefinition)

	// Process parameter declarations.
	for i, param := range node.Params {
		i := i
		r.visitPattern(param, true, func(pattern *ast.Node, info patternInfo) {
			r.currentScope().define(pattern, newParameterDefinition(pattern, node, i, info.rest))
			r.referencingDefaultValue(pattern, info.assignments, nil, true)
		})
	}

	if node.Body != nil {
		// Skip BlockStatement to prevent creating BlockStatement scope.
		if node.Body.Type == "BlockStatement" {
			r.visitChildren(node.Body)
		} else {
			r.visit(node.Body)
		}
	}
	r.close(node)
}

func (r *referencer) visitClass(node *ast.Node) {
	if node.Type == "ClassDeclaration" {
		r.currentScope().define(node.ID, newDefinition(ClassName, node.ID, node, nil, -1, ""))
	}
	r.scopeManager.nestClassScope(node)
	if node.ID != nil {
		r.currentScope().define(node.ID, newDefinition(ClassName, node.ID, node, nil, -1, ""))
	}
	r.visit(node.SuperClass)
	r.visit(node.Body)
	r.close(node)
}

func (r *referencer) visitProperty(node *ast.Node) {
	if node.Computed {
		r.visit(node.Key)
	}
	isMethodDefinition := node.Type == "MethodDefinition"
	var previous bool
	if isMethodDefinition {
		previous = r.pushInnerMethodDefinition(true)
	}
	r.visit(node.Value)
	if isMethodDefinition {
		r.popInnerMethodDefinition(previous)
	}
}

func (r *referencer) visitForIn(node *ast.Node) {
	if node.Left.Type == "VariableDeclaration" && node.Left.Kind != "var" {
		r.scopeManager.nestForScope(node)
	}
	if node.Left.Type == "VariableDeclaration" {
		r.visit(node.Left)
		r.visitPattern(node.Left.Declarations[0].ID, false, func(pattern *ast.Node, _ patternInfo) {
			r.currentScope().referencing(pattern, WRITE, node.Right, nil, true, true)
		})
	} else {
		r.visitPattern(node.Left, true, func(pattern *ast.Node, info patternInfo) {
			var maybeImplicitGlobal *implicitGlobal
			if !r.currentScope().IsStrict {
				maybeImplicitGlobal = &implicitGlobal{pattern: pattern, node: node}
			}
			r.referencingDefaultValue(pattern, info.assignments, maybeImplicitGlobal, false)
			r.currentScope().referencing(pattern, WRITE, node.Right, maybeImplicitGlobal, true, false)
		})
	}
	r.visit(node.Right)
	r.visit(node.Body)
	r.close(node)
}

func (r *referencer) visitVariableDeclaration(variableTargetScope *Scope, typ string, node *ast.Node, index int) {
	decl := node.Declarations[index]
	init := decl.Init
	r.visitPattern(decl.ID, true, func(pattern *ast.Node, info patternInfo) {
		variableTargetScope.define(pattern, newDefinition(typ, pattern, decl, node, index, node.Kind))
		r.referencingDefaultValue(pattern, info.assignments, nil, true)
		if init != nil {
			r.currentScope().referencing(pattern, WRITE, init, nil, !info.topLevel, true)
		}
	})
}

func (r *referencer) visitExportDeclaration(node *ast.Node) {
	if node.Source != nil {
		return
	}
	if node.Declaration != nil {
		r.visit(node.Declaration)
		return
	}
	r.visitChildren(node)
}

// isComponentName reports `name[0].toUpperCase() === name[0]` on the first UTF-16 unit.
func isComponentName(name string) bool {
	units := ast.UTF16(name)
	if len(units) == 0 {
		return false
	}
	u := units[0]
	if utf16.IsSurrogate(rune(u)) {
		return true // a lone surrogate upper-cases to itself
	}
	c := rune(u)
	if upperExpands(c) {
		return false
	}
	return unicode.ToUpper(c) == c
}

// upperExpands reports the characters whose String#toUpperCase is longer than one unit
// (SpecialCasing.txt's unconditional mappings in the BMP).
func upperExpands(c rune) bool {
	switch {
	case c == 0xDF, c == 0x149, c == 0x1F0, c == 0x390, c == 0x3B0, c == 0x587:
		return true
	case c >= 0x1E96 && c <= 0x1E9A:
		return true
	case c == 0x1F50, c == 0x1F52, c == 0x1F54, c == 0x1F56:
		return true
	case c >= 0x1F80 && c <= 0x1FAF, c >= 0x1FB2 && c <= 0x1FB4, c == 0x1FB6, c == 0x1FB7, c == 0x1FBC:
		return true
	case c >= 0x1FC2 && c <= 0x1FC4, c == 0x1FC6, c == 0x1FC7, c == 0x1FCC:
		return true
	case c >= 0x1FD2 && c <= 0x1FD3, c == 0x1FD6, c == 0x1FD7:
		return true
	case c >= 0x1FE2 && c <= 0x1FE4, c == 0x1FE6, c == 0x1FE7:
		return true
	case c >= 0x1FF2 && c <= 0x1FF4, c == 0x1FF6, c == 0x1FF7, c == 0x1FFC:
		return true
	case c >= 0xFB00 && c <= 0xFB06, c >= 0xFB13 && c <= 0xFB17:
		return true
	}
	return false
}

// visit is esrecurse's Visitor#visit with the Referencer's handlers.
func (r *referencer) visit(node *ast.Node) {
	if node == nil {
		return
	}
	sm := r.scopeManager
	switch node.Type {
	case "AssignmentExpression":
		if isPattern(node.Left) {
			if node.Operator == "=" {
				r.visitPattern(node.Left, true, func(pattern *ast.Node, info patternInfo) {
					var maybeImplicitGlobal *implicitGlobal
					if !r.currentScope().IsStrict {
						maybeImplicitGlobal = &implicitGlobal{pattern: pattern, node: node}
					}
					r.referencingDefaultValue(pattern, info.assignments, maybeImplicitGlobal, false)
					r.currentScope().referencing(pattern, WRITE, node.Right, maybeImplicitGlobal, !info.topLevel, false)
				})
			} else {
				r.currentScope().referencing(node.Left, RW, node.Right, nil, false, false)
			}
		} else {
			r.visit(node.Left)
		}
		r.visit(node.Right)

	case "CatchClause":
		sm.nestCatchScope(node)
		r.visitPattern(node.Param, true, func(pattern *ast.Node, info patternInfo) {
			r.currentScope().define(pattern, newDefinition(CatchClause, pattern, node, nil, -1, ""))
			r.referencingDefaultValue(pattern, info.assignments, nil, true)
		})
		r.visit(node.Body)
		r.close(node)

	case "Program":
		sm.nestGlobalScope(node)
		if sm.IsGlobalReturn() {
			// Force strictness of GlobalScope to false when using node.js scope.
			r.currentScope().IsStrict = false
			sm.nestFunctionScope(node, false)
		}
		if sm.IsES6() && sm.IsModule() {
			sm.nestModuleScope(node)
		}
		if sm.IsStrictModeSupported() && sm.IsImpliedStrict() {
			r.currentScope().IsStrict = true
		}
		r.visitChildren(node)
		r.close(node)

	case "Identifier":
		r.currentScope().referencing(node, 0, nil, nil, false, false)

	case "PrivateIdentifier":
		// Do nothing.

	case "UpdateExpression":
		if isPattern(node.Argument) {
			r.currentScope().referencing(node.Argument, RW, nil, nil, false, false)
		} else {
			r.visitChildren(node)
		}

	case "MemberExpression":
		r.visit(node.Object)
		if node.Computed {
			r.visit(node.Property)
		}

	case "Property", "MethodDefinition":
		r.visitProperty(node)

	case "PropertyDefinition":
		if node.Computed {
			r.visit(node.Key)
		}
		if node.Value != nil {
			sm.nestClassFieldInitializerScope(node.Value)
			r.visit(node.Value)
			r.close(node.Value)
		}

	case "StaticBlock":
		sm.nestClassStaticBlockScope(node)
		r.visitChildren(node)
		r.close(node)

	case "BreakStatement", "ContinueStatement":

	case "LabeledStatement":
		r.visit(node.Body)

	case "ForStatement":
		// NOTE: In ES6, ForStatement dynamically generates per iteration environment. However,
		// escope is a static analyzer, we only generate one scope for ForStatement.
		if node.Init != nil && node.Init.Type == "VariableDeclaration" && node.Init.Kind != "var" {
			sm.nestForScope(node)
		}
		r.visitChildren(node)
		r.close(node)

	case "ClassExpression", "ClassDeclaration":
		r.visitClass(node)

	case "CallExpression":
		// Check this is direct call to eval
		if !sm.ignoreEval() && node.Callee.Type == "Identifier" && node.Callee.Name == "eval" {
			// NOTE: This should be `variableScope`. Since direct eval call always creates
			// Lexical environment and let / const should be enclosed into it. Only
			// VariableDeclaration affects on the caller's environment.
			r.currentScope().VariableScope.detectEval()
		}
		r.visitChildren(node)

	case "BlockStatement":
		if sm.IsES6() {
			sm.nestBlockScope(node)
		}
		r.visitChildren(node)
		r.close(node)

	case "ThisExpression":
		r.currentScope().VariableScope.detectThis()

	case "WithStatement":
		r.visit(node.Object)
		// Then nest scope for WithStatement.
		sm.nestWithScope(node)
		r.visit(node.Body)
		r.close(node)

	case "VariableDeclaration":
		variableTargetScope := r.currentScope()
		if node.Kind == "var" {
			variableTargetScope = r.currentScope().VariableScope
		}
		for i, decl := range node.Declarations {
			r.visitVariableDeclaration(variableTargetScope, VariableDef, node, i)
			if decl.Init != nil {
				r.visit(decl.Init)
			}
		}

	case "SwitchStatement":
		r.visit(node.Discriminant)
		if sm.IsES6() {
			sm.nestSwitchScope(node)
		}
		for _, c := range node.Cases {
			r.visit(c)
		}
		r.close(node)

	case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression":
		r.visitFunction(node)

	case "ForOfStatement", "ForInStatement":
		r.visitForIn(node)

	case "ImportDeclaration":
		if !(sm.IsES6() && sm.IsModule()) {
			panic("ImportDeclaration should appear when the mode is ES6 and in the module context.")
		}
		im := &importer{declaration: node, referencer: r}
		im.visit(node)

	case "ExportDeclaration", "ExportAllDeclaration", "ExportDefaultDeclaration", "ExportNamedDeclaration":
		r.visitExportDeclaration(node)

	case "ExportSpecifier":
		r.visit(node.Local)

	case "MetaProperty":
		// do nothing.

	case "JSXIdentifier":
		// Special case: "this" should not count as a reference
		if sm.isJSXEnabled() && node.Name != "this" {
			r.currentScope().referencing(node, 0, nil, nil, false, false)
		}

	case "JSXMemberExpression":
		r.visit(node.Object)

	case "JSXElement":
		if sm.isJSXEnabled() {
			r.visit(node.OpeningElement)
			for _, c := range node.Children {
				r.visit(c)
			}
		} else {
			r.visitChildren(node)
		}

	case "JSXOpeningElement":
		if sm.isJSXEnabled() {
			nameNode := node.NameNode
			isComponent := (nameNode.Type == "JSXIdentifier" && isComponentName(nameNode.Name)) ||
				nameNode.Type == "JSXMemberExpression"
			// we only want to visit JSXIdentifier nodes if they are capitalized
			if isComponent {
				r.visit(nameNode)
			}
		}
		for _, a := range node.Attributes {
			r.visit(a)
		}

	case "JSXAttribute":
		if node.Value != nil {
			r.visit(node.Value)
		}

	case "JSXExpressionContainer":
		r.visit(node.Expression)

	case "JSXNamespacedName":
		r.visit(node.Namespace)
		r.visit(node.NameNode)

	default:
		r.visitChildren(node)
	}
}
