package ts

import (
	"strings"
	"sync"

	"github.com/boracomet/go-anything/internal/lang"
)

// resolver answers `Resolve` for one run: the tsconfig aliases are read once per folder.
type resolver struct {
	root    string
	mu      sync.Mutex
	aliases map[string]PathAliases
	names   map[string]bool
}

// resolveRelative resolves `./x`, `../x.js` and folder imports the way TS bundler resolution does.
func resolveRelative(from, spec string, index map[string]int) (int, bool) {
	dir := lang.Dir(from)
	base, ok := lang.Normalize(lang.Join(dir, spec))
	if !ok {
		return 0, false
	}
	return resolveBase(base, index)
}

var jsToTS = [][2]string{
	{".js", ".ts"}, {".js", ".tsx"}, {".jsx", ".tsx"}, {".mjs", ".mts"}, {".cjs", ".cts"},
}

var resolveExts = []string{"ts", "tsx", "mts", "cts", "js", "jsx", "mjs", "cjs", "vue", "svelte", "astro"}

// resolveBase resolves a root-relative import target with the extensions and index files
// bundlers try.
func resolveBase(base string, index map[string]int) (int, bool) {
	candidates := []string{base}
	for _, p := range jsToTS {
		if stem, ok := strings.CutSuffix(base, p[0]); ok {
			candidates = append(candidates, stem+p[1])
		}
	}
	for _, e := range resolveExts {
		candidates = append(candidates, base+"."+e)
	}
	for _, e := range resolveExts {
		candidates = append(candidates, base+"/index."+e)
	}
	for _, c := range candidates {
		if i, ok := index[c]; ok {
			return i, true
		}
	}
	return 0, false
}

func (r *resolver) aliasesFor(dir string) PathAliases {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.aliases[dir]; ok {
		return a
	}
	a := NearestAliases(r.root, dir)
	r.aliases[dir] = a
	return a
}

// resolve reproduces `analyze`'s classification of an import specifier.
func (r *resolver) resolve(from, spec string, ix *lang.Index) lang.Resolution {
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") || spec == "." || spec == ".." {
		if i, ok := resolveRelative(from, spec, ix.Files); ok {
			return lang.Resolution{Kind: lang.ToFile, File: i}
		}
		return lang.Resolution{Kind: lang.Unresolved}
	}
	if _, ok := PlatformOf(spec); ok {
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	// tsconfig `paths` (`~/utils`, `@/lib`), from the tsconfig nearest the importing file.
	aliases := r.aliasesFor(lang.Dir(from))
	for _, base := range aliases.Candidates(spec) {
		if i, ok := resolveBase(base, ix.Files); ok {
			return lang.Resolution{Kind: lang.ToFile, File: i}
		}
	}
	if strings.HasPrefix(spec, "#") || strings.HasPrefix(spec, "~") || strings.HasPrefix(spec, "@/") || strings.Contains(spec, ":") {
		return lang.Resolution{Kind: lang.Unresolved}
	}
	name := PackageName(spec)
	for _, p := range ix.Workspace.Packages {
		if p.Name == name {
			return lang.Resolution{Kind: lang.ToWorkspacePackage, Name: name}
		}
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: name}
}
