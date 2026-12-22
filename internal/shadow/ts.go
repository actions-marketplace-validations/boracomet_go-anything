package shadow

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"regexp"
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
	var imports, reexports, specs []string
	for i, f := range files {
		spec := relative(shadowDir, filepath.Join(root, filepath.FromSlash(f)))
		if !strings.HasPrefix(spec, ".") {
			spec = "./" + spec
		}
		imports = append(imports, fmt.Sprintf("import * as legacy%d from '%s'", i, spec))
		reexports = append(reexports, fmt.Sprintf("export * from '%s'", spec))
		specs = append(specs, spec)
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
	names := newTSNames(root, m, files)
	for _, commonJS := range names.commonJS {
		if commonJS {
			code += tsExportedHelper
			break
		}
	}
	var b strings.Builder
	code, helper := clearOfExports(code, m)
	names.helper = helper
	b.WriteString(code)
	whole, wholeFile := "", 0 // the function a CommonJS module is, and which file that is
	ownDefault := false
	locals := map[string]string{}
	for _, e := range m.Exports {
		i := indexOf(files, e.File)
		original, kind := names.original(i, e.Name), "any"
		if !names.commonJS[i] {
			kind = "typeof " + original
		}
		head, tail, local := names.declare(e.Name)
		locals[e.Name] = local
		fmt.Fprintf(&b, "\n%s: %s = ((...args: unknown[]) => %s('%s', %s, args)) as any\n%s", head, kind, helper("call"), e.Name, original, tail)
		ownDefault = ownDefault || e.Name == "default"
		if e.WholeModule {
			whole, wholeFile = local, i
		}
	}
	// What the shadow does not wrap (a constant, a type, an interface) still comes from the original
	// through the shadow module: a name declared above wins over `export *`. A default export is
	// re-exported when one file of the unit has it; with several, none is, since two would not load.
	b.WriteString("\n" + strings.Join(reexports, "\n") + "\n")
	oneDefault := !ownDefault && len(names.defaults) == 1
	if oneDefault && !names.commonJS[names.defaults[0]] {
		fmt.Fprintf(&b, "export { default } from '%s'\n", specs[names.defaults[0]])
	}
	for _, c := range m.Classes {
		tsClass(&b, c, indexOf(files, c.File), helper)
	}
	for _, k := range m.Kept {
		i := indexOf(files, k.File)
		// An ES module's own names pass through `export *` above, and its default export with them.
		if k.Name == "default" && !(oneDefault && names.commonJS[i]) || !names.commonJS[i] && !codegen.JSBindable(k.Name) {
			continue
		}
		head, tail, _ := names.declare(k.Name)
		fmt.Fprintf(&b, "\n/** Stays in TS/JS (%s). */\n%s = %s\n%s", strings.ReplaceAll(oneLine(k.Reason), "*/", "* /"), head, names.original(i, k.Name), tail)
	}
	if whole != "" {
		tsWhole(&b, m, whole, wholeFile, locals)
	}
	return b.String(), nil
}

// tsWhole gives the wrapper of a function that is a whole CommonJS module (`module.exports = f`) the
// function's own properties, the ported ones among them wrapped, and hands it to a `require` of the
// shadow module as the original does (Node reads the export named `module.exports` for that).
func tsWhole(b *strings.Builder, m *core.Manifest, whole string, file int, locals map[string]string) {
	var ported []string
	for _, e := range m.Exports {
		if !e.WholeModule && e.File == sources(m)[file] {
			ported = append(ported, jsonString(e.Name)+": "+locals[e.Name])
		}
	}
	fmt.Fprintf(b, "\n{\n  const own: any = { ...(legacy%d as any).default, %s }\n"+
		"  for (const key of Reflect.ownKeys(own)) Object.defineProperty(%s, key, { value: own[key], writable: true, enumerable: true, configurable: true })\n}\n"+
		"export { %[3]s as 'module.exports' }\n", file, strings.Join(ported, ", "), whole)
}

var tsDefaultExport = regexp.MustCompile(`(?m)^\s*export\s+default\b|^\s*export\s*\{[^}]*\bas\s+default\b`)

