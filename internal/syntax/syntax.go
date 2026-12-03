// Package syntax parses source files of the original with tree-sitter.
//
// rust-anything parses TS/JS with oxc and the other languages with tree-sitter. Go has no oxc,
// so every language goes through tree-sitter here, TS/JS included. The bindings are cgo; that is
// no extra requirement, since building a port module (`-buildmode=c-shared`) needs a C compiler
// anyway and `doctor` checks for one.
package syntax

import (
	"fmt"

	sitter "github.com/tree-sitter/go-tree-sitter"
	javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	python "github.com/tree-sitter/tree-sitter-python/bindings/go"
	typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// Grammar names a tree-sitter grammar. One source language can need several: TS/JS has four.
type Grammar string

const (
	Python     Grammar = "python"
	JavaScript Grammar = "javascript" // also JSX
	TypeScript Grammar = "typescript"
	TSX        Grammar = "tsx"
)

func language(g Grammar) (*sitter.Language, error) {
	switch g {
	case Python:
		return sitter.NewLanguage(python.Language()), nil
	case JavaScript:
		return sitter.NewLanguage(javascript.Language()), nil
	case TypeScript:
		return sitter.NewLanguage(typescript.LanguageTypescript()), nil
	case TSX:
		return sitter.NewLanguage(typescript.LanguageTSX()), nil
	}
	if lang, ok := registeredLanguage(g); ok {
		return lang, nil
	}
	return nil, fmt.Errorf("syntax: no grammar %q", g)
}

// Tree is a parsed file. Close it when done: the tree lives in C memory.
type Tree struct {
	Source []byte
	tree   *sitter.Tree
}

// Parse parses source with the grammar. A file with syntax errors still parses; ask HasError.
func Parse(g Grammar, source []byte) (*Tree, error) {
	lang, err := language(g)
	if err != nil {
		return nil, err
	}
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(lang); err != nil {
		return nil, fmt.Errorf("syntax: %s: %w", g, err)
	}
	tree := parser.Parse(source, nil)
	if tree == nil {
		return nil, fmt.Errorf("syntax: %s: the parser returned no tree", g)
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
