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
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/boracomet/go-anything/internal/audit"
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
	if _, err := Switches.For(m.Language, m, ""); err != nil {
		return err
	}
	// A TS/JS unit's wasm bridge is switched through the same index.cjs.
	if m.Kind != core.BridgeCShared && !(m.Kind == core.BridgeWasm && m.Language == core.LangTS) {
		return &core.MissingStep{Lang: m.Language, Step: core.StepEnable, Why: notInPlace(m.Language, m.Kind, Switches.Languages())}
	}
	return nil
}

// notInPlace is rust-anything's sentence for a port `enable` cannot switch in place.
func notInPlace(lang core.Lang, kind core.BridgeKind, have []core.Lang) string {
	return fmt.Sprintf("`enable` switches %s ports built as a C shared library in place; for %s (%s) use the shadow module (`%s shadow`), imported where the app imported the original, and %s=old|shadow|new",
		core.ShortList(have), lang.DisplayName(), kind, core.Name, core.EnvMode)
}

// Switch is how `enable` switches a language's original over to the port in place, and
// `disable` back: a marked block at the end of each original file that rebinds the ported
// functions to the wrapper, with the kill switch and GO_ANYTHING_MODE (docs/how-it-works.md,
// "Switch a port on and off"). A language registers one from an init function in its own file
// (python.go, ts.go); a language without one is told to use the shadow module.
type Switch interface {
	// Declared reports whether text declares name the way the block can rebind it: a top-level
	// function declaration.
	Declared(text, name string) bool
	// Block is the block for one original file (file, relative to the repository, in the folder
	// dir, whose text without a block is base) switching on names, and the comment syntax of
	// its markers.
	Block(r *resolved, dir, file, base string, names []string) (string, block.Lang)
	// SwitchedOn reports whether the block blk, written for the module whose rebinding variable
	// is variable, switched on name.
	SwitchedOn(blk, variable, name string) bool
	// Probe is the command that loads the built wrapper as the block does and checks that it
	// provides names (exit status 0), and what it loads, for the error.
	Probe(ctx context.Context, r *resolved, names []string) (*exec.Cmd, string)
}

// placer is a Switch whose block goes at a place of its own in the file: PowerShell's after the
// last function, before the script's own code runs.
type placer interface {
	// Place is the byte offset, at the start of a line or the end of base, where the block goes.
	Place(base string) int
}

// wholeFile is a Switch that switches on every export of a file or none (a PowerShell block
// dot-sources a wrapper that rebinds them all): Partial is why `--only` and `--partial` are
// refused.
type wholeFile interface {
	Partial() string
}

// binder is a Switch whose files may export a function under another name than its own (a CommonJS
// module's `module.exports = slug`): Bind says which of the wanted exports the block can rebind,
// out of all the port has from that file.
type binder interface {
	Bind(file, base string, all, wanted []string) bound
}

// bound is what bind found: the exports the block rebinds, the ones that are the same function as
// one of those, and why the others stay.
type bound struct {
	swap, same, skipped, notes []string
}

func bind(sw Switch, file, base string, all, wanted []string) (b bound) {
	if s, ok := sw.(binder); ok {
		return s.Bind(file, base, all, wanted)
	}
	for _, n := range wanted {
		if sw.Declared(base, n) {
			b.swap = append(b.swap, n)
		} else {
			b.skipped = append(b.skipped, notDeclared(n, file))
		}
	}
	return b
}

