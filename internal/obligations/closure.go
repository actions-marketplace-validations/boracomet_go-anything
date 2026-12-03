package obligations

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/ts"
)

// The closure of imports: the files that discovery skips (`database.config.ts`, a `testing`
// subpackage) but that an inventoried file imports by a literal specifier. The registry reads
// them like the others; a file that nothing imports stays outside the registry.
//
// An import that cannot be followed and could still name code of the repository (an alias that
// does not resolve, a package that nobody declares) becomes a site: the registry does not
// conclude that there is nothing behind it.

// neverRead are the folders that no read opens.
var neverRead = []string{".git", "node_modules"}

// tsSources are the code extensions that a TS closure reads (UI files and types alone are not
// among them).
var tsSources = []string{"ts", "mts", "cts", "js", "mjs", "cjs"}

// tsUI are the extensions of UI files, which the closure does not read.
var tsUI = []string{"tsx", "jsx", "vue", "svelte", "astro"}

// native are the extensions of a file that Node loads as native code: no reader opens it.
var native = []string{"node", "wasm"}

type followKind int

const (
	// followFile is a file of the repository, to read.
	followFile followKind = iota
	// followIgnored: nothing to read: a built-in module, a declared package, a data file (JSON,
	// CSS...) or a types-only import.
	followIgnored
	// followUnfollowed: code of the repository may hide behind it; the reason is the site.
	followUnfollowed
)

type followed struct {
	Kind   followKind
	Target string // the file, for followFile
	Reason string // for followUnfollowed
}

