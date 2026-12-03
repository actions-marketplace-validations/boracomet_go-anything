package recording

import (
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangSwift, swiftSource{}) }

// swiftSource is Swift's Source: `import` names a module, not a file, so a unit's fingerprint
// follows no imports (the files of one target are all compiled together and the unit's own files
// are hashed); `NSRegularExpression` and `Regex` are its regular expressions.
type swiftSource struct{}

func (swiftSource) Imports(_, _, _ string) []string { return nil }

func (swiftSource) UsesRegex(source string) bool {
	return strings.Contains(source, "NSRegularExpression") || strings.Contains(source, "Regex")
}

func (swiftSource) Extensions() []string   { return []string{".swift"} }
func (swiftSource) IntsForFloats() bool    { return false }
func (swiftSource) KeywordArguments() bool { return false }

func (swiftSource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.Swift, strings.ToLower(filepath.Ext(path)) == ".swift"
}
