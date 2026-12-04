// Ports eslint-scope 9.1.2 lib/scope-manager.js and lib/index.js (analyze, defaultOptions)
// (dist/eslint-scope.cjs).

package scope

import "eslintgo/ast"

// Options are eslint-scope's analyze options. ESLint 10.15.0 (lib/languages/js/index.js,
// analyzeScope) passes: IgnoreEval true, Nodejs = ecmaFeatures.globalReturn, ImpliedStrict =
// ecmaFeatures.impliedStrict, EcmaVersion = languageOptions.ecmaVersion (3, 5 or a year),
// SourceType = languageOptions.sourceType, ChildVisitorKeys = ast.VisitorKeys, Fallback =
// evk.getKeys, JSX = ecmaFeatures.jsx === true.
type Options struct {
	EcmaVersion      int                 // 0 means eslint-scope's default, 5
	SourceType       string              // "script" (also for ""), "module", "commonjs"
	ChildVisitorKeys map[string][]string // nil means ast.VisitorKeys
	// Fallback is used for a node type ChildVisitorKeys lacks; the Go tree has no fields
	// beyond the visitor keys, so any value visits no children of such a node.
	Fallback      string
	Nodejs        bool // nodejsScope
	ImpliedStrict bool
	Optimistic    bool
	IgnoreEval    bool
	JSX           bool
	// JSXPragma and JSXFragmentPragma are not read by eslint-scope 9.
	JSXPragma         string
	JSXFragmentPragma string
}

// ScopeManager holds the scopes of an analyzed tree.
type ScopeManager struct {
	Scopes      []*Scope
	GlobalScope *Scope

	nodeToScope       map[*ast.Node][]*Scope
	currentScope      *Scope
	options           Options
	declaredVariables map[*ast.Node][]*Variable
}

func newScopeManager(options Options) *ScopeManager {
	return &ScopeManager{
		nodeToScope:       map[*ast.Node][]*Scope{},
		options:           options,
		declaredVariables: map[*ast.Node][]*Variable{},
	}
}

// Analyze runs eslint-scope's analyze on a Program.
func Analyze(program *ast.Node, opts Options) *ScopeManager {
	if opts.EcmaVersion == 0 {
		opts.EcmaVersion = 5
	}
	if opts.SourceType == "" {
		opts.SourceType = "script"
	}
	if opts.ChildVisitorKeys == nil {
		opts.ChildVisitorKeys = ast.VisitorKeys
	}
	if opts.Fallback == "" {
		opts.Fallback = "iteration"
	}
	sm := newScopeManager(opts)
	r := newReferencer(opts, sm)
	r.visit(program)
	if sm.currentScope != nil {
		panic("currentScope should be null.")
	}
	return sm
}

func (m *ScopeManager) isOptimistic() bool { return m.options.Optimistic }
func (m *ScopeManager) ignoreEval() bool   { return m.options.IgnoreEval }
func (m *ScopeManager) isJSXEnabled() bool { return m.options.JSX }

// IsGlobalReturn says whether the program body is a function body (nodejsScope or commonjs).
func (m *ScopeManager) IsGlobalReturn() bool {
	return m.options.Nodejs || m.options.SourceType == "commonjs"
}

// IsModule says whether sourceType is "module".
func (m *ScopeManager) IsModule() bool { return m.options.SourceType == "module" }

// IsImpliedStrict says whether impliedStrict is set.
func (m *ScopeManager) IsImpliedStrict() bool { return m.options.ImpliedStrict }

// IsStrictModeSupported says whether ecmaVersion >= 5.
func (m *ScopeManager) IsStrictModeSupported() bool { return m.options.EcmaVersion >= 5 }

// IsES6 says whether ecmaVersion >= 6 (__isES6).
func (m *ScopeManager) IsES6() bool { return m.options.EcmaVersion >= 6 }

// GetDeclaredVariables returns the variables a node declares.
func (m *ScopeManager) GetDeclaredVariables(node *ast.Node) []*Variable {
	return m.declaredVariables[node]
}

// Acquire returns the scope of a node (the innermost with inner), skipping
// function-expression-name scopes when there are several.
func (m *ScopeManager) Acquire(node *ast.Node, inner bool) *Scope {
	predicate := func(s *Scope) bool {
		return !(s.Type == "function" && s.FunctionExpressionScope)
	}
	scopes := m.nodeToScope[node]
	if len(scopes) == 0 {
		return nil
	}
	if len(scopes) == 1 {
		return scopes[0]
	}
	if inner {
		for i := len(scopes) - 1; i >= 0; i-- {
			if predicate(scopes[i]) {
				return scopes[i]
			}
		}
	} else {
		for _, s := range scopes {
			if predicate(s) {
				return s
			}
		}
	}
	return nil
}

// AcquireAll returns every scope of a node.
func (m *ScopeManager) AcquireAll(node *ast.Node) []*Scope {
	return m.nodeToScope[node]
}

// Release returns the scope above the node's scope.
func (m *ScopeManager) Release(node *ast.Node, inner bool) *Scope {
	scopes := m.nodeToScope[node]
	if len(scopes) > 0 {
		s := scopes[0].Upper
		if s == nil {
			return nil
		}
		return m.Acquire(s.Block, inner)
	}
	return nil
}

// AddGlobals declares names in the global scope and resolves the references that went through
// to them.
func (m *ScopeManager) AddGlobals(names []string) {
	m.GlobalScope.addVariables(names)
}

func (m *ScopeManager) nestScope(s *Scope) *Scope {
	if s.Type == "global" {
		if m.currentScope != nil {
			panic("Assertion failed.")
		}
		m.GlobalScope = s
	}
	m.currentScope = s
	return s
}

func (m *ScopeManager) nest(typ string, node *ast.Node, isMethodDefinition bool) *Scope {
	return m.nestScope(newScope(m, typ, m.currentScope, node, isMethodDefinition))
}

func (m *ScopeManager) nestGlobalScope(node *ast.Node) *Scope {
	return m.nestScope(newScope(m, "global", nil, node, false))
}
func (m *ScopeManager) nestBlockScope(node *ast.Node) *Scope { return m.nest("block", node, false) }
func (m *ScopeManager) nestFunctionScope(node *ast.Node, isMethodDefinition bool) *Scope {
	return m.nest("function", node, isMethodDefinition)
}
func (m *ScopeManager) nestForScope(node *ast.Node) *Scope   { return m.nest("for", node, false) }
func (m *ScopeManager) nestCatchScope(node *ast.Node) *Scope { return m.nest("catch", node, false) }
func (m *ScopeManager) nestWithScope(node *ast.Node) *Scope  { return m.nest("with", node, false) }
func (m *ScopeManager) nestClassScope(node *ast.Node) *Scope { return m.nest("class", node, false) }
func (m *ScopeManager) nestClassFieldInitializerScope(node *ast.Node) *Scope {
	return m.nest("class-field-initializer", node, true)
}
func (m *ScopeManager) nestClassStaticBlockScope(node *ast.Node) *Scope {
	return m.nest("class-static-block", node, true)
}
func (m *ScopeManager) nestSwitchScope(node *ast.Node) *Scope { return m.nest("switch", node, false) }
func (m *ScopeManager) nestModuleScope(node *ast.Node) *Scope { return m.nest("module", node, false) }
func (m *ScopeManager) nestFunctionExpressionNameScope(node *ast.Node) *Scope {
	return m.nest("function-expression-name", node, false)
}
