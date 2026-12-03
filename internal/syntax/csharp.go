package syntax

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
	csharp "github.com/tree-sitter/tree-sitter-c-sharp/bindings/go"
)

// CSharp is the grammar of `.cs` files.
const CSharp Grammar = "csharp"

func init() {
	Register(CSharp, func() *sitter.Language { return sitter.NewLanguage(csharp.Language()) })
}
