package syntax

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
	kotlin "github.com/tree-sitter-grammars/tree-sitter-kotlin/bindings/go"
)

// Kotlin is the grammar of `.kt` and `.kts` files: tree-sitter-kotlin-ng 1.1.0, the grammar
// rust-anything reads Kotlin with.
const Kotlin Grammar = "kotlin"

func init() {
	Register(Kotlin, func() *sitter.Language { return sitter.NewLanguage(kotlin.Language()) })
}
