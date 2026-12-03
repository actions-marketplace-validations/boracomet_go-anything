package recording

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangPHP, phpSource{}) }

// phpSource is PHP's Source: `require` and `include` of a literal path (`'x.php'` or
// `__DIR__ . '/x.php'`) and the PCRE functions. PHP callers pass arguments by position and
// write floats where floats go, so neither shaping applies.
type phpSource struct{}

func (phpSource) Imports(root, file, text string) []string { return phpImports(file, text) }

// UsesRegex: `preg_*` and `mb_ereg*` (rust-anything's `uses_regex` for PHP).
func (phpSource) UsesRegex(source string) bool {
	return strings.Contains(source, "preg_") || strings.Contains(source, "mb_ereg")
}

func (phpSource) IntsForFloats() bool    { return false }
func (phpSource) KeywordArguments() bool { return false }
func (phpSource) Extensions() []string   { return []string{".php"} }

func (phpSource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.PHP, strings.ToLower(filepath.Ext(path)) == ".php"
}

var phpInclude = regexp.MustCompile(`(?i)\b(?:require|include)(?:_once)?\s*\(?\s*(__DIR__\s*\.\s*)?['"]([^'"$]+)['"]`)

// phpImports finds the repository files a PHP file requires or includes by a literal path:
// `__DIR__ . '/x.php'` and `'./x.php'` are relative to the file's folder. A bare `'x.php'` is
// looked up on the include path, which a static reader cannot know: it is tried in the file's
// folder, as PHP does after the include path.
func phpImports(file, text string) []string {
	here := filepath.Dir(file)
	var found []string
	for _, c := range phpInclude.FindAllStringSubmatch(text, -1) {
		path := c[2]
		var candidate string
		switch {
		case c[1] != "":
			candidate = filepath.Join(here, path)
		case filepath.IsAbs(path):
			candidate = path
		default:
			candidate = filepath.Join(here, path)
		}
		if isFile(candidate) {
			found = append(found, candidate)
		}
	}
	return found
}
