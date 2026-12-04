package php

// The environment variables PHP code reads: `env('NAME')` (Laravel's helper, in config/*.php
// above all), `getenv('NAME')`, `Env::get('NAME')` and `$_ENV['NAME']`. A name that is not a
// string literal, and `$_ENV` or getenv() read whole, are unenumerated sites.

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

type env struct{}

func (env) Name() string                   { return "php-env" }
func (env) Lang() core.Lang                { return core.LangPHP }
func (env) Families() []obligations.Family { return []obligations.Family{obligations.Env} }

func init() { obligations.RegisterDetector(env{}) }

func (env) Detect(f *obligations.File) obligations.Surface {
	var s obligations.Surface
	text := string(f.Source)
	if !strings.Contains(text, "env") && !strings.Contains(text, "Env") && !strings.Contains(text, "$_ENV") {
		return s
	}
	tree, why := parsed(f)
	if tree == nil {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Env, Line: 1, Reason: why})
		return s
	}
	src := f.Source
	read := func(call *sitter.Node, first *sitter.Node, how string) {
		if first == nil {
			s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Env, Line: syntax.Line(call), Reason: how + " reads the whole environment, not named variables"})
			return
		}
		name, ok := literal(first, src)
		if !ok {
			s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Env, Line: syntax.Line(call), Reason: "environment variable name is not a string literal"})
			return
		}
		s.Found = append(s.Found, obligations.Found{Family: obligations.Env, Name: name, Line: syntax.Line(call), Detail: how})
	}
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "function_call_expression":
			fn := n.ChildByFieldName("function")
			if fn == nil {
				return true
			}
			name := strings.TrimPrefix(syntax.Text(fn, src), `\`)
			if name != "env" && name != "getenv" {
				return true
			}
			a := args(n)
			if len(a) == 0 {
				read(n, nil, name+"()")
				return true
			}
			read(n, a[0], name+"()")
		case "scoped_call_expression":
			if class, method, ok := staticCall(n, src); ok && class == "Env" && (method == "get" || method == "getOrFail") {
				var first *sitter.Node
				if a := args(n); len(a) > 0 {
					first = a[0]
				}
				read(n, first, "Env::"+method)
			}
		case "subscript_expression":
			kids := syntax.NamedChildren(n)
			if len(kids) == 2 && syntax.Text(kids[0], src) == "$_ENV" {
				read(n, kids[1], "$_ENV")
				return false
			}
		case "variable_name":
			if syntax.Text(n, src) == "$_ENV" {
				if p := n.Parent(); p == nil || p.Kind() != "subscript_expression" {
					read(n, nil, "$_ENV")
				}
			}
		}
		return true
	})
	return s
}
