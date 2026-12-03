package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Languages.Register(core.LangKotlin, kotlinLanguage{}) }

// kotlinLanguage reads Kotlin originals: `throw` expressions (rust-anything's error_paths reads
// Kotlin's `throw` lines), `//` and block comments.
type kotlinLanguage struct{}

func (kotlinLanguage) RaiseKind() string { return "throw_expression" }

func (kotlinLanguage) CodeLines(text string) int {
	return syntax.CodeLines(text, []string{"//", "/*", "* ", "*/"})
}

// ErrorTextAgrees: the same exception class (the simple name the driver records), and with
// --messages the same message.
func (kotlinLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, message, found := strings.Cut(text, ": ")
	if !found {
		return false
	}
	if i := strings.LastIndex(class, "."); i >= 0 {
		class = class[i+1:]
	}
	if want.ErrorClass() != class {
		return false
	}
	return !o.Messages || *want.Error == message
}
