package gate

import (
	"path"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
)

// handWritten are the files of a port written by hand at go/: not the recorded cases, whose files
// may be Go source, and not the modules below it, which have a go.mod and a gate of their own.
func handWritten(moduleDir string, files []*goFile) []*goFile {
	nested := map[string]bool{}
	var out []*goFile
	for _, f := range files {
		if !strings.HasPrefix(f.Rel, path.Base(app.CasesDir)+"/") && !inNestedModule(moduleDir, path.Dir(f.Rel), nested) {
			out = append(out, f)
		}
	}
	return out
}
