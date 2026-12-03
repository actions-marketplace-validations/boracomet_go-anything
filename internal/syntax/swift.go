package syntax

import (
	tree_sitter_swift "github.com/alex-pinkus/tree-sitter-swift/bindings/go"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Swift is the tree-sitter Swift grammar (alex-pinkus's, the one rust-anything uses).
const Swift Grammar = "swift"

func init() {
	Register(Swift, func() *sitter.Language { return sitter.NewLanguage(tree_sitter_swift.Language()) })
}
