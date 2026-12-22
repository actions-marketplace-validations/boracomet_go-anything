package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Stubs are the places (`port/port.go:12`) in the port's own code that are still stubs, as the
// `ported` check counts them.
func Stubs(moduleDir string, m *core.Manifest) []string {
	generated, _ := generatedFiles(m)
	var port []*goFile
	for _, f := range production(loadGoFiles(moduleDir, generated)) {
		if strings.HasPrefix(f.Rel, core.PortDir+"/") {
			port = append(port, f)
		}
	}
	return stubs(port)
}
