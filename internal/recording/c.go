package recording

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangC, cSource{}) }

// cSource is C: `.c` and `.h` files, and the project headers a file includes with quotes (and
// the `.c` file beside each), which the recording's fingerprint follows.
type cSource struct{}

var cInclude = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*include[ \t]*"([^"]+)"`)

func (cSource) Imports(root, file, text string) []string {
	var out []string
	for _, m := range cInclude.FindAllStringSubmatch(text, -1) {
		for _, base := range []string{filepath.Dir(file), root} {
			h := filepath.Join(base, filepath.FromSlash(m[1]))
			if isFile(h) {
				out = append(out, h)
				if c := strings.TrimSuffix(h, ".h") + ".c"; strings.HasSuffix(h, ".h") && isFile(c) && c != file {
					out = append(out, c)
				}
				break
			}
		}
	}
	return out
}

// UsesRegex: POSIX regex.h.
func (cSource) UsesRegex(text string) bool {
	return strings.Contains(text, "<regex.h>") || strings.Contains(text, "regcomp(")
}

func (cSource) Extensions() []string { return []string{".c", ".h"} }

func (cSource) Grammar(path string) (syntax.Grammar, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	return syntax.C, ext == ".c" || ext == ".h"
}

func (cSource) IntsForFloats() bool    { return false }
func (cSource) KeywordArguments() bool { return false }
