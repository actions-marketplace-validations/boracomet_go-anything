package syntax

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
	ruby "github.com/tree-sitter/tree-sitter-ruby/bindings/go"
)

// Ruby is the tree-sitter grammar of Ruby source files.
const Ruby Grammar = "ruby"

func init() {
	Register(Ruby, func() *sitter.Language { return sitter.NewLanguage(ruby.Language()) })
}
