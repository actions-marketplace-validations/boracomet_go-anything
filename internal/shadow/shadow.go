// Package shadow writes the drop-in module that runs the original and the Go port side by side.
//
// Import the generated module where the app imported the original. Every call returns the
// original's result; the Go result is compared and mismatches are reported. Once production
// traffic shows none, `GO_ANYTHING_MODE=new` switches to Go, still without a code change.
// `GO_ANYTHING_UNIT_<NAME>=original` sends the module back to the original on its own, before
// the mode is read.
//
// It is rust-anything's `shadow.rs` for Python and TS/JS, with one difference in what it writes:
// the paths in the module are relative to the module's own folder, so a shadow that is committed
// holds no path of the machine that made it.
package shadow

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/harness"
)

//go:embed python.py.tmpl
var pythonTemplate string

//go:embed ts.ts.tmpl
var tsTemplate string

// Outcome is what `shadow` wrote.
type Outcome struct {
	Path    string   `json:"path"`
	Exports []string `json:"exports"`
}

// Shadow writes the shadow module of a port module: at out when given, else at
// `<module>/shadow/<name>_shadow.py` (Python) or `<module>/shadow/<name>.shadow.ts` (TS/JS). It
// refuses to replace a file.
func Shadow(moduleDir, out string) (*Outcome, error) {
	dir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		return nil, fmt.Errorf("%w (run `%s bridge` first)", err, core.Name)
	}
	root, err := m.OriginalRoot(dir)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	var code string
	var path string
	stem := strings.TrimSuffix(m.ModuleName, core.ModuleSuffix)
	switch m.Language {
	case core.LangPython:
		path = filepath.Join(dir, "shadow", strings.ReplaceAll(stem, "-", "_")+"_shadow.py")
		if out != "" {
			path = out
		}
		if code, err = pythonShadow(dir, root, m, targetDir(path)); err != nil {
			return nil, err
		}
	case core.LangTS:
		path = filepath.Join(dir, "shadow", stem+".shadow.ts")
		if out != "" {
			path = out
		}
		if code, err = tsShadow(dir, root, m, targetDir(path)); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("there is no shadow module for %s yet: this milestone does Python and TS/JS", m.Language.DisplayName())
	}
	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("%s exists; remove it first or pass --out", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		return nil, fmt.Errorf("writing %s: %w", path, err)
	}
	o := &Outcome{Path: path, Exports: []string{}}
	for _, e := range m.Exports {
		o.Exports = append(o.Exports, e.Name)
	}
	for _, c := range m.Classes {
		o.Exports = append(o.Exports, "class "+c.Name+" (stays in the original)")
	}
	return o, nil
}

// targetDir is the folder the shadow is written to, made absolute and free of symlinks as far as
// it exists, so the relative paths in it hold wherever the repository is.
func targetDir(path string) string {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return filepath.Dir(path)
	}
	// The folder may not exist yet: resolve its nearest existing parent.
	rest := ""
	for d := dir; ; d = filepath.Dir(d) {
		if real, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(real, rest)
		}
		rest = filepath.Join(filepath.Base(d), rest)
		if filepath.Dir(d) == d {
			return dir
		}
	}
}

// sources are the original files the shadow imports: the files of every export and of what stays
// in the original, sorted, each once.
func sources(m *core.Manifest) []string {
	seen := map[string]bool{}
	var out []string
	add := func(f string) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for _, e := range m.Exports {
		add(e.File)
	}
	for _, c := range m.Classes {
		add(c.File)
	}
	for _, k := range m.Kept {
		add(k.File)
	}
	sort.Strings(out)
	return out
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return 0
}

// relative is a path from the folder `from` to `to`, with `/`.
func relative(from, to string) string {
	rel, err := filepath.Rel(from, to)
	if err != nil {
		return filepath.ToSlash(to)
	}
	return filepath.ToSlash(rel)
}

// effectful names the exports whose port changes arguments or prints: run on copies, compared on
// all three.
func effectful(m *core.Manifest) []string {
	var out []string
	for _, e := range m.Exports {
		if len(e.Mutates) > 0 || e.Prints {
			out = append(out, e.Name)
		}
	}
	return out
}

func jsonString(s string) string {
	b, _ := json.Marshal(s) // a string always encodes
	return string(b)
}

func jsonList(list []string) string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = jsonString(s)
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func fill(template string, values map[string]string) string {
	pairs := make([]string, 0, 2*len(values))
	for k, v := range values {
		pairs = append(pairs, "{{"+k+"}}", v)
	}
	return strings.NewReplacer(pairs...).Replace(template)
}

func pythonShadow(dir, root string, m *core.Manifest, shadowDir string) (string, error) {
	codec, err := harness.PythonCodec()
	if err != nil {
		return "", err
	}
	files := sources(m)
	var paths []string
	for _, f := range files {
		paths = append(paths, "os.path.join(_HERE, "+strconv.Quote(relative(shadowDir, filepath.Join(root, filepath.FromSlash(f))))+")")
	}
	set := "set()"
	if names := effectful(m); len(names) > 0 {
		set = "{" + strings.Join(quoteAll(names, strconv.Quote), ", ") + "}"
	}
	code := fill(pythonTemplate, map[string]string{
		"MODE":        `"old" if os.environ.get("` + block.KillSwitch(m.ModuleName) + `") == "original" else os.environ.get("` + core.EnvMode + `", "shadow")`,
		"SOURCES":     strings.Join(paths, ", "),
		"PACKAGE_DIR": strconv.Quote(relative(shadowDir, filepath.Join(dir, "python"))),
		"CODEC":       strings.TrimRight(codec, "\n"),
		"LIB":         strconv.Quote(codegen.LibName(m)),
		"EFFECTFUL":   set,
	})
	var b strings.Builder
	b.WriteString(code)
	for _, e := range m.Exports {
		fmt.Fprintf(&b, "\n\ndef %s(*args, **kwargs):\n    return _call(%d, %s, args, kwargs)\n", e.Name, indexOf(files, e.File), strconv.Quote(e.Name))
	}
	for _, c := range m.Classes {
		fmt.Fprintf(&b, "\n\n# Stays in Python (classes are not ported yet).\n%s = _legacy[%d].%s\n", c.Name, indexOf(files, c.File), c.Name)
	}
	for _, k := range m.Kept {
		fmt.Fprintf(&b, "\n\n# Stays in Python (%s).\n%s = _legacy[%d].%s\n", oneLine(k.Reason), k.Name, indexOf(files, k.File), k.Name)
	}
	return b.String(), nil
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

func quoteAll(list []string, quote func(string) string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = quote(s)
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
