// Ports eslint-scope 9.1.2 lib/scope/scope.js and the scope classes of lib/scope/*.js
// (dist/eslint-scope.cjs): one Scope struct, the subclasses' overrides switched on Type.

package scope

import "eslintgo/ast"

// Scope is one of eslint-scope's scopes. Type is one of "global", "module", "function",
// "function-expression-name", "block", "switch", "catch", "with", "for", "class",
// "class-field-initializer", "class-static-block".
type Scope struct {
	Type          string
	IsStrict      bool
	Upper         *Scope
	ChildScopes   []*Scope
	VariableScope *Scope
	Block         *ast.Node
	Variables     []*Variable
	Set           map[string]*Variable
	// Taints is the names of the tainted variables (scope.taints), in insertion order.
	Taints     []string
	References []*Reference
	Through    []*Reference
	// FunctionExpressionScope says the scope was created by a named FunctionExpression.
	FunctionExpressionScope bool
	DynamicFlag             bool // scope.dynamic
	DirectCallToEvalScope   bool
	ThisFound               bool
	// Implicit is the global scope's implicit globals.
	Implicit struct {
		Set       map[string]*Variable
		Variables []*Variable
		Left      []*Reference
	}

	left       []*Reference // __left; nil with leftClosed once closed
	leftClosed bool
	taintSet   map[string]bool
	declared   map[*ast.Node][]*Variable
}

// isStrictScope tests if the scope is strict.
func isStrictScope(scope *Scope, block *ast.Node, isMethodDefinition bool) bool {
	var body *ast.Node

	// When upper scope is exists and strict, inner scope is also strict.
	if scope.Upper != nil && scope.Upper.IsStrict {
		return true
	}
	if isMethodDefinition {
		return true
	}
	if scope.Type == "class" || scope.Type == "module" {
		return true
	}
	if scope.Type == "block" || scope.Type == "switch" {
		return false
	}
	if scope.Type == "function" {
		if block.Type == "ArrowFunctionExpression" && block.Body.Type != "BlockStatement" {
			return false
		}
		if block.Type == "Program" {
			body = block
		} else {
			body = block.Body
		}
		if body == nil {
			return false
		}
	} else if scope.Type == "global" {
		body = block
	} else {
		return false
	}

	// Search for a 'use strict' directive.
	for _, stmt := range body.BodyList {
		if !stmt.HasDirective {
			break
		}
		if stmt.Directive == "use strict" {
			return true
		}
	}
	return false
}

func registerScope(sm *ScopeManager, scope *Scope) {
	sm.Scopes = append(sm.Scopes, scope)
	sm.nodeToScope[scope.Block] = append(sm.nodeToScope[scope.Block], scope)
}

func newScope(sm *ScopeManager, typ string, upper *Scope, block *ast.Node, isMethodDefinition bool) *Scope {
	s := &Scope{
		Type:     typ,
		Set:      map[string]*Variable{},
		taintSet: map[string]bool{},
		Block:    block,
	}
	s.DynamicFlag = typ == "global" || typ == "with"
	switch typ {
	case "global", "module", "function", "class-field-initializer", "class-static-block":
		s.VariableScope = s
	default:
		s.VariableScope = upper.VariableScope
	}
	s.left = []*Reference{}
	s.Upper = upper
	if sm.IsStrictModeSupported() {
		s.IsStrict = isStrictScope(s, block, isMethodDefinition)
	}
	if s.Upper != nil {
		s.Upper.ChildScopes = append(s.Upper.ChildScopes, s)
	}
	s.declared = sm.declaredVariables
	registerScope(sm, s)

	switch typ {
	case "global":
		s.Implicit.Set = map[string]*Variable{}
	case "function-expression-name":
		s.define(block.ID, newDefinition(FunctionName, block.ID, block, nil, -1, ""))
		s.FunctionExpressionScope = true
	case "function":
		// section 9.2.13, FunctionDeclarationInstantiation.
		// NOTE Arrow functions never have an arguments objects.
		if s.Block.Type != "ArrowFunctionExpression" {
			s.defineArguments()
		}
	}
	return s
}

func (s *Scope) setTaint(name string) {
	if !s.taintSet[name] {
		s.taintSet[name] = true
		s.Taints = append(s.Taints, name)
	}
}

