package shadow

import (
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
)

// WriteWithUntil writes the shadow of a unit with the --until instant given as epoch seconds,
// which Shadow itself refuses to take in the past, so a test can run an expired shadow.
func WriteWithUntil(moduleDir, out string, epoch string) error {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return err
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return err
	}
	sh, err := Shadowers.For(m.Language, m, moduleDir)
	if err != nil {
		return err
	}
	code, err := sh.(limitedShadower).codeWith(moduleDir, root, m, targetDir(out), resolved{until: epoch})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, []byte(code), 0o644)
}