var (
	tsTopLevel  = regexp.MustCompile(`(?m)^(?:const|let|var|function|async function|class) ([A-Za-z_$][\w$]*)|^import \* as ([A-Za-z_$][\w$]*)`)
	tsNotMember = "[^\\w$.'\"`]"
)

// clearOfExports renames the shadow module's own top-level helpers (`check`, `same`, `enc`, ...)
// that an export, class or kept name of the original would declare a second time, so a module
// that exports `check` still loads. The names the module exports itself (`shadowStats`,
// `onMismatch`) are left alone.
func clearOfExports(code string, m *core.Manifest) (string, func(string) string) {
	taken := map[string]bool{}
	for _, e := range m.Exports {
		taken[e.Name] = true
	}
	for _, c := range m.Classes {
		taken[c.Name] = true
	}
	for _, k := range m.Kept {
		taken[k.Name] = true
	}
	renamed := map[string]string{}
	for _, hit := range tsTopLevel.FindAllStringSubmatch(code, -1) {
		name := hit[1] + hit[2]
		if !taken[name] {
			continue
		}
		fresh := "raShadow_" + name
		for taken[fresh] {
			fresh += "_"
		}
		taken[fresh] = true
		renamed[name] = fresh
		re := regexp.MustCompile("(^|" + tsNotMember + ")" + regexp.QuoteMeta(name) + `\b`)
		code = re.ReplaceAllString(code, "${1}"+fresh)
	}
	return code, func(name string) string {
		if fresh, ok := renamed[name]; ok {
			return fresh
		}
		return name
	}
}

// helperRef marks a helper of the shadow module in the code written for a class: `@check@`.
var helperRef = regexp.MustCompile(`@[a-z]+@`)

// tsClass is a ported class in the shadow: each object holds an instance of the original and one
// of the port, callers get the original's results, and a constructor the port refuses or a method
// that answers differently is reported (rust-anything's shadow.rs, `ts_shadow`).
func tsClass(b *strings.Builder, c core.Class, module int, h func(string) string) {
	var class strings.Builder
	out := b
	b = &class
	defer func() {
		out.WriteString(helperRef.ReplaceAllStringFunc(class.String(), func(m string) string { return h(m[1 : len(m)-1]) }))
	}()
	name := c.Name
	fmt.Fprintf(b, `
/** `+"`%[1]s`"+`: a TS instance and a Go instance side by side; callers get the TS results. */
export class %[1]s {
  #legacy: any = null
  #native: any = null
  constructor(...args: any[]) {
    if (@mode@ === 'new' && @native@) {
      this.#native = new @native@.%[1]s(...args)
      return
    }
    this.#legacy = new (legacy%[2]d as any).%[1]s(...args)
    if (@mode@ === 'old' || !@native@ || !@compared@('%[1]s')) return
    try {
      this.#native = new @native@.%[1]s(...args)
    }
    catch (error) {
      shadowStats.mismatches++
      @report@({ fn: '%[1]s constructor', args, expected: { ok: true }, actual: { error: String((error as Error)?.message ?? error) } })
    }
  }
`, name, module)
	for _, m := range c.Methods {
		fmt.Fprintf(b, "  %s(...args: any[]): any {\n    return this.#call('%s', args)\n  }\n", m.Name, m.Name)
	}
	fmt.Fprintf(b, `  #call(method: string, args: unknown[]): any {
    if (!this.#legacy) return this.#native[method](...args)
    if (!this.#native || !@compared@('%[1]s', `+"`%[1]s.${method}`"+`)) return this.#legacy[method](...args)
    let expected: unknown
    try {
      expected = this.#legacy[method](...args)
    } catch (error) {
      @check@(`+"`%[1]s.${method}`"+`, args, @thrown@(error), () => this.#native[method](...args))
      throw error
    }
    @check@(`+"`%[1]s.${method}`"+`, args, { ok: @encoded@(expected) }, () => this.#native[method](...args))
    return expected
  }
}
`, name)
}
