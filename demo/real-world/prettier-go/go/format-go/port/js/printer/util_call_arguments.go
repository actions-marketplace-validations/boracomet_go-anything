// Port of Prettier 3.10.1 src/language-js/utilities/call-arguments.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

// getCallArguments is getCallArguments(node).
func getCallArguments(n *ast.Node) []*ast.Node {
	if n.Type == "ImportExpression" || isImportType(n) {
		args := []*ast.Node{n.N("source")}
		if o := n.N("options"); o != nil {
			args = append(args, o)
		}
		return args
	}
	if isExternalModuleRef(n) {
		return []*ast.Node{n.N("expression")}
	}
	if n.Type == "DeclareClassExtendsCall" {
		return []*ast.Node{n.N("argument")}
	}
	return n.L("arguments")
}

// iterateCallArgumentsPath is iterateCallArgumentsPath(path, iteratee): fn gets the index.
func iterateCallArgumentsPath(path *AstPath, fn func(i int)) {
	n := path.Node()
	switch {
	case n.Type == "ImportExpression" || isImportType(n):
		path.Do(func() { fn(0) }, "source")
		if n.N("options") != nil {
			path.Do(func() { fn(1) }, "options")
		}
	case isExternalModuleRef(n):
		path.Do(func() { fn(0) }, "expression")
	case n.Type == "DeclareClassExtendsCall":
		path.Do(func() { fn(0) }, "argument")
	default:
		path.Each(fn, "arguments")
	}
}

// getCallArgumentSelector is getCallArgumentSelector(node, index).
func getCallArgumentSelector(n *ast.Node, index int) []any {
	if n.Type == "ImportExpression" || isImportType(n) {
		last := -1
		if n.N("options") != nil {
			last = -2
		}
		if index == 0 || index == last {
			return []any{"source"}
		}
		if n.N("options") != nil && (index == 1 || index == -1) {
			return []any{"options"}
		}
		panic("Invalid argument index")
	}
	if isExternalModuleRef(n) {
		if index == 0 || index == -1 {
			return []any{"expression"}
		}
	} else if n.Type == "DeclareClassExtendsCall" {
		if index == 0 || index == -1 {
			return []any{"argument"}
		}
	} else {
		args := n.L("arguments")
		if index < 0 {
			index = len(args) + index
		}
		if index >= 0 && index < len(args) {
			return []any{"arguments", index}
		}
	}
	panic("Invalid argument index")
}
