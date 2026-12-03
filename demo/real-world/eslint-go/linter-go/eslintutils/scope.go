// Ports @eslint-community/eslint-utils 4.10.1 index.js: getInnermostScope and findVariable.

// Package eslintutils is @eslint-community/eslint-utils 4.10.1: getStaticValue,
// getStringIfConstant, getPropertyName, getFunctionNameWithKind, getFunctionHeadLocation,
// getInnermostScope, findVariable, hasSideEffect, isParenthesized, ReferenceTracker and the
// token predicates.
//
// getStaticValue runs JavaScript's builtins (String, Number, Math, Array, Object methods, ...)
// on the values it finds. This port reproduces those it can exactly and returns *Unsupported
// for the rest (RegExp, Date, Map, Set and Symbol values and methods, locale-dependent methods,
// floating-point functions whose last bit could differ from V8's), so a rule can let the run
// go to ESLint instead of guessing.
package eslintutils

import (
	"eslintgo/ast"
	"eslintgo/scope"
)

// GetInnermostScope gets the innermost scope which contains the node's start, searching down
// from initialScope.
func GetInnermostScope(initialScope *scope.Scope, node *ast.Node) *scope.Scope {
	location := node.Range[0]
	s := initialScope
	for {
		found := false
		for _, child := range s.ChildScopes {
			r := child.Block.Range
			if r[0] <= location && location < r[1] {
				s = child
				found = true
				break
			}
		}
		if !found {
			return s
		}
	}
}

// FindVariable finds the variable of an Identifier node's name, from the innermost scope
// containing the node (below initialScope) outwards. It returns nil when there is none.
func FindVariable(initialScope *scope.Scope, node *ast.Node) *scope.Variable {
	return findVariableFrom(GetInnermostScope(initialScope, node), node.Name)
}

// FindVariableByName finds the variable of a name from initialScope outwards (findVariable
// with a string).
func FindVariableByName(initialScope *scope.Scope, name string) *scope.Variable {
	return findVariableFrom(initialScope, name)
}

func findVariableFrom(s *scope.Scope, name string) *scope.Variable {
	for ; s != nil; s = s.Upper {
		if v := s.Set[name]; v != nil {
			return v
		}
	}
	return nil
}
