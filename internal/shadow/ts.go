package shadow

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/harness"
)

func init() { Shadowers.Register(core.LangTS, tsShadower{}) }

//go:embed ts.ts.tmpl
var tsTemplate string

// tsShadower writes <module>/shadow/<name>.shadow.ts.
type tsShadower struct{}

func (tsShadower) File(stem string) string { return stem + ".shadow.ts" }

func (tsShadower) Code(dir, root string, m *core.Manifest, shadowDir string) (string, error) {
	return tsShadow(dir, root, m, shadowDir)
}

func tsShadow(dir, root string, m *core.Manifest, shadowDir string) (string, error) {
	codec, err := harness.NodeCodec()
	if err != nil {
		return "", err
	}
	files := sources(m)
	var imports []string
	for i, f := range files {
		spec := relative(shadowDir, filepath.Join(root, filepath.FromSlash(f)))
		if !strings.HasPrefix(spec, ".") {
			spec = "./" + spec
		}
		imports = append(imports, fmt.Sprintf("import * as legacy%d from '%s'", i, spec))
	}
	native := relative(shadowDir, filepath.Join(dir, "index.cjs"))
	lib := codegen.LibName(m)
	libs := fmt.Sprintf("['lib%s.dylib', 'lib%s.so', '%s.dll']", lib, lib, lib)
	mode := "((globalThis as any).process?.env?." + block.KillSwitch(m.ModuleName) + " === 'original' ? 'old' : ((globalThis as any).process?.env?." + core.EnvMode + " ?? 'shadow'))"
	code := fill(tsTemplate, map[string]string{
		"IMPORTS":   strings.Join(imports, "\n"),
		"MODE":      mode,
		"NATIVE":    jsonString(native),
		"LIBS":      libs,
		"CODEC":     strings.TrimRight(codec, "\n"),
		"EFFECTFUL": jsonList(effectful(m)),
	})
	var b strings.Builder
	b.WriteString(code)
	for _, e := range m.Exports {
		i := indexOf(files, e.File)
		fmt.Fprintf(&b, "\nexport const %s: typeof legacy%d.%s = ((...args: unknown[]) => call('%s', legacy%d.%s, args)) as any\n", e.Name, i, e.Name, e.Name, i, e.Name)
	}
	for _, c := range m.Classes {
		i := indexOf(files, c.File)
		fmt.Fprintf(&b, "\n/** Stays in TS/JS (classes are not ported yet). */\nexport const %s = legacy%d.%s\n", c.Name, i, c.Name)
	}
	for _, k := range m.Kept {
		i := indexOf(files, k.File)
		fmt.Fprintf(&b, "\n/** Stays in TS/JS (%s). */\nexport const %s = legacy%d.%s\n", oneLine(k.Reason), k.Name, i, k.Name)
	}
	return b.String(), nil
}