// resolver knows what is needed about the repository to follow an import.
type resolver struct {
	root string
	lang core.Lang
	// skipsDir says whether the language's discovery skips a folder by name.
	skipsDir func(dir string) bool
	// bases are the roots where an absolute Python import is looked up.
	bases []string
	// declared are the package names that the repository's `package.json` files declare or are.
	declared map[string]bool
	// workspace are the names of the repository's own packages.
	workspace map[string]bool
	// hasDependencies: at least one `package.json` of the repository declares a dependency.
	hasDependencies bool
	aliases         map[string]ts.PathAliases
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// skipped: the path goes through a folder that reading does not open: one that nothing reads, or
// one the language's discovery skips.
func (r *resolver) skipped(p string) bool {
	parts := strings.Split(p, "/")
	for n := 1; n < len(parts); n++ {
		if contains(neverRead, parts[n-1]) || r.skipsDir(strings.Join(parts[:n], "/")) {
			return true
		}
	}
	return false
}

func extOf(p string) string {
	name := path.Base(p)
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return ""
}

func (r *resolver) isFile(rel string) bool {
	info, err := os.Stat(filepath.Join(r.root, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular()
}

func (r *resolver) isDir(rel string) bool {
	info, err := os.Stat(filepath.Join(r.root, filepath.FromSlash(rel)))
	return err == nil && info.IsDir()
}

// readable: a real file of the right language, outside the skipped folders.
func (r *resolver) readable(p string) bool {
	if r.skipped(p) {
		return false
	}
	name := path.Base(p)
	ext := extOf(p)
	right := false
	switch r.lang {
	case core.LangTS:
		right = contains(tsSources, ext) && !strings.Contains(name, ".d.")
	case core.LangPython:
		right = ext == "py"
	}
	return right && r.isFile(p)
}

func (r *resolver) firstReadable(candidates []string) (string, bool) {
	for _, c := range candidates {
		if r.readable(c) {
			return c, true
		}
	}
	return "", false
}

// unreadCode is the first candidate that is present and is code but that the closure cannot read:
// kept in a folder that no read opens, or of a form it does not read (`.tsx`, `.jsx`, native
// module `.node`).
func (r *resolver) unreadCode(candidates []string) (string, bool) {
	for _, c := range candidates {
		name, ext := path.Base(c), extOf(c)
		code := false
		switch r.lang {
		case core.LangTS:
			code = (contains(tsSources, ext) || contains(tsUI, ext) || contains(native, ext)) && !strings.Contains(name, ".d.")
		case core.LangPython:
			code = ext == "py"
		}
		if code && !r.readable(c) && r.isFile(c) {
			return c, true
		}
	}
	return "", false
}

func notRead(spec, file string) followed {
	return followed{Kind: followUnfollowed, Reason: fmt.Sprintf("import \"%s\" is not followed: it loads %s, which the scan does not read", spec, file)}
}

func unfollowedSpec(spec string) followed {
	return followed{Kind: followUnfollowed, Reason: fmt.Sprintf("import \"%s\" is not followed: it is neither a relative path, a resolved alias nor a declared package", spec)}
}

// follow follows spec, imported from `from`. typeOnly: the import leaves no trace at run time; it
// is read if it resolves but is never a site.
func (r *resolver) follow(from, spec string, typeOnly bool) followed {
	switch r.lang {
	case core.LangTS:
		return r.followTS(from, spec, typeOnly)
	case core.LangPython:
		return r.followPython(from, spec, typeOnly)
	}
	// The closure follows only TS and Python: the other languages have no import reader.
	return followed{Kind: followIgnored}
}

// owns: the package, imported from `from` by one of specs (those of the file that name it; the
// bare name by default), is code of the repository: a workspace package, a `tsconfig` alias that
// leads to a file that is read, a Python module or package present under the search roots.
func (r *resolver) owns(from, pkg string, specs []string) bool {
	tried := specs
	if len(tried) == 0 {
		tried = []string{pkg}
	}
	switch r.lang {
	case core.LangTS:
		if r.workspace[pkg] {
			return true
		}
		for _, s := range tried {
			if r.follow(from, s, false).Kind == followFile {
				return true
			}
		}
	case core.LangPython:
		for _, s := range tried {
			if r.follow(from, s, false).Kind == followFile || r.namespacePackage(from, s) {
				return true
			}
		}
	}
	return false
}

// namespacePackage: a folder of the repository without `__init__.py` holds the top-level module of
// spec (PEP 420).
func (r *resolver) namespacePackage(from, spec string) bool {
	top := strings.SplitN(spec, ".", 2)[0]
	if top == "" {
		return false
	}
	beside := ""
	if i := strings.LastIndex(from, "/"); i >= 0 {
		beside = from[:i]
	}
	for _, base := range append(append([]string(nil), r.bases...), beside) {
		dir := top
		if base != "" {
			dir = base + "/" + top
		}
		if !r.skipped(dir+"/x") && r.isDir(dir) {
			return true
		}
	}
	return false
}

func (r *resolver) followPython(from, spec string, typeOnly bool) followed {
	candidates := pythonModules(from, spec, r.bases)
	if f, ok := r.firstReadable(candidates); ok {
		return followed{Kind: followFile, Target: f}
	}
	if typeOnly {
		return followed{Kind: followIgnored}
	}
	if hidden, ok := r.unreadCode(candidates); ok {
		return notRead(spec, hidden)
	}
	// An absolute import with no file under the search roots is an installed package; the surface
	// detectors classify it (Surface.UnknownPackages).
	if !strings.HasPrefix(spec, ".") {
		return followed{Kind: followIgnored}
	}
	// A relative import names the repository. With no `.py` file, what is left is the folder of a
	// namespace package, or nothing readable: a compiled module, one generated at build time, or
	// a broken import. Nothing then proves that there is no surface behind it.
	for _, c := range candidates {
		if !strings.HasSuffix(c, "__init__.py") {
			continue
		}
		dir := strings.TrimSuffix(strings.TrimSuffix(c, "__init__.py"), "/")
		if r.isDir(dir) {
			if r.skipped(dir + "/x") {
				return notRead(spec, dir)
			}
			return followed{Kind: followIgnored}
		}
	}
	return followed{Kind: followUnfollowed, Reason: fmt.Sprintf("import \"%s\" is not followed: no file of the repository backs it (a compiled or generated module?)", spec)}
}

func (r *resolver) followTS(from, spec string, typeOnly bool) followed {
	if isRelative(spec) {
		candidates := tsCandidates(from, spec)
		if f, ok := r.firstReadable(candidates); ok {
			return followed{Kind: followFile, Target: f}
		}
		if typeOnly {
			return followed{Kind: followIgnored}
		}
		if hidden, ok := r.unreadCode(candidates); ok {
			return notRead(spec, hidden)
		}
		// A file that is present and is not code (JSON, CSS, text) is data: the code that reads
		// it is read. A declarations file alone (`x.d.ts`) holds only types, which compilation
		// erases along with the import.
		for _, c := range candidates {
			if r.isFile(c) {
				return followed{Kind: followIgnored}
			}
			if stem := strings.TrimSuffix(c, ".ts"); stem != c && !strings.HasSuffix(stem, ".d") && r.isFile(stem+".d.ts") {
				return followed{Kind: followIgnored}
			}
		}
		// No file: a module generated at build time, or a broken import.
		return followed{Kind: followUnfollowed, Reason: fmt.Sprintf("import \"%s\" is not followed: no file of the repository backs it (a generated file?)", spec)}
	}
	if _, ok := ts.PlatformOf(spec); ok {
		return followed{Kind: followIgnored}
	}
	if found, isAlias := r.alias(from, spec); isAlias {
		switch {
		case found != "":
			return followed{Kind: followFile, Target: found}
		case typeOnly:
			return followed{Kind: followIgnored}
		}
		return unfollowedSpec(spec)
	}
	if typeOnly || r.declared[ts.PackageName(spec)] {
		return followed{Kind: followIgnored}
	}
	// A bundler alias is written like a package; only those written in a way that no package has
	// (`#x`, `~/x`, `@/x`) are recognised without the manifest. A repository where no manifest
	// declares a dependency says nothing about packages: a bare name is ignored there rather
	// than making a site of every import (`commander`, `express`...).
	aliasShaped := strings.HasPrefix(spec, "#") || strings.HasPrefix(spec, "~") || strings.HasPrefix(spec, "@/")
	if aliasShaped || r.hasDependencies {
		return unfollowedSpec(spec)
	}
	return followed{Kind: followIgnored}
}

// alias: found is the readable file spec names when it is an alias of the nearest tsconfig.json;
// isAlias is false when spec is not one.
func (r *resolver) alias(from, spec string) (found string, isAlias bool) {
	dir := ""
	if i := strings.LastIndex(from, "/"); i >= 0 {
		dir = from[:i]
	}
	a, ok := r.aliases[dir]
	if !ok {
		a = ts.NearestAliases(r.root, dir)
		r.aliases[dir] = a
	}
	bases := a.Candidates(spec)
	if len(bases) == 0 {
		return "", false
	}
	for _, b := range bases {
		if n, ok := normalize(b); ok {
			if f, ok := r.firstReadable(tsExpand(n)); ok {
				return f, true
			}
		}
	}
	return "", true
}

// pythonModules are the files that a Python import may name, from most to least likely. A
// relative import (`.x`, `..a.b`) starts from the file's folder; an absolute import is looked up
// under each root of bases and beside the file.
func pythonModules(from, module string, bases []string) []string {
	dots := len(module) - len(strings.TrimLeft(module, "."))
	rest := strings.ReplaceAll(module[dots:], ".", "/")
	dir := strings.Split(from, "/")
	dir = dir[:len(dir)-1]
	join := func(base, tail string) string {
		switch {
		case tail == "":
			return base
		case base == "":
			return tail
		}
		return base + "/" + tail
	}
	var targets []string
	switch {
	case dots > 0:
		for i := 1; i < dots; i++ {
			if len(dir) == 0 {
				return nil
			}
			dir = dir[:len(dir)-1]
		}
		targets = []string{join(strings.Join(dir, "/"), rest)}
	case rest == "":
		return nil
	default:
		beside := strings.Join(dir, "/")
		for _, base := range append(append([]string(nil), bases...), beside) {
			targets = append(targets, join(base, rest))
		}
	}
	var out []string
	for _, t := range targets {
		init := t + "/__init__.py"
		if t == "" {
			init = "__init__.py"
		}
		// `from . import x` (nothing after the dots) names the package, not a module of the same
		// name.
		if rest != "" {
			out = append(out, t+".py")
		}
		out = append(out, init)
	}
	seen := map[string]bool{}
	var uniq []string
	for _, c := range out {
		if !seen[c] {
			seen[c] = true
			uniq = append(uniq, c)
		}
	}
	return uniq
}

// packageRoots are the folders in which an absolute Python import names a package of the
// repository: the parent of each top-level package (a folder with `__init__.py` whose parent has
// none).
func (r *resolver) packageRoots(files []string) []string {
	withInit := map[string]bool{}
	for _, f := range files {
		if d, ok := strings.CutSuffix(f, "/__init__.py"); ok {
			withInit[d] = true
		}
	}
	set := map[string]bool{}
	for dir := range withInit {
		if r.skipped(dir + "/__init__.py") {
			continue
		}
		parent := ""
		if i := strings.LastIndex(dir, "/"); i >= 0 {
			parent = dir[:i]
		}
		if !withInit[parent] {
			set[parent] = true
		}
	}
	var out []string
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
