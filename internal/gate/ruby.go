package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Languages.Register(core.LangRuby, rubyLanguage{}) }

// rubyLanguage reads Ruby originals: `#` comments and `=begin`/`=end` blocks.
type rubyLanguage struct{}

// RaiseKind is "": Ruby's `raise` is a method call, not a statement of its own kind, so a node
// kind cannot name it (gate.Language would need a predicate on the node). Until then the error
// cases check finds no raise sites in a Ruby original.
func (rubyLanguage) RaiseKind() string { return "" }

func (rubyLanguage) CodeLines(text string) int {
	n := 0
	inDoc := false
	for _, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(raw, "=begin"):
			inDoc = true
			continue
		case strings.HasPrefix(raw, "=end"):
			inDoc = false
			continue
		case inDoc, l == "", strings.HasPrefix(l, "#"):
			continue
		}
		n++
	}
	return n
}

// ErrorTextAgrees: the wrapper raises the class a "Class: message" names when it is one, else a
// RuntimeError of the whole text; the recorded class must be that class exactly.
func (rubyLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, message, found := strings.Cut(text, ": ")
	if !found {
		class, message = "RuntimeError", text
	}
	if class == "TypeError" && strings.HasPrefix(message, "argument '") {
		return true
	}
	if want.ErrorClass() != class {
		return false
	}
	return !o.Messages || *want.Error == message
}
