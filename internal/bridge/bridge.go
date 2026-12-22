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
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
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
	// Kind is how the original loads the port: the C shared library (the default, empty) or, for
	// a TS/JS unit, a WebAssembly module (`--kind wasm`).
	Kind core.BridgeKind
	// Force writes the generated files of a module that exists already. port/port.go is never
	// overwritten.
	Force bool
	// Keep lists exports to leave in the original: `name` or `name: reason`.
	Keep []string
	// Batch lists batch classes to add: `function:param` runs function over many param values
	// kept in Go, on all cores.
	Batch []string
	// AsJSON lists type parameters to bridge as JSON values (`unknown`), for a generic export the
	// app only fills with data.
	AsJSON []string

	// notes is what Bridge found beside the exports Scaffold gets: printed with the outcome, and in
	// the refusal of a unit with nothing to port.
	notes []string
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
	var planned *analyze.UnitReport
	if !opts.Force || opts.Lang == core.LangTS {
		planned = plannedUnit(root, opts)
	}
	if !opts.Force {
		if err := checkPlanned(planned, opts); err != nil {
			return nil, err
		}
	}
	ux, err := plugin.Exports(root, strings.TrimPrefix(opts.Unit, "./"))
	if err != nil {
		return nil, fmt.Errorf("reading the exports of %s: %w", opts.Unit, err)
	}
	// A syntax error can hide the functions after it, or mangle one: the export list would be
	// shorter than the file's, and nothing else says so.
	broken := parseErrors(root, ux, strings.TrimPrefix(opts.Unit, "./"))
	if broken > 0 && !opts.Force {
		return nil, fmt.Errorf("unit `%s` has %s (a syntax error, or a file that is not UTF-8): its export list may miss functions that follow the error. Fix the syntax or save the file as UTF-8 (run `%s analyze` to see where), or pass --force to bridge only what was read",
			opts.Unit, count(broken, "parse error"), core.Name)
	}
	opts.notes = accountFor(root, opts.Lang, ux)
	out, err := Scaffold(opts, ux)
	if err != nil {
		return nil, err
	}
	if broken > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("this unit has %s, so the exports above are only the ones that were read: functions after the error may be missing", count(broken, "parse error")))
	}
	// UTF-16 indexing matters for JS strings only: Python indexes code points (rust-anything's
	// bridge.rs, the `utf16` note).
	if opts.Lang == core.LangTS && planned != nil && slices.ContainsFunc(planned.Risks, func(r analyze.RiskReport) bool { return r.Risk == risks.StringOffsets }) {
		out.Notes = append(out.Notes, utf16Note)
	}
	return out, nil
}

// utf16Note is bridge's note on a TS/JS unit that works with string offsets.
const utf16Note = "The unit works with string offsets: goany has UTF-16 helpers that match JS indexing (goany.Units, IndexOf, LastIndexOf, SliceUnits, SliceText, ByteOffset, UTF16Offset). " +
	"A substring that can cut a surrogate pair goes back to JS as a goany.Value built by `goany.UTF16String(goany.SliceUnits(..))`, not a string (run `refresh` after changing the signature)."

// plannedUnit is the plan's report of the unit, or of the unit a file belongs to; nil when the
// plan does not list it or cannot be made.
func plannedUnit(root string, opts Options) *analyze.UnitReport {
	rep, err := analyze.Run(root, analyze.Options{Lang: opts.Lang})
	if err != nil {
		return nil
	}
	wanted := strings.TrimPrefix(filepath.ToSlash(opts.Unit), "./")
	var unit *analyze.UnitReport
	for i := range rep.Units {
		if u := &rep.Units[i]; u.ID == wanted || strings.TrimSuffix(u.ID, "/") == strings.TrimSuffix(wanted, "/") {
			unit = u
		}
	}
	for i := range rep.Units {
		if unit == nil && slices.Contains(rep.Units[i].Files, wanted) {
			unit = &rep.Units[i]
		}
	}
	return unit
}

