package shadow

import (
	"path/filepath"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	Shadowers.Refuse(core.LangPowerShell, func(m *core.Manifest, dir string) string {
		return "there is no shadow module for PowerShell yet; once `diff` passes, `" + core.Name + " enable " + dir +
			"` dot-sources " + filepath.Join(dir, codegen.PowerShellWrapperPath(m)) + " at the end of the original file"
	})
}
