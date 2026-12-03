package gate

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/csharp"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() {
	Languages.Register(core.LangCSharp, csharpLanguage{})
	// cs/ holds the wrapper the original's callers compile, not the port, as python/ is for
	// Python and swift/ for Swift.
	skippedDirs["cs"] = true
}

// csharpLanguage reads C# originals: `throw` statements and `throw` expressions (`?? throw new
// X()`), `//` and `/* */` comments.
type csharpLanguage struct{}

func (csharpLanguage) RaiseKind() string { return "throw_statement" }

// IsRaise: a throw statement, or a throw expression.
func (csharpLanguage) IsRaise(n *sitter.Node, _ []byte) bool {
	return n.Kind() == "throw_statement" || n.Kind() == "throw_expression"
}

// FunctionKinds: a C# method is a `method_declaration`.
func (csharpLanguage) FunctionKinds() []string { return []string{"method_declaration"} }

func (csharpLanguage) CodeLines(text string) int {
	return syntax.CodeLines(text, csharp.CommentPrefixes)
}

// ErrorTextAgrees: the same exception type, and with --messages the same text.
func (csharpLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, message, found := strings.Cut(text, ": ")
	if want.Error == nil || !found || want.ErrorClass() != class {
		return false
	}
	return !o.Messages || *want.Error == message
}
