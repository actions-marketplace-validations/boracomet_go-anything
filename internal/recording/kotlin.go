package recording

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangKotlin, kotlinSource{}) }

// kotlinSource is Kotlin's Source. A Kotlin import names a package or a declaration, not a file:
// the files a file imports are the repository's `.kt` files whose `package` the import names (or
// whose package holds the imported declaration), and the other files of the file's own package,
// which it reaches without an import. Callers pass arguments by position (named arguments exist,
// but the driver calls positionally), and an Int literal is not where a Double goes.
type kotlinSource struct{}

var (
	kotlinImport  = regexp.MustCompile(`(?m)^\s*import\s+([A-Za-z_][\w.]*(?:\.\*)?)`)
	kotlinPackage = regexp.MustCompile(`(?m)^\s*package\s+([A-Za-z_][\w.]*)`)
)

func (kotlinSource) Imports(root, file, text string) []string {
	own := ""
	if m := kotlinPackage.FindStringSubmatch(text); m != nil {
		own = m[1]
	}
	wanted := map[string]bool{}
	if own != "" {
		wanted[own] = true
	}
	for _, m := range kotlinImport.FindAllStringSubmatch(text, -1) {
		spec := strings.TrimSuffix(m[1], ".*")
		wanted[spec] = true
		if i := strings.LastIndex(spec, "."); i > 0 {
			wanted[spec[:i]] = true
		}
	}
	var out []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "build", ".gradle", ".idea", "out", "target", "node_modules", ".git", ".go-anything", ".kotlin":
				if path != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".kt") || path == file {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		pkg := ""
		if m := kotlinPackage.FindSubmatch(data); m != nil {
			pkg = string(m[1])
		}
		if wanted[pkg] && (pkg != "" || own == "") {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// UsesRegex: `Regex(`, `.toRegex(`, `java.util.regex`.
func (kotlinSource) UsesRegex(source string) bool {
	for _, n := range []string{"Regex(", ".toRegex(", "java.util.regex", "Pattern.compile("} {
		if strings.Contains(source, n) {
			return true
		}
	}
	return false
}

func (kotlinSource) IntsForFloats() bool    { return false }
func (kotlinSource) KeywordArguments() bool { return false }
func (kotlinSource) Extensions() []string   { return []string{".kt"} }

func (kotlinSource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.Kotlin, strings.ToLower(filepath.Ext(path)) == ".kt"
}
