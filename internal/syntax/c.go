package syntax

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
	tsc "github.com/tree-sitter/tree-sitter-c/bindings/go"
)

// C is the grammar of C sources and headers (`.c`, `.h`).
const C Grammar = "c"

func init() { Register(C, func() *sitter.Language { return sitter.NewLanguage(tsc.Language()) }) }
