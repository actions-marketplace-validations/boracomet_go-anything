// Package bridge is step 2 of the loop: it reads what a unit of the original offers and writes
// the port module that carries it to Go, `<repo>/go/<unit>-go/` (rust-anything's `bridge.rs`).
//
// The exports come from the source language's plugin (`core.PluginFor`). Scaffold does the
// rest from a `*core.UnitExports`, so it works and is tested without a plugin.
package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// Options say what to bridge and where.
type Options struct {
	Root string    // the original's repository
	Unit string    // a unit id from `analyze`, or a source file, relative to Root
	Lang core.Lang // empty: detected
	// Out is the port module's folder; empty means <Root>/go/<unit>-go.
	Out string
	// Name is the module name (`textkit-go`); empty means the unit's name with `-go`.
	Name string
	// Force writes the generated files of a module that exists already. port/port.go is never
	// overwritten.
	Force bool
	// Keep lists exports to leave in the original: `name` or `name: reason`.
	Keep []string
}

// Outcome is what Bridge wrote.
type Outcome struct {
	ModuleDir string
	Manifest  *core.Manifest
	Files     []string // written, relative to ModuleDir
	Notes     []string
}

// ExportsFile is the JSON form of core.UnitExports that `bridge --exports` reads in place of
// the language plugin: {"files": [..], "exports": [..], "classes": [..], "kept": [..]}, each
// export, class and kept entry in the manifest's own JSON shape.
type ExportsFile struct {
	Files   []string      `json:"files"`
	Exports []core.Export `json:"exports"`
	Classes []core.Class  `json:"classes"`
	Kept    []core.Kept   `json:"kept"`
}

// ReadExports loads an ExportsFile.
func ReadExports(path string) (*core.UnitExports, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f ExportsFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &core.UnitExports{Files: f.Files, Exports: f.Exports, Classes: f.Classes, Kept: f.Kept}, nil
}

// ErrPluginMissing wraps core.ErrNotImplemented when the language plugin is not there.
var ErrPluginMissing = errors.New("the language plugin is missing")

// Bridge reads the unit's exports through its language plugin and scaffolds the port module.
func Bridge(opts Options) (*Outcome, error) {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", opts.Root)
	}
	opts.Root = root
	if opts.Lang == "" {
		opts.Lang = Detect(root, opts.Unit)
	}
	if opts.Lang == "" {
		return nil, fmt.Errorf("cannot tell the language of %s: pass --lang (python or ts)", opts.Unit)
	}
	plugin, err := core.PluginFor(opts.Lang)
	if err != nil {
		if errors.Is(err, core.ErrNotImplemented) {
			return nil, fmt.Errorf("%w: %s cannot read the exports of %s yet, because the %s plugin (internal/lang) is not in this build: %w",
				ErrPluginMissing, core.Name, opts.Unit, opts.Lang.DisplayName(), err)
		}
		return nil, err
	}
	ux, err := plugin.Exports(root, strings.TrimPrefix(opts.Unit, "./"))
	if err != nil {
		return nil, fmt.Errorf("reading the exports of %s: %w", opts.Unit, err)
	}
	return Scaffold(opts, ux)
}

// Detect picks the language of a unit: the plugin that scores the repository highest, else the
// unit's file extension.
func Detect(root, unit string) core.Lang {
	best, lang := 0, core.Lang("")
	for _, p := range core.Plugins() {
		if s := p.Detect(root); s > best {
			best, lang = s, p.Lang()
		}
	}
	if lang != "" {
		return lang
	}
	if lang = LangOfFile(unit); lang != "" {
		return lang
	}
	// A folder: the language most of its source files are in.
	counts := map[core.Lang]int{}
	_ = filepath.WalkDir(filepath.Join(root, unit), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == core.GoDir && path != filepath.Join(root, unit)) {
			return filepath.SkipDir
		}
		if l := LangOfFile(path); l != "" && !d.IsDir() {
			counts[l]++
		}
		return nil
	})
	for l, n := range counts {
		if n > counts[lang] || n == counts[lang] && l < lang {
			lang = l
		}
	}
	return lang
}

// LangOfFile is the source language a file name says.
func LangOfFile(file string) core.Lang {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".py":
		return core.LangPython
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return core.LangTS
	}
	return ""
}

