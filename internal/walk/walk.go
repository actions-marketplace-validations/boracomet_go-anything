// Package walk finds a repository's files the way git sees them: it reads `.gitignore` (and
// `.ignore`) from the repository root down to the scanned folder and below it, never from
// folders above the repository (a `*` in a home-folder `.gitignore` would otherwise hide every
// file), and skips hidden files and folders. It is the counterpart of rust-anything's
// `walk.rs`.
package walk

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ErrNoFolder is wrapped by ResolveRoot when the folder does not exist.
var ErrNoFolder = errors.New("no folder")

// ResolveRoot is root as an absolute, symlink-free path, or `no folder <root>` when it does not
// exist: the words `analyze`, `log` and `rules` use, instead of the operating system's error.
func ResolveRoot(root string) (string, error) {
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%w %s", ErrNoFolder, root)
		}
		return "", fmt.Errorf("reading %s: %w", root, err)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", root, err)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return abs, nil
}

// Keep says whether to go on with an entry: rel is its path relative to the walked root, with
// `/`. A folder for which it answers false is not entered.
type Keep func(rel string, isDir bool) bool

// Options changes what a walk skips. The zero value is the standard walk: hidden entries and
// whatever git would ignore are left out.
type Options struct {
	// IncludeHidden walks dot-files and dot-folders too (except `.git`).
	IncludeHidden bool
	// NoIgnoreFiles walks what .gitignore and .ignore would hide.
	NoIgnoreFiles bool
}

// Files lists the files under root (paths relative to it, `/`-separated, sorted) that keep
// accepts and git would not ignore. Folders holding a go-anything port module (`go-anything.json`)
// and the `go/` folder of a repository that go-anything works in are not part of the original
// and are never entered.
func Files(root string, keep Keep) ([]string, error) {
	return FilesWith(root, Options{}, keep)
}

