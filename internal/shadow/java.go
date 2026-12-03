package shadow

import (
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

func init() { Shadowers.Register(core.LangJava, javaShadower{}) }

// javaShadower writes <module>/shadow/Shadow<Lib>.java, class goanything.Shadow<Lib>: the ported
// static methods, each running the original and the Go port (rust-anything's
// `codegen_java::shadows`, which writes a `<Class>Shadow` beside each class). Compile it with the
// original classes and the port module's java/goanything/ classes, and call its methods in place
// of the original's.
type javaShadower struct{}

func (javaShadower) File(stem string) string {
	return codegen.JavaShadowClass(stem) + ".java"
}

func (javaShadower) Code(dir, root string, m *core.Manifest, _ string) (string, error) {
	return codegen.JavaShadowSource(m, root, block.KillSwitch(m.ModuleName), core.EnvMode)
}
