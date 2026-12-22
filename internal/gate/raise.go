package gate

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// RaiseMatcher is a Language whose raise sites no node kind names: Ruby's `raise` is an ordinary
// method call. When a language's Language implements it, gate asks it about every node of an
// export's function instead of comparing node kinds with RaiseKind.
type RaiseMatcher interface {
	// IsRaise reports whether node n (of a file whose text is src) raises.
	IsRaise(n *sitter.Node, src []byte) bool
}

// raiseRowsFor are the 0-based rows of the raise sites inside fn: by the language's
// RaiseMatcher when it has one, else by its RaiseKind.
func raiseRowsFor(lang Language, fn *sitter.Node, src []byte) []int {
	m, ok := lang.(RaiseMatcher)
	if !ok {
		return raiseRows(fn, lang.RaiseKind())
	}
	var rows []int
	walk(fn, func(n *sitter.Node) bool {
		if m.IsRaise(n, src) {
			rows = append(rows, int(n.StartPosition().Row))
		}
		return true
	})
	return rows
}

// ConstructorNamer is a Language whose classes `bridge` takes across the bridge.
type ConstructorNamer interface {
	// ConstructorName is the name a class of the language gives its constructor.
	ConstructorName() string
}

// constructorName is what the constructor of a class is called in an original of lang; "" for a
// language whose classes stay in the original.
func constructorName(lang core.Lang) string {
	l, _ := Languages.Lookup(lang)
	if n, ok := l.(ConstructorNamer); ok {
		return n.ConstructorName()
	}
	return ""
}

// FunctionFinder is a Language whose function definitions have node kinds of their own (Ruby's
// `method` and `singleton_method`): gate looks for an export's function among those nodes too.
type FunctionFinder interface {
	FunctionKinds() []string
}

// FunctionNamer is a FunctionFinder whose function nodes hold their name in a child node of its
// own kind rather than a `name` field (PowerShell's `function_name`).
type FunctionNamer interface {
	FunctionName(n *sitter.Node) *sitter.Node
}

// functionNodesFor are the named functions of a file: the kinds every grammar shares, and the
// language's own when its Language is a FunctionFinder.
func functionNodesFor(lang Language, tree *syntax.Tree) []funcNode {
	out := functionNodes(tree)
	f, ok := lang.(FunctionFinder)
	if !ok {
		return out
	}
	kinds := map[string]bool{}
	for _, k := range f.FunctionKinds() {
		kinds[k] = true
	}
	namer, _ := lang.(FunctionNamer)
	walk(tree.Root(), func(n *sitter.Node) bool {
		if kinds[n.Kind()] {
			name := n.ChildByFieldName("name")
			if name == nil && namer != nil {
				name = namer.FunctionName(n)
			}
			if name != nil {
				out = append(out, funcNode{tree.Text(name), n, int(n.StartPosition().Row)})
			}
		}
		return true
	})
	return out
}