// checkPlanned refuses a unit the plan marks blocked or keep, or a file of such a unit, unless
// forced (rust-anything's bridge.rs, `unit ... is blocked: <why>. Pass --force`). A unit the
// plan does not list is left to the plugin.
func checkPlanned(unit *analyze.UnitReport, opts Options) error {
	wanted := strings.TrimPrefix(filepath.ToSlash(opts.Unit), "./")
	if unit == nil || unit.Status != analyze.Blocked && unit.Status != analyze.Keep {
		return nil
	}
	why := ""
	if len(unit.Reasons) > 0 {
		why = unit.Reasons[0]
	} else if len(unit.Notes) > 0 {
		why = unit.Notes[0]
	}
	return fmt.Errorf("unit `%s` is %s: %s. Pass --force to bridge it anyway", wanted, unit.Status, why)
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

// LangOfFile is the source language a file name says: the language whose recording.Source
// claims its extension.
func LangOfFile(file string) core.Lang { return recording.LangOfFile(file) }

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
	// The module's folder and its Python package carry the name: Windows has no folder named
	// after a device, and Python imports no package named after a keyword (rust-anything's
	// `validate_crate_name` refuses both, for its folder and its library name).
	lib := strings.ReplaceAll(name, "-", "_")
	if slices.Contains(windowsDevices, name) || len(name) == 4 && (strings.HasPrefix(name, "com") || strings.HasPrefix(name, "lpt")) && name[3] >= '1' && name[3] <= '9' {
		return fmt.Errorf("module name %q: Windows has no folder of that name, it names a device", name)
	}
	if slices.Contains(pythonKeywords, lib) {
		return fmt.Errorf("module name %q: its Python package `%s` would be a keyword Python cannot import", name, lib)
	}
	return nil
}

var windowsDevices = []string{"con", "prn", "aux", "nul"}

var pythonKeywords = []string{"and", "as", "assert", "async", "await", "break", "class", "continue", "def", "del", "elif", "else", "except",
	"finally", "for", "from", "global", "if", "import", "in", "is", "lambda", "nonlocal", "not", "or", "pass", "raise", "return", "try", "while", "with", "yield"}

// keepEntry is the name and the reason of a `--keep name` or `--keep "name: reason"` entry,
// trimmed. A `::` in a qualified name (`Str::length`) stays part of the name.
func keepEntry(k string) (name, reason string) {
	for i := 0; i < len(k); i++ {
		if k[i] != ':' {
			continue
		}
		if i+1 < len(k) && k[i+1] == ':' {
			i++
			continue
		}
		if i > 0 && k[i-1] == ':' {
			continue
		}
		return strings.TrimSpace(k[:i]), strings.TrimSpace(k[i+1:])
	}
	return strings.TrimSpace(k), ""
}

// keptOnRequest is the reason of a `--keep` entry that gives none.
const keptOnRequest = "kept on request"