// Switches are the registered languages' Switch parts.
var Switches = core.NewRegistry[Switch](core.StepEnable, func(l core.Lang, have []core.Lang) string {
	return notInPlace(l, core.BridgeCShared, have)
})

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
		if err == nil && block.Has(decodeText(data).text, r.m.ModuleName) {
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
	sw, err := Switches.For(m.Language, m, r.dir)
	if err != nil {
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
	if wf, ok := sw.(wholeFile); ok && selected != nil && len(selected) < len(m.Exports) {
		return nil, errors.New(wf.Partial())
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
	out.Skipped = append(out.Skipped, classesKept(m)...)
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
		file0 := decodeText(data)
		text := file0.text
		base := text
		if restored, ok := block.Remove(text, m.ModuleName); ok {
			base = restored
		}
		var wanted []string
		for _, n := range byFile[file] {
			if selected == nil || selected[n] {
				wanted = append(wanted, n)
			}
		}
		found := bind(sw, file, base, byFile[file], wanted)
		swap := found.swap
		out.Skipped = append(out.Skipped, found.skipped...)
		out.Notes = append(out.Notes, found.notes...)
		if len(swap) == 0 {
			if base != text {
				edits = append(edits, edit{path, string(data), file0.encode(base)})
				out.Files = append(out.Files, path)
			}
			continue
		}
		dir, err := canonical(filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		blk, lang := sw.Block(r, dir, file, base, swap)
		var edited string
		if p, ok := sw.(placer); ok {
			edited = block.InsertAt(base, blk, p.Place(base))
		} else {
			edited = block.Insert(base, blk, lang)
		}
		if edited != text {
			edits = append(edits, edit{path, string(data), file0.encode(edited)})
			out.Files = append(out.Files, path)
		}
		out.Functions = append(append(out.Functions, swap...), found.same...)
	}
	if len(out.Functions) == 0 {
		return nil, fmt.Errorf("nothing to switch on in %s: %s", m.ModuleName, strings.Join(out.Skipped, "; "))
	}
	if err := probe(r, out.Functions); err != nil {
		return nil, err
	}
	return commit(r, "enable", out, edits)
}

// classesKept are the classes of the unit, which no switch turns on: callers keep the original's.
func classesKept(m *core.Manifest) []string {
	var out []string
	for _, c := range m.Classes {
		out = append(out, c.Name+": a class, kept in the original (enable switches functions only)")
	}
	return out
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
		file0 := decodeText(data)
		text := file0.text
		restored, ok := block.Remove(text, r.m.ModuleName)
		if !ok {
			continue
		}
		for _, name := range switchedIn(text, r.m, file) {
			if !contains(out.Functions, name) {
				out.Functions = append(out.Functions, name)
			}
		}
		edits = append(edits, edit{path, string(data), file0.encode(restored)})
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
	sw, ok := Switches.Lookup(m.Language)
	if !ok {
		return nil
	}
	var out []string
	for _, e := range m.Exports {
		if e.File != file {
			continue
		}
		if sw.SwitchedOn(blk, variable, e.Name) {
			out = append(out, e.Name)
		}
	}
	return out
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
	sw, err := Switches.For(r.m.Language, r.m, r.dir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd, what := sw.Probe(ctx, r, names)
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

// fileText is a source file's text and the encoding it has on disk, so a file saved as UTF-16 (Windows
// PowerShell's `>`, Notepad) or UTF-8 with a byte order mark is switched without corrupting it.
type fileText struct {
	text string
	enc  string // "", "utf8bom", "utf16le", "utf16be"
}

func decodeText(data []byte) fileText {
	switch {
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		return fileText{string(utf16.Decode(units(data[2:], binary.LittleEndian))), "utf16le"}
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		return fileText{string(utf16.Decode(units(data[2:], binary.BigEndian))), "utf16be"}
	case len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF:
		return fileText{string(data[3:]), "utf8bom"}
	}
	return fileText{string(data), ""}
}

func units(b []byte, order binary.ByteOrder) []uint16 {
	out := make([]uint16, len(b)/2)
	for i := range out {
		out[i] = order.Uint16(b[2*i:])
	}
	return out
}

func (f fileText) encode(text string) string {
	put := func(order binary.AppendByteOrder, bom []byte) string {
		u := utf16.Encode([]rune(text))
		b := append([]byte(nil), bom...)
		for _, c := range u {
			b = order.AppendUint16(b, c)
		}
		return string(b)
	}
	switch f.enc {
	case "utf16le":
		return put(binary.LittleEndian, []byte{0xFF, 0xFE})
	case "utf16be":
		return put(binary.BigEndian, []byte{0xFE, 0xFF})
	case "utf8bom":
		return "\xEF\xBB\xBF" + text
	}
	return text
}
