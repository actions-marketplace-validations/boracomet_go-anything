// Package exportgaps finds what a unit exports that its port module does not name: neither ported
// nor kept in the original (rust-anything's `export_gaps.rs`). `bridge` lists each with its line
// and its reason, and `gate` says when a module written earlier leaves one out in silence. It reads
// TypeScript and JavaScript; for the other languages it finds nothing.
package exportgaps

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/obligations"
)

// LeftOut is an export the port module does not name.
type LeftOut struct {
	Name   string
	File   string
	Line   int
	Reason string
	// Constant is a value no caller can call: nothing to port, and nothing to keep a function for.
	Constant bool
}

// Account is what a unit exports beside what its port module names.
type Account struct {
	LeftOut []LeftOut
	// Unlisted are the places that may export more, which no reader can list.
	Unlisted []string
	// Unread are the files that could not be read.
	Unread []string
}

// Export names one export of a unit.
type Export struct{ File, Name string }

// Of reads the exports of files that are not in named.
func Of(root string, lang core.Lang, named []Export, files []string) Account {
	var out Account
	if lang != core.LangTS {
		return out
	}
	slashed := func(file string) string { return strings.ReplaceAll(file, `\`, "/") }
	has := map[Export]bool{}
	for _, n := range named {
		has[Export{slashed(n.File), n.Name}] = true
	}
	files = slices.DeleteFunc(slices.Clone(files), func(f string) bool {
		switch path.Ext(f) {
		case ".vue", ".svelte", ".astro":
			return true
		}
		return false
	})
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			out.Unread = append(out.Unread, file)
			continue
		}
		out.file(has, files, slashed(file), block.Original(string(data)))
	}
	return out
}

func (a *Account) file(has map[Export]bool, files []string, file, text string) {
	read := obligations.TSFileExports(file, text)
	found := ts.ReadExportShapes(file, text)
	names := slices.DeleteFunc(read.Named, func(e obligations.FileExport) bool {
		return e.Name == "__esModule" || slices.Contains(found.Gone, e.Name)
	})
	for _, c := range found.CommonJS {
		if !slices.ContainsFunc(names, func(e obligations.FileExport) bool { return e.Name == c.Name }) {
			names = append(names, obligations.FileExport{Name: c.Name, Line: c.Line})
		}
	}
	seen := map[string]bool{}
	for _, e := range names {
		// `Class.method` is part of `Class`; a dot can also be in the name itself.
		head := e.Name
		if _, whole := found.Shapes[head]; !whole {
			head, _, _ = strings.Cut(head, ".")
		}
		if has[Export{file, e.Name}] || has[Export{file, head}] || seen[head] {
			continue
		}
		seen[head] = true
		shape, known := found.Shapes[head]
		portedThere := shape.Module != "" && slices.ContainsFunc(obligations.TSImportCandidates(file, shape.Module), func(target string) bool {
			return has[Export{target, shape.Name}]
		})
		if portedThere && shape.Name == head {
			continue
		}
		l := LeftOut{Name: head, File: file, Line: e.Line, Constant: shape.Constant || e.Detail == "enum"}
		switch {
		case !known:
			l.Reason = unread(e.Detail)
		case portedThere:
			l.Reason = fmt.Sprintf("another name for `%s` of `%s`, which has its own entry", shape.Name, shape.Module)
		default:
			l.Reason = reason(shape)
		}
		a.LeftOut = append(a.LeftOut, l)
	}
	for _, s := range read.Stars {
		if !slices.ContainsFunc(obligations.TSImportCandidates(file, s.Text), func(target string) bool { return slices.Contains(files, target) }) {
			a.Unlisted = append(a.Unlisted, fmt.Sprintf("%s:%d: every export of `%s` is exported again, and that file is not part of this unit", file, s.Line, s.Text))
		}
	}
	for _, u := range read.Unresolved {
		a.Unlisted = append(a.Unlisted, fmt.Sprintf("%s:%d: %s", file, u.Line, u.Text))
	}
}

func reason(s ts.ExportShape) string {
	switch {
	case s.Constant:
		return "a value, not a function"
	case s.Module == "":
		return s.Reason
	case s.Name == "=":
		return fmt.Sprintf("whatever `%s` exports: bridge that file", s.Module)
	case s.Name == "*":
		return fmt.Sprintf("everything `%s` exports, as one object", s.Module)
	}
	return fmt.Sprintf("`%s` of `%s`, exported again: bridge that file", s.Name, s.Module)
}

func unread(detail string) string {
	switch {
	case detail == "class":
		return "a class `bridge` does not read"
	case strings.HasPrefix(detail, "re-export"):
		return detail
	}
	return "exported in a way `bridge` does not read"
}

// KeptReason is the reason of an export that gets an entry of its own among what stays in the
// original.
func (l LeftOut) KeptReason() string {
	if l.Reason == "a function" || l.Reason == "a class" {
		return l.Reason + ", exported in a way `bridge` does not read"
	}
	return l.Reason
}

// functions are the exports left out that are no constants.
func (a Account) functions() []LeftOut {
	return slices.DeleteFunc(slices.Clone(a.LeftOut), func(l LeftOut) bool { return l.Constant })
}

func (a Account) constants() string {
	var names []string
	for _, l := range a.LeftOut {
		if l.Constant {
			names = append(names, "`"+l.Name+"`")
		}
	}
	return strings.Join(names, ", ")
}

func listed(left []LeftOut) string {
	parts := make([]string, len(left))
	for i, l := range left {
		parts[i] = fmt.Sprintf("`%s` (%s:%d, %s)", l.Name, l.File, l.Line, l.Reason)
	}
	return strings.Join(parts, ", ")
}

// Notes say what the account holds, for the person who bridges the unit.
func (a Account) Notes() []string {
	var notes []string
	if f := a.functions(); len(f) > 0 {
		notes = append(notes, "Not ported and not listed as kept: "+listed(f)+".")
	}
	if c := a.constants(); c != "" {
		notes = append(notes, "Constants are not ported: "+c+". Read them from the original.")
	}
	unknown := slices.Clone(a.Unlisted)
	for _, f := range a.Unread {
		unknown = append(unknown, f+": the file could not be read")
	}
	if len(unknown) > 0 {
		notes = append(notes, "Whether the original exports more is unknown: "+strings.Join(unknown, "; ")+".")
	}
	return notes
}

// OfModule is the account of a port module that exists, read from its manifest and the original as
// it is now.
func OfModule(root string, m *core.Manifest) Account {
	if m.Language != core.LangTS {
		return Account{}
	}
	var named []Export
	for _, e := range m.Exports {
		named = append(named, Export{e.File, e.Name})
	}
	for _, c := range m.Classes {
		named = append(named, Export{c.File, c.Name})
	}
	for _, k := range m.Kept {
		named = append(named, Export{k.File, k.Name})
	}
	var files []string
	for _, n := range named {
		if n.File != "" {
			files = append(files, n.File)
		}
	}
	unit := filepath.Join(root, filepath.FromSlash(m.Unit))
	if st, err := os.Stat(unit); err == nil && !st.IsDir() {
		files = append(files, strings.TrimPrefix(filepath.ToSlash(m.Unit), "./"))
	}
	entries, _ := os.ReadDir(unit)
	for _, e := range entries {
		if e.Type().IsRegular() && ofTheUnit(e.Name()) {
			files = append(files, path.Join(strings.Trim(filepath.ToSlash(m.Unit), "./"), e.Name()))
		}
	}
	sort.Strings(files)
	return Of(root, m.Language, named, slices.Compact(files))
}

func ofTheUnit(name string) bool {
	ext := path.Ext(name)
	switch ext {
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
	default:
		return false
	}
	switch path.Ext(strings.TrimSuffix(name, ext)) {
	case ".d", ".test", ".spec", ".config", ".stories", ".bench":
		return false
	}
	return true
}

// GateNote says what a port module leaves out without a word: exports of the original that its
// manifest neither ports nor keeps. It is no failure, and nil when there is nothing to say: an
// original that is not there, as after a cut-over, is for the check of the recording to tell.
func GateNote(root string, m *core.Manifest) []string {
	a := OfModule(root, m)
	missing := a.functions()
	if len(missing) == 0 && len(a.Unlisted) == 0 {
		return nil
	}
	note := fmt.Sprintf("exports: %d ported, %d kept in the original, %d not accounted for", len(m.Exports)+len(m.Classes), len(m.Kept), len(missing))
	if len(missing) > 0 {
		them := "them"
		if len(missing) == 1 {
			them = "it"
		}
		note += fmt.Sprintf(": %s. The port does not have %s, and nothing else here says so. To list what stays, or to port it, run `%s bridge <root> %s --out <new folder>` and copy %s into it",
			listed(missing), them, core.Name, m.Unit, core.PortFile)
	}
	if len(a.Unlisted) > 0 {
		note += "; there may be more, unknown: " + strings.Join(a.Unlisted, "; ")
	}
	return []string{note}
}