// DefaultName is a module name from a unit: `src/textkit/` is `textkit-go`, `src/text.ts` is
// `text-go` (rust-anything's `default_crate_name`, with Go's suffix).
func DefaultName(unit string) string {
	stem := filepath.Base(strings.TrimRight(filepath.ToSlash(unit), "/"))
	if ext := filepath.Ext(stem); ext != "" && ext != stem {
		stem = strings.TrimSuffix(stem, ext)
	}
	var b strings.Builder
	for _, r := range stem {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r - 'A' + 'a')
		default:
			b.WriteByte('-')
		}
	}
	clean := strings.Trim(b.String(), "-")
	switch {
	case clean == "" || clean == ".":
		return "unit" + core.ModuleSuffix
	case clean[0] >= '0' && clean[0] <= '9':
		return "unit-" + clean + core.ModuleSuffix
	}
	return clean + core.ModuleSuffix
}

func validName(name string) error {
	if name == "" {
		return fmt.Errorf("empty module name")
	}
	for i, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
		if !ok || (i == 0 && !(r >= 'a' && r <= 'z')) {
			return fmt.Errorf("module name %q: use lower-case letters, digits, - and _, starting with a letter", name)
		}
	}
	return nil
}

// keepReason is the reason an export stays in the original, or "" when it can cross.
func keepReason(keep map[string]string, e core.Export) string {
	if r, ok := keep[e.Name]; ok {
		if r == "" {
			r = "kept by --keep"
		}
		return r
	}
	switch {
	case e.IsGenerator:
		return "a generator: values produced one at a time cross no bridge"
	case len(e.TypeParams) > 0:
		return "generic (" + strings.Join(e.TypeParams, ", ") + "): its types are decided by each caller"
	case e.UsesInstanceof:
		return "checks instanceof: the classes it tests live in the original"
	}
	for _, p := range e.Params {
		if isFunctionType(p.TSType) {
			return fmt.Sprintf("parameter `%s` is a function, which cannot cross the bridge", p.Name)
		}
	}
	if isFunctionType(e.Returns) {
		return "returns a function, which cannot cross the bridge"
	}
	return ""
}

// classReason is why a class stays in the original, or "" when it crosses: `--keep`, the
// blocker the language plugin found (inheritance it cannot follow, public attributes, special
// methods, accessors and so on), else the first method that cannot cross, as rust-anything's
// `class_reason` words it. A method that changes an argument or prints is one: a class's
// recording keeps what each step returned, not what it did besides.
func classReason(keep map[string]string, c core.Class) string {
	if r, ok := keep[c.Name]; ok {
		if r == "" {
			r = "kept by --keep"
		}
		return r
	}
	if c.Blocker != nil && *c.Blocker != "" {
		return *c.Blocker
	}
	ctor := core.Export{Name: c.Name + " constructor", Params: c.Constructor, Returns: "void"}
	for _, e := range append([]core.Export{ctor}, c.Methods...) {
		if r := keepReason(nil, e); r != "" {
			return "`" + e.Name + "`: " + r
		}
		if len(e.Mutates) > 0 {
			return "`" + e.Name + "`: changes `" + strings.Join(e.Mutates, "`, `") + "` in place, which a method's recording does not see"
		}
		if e.Prints {
			return "`" + e.Name + "`: prints, which a method's recording does not see"
		}
		if e.IsAsync {
			return "`" + e.Name + "`: async methods cross the bridge in a later milestone"
		}
	}
	return ""
}

func isFunctionType(ts string) bool {
	ts = strings.TrimSpace(ts)
	return strings.Contains(ts, "=>") || ts == "Function" || strings.HasPrefix(ts, "Callable")
}

