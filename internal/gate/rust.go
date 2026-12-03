package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Languages.Register(core.LangRust, rustLanguage{}) }

// rustLanguage reads Rust originals: `//` and `///` comments (a line inside a block comment
// counts as code), and errors written `Err: message` or `panic: message` by the Rust driver.
type rustLanguage struct{}

// RaiseKind is the macro call a `panic!` is. Rust's other error path, `Err(...)` and `?`, has
// no node kind of its own, and gate's function finder does not read Rust's `function_item`
// yet, so the error-path check finds no Rust raise site (docs/STATUS.md says so).
func (rustLanguage) RaiseKind() string { return "macro_invocation" }

func (rustLanguage) CodeLines(text string) int { return syntax.CodeLines(text, []string{"//"}) }

// ErrorTextAgrees: the same class (`Err`, `panic`), and the same message with --messages.
func (rustLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, _, found := strings.Cut(text, ": ")
	if o.Messages {
		return *want.Error == text
	}
	return want.ErrorClass() == class && found
}
