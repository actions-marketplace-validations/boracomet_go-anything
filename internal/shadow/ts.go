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

func (tsShadower) codeWith(dir, root string, m *core.Manifest, shadowDir string, r resolved) (string, error) {
	return tsShadowWith(dir, root, m, shadowDir, r)
}

func tsShadow(dir, root string, m *core.Manifest, shadowDir string) (string, error) {
	return tsShadowWith(dir, root, m, shadowDir, resolved{})
}

func tsShadowWith(dir, root string, m *core.Manifest, shadowDir string, limits resolved) (string, error) {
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
	sample, until, side := limits.ts()
	code := fill(tsTemplate, map[string]string{
		"SAMPLE":       sample,
		"UNTIL":        until,
		"SIDE_EFFECTS": side,
		"IMPORTS":      strings.Join(imports, "\n"),
		"MODE":         mode,
		"NATIVE":       jsonString(native),
		"LIBS":         libs,
		"CODEC":        strings.TrimRight(codec, "\n"),
		"EFFECTFUL":    jsonList(effectful(m)),
	})
	var b strings.Builder
	b.WriteString(code)
	for _, e := range m.Exports {
		i := indexOf(files, e.File)
		fmt.Fprintf(&b, "\nexport const %s: typeof legacy%d.%s = ((...args: unknown[]) => call('%s', legacy%d.%s, args)) as any\n", e.Name, i, e.Name, e.Name, i, e.Name)
	}
	for _, c := range m.Classes {
		tsClass(&b, c, indexOf(files, c.File))
	}
	for _, k := range m.Kept {
		i := indexOf(files, k.File)
		fmt.Fprintf(&b, "\n/** Stays in TS/JS (%s). */\nexport const %s = legacy%d.%s\n", oneLine(k.Reason), k.Name, i, k.Name)
	}
	return b.String(), nil
}

// tsClass is a ported class in the shadow: each object holds an instance of the original and one
// of the port, callers get the original's results, and a constructor the port refuses or a method
// that answers differently is reported (rust-anything's shadow.rs, `ts_shadow`).
func tsClass(b *strings.Builder, c core.Class, module int) {
	name := c.Name
	fmt.Fprintf(b, `
/** `+"`%[1]s`"+`: a TS instance and a Go instance side by side; callers get the TS results. */
export class %[1]s {
  #legacy: any = null
  #native: any = null
  constructor(...args: any[]) {
    if (mode === 'new' && native) {
      this.#native = new native.%[1]s(...args)
      return
    }
    this.#legacy = new (legacy%[2]d as any).%[1]s(...args)
    if (mode === 'old' || !native || !compared('%[1]s')) return
    try {
      this.#native = new native.%[1]s(...args)
    }
    catch (error) {
      shadowStats.mismatches++
      report({ fn: '%[1]s constructor', args, expected: { ok: true }, actual: { error: String((error as Error)?.message ?? error) } })
    }
  }
`, name, module)
	for _, m := range c.Methods {
		fmt.Fprintf(b, "  %s(...args: any[]): any {\n    return this.#call('%s', args)\n  }\n", m.Name, m.Name)
	}
	fmt.Fprintf(b, `  #call(method: string, args: unknown[]): any {
    if (!this.#legacy) return this.#native[method](...args)
    if (!this.#native || !compared('%[1]s', `+"`%[1]s.${method}`"+`)) return this.#legacy[method](...args)
    let expected: unknown
    try {
      expected = this.#legacy[method](...args)
    } catch (error) {
      check(`+"`%[1]s.${method}`"+`, args, thrown(error), () => this.#native[method](...args))
      throw error
    }
    check(`+"`%[1]s.${method}`"+`, args, { ok: encoded(expected) }, () => this.#native[method](...args))
    return expected
  }
}
`, name)
}