// keepReason is the reason an export stays in the original, or "" when it can cross.
func keepReason(keep map[string]string, e core.Export) string {
	if r, ok := keep[e.Name]; ok {
		if r == "" {
			r = keptOnRequest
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
			r = keptOnRequest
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
	if !codegen.Wrappers.Has(lang) {
		return nil, &core.MissingStep{Lang: lang, Step: core.StepWrapper,
			Why: fmt.Sprintf("source language %q: this milestone bridges %s", lang, core.ShortList(codegen.Wrappers.Languages()))}
	}
	kind, err := bridgeKind(opts.Kind, lang)
	if err != nil {
		return nil, err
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
	rel, err := manifestRoot(out, root)
	if err != nil {
		return nil, err
	}

	keep := map[string]string{}
	for _, k := range opts.Keep {
		n, reason := keepEntry(k)
		if _, dup := keep[n]; !dup {
			keep[n] = reason
		}
	}
	if err := checkDefined(opts.Unit, opts.Keep, ux); err != nil {
		return nil, err
	}
	if len(opts.AsJSON) > 0 && lang != core.LangTS {
		return nil, fmt.Errorf("--as-json is for the generic exports of a TypeScript/JavaScript unit (`function first<T>(xs: T[])`), and `%s` is %s: "+
			"drop --as-json; another language's generics are kept in the original, with the reason in the bridge's notes", opts.Unit, lang.DisplayName())
	}
	if err := checkAsJSON(opts.AsJSON, declaredTypeParams(root, ux), opts.Unit); err != nil {
		return nil, err
	}
	var batches []core.Batch
	for _, spec := range opts.Batch {
		b, err := codegen.ParseBatch(spec)
		if err != nil {
			return nil, err
		}
		if !hasBatch(batches, b) {
			batches = append(batches, b)
		}
	}
	m := &core.Manifest{
		Schema: core.ManifestSchema, Root: filepath.ToSlash(rel), Unit: opts.Unit, Language: lang,
		Kind: kind, ModuleName: name, Exports: []core.Export{}, Classes: []core.Class{},
		Kept: []core.Kept{}, Batches: []core.Batch{},
	}
	notes := slices.Clone(opts.notes)
	for _, e := range ux.Exports {
		substituteJSON(&e, opts.AsJSON)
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
	// What the plugin keeps, `--keep` may name too: the reason given there wins, as it does for
	// an export that could cross.
	for _, k := range ux.Kept {
		if r, ok := keep[k.Name]; ok {
			if r == "" {
				r = keptOnRequest
			}
			k.Reason = r
		}
		m.Kept = append(m.Kept, k)
	}
	if len(m.Exports) == 0 && len(m.Classes) == 0 {
		return nil, nothingCrosses(opts.Unit, m.Kept, opts.notes)
	}
	if _, err := codegen.PlanClasses(m); err != nil {
		return nil, err
	}

	portPath := filepath.Join(out, core.PortFile)
	_, statErr := os.Stat(portPath)
	portExists := statErr == nil
	m.Batches = batches
	if err := readIndexes(m, portPath); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(out, core.ManifestFile)); err == nil && !opts.Force {
		return nil, fmt.Errorf("%s already exists and is not empty; %s never overwrites a port in progress. Run `%s refresh %s` to regenerate the generated files, pass --out or --name for a new module, pass --force to write its generated files again (%s is kept), or remove the folder to start over",
			out, core.Name, core.Name, out, core.PortFile)
	}

	files, err := codegen.GeneratedGoFiles(m)
	if err != nil {
		return nil, err
	}
	files["go.mod"] = codegen.GoMod(m)
	files["README.md"] = []byte(readme(m))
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
	wrapper, err := codegen.WrapperFiles(m, root, true)
	if err != nil {
		return nil, err
	}
	for path, data := range wrapper {
		files[path] = data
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

// checkDefined refuses a `--keep` name the unit does not define, and a name the unit defines
// twice, whether it crosses or stays (rust-anything's `check_keep` and its `defined twice`
// check): the bridge names every export by itself, so one would silently replace the other.
func checkDefined(unit string, keepList []string, ux *core.UnitExports) error {
	type def struct{ name, at string }
	var defined []def
	at := func(file string, line int) string { return fmt.Sprintf("%s:%d", file, line) }
	for _, e := range ux.Exports {
		defined = append(defined, def{e.Name, at(e.File, e.Line)})
	}
	for _, c := range ux.Classes {
		defined = append(defined, def{c.Name, at(c.File, c.Line)})
	}
	defaults := 0
	for _, k := range ux.Kept {
		if k.Reason == multiDefault {
			if defaults++; defaults > 1 { // they all stay, so none replaces another
				continue
			}
		}
		defined = append(defined, def{k.Name, at(k.File, k.Line)})
	}
	sort.SliceStable(defined, func(i, j int) bool {
		if defined[i].name != defined[j].name {
			return defined[i].name < defined[j].name
		}
		return defined[i].at < defined[j].at
	})
	names := make([]string, 0, len(defined))
	for _, d := range defined {
		names = append(names, d.name)
	}
	for _, k := range keepList {
		if n, _ := keepEntry(k); !slices.Contains(names, n) {
			return fmt.Errorf("--keep `%s` is not an export of `%s` (exports: %s)", n, unit, strings.Join(slices.Compact(slices.Clone(names)), ", "))
		}
	}
	for i := 1; i < len(defined); i++ {
		if defined[i].name == defined[i-1].name {
			return fmt.Errorf("`%s` is defined twice in `%s` (%s and %s), and the bridge names every export by itself, so one would silently replace the other. "+
				"Bridge the module you want on its own (`%s bridge <root> <that file>`), or rename one of them",
				defined[i].name, unit, defined[i-1].at, defined[i].at, core.Name)
		}
	}
	return nil
}

// readme is the port module's README.md (rust-anything's `readme`): what crosses, what stays in
// the original and why, and the loop. A heading with nothing under it is left out.
func readme(m *core.Manifest) string {
	section := func(heading string, items []string) string {
		if len(items) == 0 {
			return ""
		}
		return "## " + heading + "\n\n" + strings.Join(items, "") + "\n"
	}
	var fns, classes, kept []string
	for _, e := range m.Exports {
		fns = append(fns, fmt.Sprintf("- `%s` (`%s:%d`)\n", e.Name, e.File, e.Line))
	}
	for _, c := range m.Classes {
		classes = append(classes, fmt.Sprintf("- `%s` (`%s:%d`)\n", c.Name, c.File, c.Line))
	}
	for _, k := range m.Kept {
		kept = append(kept, fmt.Sprintf("- `%s` (`%s:%d`): %s\n", k.Name, k.File, k.Line, k.Reason))
	}
	original := m.Language.ShortName()
	shadow := core.Name + " shadow .   # run both in the app, log mismatches\n"
	var instead string
	switch m.Language {
	case core.LangPHP:
		shadow, instead = "", fmt.Sprintf("\nPHP has no shadow module: once `diff` passes, require `%s` in place of the original files.\n", filepath.ToSlash(codegen.PHPWrapperPath(m)))
	case core.LangSwift:
		shadow, instead = "", fmt.Sprintf("\nSwift has no shadow module: once `diff` passes, compile `%s` into the target in place of the original file.\n", codegen.SwiftWrapperPath(m))
	case core.LangRust:
		shadow, instead = "", "\nRust has no shadow module: once `diff` passes, depend on the wrapper crate in `rust/` in place of the original.\n"
	}
	return fmt.Sprintf("# %s\n\nGo port of `%s`, bridged as a C shared library. Generated by %s.\n\n%s%s%s"+
		"## Loop\n\n```sh\n"+
		"%[3]s record .   # record what the %[7]s code does\n"+
		"%[3]s build .    # build the C shared library\n"+
		"%[3]s diff .     # run the recorded cases against Go\n"+
		"%[8]s"+
		"%[3]s gate .     # gofmt, vet, tests, unsafe, API, diff\n```\n%[9]s",
		m.ModuleName, m.Unit, core.Name, section("Functions", fns), section("Classes", classes), section("Kept in "+original, kept), original, shadow, instead)
}

func hasBatch(batches []core.Batch, b core.Batch) bool {
	for _, x := range batches {
		if x.Function == b.Function && x.Param == b.Param {
			return true
		}
	}
	return false
}

// readIndexes checks the manifest's batches against the functions and records, for each, the
// index port/port.go defines to prepare its items once (codegen.FindIndex), when it defines one.
func readIndexes(m *core.Manifest, portPath string) error {
	plans, err := codegen.PlanBatches(m)
	if err != nil {
		return err
	}
	if len(plans) == 0 {
		return nil
	}
	files, err := parsePort(filepath.Dir(portPath))
	if err != nil {
		return err
	}
	for i, p := range plans {
		m.Batches[i].Index, m.Batches[i].IndexRanks = "", false
		if len(files) == 0 {
			continue
		}
		index, ranks, err := codegen.FindIndexIn(files, p)
		if err != nil {
			return err
		}
		m.Batches[i].Index, m.Batches[i].IndexRanks = index, ranks
	}
	return nil
}

// typeParamName is the name a type parameter declares: `T extends string` is T.
func typeParamName(tp string) string {
	name, _, _ := strings.Cut(tp, " extends ")
	return strings.TrimSpace(name)
}

// substituteJSON bridges the type parameters named by --as-json as `unknown`: JSON values, which
// the wire carries whatever the app fills them with (rust-anything's `substitute_json`).
func substituteJSON(e *core.Export, names []string) {
	if len(names) == 0 {
		return
	}
	remaining := []string{}
	for _, tp := range e.TypeParams {
		name := typeParamName(tp)
		if !contains(names, name) {
			remaining = append(remaining, tp)
			continue
		}
		for i := range e.Params {
			e.Params[i].TSType = replaceWord(e.Params[i].TSType, name, "unknown")
		}
		e.Returns = replaceWord(e.Returns, name, "unknown")
	}
	e.TypeParams = remaining
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// replaceWord replaces the identifier word in a type with with.
func replaceWord(text, word, with string) string {
	var out, current strings.Builder
	flush := func() {
		if current.String() == word {
			out.WriteString(with)
		} else {
			out.WriteString(current.String())
		}
		current.Reset()
	}
	for _, r := range text {
		if r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
			continue
		}
		flush()
		out.WriteRune(r)
	}
	flush()
	return out.String()
}

// checkAsJSON refuses an --as-json name that no export of the unit declares as a type
// parameter, so a typo does not leave the generic export in the original without a word.
func checkAsJSON(asJSON, typeParams []string, unit string) error {
	for _, name := range asJSON {
		if contains(typeParams, name) {
			continue
		}
		known := append([]string(nil), typeParams...)
		sort.Strings(known)
		known = slices.Compact(known)
		if len(known) == 0 {
			return fmt.Errorf("--as-json `%s` is not a type parameter of `%s` (it has none)", name, unit)
		}
		return fmt.Errorf("--as-json `%s` is not a type parameter of `%s` (type parameters: %s)", name, unit, strings.Join(known, ", "))
	}
	return nil
}

// declaredTypeParams are the type parameters the unit's exports declare: those the plugin left
// on the exports, and those of its TS files' declarations, read again with tree-sitter, because
// the plugin resolves a data constraint (`T extends string`) away and skips bodyless overload
// signatures, though the export still declares the name.
func declaredTypeParams(root string, ux *core.UnitExports) []string {
	var out []string
	for _, e := range ux.Exports {
		for _, tp := range e.TypeParams {
			out = append(out, typeParamName(tp))
		}
	}
	for _, f := range ux.Files {
		g := tsGrammar(f)
		if g == "" {
			continue
		}
		src, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue
		}
		tree, err := syntax.Parse(g, src)
		if err != nil {
			continue
		}
		syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
			if n.Kind() == "type_parameter" {
				if name := n.ChildByFieldName("name"); name != nil {
					out = append(out, tree.Text(name))
				}
			}
			return true
		})
		tree.Close()
	}
	return out
}

// tsGrammar is the tree-sitter grammar of a TS/JS file, or "" for another file.
func tsGrammar(file string) syntax.Grammar {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".ts", ".mts", ".cts":
		return syntax.TypeScript
	case ".tsx":
		return syntax.TSX
	case ".js", ".jsx", ".mjs", ".cjs":
		return syntax.JavaScript
	}
	return ""
}

// parseErrors counts the unit's files that have a syntax error or are not UTF-8: their export
// list may miss the functions after the error (rust-anything's `parse_errors` check in `bridge`).
func parseErrors(root string, ux *core.UnitExports, unit string) int {
	files := ux.Files
	if len(files) == 0 && LangOfFile(unit) != "" {
		files = []string{unit}
	}
	n := 0
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue
		}
		g, ok := recording.Grammar(f)
		if !ok {
			continue
		}
		if bytes.HasPrefix(src, []byte{0xff, 0xfe}) || bytes.HasPrefix(src, []byte{0xfe, 0xff}) {
			continue // UTF-16 with a byte-order mark: the plugin decodes it
		}
		if !utf8.Valid(src) {
			n++
			continue
		}
		tree, err := syntax.Parse(g, src)
		if err != nil {
			continue
		}
		if tree.HasError() || LangOfFile(f) == core.LangTS && ts.StrayReturn(root, f, string(src)) > 0 {
			n++
		}
		tree.Close()
	}
	return n
}

