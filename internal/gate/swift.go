package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() {
	Languages.Register(core.LangSwift, swiftLanguage{})
	// swift/ holds the wrapper and its C module (a header): what the original's callers compile,
	// not the port, as python/ is for Python. gate has no per-language list of such folders yet,
	// so Swift adds its own to the one every language shares.
	skippedDirs["swift"] = true
}

// swiftLanguage reads Swift originals: `throw` statements, `//` and `/* */` comments (the same
// code lines as TS/JS; Swift also nests block comments, which no unit here relies on).
type swiftLanguage struct{}

// RaiseKind is the `throw` keyword of a throw statement: `control_transfer_statement` also holds
// `return`, `break` and `continue`.
func (swiftLanguage) RaiseKind() string { return "throw_keyword" }

func (swiftLanguage) CodeLines(text string) int { return tsLanguage{}.CodeLines(text) }

// ErrorTextAgrees: Swift compares an error's type and its text always, so the port's
// "Type: message" must be the recorded type and message.
func (swiftLanguage) ErrorTextAgrees(want core.Case, text string, _ mismatch.Options) bool {
	class, message, found := strings.Cut(text, ": ")
	if want.Error == nil || !found {
		return false
	}
	return want.ErrorClass() == class && *want.Error == message
}
