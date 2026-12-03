package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/java"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() {
	Languages.Register(core.LangJava, javaLanguage{})
	// java/ holds the wrapper classes: what the original's callers compile, not the port, as
	// python/ is for Python. gate has no per-language list of such folders yet, so Java adds its
	// own to the one every language shares, as Swift does.
	skippedDirs["java"] = true
}

// javaLanguage reads Java originals: `throw` statements, `//`, `/* */` and `*` comment lines.
type javaLanguage struct{}

func (javaLanguage) RaiseKind() string { return "throw_statement" }

// FunctionKinds: a Java method is a `method_declaration`.
func (javaLanguage) FunctionKinds() []string { return []string{"method_declaration"} }

func (javaLanguage) CodeLines(text string) int { return syntax.CodeLines(text, java.CommentPrefixes) }

// ErrorTextAgrees: the port's "Type: message" names the exception the original threw, by its
// simple name or its full name (`com.acme.ParseException`), and with --messages the same text.
func (javaLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, message, found := strings.Cut(text, ": ")
	if !found || want.Error == nil {
		return false
	}
	class = class[strings.LastIndex(class, ".")+1:]
	return class == want.ErrorClass() && (!o.Messages || *want.Error == message)
}
