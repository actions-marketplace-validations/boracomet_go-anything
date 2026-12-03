package recording

import (
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/powershell"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangPowerShell, powerShellSource{}) }

// powerShellSource is PowerShell's Source: dot-sourced scripts, `Import-Module` and `using
// module` of a path next to the file, and the regex operators. The driver binds recorded
// arguments to the parameters by name itself, so callers' named arguments need no shaping.
type powerShellSource struct{}

func (powerShellSource) Imports(root, file, text string) []string {
	here := filepath.Dir(file)
	var found []string
	for _, imp := range powershell.Scan(text).Imports {
		if !strings.HasPrefix(imp.Specifier, "./") && !strings.HasPrefix(imp.Specifier, "../") {
			continue
		}
		path := filepath.Join(here, filepath.FromSlash(imp.Specifier))
		base := filepath.Base(path)
		for _, c := range []string{path, path + ".psm1", path + ".ps1", filepath.Join(path, base+".psm1")} {
			if isFile(c) {
				found = append(found, c)
				break
			}
		}
	}
	return found
}

// UsesRegex: `-match`, `-replace`, `-split`, `[regex]` and `Select-String`.
func (powerShellSource) UsesRegex(source string) bool {
	return risks.UsesRegex(core.LangPowerShell, source)
}

func (powerShellSource) IntsForFloats() bool    { return false }
func (powerShellSource) KeywordArguments() bool { return false }
func (powerShellSource) Extensions() []string   { return []string{".ps1", ".psm1"} }

func (powerShellSource) Grammar(path string) (syntax.Grammar, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	return syntax.PowerShell, ext == ".ps1" || ext == ".psm1"
}
