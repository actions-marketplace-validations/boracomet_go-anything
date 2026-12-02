// Package enable switches a ported unit in and out of the app with one command.
//
// `enable` puts one marked block in each original source file of the unit (Python or TS/JS). The
// block loads the built Go module and rebinds the ported functions, so every caller gets Go
// without an import changing. `disable` removes exactly the lines `enable` added, and the file is
// byte for byte what it was. At run time `GO_ANYTHING_MODE=old` or the unit's
// `GO_ANYTHING_UNIT_<NAME>=original` keeps the original, and a module that fails to load falls
// back to it (`GO_ANYTHING_MODE=new` makes that an error instead).
//
// It is rust-anything's `enable.rs`; the text of a block and the rules for putting it in and
// taking it out are in the block package, which `recording` and `harness` read too.
package enable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

// Switched is what `enable` or `disable` did.
type Switched struct {
	// Schema is the version of this JSON.
	Schema string `json:"schema"`
	// At is when the switch happened, UTC.
	At     string `json:"at"`
	Module string `json:"module"`
	On     bool   `json:"on"`
	// Files are the source files that changed.
	Files []string `json:"files"`
	// Functions run in Go while the unit is on.
	Functions []string `json:"functions"`
	// Skipped are exports left to the original, with why.
	Skipped []string `json:"skipped"`
	// Switch is the variable that sends this unit back to the original for one run.
	Switch string `json:"switch"`
	// Notes is what the switch leaned on besides a clean diff: a loosened comparison, cases
	// accepted as known differences, and with --force every check it went past. Also in the
	// audit log.
	Notes []string `json:"notes,omitempty"`
}

// Options are what `Enable` is asked to switch on.
type Options struct {
	// Only switches on these exports; nil switches on all of them.
	Only []string
	// ExtraSkipped are skip reasons the caller already decided (per function diff counts under
	// --partial).
	ExtraSkipped []string
}

// Supported is nil when `enable` can switch this port module in place, and the way to use the
// shadow module instead when it cannot.
func Supported(m *core.Manifest) error {
	if (m.Language == core.LangPython || m.Language == core.LangTS) && m.Kind == core.BridgeCShared {
		return nil
	}
	return fmt.Errorf("`enable` switches Python and TS/JS ports built as a C shared library in place; for %s (%s) use the shadow module (`%s shadow`), imported where the app imported the original, and %s=old|shadow|new",
		m.Language.DisplayName(), m.Kind, core.Name, core.EnvMode)
}

// resolved is a port module with its paths made absolute and free of symlinks, so the relative
// path a block names does not depend on how the command was given the folder.
type resolved struct {
	dir  string
	root string
	m    *core.Manifest
}

func resolve(moduleDir string) (*resolved, error) {
	dir, err := canonical(moduleDir)
	if err != nil {
		return nil, fmt.Errorf("resolving %s (run `%s bridge` first): %w", moduleDir, core.Name, err)
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(dir)
	if err != nil {
		return nil, err
	}
	if root, err = canonical(root); err != nil {
		return nil, fmt.Errorf("the original's repository %s: %w", root, err)
	}
	return &resolved{dir: dir, root: root, m: m}, nil
}

func canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// files are the unit's source files with exports, relative to the repository, sorted.
func files(m *core.Manifest) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range m.Exports {
		if !seen[e.File] {
			seen[e.File] = true
			out = append(out, e.File)
		}
	}
	sort.Strings(out)
	return out
}

// IsEnabled reports whether `enable` left its block in any of the unit's files.
func IsEnabled(moduleDir string) (bool, error) {
	r, err := resolve(moduleDir)
	if err != nil {
		return false, err
	}
	for _, f := range files(r.m) {
		data, err := os.ReadFile(filepath.Join(r.root, filepath.FromSlash(f)))
		if err == nil && block.Has(string(data), r.m.ModuleName) {
			return true, nil
		}
	}
	return false, nil
}

// edit is one file's change: what was read, and what to write.
type edit struct {
	path, read, text string
}