// count is "1 parse error" or "n parse errors".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// SetEndState records what the unit's bindings are for once the port is done in its manifest,
// keeping the rest of it (rust-anything's `set_end_state`).
func SetEndState(moduleDir, endState string) error {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return err
	}
	m.EndState = endState
	return m.Write(moduleDir)
}

// manifestRoot is how the manifest of a module in moduleDir names the repository at root: `../..`
// for <root>/go/x-go, so a module kept inside the repository it ports works in any clone; the
// absolute root for a module outside it, where only an absolute path says where the repository
// is (rust-anything's `relative_root`, which gives None there).
func manifestRoot(moduleDir, root string) (string, error) {
	inside, err := filepath.Rel(root, moduleDir)
	if err != nil {
		return "", err
	}
	if inside != ".." && !strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return filepath.Rel(moduleDir, root)
	}
	return root, nil
}

// bridgeKind is the kind a bridge is made with: the C shared library unless `--kind wasm` asks
// for a WebAssembly module, which only a TS/JS unit has (rust-anything's `--kind napi|wasm`;
// `napi` is the C shared library here).
func bridgeKind(kind core.BridgeKind, lang core.Lang) (core.BridgeKind, error) {
	switch kind {
	case "", core.BridgeCShared, "napi":
		return core.BridgeCShared, nil
	case core.BridgeWasm:
		if lang != core.LangTS {
			return "", fmt.Errorf("--kind wasm is for TS/JS units; this unit is %s and is bridged with the C shared library", lang.DisplayName())
		}
		return core.BridgeWasm, nil
	}
	return "", fmt.Errorf("invalid --kind %q: use cshared or wasm", kind)
}
