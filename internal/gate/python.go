package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Languages.Register(core.LangPython, pythonLanguage{}) }

// pythonLanguage reads Python originals: `raise` statements, `#` comments.
type pythonLanguage struct{}

func (pythonLanguage) RaiseKind() string { return "raise_statement" }

func (pythonLanguage) ConstructorName() string { return "__init__" }

func (pythonLanguage) CodeLines(text string) int {
	n := 0
	for _, raw := range strings.Split(text, "\n") {
		if l := strings.TrimSpace(raw); l != "" && !strings.HasPrefix(l, "#") {
			n++
		}
	}
	return n
}

// ErrorTextAgrees: the same class (and message with --messages), or the bindings refusing an
// argument, which agrees with any error of the original handed the same value.
func (pythonLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, _, found := strings.Cut(text, ": ")
	if strings.HasPrefix(text, "TypeError: argument '") {
		return true
	}
	if o.Messages {
		return *want.Error == text
	}
	return want.ErrorClass() == class && found
}