// Enable switches the unit on: every ported function of every file of the unit is rebound to the
// Go module. It loads the module first, the way the block will, so a module that does not load
// is an error and not an "On" that leaves every caller on the original.
func Enable(moduleDir string, opts Options) (*Switched, error) {
	r, err := resolve(moduleDir)
	if err != nil {
		return nil, err
	}
	m := r.m
	if err := Supported(m); err != nil {
		return nil, err
	}
	var selected map[string]bool
	if opts.Only != nil {
		selected = map[string]bool{}
		var unknown []string
		for _, name := range opts.Only {
			if hasExport(m, name) {
				selected[name] = true
			} else {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			noun := "export"
			if len(unknown) > 1 {
				noun = "exports"
			}
			return nil, fmt.Errorf("unknown %s in %s: %s (exports: %s)", noun, m.ModuleName, strings.Join(unknown, ", "), strings.Join(exportNames(m), ", "))
		}
	}
	byFile := map[string][]string{}
	for _, e := range m.Exports {
		byFile[e.File] = append(byFile[e.File], e.Name)
	}
	out := &Switched{
		Schema: "go-anything/enable@1", At: audit.UTC(time.Now()), Module: m.ModuleName, On: true,
		Files: []string{}, Functions: []string{}, Skipped: []string{}, Switch: block.KillSwitch(m.ModuleName),
	}
	for _, k := range m.Kept {
		out.Skipped = append(out.Skipped, k.Name+": kept in the original")
	}
	out.Skipped = append(out.Skipped, opts.ExtraSkipped...)
	if selected != nil {
		for _, e := range m.Exports {
			if selected[e.Name] || decided(opts.ExtraSkipped, e.Name) {
				continue
			}
			out.Skipped = append(out.Skipped, e.Name+": not selected (--only), kept in the original")
		}
	}
	var edits []edit
	for _, file := range files(m) {
		path := filepath.Join(r.root, filepath.FromSlash(file))
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
		text := string(data)
		base := text
		if restored, ok := block.Remove(text, m.ModuleName); ok {
			base = restored
		}
		var swap []string
		for _, n := range byFile[file] {
			if selected != nil && !selected[n] {
				continue
			}
			if declared(base, n, m.Language) {
				swap = append(swap, n)
			} else {
				out.Skipped = append(out.Skipped, fmt.Sprintf("%s: not a plain function declaration in %s, so callers keep the original", n, file))
			}
		}
		if len(swap) == 0 {
			if base != text {
				edits = append(edits, edit{path, text, base})
				out.Files = append(out.Files, path)
			}
			continue
		}
		dir, err := canonical(filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		var blk string
		var lang block.Lang
		if m.Language == core.LangPython {
			blk, lang = pythonBlock(r, dir, swap), block.Python
		} else {
			blk, lang = jsBlock(r, dir, swap, isESM(file, base)), block.JS
		}
		edited := block.Insert(base, blk, lang)
		if edited != text {
			edits = append(edits, edit{path, text, edited})
			out.Files = append(out.Files, path)
		}
		out.Functions = append(out.Functions, swap...)
	}
	if len(out.Functions) == 0 {
		return nil, fmt.Errorf("nothing to switch on in %s: %s", m.ModuleName, strings.Join(out.Skipped, "; "))
	}
	if err := probe(r, out.Functions); err != nil {
		return nil, err
	}
	return commit(r, "enable", out, edits)
}

func hasExport(m *core.Manifest, name string) bool {
	for _, e := range m.Exports {
		if e.Name == name {
			return true
		}
	}
	return false
}

func exportNames(m *core.Manifest) []string {
	var out []string
	for _, e := range m.Exports {
		out = append(out, e.Name)
	}
	return out
}

func decided(skipped []string, name string) bool {
	for _, s := range skipped {
		if strings.HasPrefix(s, name+":") {
			return true
		}
	}
	return false
}

// Disable removes the block from every file of the unit that has it, and returns the functions
// that were on.
func Disable(moduleDir string) (*Switched, error) {
	r, err := resolve(moduleDir)
	if err != nil {
		return nil, err
	}
	out := &Switched{
		Schema: "go-anything/disable@1", At: audit.UTC(time.Now()), Module: r.m.ModuleName,
		Files: []string{}, Functions: []string{}, Skipped: []string{}, Switch: block.KillSwitch(r.m.ModuleName),
	}
	var edits []edit
	for _, file := range files(r.m) {
		path := filepath.Join(r.root, filepath.FromSlash(file))
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text := string(data)
		restored, ok := block.Remove(text, r.m.ModuleName)
		if !ok {
			continue
		}
		for _, name := range switchedIn(text, r.m, file) {
			if !contains(out.Functions, name) {
				out.Functions = append(out.Functions, name)
			}
		}
		edits = append(edits, edit{path, text, restored})
		out.Files = append(out.Files, path)
	}
	return commit(r, "disable", out, edits)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// switchedIn are the functions the unit's block in text had switched on, in the order the
// manifest lists the file's exports. A partly enabled unit (`--only`) switched on only some of
// them, and the block is what was on: JS rebinds each one (`add = __goAnything_math_go.add`),
// Python lists each one for `globals().update`.
func switchedIn(text string, m *core.Manifest, file string) []string {
	start, end, _, ok := block.Find(text, m.ModuleName)
	if !ok {
		return nil
	}
	blk := text[start:end]
	variable := "__goAnything_" + block.Ident(m.ModuleName)
	pyNames, havePy := pythonNameList(blk)
	var out []string
	for _, e := range m.Exports {
		if e.File != file {
			continue
		}
		var on bool
		if m.Language == core.LangPython {
			// Only the names in the generated list were switched on: the word `old` also stands in
			// the block (`mode == "old"`), so an export of that name must not be read as switched
			// on from anywhere else in it.
			on = havePy && strings.Contains(pyNames, strconv.Quote(e.Name))
		} else {
			on = assigned(blk, e.Name+" = "+variable+"."+e.Name)
		}
		if on {
			out = append(out, e.Name)
		}
	}
	return out
}

// assigned reports whether blk holds the complete generated assignment: the characters on either
// side must not be part of a longer name, so `sum_sum = ...sum_sum` does not also count as an
// assignment of `sum`.
func assigned(blk, assign string) bool {
	word := func(c rune) bool {
		return c == '_' || c == '$' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	}
	for from := 0; from < len(blk); {
		at := strings.Index(blk[from:], assign)
		if at < 0 {
			return false
		}
		start := from + at
		end := start + len(assign)
		before := rune(-1)
		if start > 0 {
			before = lastRune(blk[:start])
		}
		after := rune(-1)
		if end < len(blk) {
			after = firstRune(blk[end:])
		}
		if (before < 0 || !word(before)) && (after < 0 || !word(after)) {
			return true
		}
		// Step over one whole character: a rejected match can start inside a multibyte name.
		from = start + max(1, len(string(firstRune(blk[start:]))))
	}
	return false
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return -1
}

func lastRune(s string) rune {
	r := rune(-1)
	for _, c := range s {
		r = c
	}
	return r
}

// pythonNameList is the names listed in a Python block's generated `globals().update(...)`, as
// written there. The whole generated prefix is the marker, so nothing else in the block (the
// package path it joins, say) can be mistaken for the list.
func pythonNameList(blk string) (string, bool) {
	_, after, ok := strings.Cut(blk, "globals().update({name: getattr(native, name) for name in [")
	if !ok {
		return "", false
	}
	list, _, _ := strings.Cut(after, "]")
	return list, true
}

// declared reports whether the block can rebind the function: a top-level `def` (Python) or a
// `function` declaration.
func declared(text, name string, lang core.Lang) bool {
	q := regexp.QuoteMeta(name)
	pattern := `(?m)^\s*(export\s+)?(default\s+)?(async\s+)?function\s*\*?\s*` + q + `\s*[<(]`
	if lang == core.LangPython {
		pattern = `(?m)^(async\s+)?def\s+` + q + `\s*\(`
	}
	return regexp.MustCompile(pattern).MatchString(text)
}

// isESM says whether a JS file is an ES module, which decides where the block finds its own
// folder (`import.meta.dirname` or `__dirname`).
func isESM(file, text string) bool {
	if strings.HasSuffix(file, ".cjs") || strings.HasSuffix(file, ".cts") {
		return false
	}
	if strings.HasSuffix(file, ".mjs") || strings.HasSuffix(file, ".mts") {
		return true
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "import ") || strings.HasPrefix(line, "export ") {
			return true
		}
	}
	return false
}

// relative is a path from the folder `from` to `to`, with `/`, and `./` in front when it does
// not start with `..`.
func relative(from, to string) string {
	rel, err := filepath.Rel(from, to)
	if err != nil {
		return filepath.ToSlash(to)
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "..") {
		return rel
	}
	return "./" + rel
}

func markers(comment string, r *resolved, dir string) (start, end string) {
	at := relative(dir, r.dir)
	return fmt.Sprintf("%s %s %s is on. `%s disable %s` removes this block.", comment, block.Start, r.m.ModuleName, core.Name, at),
		fmt.Sprintf("%s %s %s", comment, block.End, r.m.ModuleName)
}

func jsString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// jsBlock is the block of a TS/JS file. It names the wrapper `index.cjs` by a path relative to the
// file, loads it through `process.getBuiltinModule` (no import to add to the file), and checks
// that the library and koffi are there, because the wrapper loads both on its first call: a
// module that cannot load must fall back now, not on the first call a caller makes.
func jsBlock(r *resolved, dir string, names []string, esm bool) string {
	start, end := markers("//", r, dir)
	rel := relative(dir, filepath.Join(r.dir, "index.cjs"))
	here := "__dirname"
	if esm {
		here = "import.meta.dirname"
	}
	variable := "__goAnything_" + block.Ident(r.m.ModuleName)
	lib := codegen.LibName(r.m)
	libs := fmt.Sprintf("['lib%s.dylib', 'lib%s.so', '%s.dll']", lib, lib, lib)
	assign := make([]string, len(names))
	for i, n := range names {
		assign[i] = n + " = " + variable + "." + n
	}
	return fmt.Sprintf("%s\n"+
		"// @ts-ignore\n"+
		"const %s = ((p) => p && p.env.%s !== 'old' && p.env.%s !== 'original' && (() => { try { const m = p.getBuiltinModule('node:module'); const fs = p.getBuiltinModule('node:fs'); const path = p.getBuiltinModule('node:path'); const at = path.join(%s, %s); const built = path.join(path.dirname(at), 'build'); if (!%s.some((f) => fs.existsSync(path.join(built, f)))) throw new Error('no built Go library in ' + built); const req = m.createRequire(at); req.resolve('koffi'); return req(at) } catch (e) { if (p.env.%s === 'new') throw e } })())(globalThis.process)\n"+
		"// @ts-ignore\n"+
		"if (%s) { %s }\n"+
		"%s\n",
		start, variable, "GO_ANYTHING_MODE", block.KillSwitch(r.m.ModuleName), here, jsString(rel), libs, "GO_ANYTHING_MODE",
		variable, strings.Join(assign, "; "), end)
}

// pythonBlock is the block of a Python file: it puts the port module's folder on the import path
// for the one import, falls back to the original when the module or its library does not load
// (the wrapper loads the library on its first call, so the block asks it to now), and rebinds the
// names in the file's globals.
func pythonBlock(r *resolved, dir string, names []string) string {
	start, end := markers("#", r, dir)
	rel := relative(dir, filepath.Join(r.dir, "python"))
	fun := "_go_anything_" + block.Ident(r.m.ModuleName)
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = strconv.Quote(n)
	}
	return fmt.Sprintf("%s\n"+
		"def %s():\n"+
		"    import importlib, os, sys\n"+
		"    mode = os.environ.get(\"%s\")\n"+
		"    if mode == \"old\" or os.environ.get(\"%s\") == \"original\":\n"+
		"        return\n"+
		"    at = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), %s))\n"+
		"    sys.path.insert(0, at)\n"+
		"    try:\n"+
		"        native = importlib.import_module(%s)\n"+
		"        load = getattr(native, \"_library\", None)\n"+
		"        if load is not None:\n"+
		"            load()\n"+
		"    except (ImportError, OSError):\n"+
		"        if mode == \"new\":\n"+
		"            raise\n"+
		"        return\n"+
		"    finally:\n"+
		"        sys.path.remove(at)\n"+
		"    globals().update({name: getattr(native, name) for name in [%s]})\n"+
		"\n\n"+
		"%s()\n"+
		"del %s\n"+
		"%s\n",
		start, fun, core.EnvMode, block.KillSwitch(r.m.ModuleName), strconv.Quote(rel), strconv.Quote(codegen.LibName(r.m)),
		strings.Join(quoted, ", "), fun, fun, end)
}

// commit writes the switch's files; when some of them could not be put back after a failure, the
// audit log gets what did change.
func commit(r *resolved, command string, out *Switched, edits []edit) (*Switched, error) {
	left, err := writeFiles(edits)
	if err == nil {
		return out, nil
	}
	if len(left) > 0 {
		out.Files = left
		note := fmt.Sprintf("`%s` failed part way: only these files changed, and could not be put back", command)
		_ = Log(r.dir, command, out, audit.Entry{Notes: []string{note}})
	}
	return nil, err
}

// writeFiles writes each edit, all or none: a file that changed since it was read (saved in an
// editor while the module was probed) is not overwritten, and a failed write puts back the files
// already written. On failure it also returns the files that keep the new text.
func writeFiles(edits []edit) (left []string, err error) {
	for done, e := range edits {
		var werr error
		switch now, rerr := os.ReadFile(e.path); {
		case rerr != nil:
			werr = fmt.Errorf("reading %s: %w", e.path, rerr)
		case string(now) != e.read:
			werr = fmt.Errorf("%s changed while this ran, so it was not overwritten: run it again", e.path)
		default:
			werr = writeFile(e.path, e.text)
		}
		if werr == nil {
			continue
		}
		for _, d := range edits[:done] {
			if now, rerr := os.ReadFile(d.path); rerr == nil && string(now) == d.text && writeFile(d.path, d.read) == nil {
				continue
			}
			left = append(left, d.path)
		}
		if len(left) == 0 {
			return nil, fmt.Errorf("no file was changed: %w", werr)
		}
		return left, fmt.Errorf("these files keep the change: %s: %w", strings.Join(left, ", "), werr)
	}
	return nil, nil
}

// writeFile replaces a file's contents in one step, keeping its permissions and following a
// symbolic link to the file it stands for.
func writeFile(path, text string) error {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(real), "."+filepath.Base(real)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), real)
}