// FilesWith is Files with options.
func FilesWith(root string, opts Options, keep Keep) ([]string, error) {
	var out []string
	w := &walker{root: root, opts: opts, keep: keep, outer: outerMatchers(root)}
	if err := w.dir("", nil, func(rel string) { out = append(out, rel) }); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

type walker struct {
	root  string
	opts  Options
	keep  Keep
	outer []*matcher
}

// ignored asks the ignore files that apply to rel, deepest first, then the ones above the
// scanned folder.
func (w *walker) ignored(rel string, isDir bool, stack []*matcher) bool {
	for i := len(stack) - 1; i >= 0; i-- {
		switch stack[i].match(rel, isDir) {
		case ignore:
			return true
		case whitelist:
			return false
		}
	}
	for i := len(w.outer) - 1; i >= 0; i-- {
		switch w.outer[i].match(rel, isDir) {
		case ignore:
			return true
		case whitelist:
			return false
		}
	}
	return false
}

func (w *walker) dir(rel string, stack []*matcher, found func(string)) error {
	abs := filepath.Join(w.root, filepath.FromSlash(rel))
	entries, err := os.ReadDir(abs)
	if err != nil {
		if rel == "" {
			return err
		}
		return nil // an unreadable folder below the root is skipped
	}
	if !w.opts.NoIgnoreFiles {
		for _, name := range []string{".gitignore", ".ignore"} {
			if m := readIgnoreFile(filepath.Join(abs, name), rel); m != nil {
				stack = append(stack[:len(stack):len(stack)], m)
			}
		}
	}
	for _, e := range entries {
		name := e.Name()
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		isDir := e.IsDir()
		if e.Type()&fs.ModeSymlink != 0 {
			// A link is never listed, as `walk.rs` does not list it (the `ignore` crate reports a
			// link as a link, not a file): what a link leads to is read when something imports
			// it or a manifest names it, and only if it stays inside the repository.
			continue
		}
		if name == ".git" && isDir {
			continue
		}
		if strings.HasPrefix(name, ".") && !w.opts.IncludeHidden {
			continue
		}
		if !w.opts.NoIgnoreFiles && w.ignored(childRel, isDir, stack) {
			continue
		}
		if isDir && generated(filepath.Join(w.root, filepath.FromSlash(childRel)), childRel) {
			continue
		}
		if w.keep != nil && !w.keep(childRel, isDir) {
			continue
		}
		if isDir {
			if err := w.dir(childRel, stack, found); err != nil {
				return err
			}
			continue
		}
		found(childRel)
	}
	return nil
}

// generated reports whether a folder is something go-anything wrote: a port module (it holds
// `go-anything.json`), whose wrappers reuse the original's names, so a walk that entered it would
// find every class or module twice; or the repository's `go/` folder once go-anything works in
// it (a recording in `app-cases/` or a front door in `app/`).
func generated(abs, rel string) bool {
	if _, err := os.Stat(filepath.Join(abs, "go-anything.json")); err == nil {
		return true
	}
	if rel == "go" {
		for _, d := range []string{"app-cases", "app"} {
			if _, err := os.Stat(filepath.Join(abs, d, "go-anything.json")); err == nil {
				return true
			}
		}
	}
	return false
}

// outerMatchers reads the `.gitignore` files in the folders between the repository root and the
// scanned folder, expressed relative to the scanned folder. The walk starts at `root`, so ignore
// files above it would not be read at all; when `root` is a folder of a git repository they still
// apply, but a `.gitignore` above the repository never does.
func outerMatchers(root string) []*matcher {
	base, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}
	if exists(filepath.Join(base, ".git")) {
		return nil
	}
	repo := ""
	for d := filepath.Dir(base); ; d = filepath.Dir(d) {
		if exists(filepath.Join(d, ".git")) {
			repo = d
			break
		}
		if d == filepath.Dir(d) {
			return nil
		}
	}
	var ms []*matcher
	// From the repository root down: later (deeper) files win.
	var dirs []string
	for d := filepath.Dir(base); strings.HasPrefix(d, repo); d = filepath.Dir(d) {
		dirs = append(dirs, d)
		if d == repo {
			break
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		d := dirs[i]
		rel, err := filepath.Rel(d, base)
		if err != nil {
			continue
		}
		// Rules of an ancestor's .gitignore apply to paths below it: the matcher's base is the
		// ancestor as seen from the scanned folder, i.e. a prefix of `rel`; we express paths
		// relative to the ancestor by prefixing.
		m := readIgnoreFile(filepath.Join(d, ".gitignore"), "")
		if m == nil {
			continue
		}
		ms = append(ms, &matcher{base: "", rules: m.rules, prefix: filepath.ToSlash(rel)})
	}
	return ms
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Count is the number of files under root, outside folders that never hold source
// (dependencies, build output, version control), whose extension is one of extensions, and that
// ignore rules exclude: what makes an empty plan "empty because of .gitignore, not because there
// is nothing to port".
func IgnoredFiles(root string, extensions []string) int {
	skip := map[string]bool{"node_modules": true, "target": true, "vendor": true, ".git": true, "dist": true, "build": true}
	hasExt := func(p string) bool {
		ext := strings.TrimPrefix(filepath.Ext(p), ".")
		for _, e := range extensions {
			if e == ext {
				return true
			}
		}
		return false
	}
	inSkipped := func(rel string) bool {
		for _, part := range strings.Split(rel, "/") {
			if skip[part] {
				return true
			}
		}
		return false
	}
	keepDir := func(rel string, isDir bool) bool {
		return !isDir || !skip[filepath.Base(rel)]
	}
	all, _ := FilesWith(root, Options{NoIgnoreFiles: true}, keepDir)
	kept, _ := Files(root, nil)
	n, k := 0, 0
	for _, f := range all {
		if hasExt(f) {
			n++
		}
	}
	for _, f := range kept {
		if hasExt(f) && !inSkipped(f) {
			k++
		}
	}
	if n < k {
		return 0
	}
	return n - k
}
