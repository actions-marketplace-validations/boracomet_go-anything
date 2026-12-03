package shadow

import (
	"path/filepath"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	Shadowers.Refuse(core.LangSwift, func(m *core.Manifest, dir string) string {
		wrapper := "the generated swift/<Name>.swift"
		if m != nil {
			wrapper = filepath.Join(dir, codegen.SwiftWrapperPath(m))
		}
		return "Swift binds calls when it compiles, so there is no shadow module for Swift yet; once `diff` passes, " +
			"compile " + wrapper + " into the target in place of the original file"
	})
}
