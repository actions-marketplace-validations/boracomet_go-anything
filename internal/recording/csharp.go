package recording

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangCSharp, csharpSource{}) }

// csharpSource is C#'s Source. A `using` names a namespace, not a file: a namespace is a folder
// of the project (`Acme.Textkit.Util` is `src/Util/`), so the files of that folder are what the
// unit imports, and so are the files beside it, whose types it sees without a `using`. rust-anything
// follows no imports for C# (its fingerprint holds the unit's own files); a changed helper made
// no recording stale there. `Regex` and `RegularExpressions` are its regular expressions. C#
// callers pass arguments by position and write floats where floats go.
type csharpSource struct{}

var csharpUsing = regexp.MustCompile(`(?m)^\s*(?:global\s+)?using\s+(?:static\s+)?(?:[A-Za-z_][A-Za-z0-9_]*\s*=\s*)?([A-Za-z_][A-Za-z0-9_.]*)\s*;`)

func (csharpSource) Imports(root, file, text string) []string {
	var found []string
	add := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".cs") {
				found = append(found, filepath.Join(dir, e.Name()))
			}
		}
	}
	here := filepath.Dir(file)
	add(here)
	for _, m := range csharpUsing.FindAllStringSubmatch(text, -1) {
		parts := strings.Split(m[1], ".")
		if parts[0] == "System" || parts[0] == "Microsoft" {
			continue
		}
		// Each ancestor folder of the file, up to root, with each tail of the namespace below it.
		for dir := here; within(root, dir); dir = filepath.Dir(dir) {
			for skip := range parts {
				candidate := filepath.Join(append([]string{dir}, parts[skip:]...)...)
				if st, err := os.Stat(candidate); err == nil && st.IsDir() {
					add(candidate)
				}
			}
			if dir == root || dir == filepath.Dir(dir) {
				break
			}
		}
	}
	sort.Strings(found)
	return found
}

// UsesRegex: System.Text.RegularExpressions (rust-anything's `uses_regex` for C#).
func (csharpSource) UsesRegex(source string) bool {
	return strings.Contains(source, "Regex") || strings.Contains(source, "RegularExpressions")
}

func (csharpSource) IntsForFloats() bool    { return false }
func (csharpSource) KeywordArguments() bool { return false }
func (csharpSource) Extensions() []string   { return []string{".cs"} }

func (csharpSource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.CSharp, strings.ToLower(filepath.Ext(path)) == ".cs"
}
