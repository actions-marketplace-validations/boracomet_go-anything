// Package swift is the Swift source language: SwiftPM packages, imports, risks, and the top-level
// functions a Swift file declares (rust-anything's `src/lang/swift.rs`).
//
// internal/syntax keeps a switch of grammars that is not this language's to edit, so Swift parses
// with the tree-sitter Swift grammar here, with the same bindings as every other language.
package swift

import (
	"fmt"

	tree_sitter_swift "github.com/alex-pinkus/tree-sitter-swift/bindings/go"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Tree is a parsed Swift file. Close it when done: the tree lives in C memory.
type Tree struct {
	Source []byte
	tree   *sitter.Tree
}

// Parse parses Swift source. A file with syntax errors still parses; ask HasError.
func Parse(source []byte) (*Tree, error) {
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(sitter.NewLanguage(tree_sitter_swift.Language())); err != nil {
		return nil, fmt.Errorf("syntax: swift: %w", err)
	}
	tree := parser.Parse(source, nil)
	if tree == nil {
		return nil, fmt.Errorf("syntax: swift: the parser returned no tree")
	}
	return &Tree{Source: source, tree: tree}, nil
}

// Root is the tree's root node.
func (t *Tree) Root() *sitter.Node { return t.tree.RootNode() }

// HasError reports whether the file has a syntax error anywhere.
func (t *Tree) HasError() bool { return t.tree.RootNode().HasError() }

// Text is the source text of a node.
func (t *Tree) Text(n *sitter.Node) string { return n.Utf8Text(t.Source) }

// Close frees the tree.
func (t *Tree) Close() { t.tree.Close() }
