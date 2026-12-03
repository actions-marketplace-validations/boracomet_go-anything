package syntax

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
	java "github.com/tree-sitter/tree-sitter-java/bindings/go"
)

// Java is the tree-sitter grammar of Java source files (tree-sitter-java 0.23.5, the version
// rust-anything uses).
const Java Grammar = "java"

func init() {
	Register(Java, func() *sitter.Language { return sitter.NewLanguage(java.Language()) })
}