func (s *Scope) shouldStaticallyClose(sm *ScopeManager) bool {
	return !s.DynamicFlag || sm.isOptimistic() || s.Type == "global"
}

func (s *Scope) staticCloseRef(ref *Reference) {
	if !s.resolve(ref) {
		s.delegateToUpperScope(ref)
	}
}

func (s *Scope) dynamicCloseRef(ref *Reference) {
	// notify all names are through to global
	for current := s; current != nil; current = current.Upper {
		current.Through = append(current.Through, ref)
	}
}

func (s *Scope) close(sm *ScopeManager) *Scope {
	switch s.Type {
	case "global":
		return s.closeGlobal(sm)
	case "with":
		if !s.shouldStaticallyClose(sm) {
			for _, ref := range s.left {
				ref.Tainted = true
				s.delegateToUpperScope(ref)
			}
			s.left, s.leftClosed = nil, true
			return s.Upper
		}
	}
	return s.closeBase(sm)
}

func (s *Scope) closeBase(sm *ScopeManager) *Scope {
	static := s.shouldStaticallyClose(sm)
	// Try Resolving all references in this scope.
	for i := 0; i < len(s.left); i++ {
		if static {
			s.staticCloseRef(s.left[i])
		} else {
			s.dynamicCloseRef(s.left[i])
		}
	}
	s.left, s.leftClosed = nil, true
	return s.Upper
}

// isValidResolution: references in default parameters aren't resolved to variables which are
// in their function body (FunctionScope's override).
func (s *Scope) isValidResolution(ref *Reference, variable *Variable) bool {
	if s.Type != "function" {
		return true
	}
	// If `options.nodejsScope` is true, `this.block` becomes a Program node.
	if s.Block.Type == "Program" {
		return true
	}
	bodyStart := s.Block.Body.Range[0]
	if variable.Scope == s && ref.Identifier.Range[0] < bodyStart {
		for _, d := range variable.Defs {
			if d.Name.Range[0] < bodyStart {
				return true
			}
		}
		return false
	}
	return true
}

func (s *Scope) resolve(ref *Reference) bool {
	name := ref.Identifier.Name
	variable, ok := s.Set[name]
	if !ok {
		return false
	}
	if !s.isValidResolution(ref, variable) {
		return false
	}
	variable.References = append(variable.References, ref)
	variable.Stack = variable.Stack && ref.From.VariableScope == s.VariableScope
	if ref.Tainted {
		variable.Tainted = true
		s.setTaint(variable.Name)
	}
	ref.Resolved = variable
	return true
}

func (s *Scope) delegateToUpperScope(ref *Reference) {
	if s.Upper != nil {
		s.Upper.left = append(s.Upper.left, ref)
	}
	s.Through = append(s.Through, ref)
}

func (s *Scope) addDeclaredVariablesOfNode(variable *Variable, node *ast.Node) {
	if node == nil {
		return
	}
	variables := s.declared[node]
	for _, v := range variables {
		if v == variable {
			return
		}
	}
	s.declared[node] = append(variables, variable)
}

func (s *Scope) defineGeneric(name string, set map[string]*Variable, variables *[]*Variable, node *ast.Node, def *Definition) {
	variable := set[name]
	if variable == nil {
		variable = newVariable(name, s)
		set[name] = variable
		*variables = append(*variables, variable)
	}
	if def != nil {
		variable.Defs = append(variable.Defs, def)
		s.addDeclaredVariablesOfNode(variable, def.Node)
		s.addDeclaredVariablesOfNode(variable, def.Parent)
	}
	if node != nil {
		variable.Identifiers = append(variable.Identifiers, node)
	}
}

func (s *Scope) define(node *ast.Node, def *Definition) {
	if node != nil && node.Type == "Identifier" {
		s.defineGeneric(node.Name, s.Set, &s.Variables, node, def)
	}
}

func (s *Scope) referencing(node *ast.Node, assign int, writeExpr *ast.Node, maybeImplicitGlobal *implicitGlobal, partial, init bool) {
	// because Array element may be null
	if node == nil || (node.Type != "Identifier" && node.Type != "JSXIdentifier") {
		return
	}
	// Specially handle like `this`.
	if node.Name == "super" {
		return
	}
	if assign == 0 {
		assign = READ
	}
	ref := newReference(node, s, assign, writeExpr, maybeImplicitGlobal, partial, init)
	s.References = append(s.References, ref)
	s.left = append(s.left, ref)
}