// probeTimeout bounds the load probe: starting an interpreter and loading a library.
const probeTimeout = 60 * time.Second

// probe loads the built Go module as the switched-on block does and checks it provides each of
// names. Run by `python -c` and `node -e`: the first argument is the module, the rest the
// functions it must provide.
func probe(r *resolved, names []string) error {
	var cmd *exec.Cmd
	var what string
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	switch r.m.Language {
	case core.LangTS:
		module := filepath.Join(r.dir, "index.cjs")
		args := append([]string{"-e", nodeProbe, module, codegen.LibName(r.m)}, names...)
		cmd, what = exec.CommandContext(ctx, "node", args...), module
	case core.LangPython:
		pkg := filepath.Join(r.dir, "python")
		args := append([]string{"-I", "-B", "-c", pythonProbe, pkg, codegen.LibName(r.m)}, names...)
		cmd, what = exec.CommandContext(ctx, python(), args...), codegen.LibName(r.m)+" in "+pkg
	default:
		return nil
	}
	cmd.Env = withoutMode(os.Environ())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Dir = r.dir
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return fmt.Errorf("loading the Go module %s to check it before switching on: %w", what, err)
		}
		return fmt.Errorf("the Go module does not load, so every caller would keep running the original while this said it was on: %s. Build it first: `%s build %s`",
			strings.TrimSpace(stderr.String()), core.Name, r.dir)
	}
	return nil
}

