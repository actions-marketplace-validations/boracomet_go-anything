package gate

import sitter "github.com/tree-sitter/go-tree-sitter"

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