func (s *Scope) detectEval() {
	s.DirectCallToEvalScope = true
	for current := s; current != nil; current = current.Upper {
		current.DynamicFlag = true
	}
}

func (s *Scope) detectThis() {
	s.ThisFound = true
}

func (s *Scope) isClosed() bool {
	return s.leftClosed
}

// Resolve returns the reference of the scope whose identifier is ident (scope.resolve; named
// for the pinned API, it returns the Reference as eslint-scope does), or nil.
func (s *Scope) Resolve(ident *ast.Node) *Reference {
	if !s.isClosed() {
		panic("Scope should be closed.")
	}
	if ident.Type != "Identifier" {
		panic("Target should be identifier.")
	}
	for _, ref := range s.References {
		if ref.Identifier == ident {
			return ref
		}
	}
	return nil
}

// IsStatic says whether the scope is static (not dynamic).
func (s *Scope) IsStatic() bool {
	return !s.DynamicFlag
}

// IsArgumentsMaterialized: always true but for function scopes, where it says whether
// `arguments` is used.
func (s *Scope) IsArgumentsMaterialized() bool {
	if s.Type != "function" {
		return true
	}
	if s.Block.Type == "ArrowFunctionExpression" {
		return false
	}
	if !s.IsStatic() {
		return true
	}
	variable := s.Set["arguments"]
	if variable == nil {
		panic("Always have arguments variable.")
	}
	return variable.Tainted || len(variable.References) != 0
}

// IsThisMaterialized: always true but for function scopes, where it says whether `this` is
// used.
func (s *Scope) IsThisMaterialized() bool {
	if s.Type != "function" {
		return true
	}
	if !s.IsStatic() {
		return true
	}
	return s.ThisFound
}

// IsUsedName says whether the name is declared in the scope or goes through it.
func (s *Scope) IsUsedName(name string) bool {
	if _, ok := s.Set[name]; ok {
		return true
	}
	for _, ref := range s.Through {
		if ref.Identifier.Name == name {
			return true
		}
	}
	return false
}

// GlobalScope's __close.
func (s *Scope) closeGlobal(sm *ScopeManager) *Scope {
	var implicit []*implicitGlobal
	for _, ref := range s.left {
		if ref.maybeImplicitGlobal != nil {
			if _, ok := s.Set[ref.Identifier.Name]; !ok {
				implicit = append(implicit, ref.maybeImplicitGlobal)
			}
		}
	}
	// create an implicit global variable from assignment expression
	for _, info := range implicit {
		s.defineImplicit(info.pattern, newDefinition(ImplicitGlobalVariable, info.pattern, info.node, nil, -1, ""))
	}
	s.closeBase(sm)
	s.Implicit.Left = append([]*Reference{}, s.Through...)
	return nil
}

func (s *Scope) defineImplicit(node *ast.Node, def *Definition) {
	if node != nil && node.Type == "Identifier" {
		s.defineGeneric(node.Name, s.Implicit.Set, &s.Implicit.Variables, node, def)
	}
}

func (s *Scope) addVariables(names []string) {
	for _, name := range names {
		s.defineGeneric(name, s.Set, &s.Variables, nil, nil)
	}
	namesSet := map[string]bool{}
	for _, n := range names {
		namesSet[n] = true
	}
	through := []*Reference{}
	for _, ref := range s.Through {
		name := ref.Identifier.Name
		if namesSet[name] {
			variable := s.Set[name]
			ref.Resolved = variable
			variable.References = append(variable.References, ref)
			continue
		}
		through = append(through, ref)
	}
	s.Through = through

	vars := []*Variable{}
	for _, v := range s.Implicit.Variables {
		if namesSet[v.Name] {
			delete(s.Implicit.Set, v.Name)
			continue
		}
		vars = append(vars, v)
	}
	s.Implicit.Variables = vars

	left := []*Reference{}
	for _, ref := range s.Implicit.Left {
		if !namesSet[ref.Identifier.Name] {
			left = append(left, ref)
		}
	}
	s.Implicit.Left = left
}

// FunctionScope's __defineArguments.
func (s *Scope) defineArguments() {
	s.defineGeneric("arguments", s.Set, &s.Variables, nil, nil)
	s.setTaint("arguments")
}
