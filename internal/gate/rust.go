package gate

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Languages.Register(core.LangRust, rustLanguage{}) }

// rustLanguage reads Rust originals: `//` and `///` comments (a line inside a block comment
// counts as code), and errors written `Err: message` or `panic: message` by the Rust driver.
type rustLanguage struct{}

// RaiseKind is the macro call a `panic!` is; IsRaise reads Rust's other error paths, which no
// single node kind names, inside the `function_item`s FunctionKinds names.
func (rustLanguage) RaiseKind() string { return "macro_invocation" }

// rustPanics are the macros that panic.
var rustPanics = map[string]bool{"panic": true, "unreachable": true, "todo": true, "unimplemented": true,
	"assert": true, "assert_eq": true, "assert_ne": true}

// FunctionKinds: a Rust function is a `function_item`.
func (rustLanguage) FunctionKinds() []string { return []string{"function_item"} }

// IsRaise: an `Err(...)` (returned or not), a `?` that passes an error on, a macro that panics,
// and `.unwrap()` or `.expect(...)`.
func (rustLanguage) IsRaise(n *sitter.Node, src []byte) bool {
	switch n.Kind() {
	case "try_expression":
		return true
	case "macro_invocation":
		if m := n.ChildByFieldName("macro"); m != nil {
			return rustPanics[syntax.Text(m, src)]
		}
	case "call_expression":
		f := n.ChildByFieldName("function")
		if f == nil {
			return false
		}
		switch f.Kind() {
		case "identifier":
			return syntax.Text(f, src) == "Err"
		case "field_expression":
			if field := f.ChildByFieldName("field"); field != nil {
				name := syntax.Text(field, src)
				return name == "unwrap" || name == "expect"
			}
		}
	}
	return false
}

func (rustLanguage) CodeLines(text string) int { return syntax.CodeLines(text, []string{"//"}) }

// ErrorTextAgrees: the same class (`Err`, `panic`), and the same message with --messages.
func (rustLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, _, found := strings.Cut(text, ": ")
	if o.Messages {
		return *want.Error == text
	}
	return want.ErrorClass() == class && found
}
