package shadow

import (
	"path/filepath"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	Shadowers.Refuse(core.LangCSharp, func(m *core.Manifest, dir string) string {
		return "C# binds calls when it compiles, so there is no shadow module for C# yet; once `diff` passes, compile " +
			filepath.Join(dir, codegen.CSharpWrapperPath(m)) + " into the project and call the `<namespace>.Go` classes " +
			"(or alias them with `using`), with the built library next to the app"
	})
}
