package obligations

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

// The places in the repository that reading the source files does not cover, and that may still
// hold surface: UI files, files of another language, folders skipped by name under a source
// folder, links that are not followed, Cython files.

// gap is a place that is not covered, and the families it may hide.
type gap struct {
	Families []Family
	Site     string
	Reason   string
}

func allFamilies() []Family { return append([]Family(nil), Families...) }

func example(files []string) string {
	shown := files
	if len(shown) > 3 {
		shown = shown[:3]
	}
	more := len(files) - len(shown)
	if more > 0 {
		return fmt.Sprintf("%s, and %d more", strings.Join(shown, ", "), more)
	}
	return strings.Join(shown, ", ")
}

// codeExts are the code extensions that a `package.json` target reads.
var codeExts = []string{"js", "mjs", "cjs", "ts", "mts", "cts", "jsx", "tsx"}

// repoFiles is what the walk of the repository meets, relative to the root, sorted.
type repoFiles struct {
	// Files are the real files, outside folders that nothing reads.
	Files []string
	// DirLinks are the folders that are symlinks: the walk does not follow them.
	DirLinks []string
	// FileLinks are the files that are symlinks: discovery does not list them.
	FileLinks []string
}

// walkRepo lists all the files of the repository, outside folders that nothing reads, and the
// symlinks. Hidden entries, the port modules and the `go/` folder of a repository go-anything works
// in are not part of the original.
func walkRepo(root string, l core.Lang, skipsDir func(string) bool) repoFiles {
	var out repoFiles
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			switch {
			case contains(neverRead, name):
				return filepath.SkipDir
			case name == "target" && (l != core.LangTS || skipsDir(rel)):
				return filepath.SkipDir
			case rel == core.GoDir:
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, core.ManifestFile)); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			info, err := os.Stat(p)
			switch {
			case err != nil:
			case info.IsDir():
				out.DirLinks = append(out.DirLinks, rel)
			case info.Mode().IsRegular():
				out.FileLinks = append(out.FileLinks, rel)
			}
		case d.Type().IsRegular():
			out.Files = append(out.Files, rel)
		}
		return nil
	})
	sort.Strings(out.Files)
	sort.Strings(out.DirLinks)
	sort.Strings(out.FileLinks)
	return out
}

// manifests declare commands for the code next to them, so an include pattern for that code need not
// name them.
var manifests = []string{"pyproject.toml", "setup.cfg", "setup.py"}

// within keeps what a scope holds; links to folders are judged like code.
func (rf repoFiles) within(holds func(file string, code bool) bool) repoFiles {
	keep := func(files []string) []string {
		var out []string
		for _, f := range files {
			if holds(f, !contains(manifests, path.Base(f))) {
				out = append(out, f)
			}
		}
		return out
	}
	return repoFiles{Files: keep(rf.Files), DirLinks: keep(rf.DirLinks), FileLinks: keep(rf.FileLinks)}
}

// langExtensions says which language an extension belongs to, for the files of another language.
var langExtensions = []struct {
	lang core.Lang
	exts []string
}{
	{core.LangPython, []string{"py"}},
	{core.LangTS, []string{"ts", "tsx", "mts", "cts", "js", "jsx", "mjs", "cjs"}},
	{core.LangRuby, []string{"rb"}},
	{core.LangJava, []string{"java"}},
	{core.LangC, []string{"c"}},
	{core.LangPHP, []string{"php"}},
	{core.LangCSharp, []string{"cs"}},
	{core.LangKotlin, []string{"kt", "kts"}},
	{core.LangPowerShell, []string{"ps1", "psm1"}},
	{core.LangSwift, []string{"swift"}},
	{core.LangRust, []string{"rs"}},
}

func extensionsOf(l core.Lang) []string {
	for _, x := range langExtensions {
		if x.lang == l {
			return x.exts
		}
	}
	return nil
}

// gapFinder is what the gap readers need to know.
type gapFinder struct {
	root      string
	lang      core.Lang
	skipsDir  func(string) bool
	workspace *lang.Workspace
	sources   map[string]bool
	read      map[string]bool
}

// skippedPrefix is the first folder of the path that the language's discovery skips by name.
func (g *gapFinder) skippedPrefix(p string) (string, bool) {
	parts := strings.Split(p, "/")
	for n := 1; n < len(parts); n++ {
		dir := strings.Join(parts[:n], "/")
		if g.skipsDir(dir) {
			return dir, true
		}
	}
	return "", false
}

func (g *gapFinder) find(rf repoFiles) []gap {
	var gaps []gap
	gaps = append(gaps, g.uiFiles()...)
	gaps = append(gaps, g.otherLanguages(rf.Files)...)
	gaps = append(gaps, g.skippedDirs(rf.Files)...)
	gaps = append(gaps, g.symlinkedDirs(rf.DirLinks)...)
	gaps = append(gaps, g.symlinkedFiles(rf.FileLinks)...)
	gaps = append(gaps, g.cythonFiles(rf.Files)...)
	return gaps
}

func (g *gapFinder) uiFiles() []gap {
	var ui []string
	for _, f := range g.workspace.Files {
		if f.Kind == lang.UI {
			ui = append(ui, f.Path)
		}
	}
	if len(ui) == 0 {
		return nil
	}
	return []gap{{allFamilies(), ui[0] + ":1", fmt.Sprintf("%d UI file(s) are not read and may export, read the environment or throw (%s)", len(ui), example(ui))}}
}

