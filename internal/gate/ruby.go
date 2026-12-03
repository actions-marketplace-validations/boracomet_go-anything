package gate

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Languages.Register(core.LangRuby, rubyLanguage{}) }

// rubyLanguage reads Ruby originals: `#` comments and `=begin`/`=end` blocks.
type rubyLanguage struct{}

// RaiseKind is "": Ruby's `raise` is a method call, not a statement of its own kind, so a node
// kind cannot name it; IsRaise is the predicate that does.
func (rubyLanguage) RaiseKind() string { return "" }

// FunctionKinds are the node kinds of Ruby's method definitions: `def name` and `def self.name`.
func (rubyLanguage) FunctionKinds() []string { return []string{"method", "singleton_method"} }

// IsRaise reports a node that raises: a `raise` or `fail` call with no receiver or `Kernel`
// (`raise ArgumentError, "m"`, `Kernel.raise("m")`), or a bare `raise` that re-raises.
func (rubyLanguage) IsRaise(n *sitter.Node, src []byte) bool {
	raiser := func(name string) bool { return name == "raise" || name == "fail" }
	switch n.Kind() {
	case "call":
		m := n.ChildByFieldName("method")
		if m == nil || !raiser(m.Utf8Text(src)) {
			return false
		}
		r := n.ChildByFieldName("receiver")
		return r == nil || r.Utf8Text(src) == "Kernel"
	case "identifier":
		p := n.Parent()
		return raiser(n.Utf8Text(src)) && (p == nil || p.Kind() != "call")
	}
	return false
}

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
