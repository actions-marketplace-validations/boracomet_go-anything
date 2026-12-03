package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Languages.Register(core.LangPHP, phpLanguage{}) }

// phpLanguage reads PHP originals: `throw` expressions, `//`, `#` and block comments.
type phpLanguage struct{}

func (phpLanguage) RaiseKind() string { return "throw_expression" }

// FunctionKinds: a PHP function is a `function_definition`, a static method a `method_declaration`.
func (phpLanguage) FunctionKinds() []string {
	return []string{"function_definition", "method_declaration"}
}

func (phpLanguage) CodeLines(text string) int {
	return syntax.CodeLines(text, []string{"//", "#", "/*", "* ", "*/"})
}

// ErrorTextAgrees: the same class (and message with --messages); PHP writes a class with a
// leading backslash in some places and not in others.
func (phpLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, _, found := strings.Cut(text, ": ")
	if o.Messages {
		return *want.Error == text
	}
	return strings.TrimPrefix(want.ErrorClass(), "\\") == strings.TrimPrefix(class, "\\") && found
}
