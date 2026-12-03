package gate

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/powershell"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Languages.Register(core.LangPowerShell, powerShellLanguage{}) }

// powerShellLanguage reads PowerShell originals: `throw` statements, `#` and `<# #>` comments.
type powerShellLanguage struct{}

// RaiseKind: the grammar has no node of its own for `throw`; IsRaise finds it.
func (powerShellLanguage) RaiseKind() string { return "flow_control_statement" }

// IsRaise: a `throw` is a flow-control statement that starts with the word (rust-anything finds
// `\bthrow\b` in the function's code).
func (powerShellLanguage) IsRaise(n *sitter.Node, src []byte) bool {
	if n.Kind() != "flow_control_statement" {
		return false
	}
	t := strings.ToLower(syntax.Text(n, src))
	return t == "throw" || strings.HasPrefix(t, "throw ") || strings.HasPrefix(t, "throw\t") || strings.HasPrefix(t, "throw[") || strings.HasPrefix(t, "throw(") || strings.HasPrefix(t, "throw\"") || strings.HasPrefix(t, "throw'")
}

// FunctionKinds: a PowerShell function, filter or workflow is a `function_statement`.
func (powerShellLanguage) FunctionKinds() []string { return []string{"function_statement"} }

// FunctionName: its name is the `function_name` child.
func (powerShellLanguage) FunctionName(n *sitter.Node) *sitter.Node {
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == "function_name" {
			return c
		}
	}
	return nil
}

func (powerShellLanguage) CodeLines(text string) int {
	return syntax.CodeLines(text, powershell.CommentPrefixes)
}

// ErrorTextAgrees: the same exception type, and with --messages the same message.
func (powerShellLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, message, found := strings.Cut(text, ": ")
	if !found || class != want.ErrorClass() {
		return false
	}
	return !o.Messages || want.Error == nil || *want.Error == message
}