// Scaffold writes the port module for exports already read: go.mod, go-anything.json,
// port/port.go (only when it is not there), main.go, wire.go, goany/goany.go and the wrapper
// of the source language.
func Scaffold(opts Options, ux *core.UnitExports) (*Outcome, error) {
	if ux == nil {
		return nil, errors.New("no exports to bridge")
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, err
	}
	lang := opts.Lang
	if lang == "" {
		lang = LangOfFile(opts.Unit)
		for _, f := range ux.Files {
			if lang == "" {
				lang = LangOfFile(f)
			}
		}
	}
	if lang != core.LangPython && lang != core.LangTS {
		return nil, fmt.Errorf("source language %q: this milestone bridges Python and TS/JS", lang)
	}
	name := opts.Name
	if name == "" {
		name = DefaultName(opts.Unit)
	}
	if err := validName(name); err != nil {
		return nil, err
	}
	out := opts.Out
	if out == "" {
		out = filepath.Join(root, core.GoDir, name)
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(out, root)
	if err != nil {
		return nil, err
	}

	keep := map[string]string{}
	for _, k := range opts.Keep {
		n, reason, _ := strings.Cut(k, ":")
		keep[strings.TrimSpace(n)] = strings.TrimSpace(reason)
	}
	m := &core.Manifest{
		Schema: core.ManifestSchema, Root: filepath.ToSlash(rel), Unit: opts.Unit, Language: lang,
		Kind: core.BridgeCShared, ModuleName: name, Exports: []core.Export{}, Classes: []core.Class{},
		Kept: []core.Kept{}, Batches: []core.Batch{},
	}
	var notes []string
	seen := map[string]bool{}
	for _, e := range ux.Exports {
		if seen[e.Name] {
			return nil, fmt.Errorf("`%s` is exported twice: bridge one unit whose names are unique", e.Name)
		}
		seen[e.Name] = true
		if reason := keepReason(keep, e); reason != "" {
			m.Kept = append(m.Kept, core.Kept{Name: e.Name, File: e.File, Line: e.Line, Reason: reason})
			continue
		}
		if e.Params == nil {
			e.Params = []core.Param{}
		}
		if e.TypeParams == nil {
			e.TypeParams = []string{}
		}
		m.Exports = append(m.Exports, e)
	}
	for _, c := range ux.Classes {
		if seen[c.Name] {
			return nil, fmt.Errorf("`%s` is exported twice: bridge one unit whose names are unique", c.Name)
		}
		seen[c.Name] = true
		if reason := classReason(keep, c); reason != "" {
			m.Kept = append(m.Kept, core.Kept{Name: c.Name, File: c.File, Line: c.Line, Reason: "class: " + reason})
			continue
		}
		if c.Constructor == nil {
			c.Constructor = []core.Param{}
		}
		methods := make([]core.Export, 0, len(c.Methods))
		for _, e := range c.Methods {
			if e.Params == nil {
				e.Params = []core.Param{}
			}
			if e.TypeParams == nil {
				e.TypeParams = []string{}
			}
			methods = append(methods, e)
		}
		c.Methods = methods
		m.Classes = append(m.Classes, c)
	}
	for n := range keep {
		if !seen[n] {
			return nil, fmt.Errorf("--keep %s: the unit exports no function or class by that name", n)
		}
	}
	m.Kept = append(m.Kept, ux.Kept...)
	if len(m.Exports) == 0 && len(m.Classes) == 0 {
		return nil, fmt.Errorf("unit %s has no function or class that can cross the bridge (%d kept in the original)", opts.Unit, len(m.Kept))
	}
	if _, err := codegen.PlanClasses(m); err != nil {
		return nil, err
	}

	portPath := filepath.Join(out, core.PortFile)
	_, statErr := os.Stat(portPath)
	portExists := statErr == nil
	if _, err := os.Stat(filepath.Join(out, core.ManifestFile)); err == nil && !opts.Force {
		return nil, fmt.Errorf("%s is bridged already: pass --force to write its generated files again (%s is kept)", out, core.PortFile)
	}

	files, err := codegen.GeneratedGoFiles(m)
	if err != nil {
		return nil, err
	}
	files["go.mod"] = codegen.GoMod(m)
	files[".gitignore"] = []byte("build/\nnode_modules/\n.go-anything/\n__pycache__/\n")
	if !portExists {
		data, err := codegen.PortGo(m)
		if err != nil {
			return nil, err
		}
		files[core.PortFile] = data
	} else {
		notes = append(notes, core.PortFile+" exists and was kept: change its signatures by hand if the exports changed")
	}
	switch lang {
	case core.LangPython:
		data, err := codegen.PythonInit(m, root)
		if err != nil {
			return nil, err
		}
		files[filepath.Join(codegen.PythonPackage(m), "__init__.py")] = data
	case core.LangTS:
		data, err := codegen.IndexCJS(m)
		if err != nil {
			return nil, err
		}
		files["index.cjs"] = data
		files["package.json"] = codegen.PackageJSON(m)
	}
	var written []string
	for path, data := range files {
		full := filepath.Join(out, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			return nil, err
		}
		written = append(written, filepath.ToSlash(path))
	}
	if err := m.Write(out); err != nil {
		return nil, err
	}
	written = append(written, core.ManifestFile)
	sort.Strings(written)
	return &Outcome{ModuleDir: out, Manifest: m, Files: written, Notes: notes}, nil
}
