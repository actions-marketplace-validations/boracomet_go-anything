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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// Outcome is what `shadow` wrote.
type Outcome struct {
	Path    string   `json:"path"`
	Exports []string `json:"exports"`
}

// Shadow writes the shadow module of a port module: at out when given, else at
// `<module>/shadow/<name>_shadow.py` (Python) or `<module>/shadow/<name>.shadow.ts` (TS/JS). It
// refuses to replace a file.
func Shadow(moduleDir, out string) (*Outcome, error) {
	return ShadowWith(moduleDir, out, Limits{})
}

// ShadowWith is Shadow with limits on what the shadow compares.
func ShadowWith(moduleDir, out string, limits Limits) (*Outcome, error) {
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
	sh, err := Shadowers.For(m.Language, m, dir)
	if err != nil {
		return nil, err
	}
	stem := strings.TrimSuffix(m.ModuleName, core.ModuleSuffix)
	path := filepath.Join(dir, "shadow", sh.File(stem))
	if out != "" {
		path = out
	}
	var code string
	if ls, ok := sh.(limitedShadower); ok {
		var r resolved
		if r, err = limits.resolve(m, time.Now()); err == nil {
			code, err = ls.codeWith(dir, root, m, targetDir(path), r)
		}
	} else if err = limits.refuse(m.Language); err == nil {
		code, err = sh.Code(dir, root, m, targetDir(path))
	}
	if err != nil {
		return nil, err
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
		o.Exports = append(o.Exports, "class "+c.Name)
	}
	return o, nil
}

// limitedShadower is a Shadower whose module can leave calls to the original alone.
type limitedShadower interface {
	Shadower
	codeWith(dir, root string, m *core.Manifest, shadowDir string, r resolved) (string, error)
}

// Shadower writes a language's shadow module: a drop-in for the original module that runs the
// original and the port, returns the original's result and reports mismatches, switched by
// GO_ANYTHING_MODE=old|shadow|new. A language registers one from an init function in its own
// file (python.go, ts.go). A language that cannot be shadowed (rust-anything: PHP, C#,
// PowerShell, Swift) registers a refusal that says what to do instead.
type Shadower interface {
	// File is the shadow module's file name in <module>/shadow/ for the module name's stem.
	File(stem string) string
	// Code is the shadow module for the port module at dir, of the original at root, written
	// to the folder shadowDir (relative paths in it are from there).
	Code(dir, root string, m *core.Manifest, shadowDir string) (string, error)
}

// Shadowers are the registered languages' Shadower parts.
var Shadowers = core.NewRegistry[Shadower](core.StepShadow, func(l core.Lang, have []core.Lang) string {
	return fmt.Sprintf("there is no shadow module for %s yet: this milestone does %s", l.DisplayName(), core.ShortList(have))
})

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

func quoteAll(list []string, quote func(string) string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = quote(s)
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