// symlinkedDirs: the folders that are symlinks under an inventoried folder: the walk does not
// follow them.
func (g *gapFinder) symlinkedDirs(links []string) []gap {
	underSource := func(dir string) bool {
		i := strings.LastIndex(dir, "/")
		if i < 0 {
			return len(g.sources) > 0
		}
		prefix := dir[:i+1]
		for s := range g.sources {
			if strings.HasPrefix(s, prefix) {
				return true
			}
		}
		return false
	}
	var hidden []string
	for _, l := range links {
		if underSource(l) {
			hidden = append(hidden, l)
		}
	}
	if len(hidden) == 0 {
		return nil
	}
	return []gap{{allFamilies(), hidden[0] + ":1", fmt.Sprintf("%d symlinked director(y/ies) are not followed (%s)", len(hidden), example(hidden))}}
}

// symlinkedFiles: the code files that are symlinks: discovery lists only real files, so a link is
// read only if an import names it. A link that nothing read hides every family.
func (g *gapFinder) symlinkedFiles(links []string) []gap {
	var unread []string
	for _, l := range links {
		if g.read[l] {
			continue
		}
		if _, skipped := g.skippedPrefix(l); skipped {
			continue
		}
		ext := extOf(l)
		code := contains(codeExts, ext)
		for _, x := range langExtensions {
			code = code || contains(x.exts, ext)
		}
		if code {
			unread = append(unread, l)
		}
	}
	if len(unread) == 0 {
		return nil
	}
	return []gap{{allFamilies(), unread[0] + ":1", fmt.Sprintf("%d symlinked file(s) are not read (%s)", len(unread), example(unread))}}
}

// cythonFiles: the `.pyx` files: no reader reads them.
func (g *gapFinder) cythonFiles(files []string) []gap {
	var pyx []string
	for _, f := range files {
		if extOf(f) == "pyx" {
			if _, skipped := g.skippedPrefix(f); !skipped {
				pyx = append(pyx, f)
			}
		}
	}
	if len(pyx) == 0 {
		return nil
	}
	return []gap{{allFamilies(), pyx[0] + ":1", fmt.Sprintf("%d .pyx file(s) are not read (%s)", len(pyx), example(pyx))}}
}

func (g *gapFinder) otherLanguages(files []string) []gap {
	per := map[core.Lang][]string{}
	for _, p := range files {
		if _, skipped := g.skippedPrefix(p); skipped {
			continue
		}
		ext := extOf(p)
		for _, x := range langExtensions {
			if x.lang != g.lang && contains(x.exts, ext) {
				per[x.lang] = append(per[x.lang], p)
				break
			}
		}
	}
	var names []core.Lang
	for l := range per {
		names = append(names, l)
	}
	sort.Slice(names, func(i, j int) bool { return names[i].DisplayName() < names[j].DisplayName() })
	var gaps []gap
	for _, l := range names {
		paths := per[l]
		gaps = append(gaps, gap{allFamilies(), paths[0] + ":1", fmt.Sprintf("%d %s file(s) are not read by the %s scan (%s)", len(paths), l.DisplayName(), g.lang.DisplayName(), example(paths))})
	}
	return gaps
}

func (g *gapFinder) skippedDirs(files []string) []gap {
	exts := extensionsOf(g.lang)
	per := map[string][]string{}
	for _, p := range files {
		dir, skipped := g.skippedPrefix(p)
		if !skipped || strings.HasSuffix(p, ".d.ts") || !contains(exts, extOf(p)) {
			continue
		}
		per[dir] = append(per[dir], p)
	}
	holdsSource := func(parent string) bool {
		for s := range g.sources {
			d := ""
			if i := strings.LastIndex(s, "/"); i >= 0 {
				d = s[:i]
			}
			if d == parent {
				return true
			}
		}
		return false
	}
	underSrcRoot := func(parent string) bool {
		for _, p := range g.workspace.Packages {
			if p.SrcRoot != "" && (parent == p.SrcRoot || strings.HasPrefix(parent, p.SrcRoot+"/")) {
				return true
			}
		}
		return false
	}
	var dirs []string
	for d := range per {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	var gaps []gap
	for _, dir := range dirs {
		i := strings.LastIndex(dir, "/")
		if i < 0 {
			continue
		}
		parent, name := dir[:i], dir[i+1:]
		if !(holdsSource(parent) || underSrcRoot(parent)) {
			continue
		}
		if ignoresItsFiles(g.root, dir) {
			// The folder's own .gitignore ignores everything in it: files a tool generates
			// (Laravel's bootstrap/cache), not source.
			continue
		}
		paths := per[dir]
		gaps = append(gaps, gap{allFamilies(), paths[0] + ":1", fmt.Sprintf("`%s` is skipped by name but sits inside the source directory `%s` and holds %d file(s) (%s)", name, parent, len(paths), example(paths))})
	}
	return gaps
}

// ignoresItsFiles: the folder's own .gitignore has a `*` line.
func ignoresItsFiles(root, dir string) bool {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), ".gitignore"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "*" {
			return true
		}
	}
	return false
}

// declaresBin: a `package.json` of the workspace declares an executable (`bin`).
func declaresBin(root string, ws *lang.Workspace) bool {
	for _, p := range ws.Packages {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path.Join(p.Dir, "package.json"))))
		if err != nil {
			continue
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(data, &m) == nil {
			if bin, ok := m["bin"]; ok && string(bin) != "null" {
				return true
			}
		}
	}
	return false
}
