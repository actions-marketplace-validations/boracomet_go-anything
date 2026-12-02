package python

import (
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
)

// lookup is the Go counterpart of a PyPI package (or import name). A variable so tests can
// stand in a table.
var lookup = func(name string) (modules.Match, bool) { return modules.Find("python", name) }

// pathIndex is what resolving asks of the set of file paths, worked out once for a run: without
// it every import that is neither a stdlib module nor a library the table knows scans every
// path of the workspace, so a repository of thousands of files takes minutes.
type pathIndex struct {
	// roots are the package source roots and the workspace root (""), sorted, without repeats.
	roots []string
	// dirNames is every folder name on a path (all of its components but the file name).
	dirNames map[string]bool
	// modules are the `<module>.py` files by module name: the path and its place in the index.
	modules map[string][]moduleFile
}

type moduleFile struct {
	path string
	i    int
}

func newPathIndex(files map[string]int, ws *lang.Workspace) *pathIndex {
	roots := map[string]bool{"": true}
	if ws != nil {
		for _, p := range ws.Packages {
			roots[p.SrcRoot] = true
		}
	}
	pi := &pathIndex{dirNames: map[string]bool{}, modules: map[string][]moduleFile{}}
	for r := range roots {
		pi.roots = append(pi.roots, r)
	}
	sort.Strings(pi.roots)
	for path, i := range files {
		parts := strings.Split(path, "/")
		file := parts[len(parts)-1]
		for _, d := range parts[:len(parts)-1] {
			pi.dirNames[d] = true
		}
		if module, ok := strings.CutSuffix(file, ".py"); ok {
			pi.modules[module] = append(pi.modules[module], moduleFile{path, i})
		}
	}
	return pi
}

// resolve resolves `pkg.mod`, `.mod` and `..mod` against the files of the workspace.
func resolve(from, spec string, files map[string]int, pi *pathIndex) lang.Resolution {
	tryModule := func(base string) (int, bool) {
		base = strings.Trim(base, "/")
		for _, c := range []string{base + ".py", base + "/__init__.py"} {
			if i, ok := files[c]; ok {
				return i, true
			}
		}
		return 0, false
	}
	file := func(i int) lang.Resolution { return lang.Resolution{Kind: lang.ToFile, File: i} }
	unresolved := lang.Resolution{Kind: lang.Unresolved}
	if strings.HasPrefix(spec, ".") {
		dots := len(spec) - len(strings.TrimLeft(spec, "."))
		dir := strings.Split(from, "/")
		dir = dir[:len(dir)-1]
		for k := 1; k < dots && len(dir) > 0; k++ {
			dir = dir[:len(dir)-1]
		}
		rest := strings.ReplaceAll(spec[dots:], ".", "/")
		base := strings.Join(dir, "/")
		if rest != "" {
			base += "/" + rest
		}
		if i, ok := tryModule(base); ok {
			return file(i)
		}
		return unresolved
	}
	path := strings.ReplaceAll(spec, ".", "/")
	for _, root := range pi.roots {
		base := path
		if root != "" {
			base = root + "/" + path
		}
		if i, ok := tryModule(base); ok {
			return file(i)
		}
	}
	segments := strings.Split(spec, ".")
	// A script's own folder is first on `sys.path`: a module beside the importing file is the
	// workspace's, whatever the package roots are. A module compiled into the interpreter is
	// found before any path is searched, so a sibling `sys.py` never answers `import sys`.
	if !builtIn[segments[0]] {
		if k := strings.LastIndex(from, "/"); k >= 0 {
			dir := from[:k]
			if !inPackage(dir, files) {
				if i, ok := tryModule(dir + "/" + path); ok {
					return file(i)
				}
			}
		}
	}
	for k := len(segments); k >= 2; k-- {
		name := strings.Join(segments[:k], ".")
		if _, ok := lookup(name); ok {
			return lang.Resolution{Kind: lang.ToExternal, Name: name}
		}
	}
	top := segments[0]
	switch {
	case stdlib[top]:
		return lang.Resolution{Kind: lang.ToPlatform}
	case hasFolder(top, files, pi):
		// A local package imported by a shorter path than its files: still local.
		return unresolved
	}
	if r, ok := moduleElsewhere(top, files, pi); ok {
		// A module in a folder the code puts on `sys.path` itself.
		return r
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: strings.ReplaceAll(strings.ToLower(top), "_", "-")}
}

func inPackage(dir string, files map[string]int) bool {
	_, ok := files[dir+"/__init__.py"]
	return ok
}

// moduleElsewhere is the workspace's own `<top>.py` in some other folder, for an import no root
// and no sibling answered: the file when there is one, unresolved when several share the name.
// A name the table knows stays the library.
func moduleElsewhere(top string, files map[string]int, pi *pathIndex) (lang.Resolution, bool) {
	if _, ok := lookup(top); ok {
		return lang.Resolution{}, false
	}
	outsideAPackage := func(path string) bool {
		k := strings.LastIndex(path, "/")
		return !(k >= 0 && inPackage(path[:k], files))
	}
	var found []int
	if strings.Contains(top, "/") {
		// Not a module name, so not in the table by name: the scan the table replaces.
		file := top + ".py"
		nested := "/" + file
		for path, i := range files {
			if (path == file || strings.HasSuffix(path, nested)) && outsideAPackage(path) {
				found = append(found, i)
			}
		}
	} else {
		for _, m := range pi.modules[top] {
			if outsideAPackage(m.path) {
				found = append(found, m.i)
			}
		}
	}
	// One file is the module, several make it ambiguous.
	switch len(found) {
	case 0:
		return lang.Resolution{}, false
	case 1:
		return lang.Resolution{Kind: lang.ToFile, File: found[0]}, true
	}
	return lang.Resolution{Kind: lang.Unresolved}, true
}

// hasFolder reports whether some path of the workspace has a folder called `top`: a local
// package imported by a shorter path than its files.
func hasFolder(top string, files map[string]int, pi *pathIndex) bool {
	if top == "" || strings.Contains(top, "/") {
		for p := range files {
			if strings.HasPrefix(p, top+"/") || strings.Contains(p, "/"+top+"/") {
				return true
			}
		}
		return false
	}
	return pi.dirNames[top]
}
