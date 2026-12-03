package syntax

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
	rust "github.com/tree-sitter/tree-sitter-rust/bindings/go"
)

// Rust is the grammar of a Rust source file: where rust-anything has Go as a source language,
// go-anything has Rust.
const Rust Grammar = "rust"

func init() { Register(Rust, func() *sitter.Language { return sitter.NewLanguage(rust.Language()) }) }
