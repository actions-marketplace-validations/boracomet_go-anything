package gate

import (
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Languages.Register(core.LangTS, tsLanguage{}) }

// tsLanguage reads TS/JS originals: `throw` statements, `//` and `/* */` comments.
type tsLanguage struct{}

func (tsLanguage) Grammar(path string) (syntax.Grammar, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ts", ".mts", ".cts":
		return syntax.TypeScript, true
	case ".tsx":
		return syntax.TSX, true
	case ".js", ".mjs", ".cjs", ".jsx":
		return syntax.JavaScript, true
	}
	return "", false
}

func (tsLanguage) RaiseKind() string { return "throw_statement" }

func (tsLanguage) CodeLines(text string) int {
	n := 0
	inBlock := false
	for _, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		if inBlock {
			if i := strings.Index(l, "*/"); i >= 0 {
				inBlock = false
				l = strings.TrimSpace(l[i+2:])
			} else {
				continue
			}
		}
		if strings.HasPrefix(l, "/*") {
			if i := strings.Index(l, "*/"); i >= 0 {
				l = strings.TrimSpace(l[i+2:])
			} else {
				inBlock = true
				continue
			}
		}
		if l == "" || strings.HasPrefix(l, "//") {
			continue
		}
		n++
	}
	return n
}

// builtInErrors are the classes the wrapper rebuilds as themselves.
var builtInErrors = map[string]bool{"Error": true, "TypeError": true, "RangeError": true, "SyntaxError": true, "ReferenceError": true, "URIError": true, "EvalError": true, "AggregateError": true}

// ErrorTextAgrees: the wrapper rebuilds "Class: message" as that built-in class, or an Error
// named Class, and text without a class as a plain Error; a built-in class must be itself, a
// class of the original's own may come back as a plain Error.
func (tsLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	class, message, found := strings.Cut(text, ": ")
	if !found {
		class, message = "Error", text
	}
	if !builtInErrors[class] {
		class = "Error"
	}
	if want.ErrorType != nil {
		wantClass := *want.ErrorType
		if builtInErrors[wantClass] && class != wantClass || !builtInErrors[wantClass] && class != "Error" {
			return false
		}
	}
	return !o.Messages || *want.Error == message
}
