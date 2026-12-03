package shadow

import (
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

func init() { Shadowers.Register(core.LangKotlin, kotlinShadower{}) }

// kotlinShadower writes <module>/shadow/<name>.shadow.kt: the original file with each ported
// function running the original and the Go port and returning the original's answer. Compile it in
// place of the original file, with the port module's runtime (kotlin/goanything/<lib>/). The
// reference shadows Kotlin with generated Java classes over JNI (`codegen_java::shadows`).
type kotlinShadower struct{}

func (kotlinShadower) File(stem string) string { return stem + ".shadow.kt" }

func (kotlinShadower) Code(_, root string, m *core.Manifest, _ string) (string, error) {
	return codegen.KotlinShadow(m, root)
}
