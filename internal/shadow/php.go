package shadow

import (
	"path/filepath"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	Shadowers.Refuse(core.LangPHP, func(m *core.Manifest, dir string) string {
		return "PHP cannot redefine a function once the original is loaded, so there is no shadow module for PHP yet; " +
			"once `diff` passes, require " + filepath.Join(dir, codegen.PHPWrapperPath(m)) + " in place of the original files"
	})
}
