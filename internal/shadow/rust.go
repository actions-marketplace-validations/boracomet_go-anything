package shadow

import (
	"fmt"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	Shadowers.Refuse(core.LangRust, func(m *core.Manifest, dir string) string {
		return fmt.Sprintf("there is no shadow module for Rust yet: once `diff` passes, depend on the wrapper crate %s in place of the original (its package is the original's with `-go`, its library name the original's)",
			filepath.Join(dir, "rust"))
	})
}
