// Ports eslint-scope 9.1.2 lib/reference.js, lib/variable.js and lib/definition.js
// (dist/eslint-scope.cjs).

// Package scope is eslint-scope 9.1.2: the scope analysis ESLint runs on every tree (Analyze,
// ScopeManager, Scope, Variable, Reference, Definition), with the esrecurse 4.3.0 traversal it
// is built on.
package scope

import "eslintgo/ast"

// Reference flags.
const (
	READ  = 0x1
	WRITE = 0x2
	RW    = READ | WRITE
)

// implicitGlobal is a Reference's __maybeImplicitGlobal: {pattern, node}.
type implicitGlobal struct {
	pattern *ast.Node
	node    *ast.Node
}

// Reference is a single occurrence of an identifier in code.
type Reference struct {
	Identifier *ast.Node
	From       *Scope
	Tainted    bool
	Resolved   *Variable
	Flag       int
	// WriteExpr, Partial and Init are set only for a write (InitSet says so); WriteExpr may be
	// nil for a write too (`x++`).
	WriteExpr *ast.Node
	Partial   bool
	Init      bool
	InitSet   bool

	maybeImplicitGlobal *implicitGlobal
}

func newReference(ident *ast.Node, scope *Scope, flag int, writeExpr *ast.Node, maybeImplicitGlobal *implicitGlobal, partial, init bool) *Reference {
	r := &Reference{Identifier: ident, From: scope, Flag: flag}
	if r.IsWrite() {
		r.WriteExpr = writeExpr
		r.Partial = partial
		r.Init = init
		r.InitSet = true
	}
	r.maybeImplicitGlobal = maybeImplicitGlobal
	return r
}

// IsStatic says whether the reference is static.
func (r *Reference) IsStatic() bool {
	return !r.Tainted && r.Resolved != nil && r.Resolved.Scope.IsStatic()
}

// IsWrite says whether the reference is writeable.
func (r *Reference) IsWrite() bool { return r.Flag&WRITE != 0 }

// IsRead says whether the reference is readable.
func (r *Reference) IsRead() bool { return r.Flag&READ != 0 }

// IsReadOnly says whether the reference is read-only.
func (r *Reference) IsReadOnly() bool { return r.Flag == READ }

// IsWriteOnly says whether the reference is write-only.
func (r *Reference) IsWriteOnly() bool { return r.Flag == WRITE }

// IsReadWrite says whether the reference is read-write.
func (r *Reference) IsReadWrite() bool { return r.Flag == RW }

// Variable definition types.
const (
	CatchClause            = "CatchClause"
	Parameter              = "Parameter"
	FunctionName           = "FunctionName"
	ClassName              = "ClassName"
	VariableDef            = "Variable"
	ImportBinding          = "ImportBinding"
	ImplicitGlobalVariable = "ImplicitGlobalVariable"
)

// Variable is a locally scoped identifier.
type Variable struct {
	Name        string
	Identifiers []*ast.Node
	References  []*Reference
	Defs        []*Definition
	Tainted     bool
	Stack       bool
	Scope       *Scope

	// Set by ESLint, not eslint-scope.
	EslintUsed                   bool
	EslintImplicitGlobalSetting  string
	EslintExplicitGlobal         bool
	EslintExplicitGlobalComments []*ast.Token
	Writeable                    *bool
}

func newVariable(name string, scope *Scope) *Variable {
	return &Variable{Name: name, Stack: true, Scope: scope}
}

// Definition is one defining occurrence of a variable.
type Definition struct {
	Type   string
	Name   *ast.Node
	Node   *ast.Node
	Parent *ast.Node // nil when null or undefined
	Index  int       // -1 when null or undefined
	Kind   string    // "" when null or undefined
	Rest   bool      // ParameterDefinition only
}

func newDefinition(typ string, name, node, parent *ast.Node, index int, kind string) *Definition {
	return &Definition{Type: typ, Name: name, Node: node, Parent: parent, Index: index, Kind: kind}
}

func newParameterDefinition(name, node *ast.Node, index int, rest bool) *Definition {
	d := newDefinition(Parameter, name, node, nil, index, "")
	d.Rest = rest
	return d
}