func withoutMode(env []string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, core.EnvMode+"=") {
			out = append(out, kv)
		}
	}
	return out
}

func python() string {
	if _, err := exec.LookPath("python3"); err == nil {
		return "python3"
	}
	return "python"
}

// nodeProbe: argv[1] is the module, argv[2] the library's name, the rest the functions it must
// provide. The block loads the module through `process.getBuiltinModule`, which older Nodes
// lack; there the block's own `catch` would hide the failure.
const nodeProbe = `if (typeof process.getBuiltinModule !== 'function') { console.error('this Node has no process.getBuiltinModule (Node 20.16 or 22.3 and later), which the switched-on block loads the module with'); process.exit(3) }
const fs = require('node:fs'), path = require('node:path'), file = process.argv[1], lib = process.argv[2]
const built = path.join(path.dirname(file), 'build')
if (!['lib' + lib + '.dylib', 'lib' + lib + '.so', lib + '.dll'].some((f) => fs.existsSync(path.join(built, f)))) { console.error('no built Go library in ' + built); process.exit(4) }
let m
try { require.resolve('koffi', { paths: [path.dirname(file)] }); m = require(file) } catch (e) { console.error('cannot load ' + file + ': ' + (e && e.message)); process.exit(4) }
const missing = process.argv.slice(3).filter((n) => typeof m[n] !== 'function')
if (missing.length) { console.error('the module does not provide ' + missing.join(', ')); process.exit(5) }`

// pythonProbe: argv[1] is the folder with the package, argv[2] its name, the rest the functions
// it must provide.
const pythonProbe = `import importlib, sys
sys.path.insert(0, sys.argv[1])
try:
    m = importlib.import_module(sys.argv[2])
    load = getattr(m, "_library", None)
    if load is not None:
        load()
except (ImportError, OSError) as e:
    print("cannot import " + sys.argv[2] + ": " + str(e), file=sys.stderr)
    sys.exit(4)
missing = [n for n in sys.argv[3:] if not hasattr(m, n)]
if missing:
    print("the module does not provide " + ", ".join(missing), file=sys.stderr)
    sys.exit(5)
`
