package obligations

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/walk"
)

// slugLength is the maximum length, in characters, of the "statement" part of an error id.
const slugLength = 60

// shownUnresolved is the number of unenumerated sites shown in the text; the JSON lists them all.
const shownUnresolved = 50

// Options changes what Build does.
type Options struct {
	// Lang forces the source language; it is detected from the repository when empty.
	Lang core.Lang
	// Scope limits the registry to part of the repository; when it asks for nothing, SourceFile's
	// does.
	Scope analyze.Scope
}

// draft is an obligation with its place in the sources, to sort it and remove duplicates.
type draft struct {
	file string
	line int
	o    Obligation
}

// site is an unenumerated site, with its place as numbers to sort it in line order.
type site struct {
	family Family
	file   string
	line   int
	reason string
}

func (s site) less(t site) bool {
	if s.family != t.family {
		return s.family.rank() < t.family.rank()
	}
	if s.file != t.file {
		return s.file < t.file
	}
	if s.line != t.line {
		return s.line < t.line
	}
	return s.reason < t.reason
}

// inventory is what reading the files gathered.
type inventory struct {
	exports []draft
	errors  []draft
	surface []draft
	sites   []site
	// reexports are the relative re-exports without a rename: (file, line, specifier).
	reexports  []reexportAt
	recognised map[recognisedKey]bool
	// pending are the packages that the detectors cannot classify in the file just read.
	pending []UnknownPackage
}

type reexportAt struct {
	file string
	reexport
}

type recognisedKey struct {
	family Family
	name   string
}

// surfaceFamilies are the families that an unknown package may declare or read.
var surfaceFamilies = []Family{Command, Flag, Route, Env}

const unknownPackage = "is not one go-anything knows: it may declare commands, flags or routes, or read the environment"

func unknownPackageReason(pkg string, files int) string {
	if files > 1 {
		return fmt.Sprintf("package %s %s (imported by %d files)", pkg, unknownPackage, files)
	}
	return fmt.Sprintf("package %s %s", pkg, unknownPackage)
}

// depth is what the registry reads of a file.
type depth int

const (
	// whole: everything: exports, error paths and surface. The inventory's files and those that
	// a file already read imports.
	whole depth = iota
	// surfaceOnly: a configuration file that discovery skips by name. What it exports or raises
	// is a tool's configuration, not a function of the application; what it reads from the
	// environment counts.
	surfaceOnly
	// entry: an executable named in SourceFile: its surface and its error paths. Its functions
	// are not exports: nobody calls them from outside the program.
	entry
)

func (inv *inventory) site(f Family, file string, line int, reason string) {
	inv.sites = append(inv.sites, site{f, file, line, reason})
}

func (inv *inventory) siteAll(file string, line int, reason string) {
	for _, f := range Families {
		inv.site(f, file, line, reason)
	}
}

func (inv *inventory) siteAt(d depth, file string, line int, reason string) {
	if d == whole {
		inv.siteAll(file, line, reason)
		return
	}
	if d == entry {
		for _, f := range append(append([]Family(nil), surfaceFamilies...), ErrorPath) {
			inv.site(f, file, line, reason)
		}
		return
	}
	for _, f := range surfaceFamilies {
		inv.site(f, file, line, reason)
	}
}

func exportID(file, name string) string { return "export:" + file + "#" + name }

func errorID(file, owner, statement string) string {
	slug := []rune(statement)
	if len(slug) > slugLength {
		slug = slug[:slugLength]
	}
	return "error:" + file + "#" + owner + ":" + string(slug)
}

// surfaceID is the id of a command, flag, route or variable; "" for the families that do not come
// from a surface detector. A command, flag and route carry the file that declares them, not a
// package: two files may have the same command, and the path does not change when a package is
// added. An environment variable is global.
func surfaceID(f Found, file string) string {
	switch f.Family {
	case Command:
		return "command:" + file + "#" + f.Name
	case Flag:
		if f.Scope != "" {
			return "flag:" + file + "#" + f.Scope + "/" + f.Name
		}
		return "flag:" + file + "#" + f.Name
	case Route:
		return "route:" + file + "#" + f.Name
	case Env:
		return "env:" + f.Name
	}
	return ""
}

func mkDraft(f Family, id, name, file string, line int, unit string, detail *string) draft {
	o := Obligation{ID: id, Family: f, Name: name, Site: fmt.Sprintf("%s:%d", file, line), Detail: detail}
	if unit != "" {
		u := unit
		o.Unit = &u
	}
	return draft{file: file, line: line, o: o}
}

func sortDrafts(ds []draft) {
	sort.SliceStable(ds, func(i, j int) bool {
		if ds[i].file != ds[j].file {
			return ds[i].file < ds[j].file
		}
		return ds[i].line < ds[j].line
	})
}

// dedupe keeps one obligation per id: the first in source order.
func dedupe(ds []draft) []draft {
	sortDrafts(ds)
	seen := map[string]bool{}
	var out []draft
	for _, d := range ds {
		if !seen[d.o.ID] {
			seen[d.o.ID] = true
			out = append(out, d)
		}
	}
	return out
}

// dedupeSurface: an environment variable has a single id (the first read in source order is its
// site); the others merge only when it is the same declaration of the same file (same id, same
// line). Two distinct declarations with the same name in one file stay two obligations, `~2`,
// `~3`...
func dedupeSurface(ds []draft) []draft {
	sortDrafts(ds)
	env := map[string]bool{}
	declared := map[string]bool{}
	var out []draft
	for _, d := range ds {
		if d.o.Family == Env {
			if env[d.o.ID] {
				continue
			}
			env[d.o.ID] = true
		} else {
			key := fmt.Sprintf("%s\x00%d", d.o.ID, d.line)
			if declared[key] {
				continue
			}
			declared[key] = true
		}
		out = append(out, d)
	}
	return disambiguate(out)
}

// disambiguate makes the ids unique by suffixing the later ones `~2`, `~3`..., in source order.
// Two identical statements of one function are two obligations.
func disambiguate(ds []draft) []draft {
	sortDrafts(ds)
	seen := map[string]int{}
	for i := range ds {
		seen[ds[i].o.ID]++
		if n := seen[ds[i].o.ID]; n > 1 {
			ds[i].o.ID = fmt.Sprintf("%s~%d", ds[i].o.ID, n)
		}
	}
	return ds
}

// app is what is known about the application when deciding whether its families are complete.
type app struct {
	lang      core.Lang
	shape     string
	detectors []Detector
	hasCLI    bool
	hasServer bool
}

// Build reads the repository at root and returns its registry.
func Build(root string, opts Options) (*Ledger, error) {
	root, err := walk.ResolveRoot(root)
	if err != nil {
		return nil, fmt.Errorf("listing the obligations: %w", err)
	}
	declaredSource, err := ReadSource(root)
	if err != nil {
		return nil, err
	}
	if opts.Lang == "" {
		opts.Lang = declaredSource.Lang
	}
	if !opts.Scope.Active() {
		opts.Scope = declaredSource.Scope
	}
	// An original whose only code is an entry the walk does not see (ignored, or with no
	// extension a plugin recognizes) has no source file for `analyze` to find.
	report, err := analyze.Run(root, analyze.Options{Lang: opts.Lang, WholeApp: true, AllowNoFiles: len(declaredSource.Entries) > 0, Scope: opts.Scope})
	if err != nil {
		return nil, err
	}
	l := report.Language
	plugin, err := core.PluginFor(l)
	if err != nil {
		return nil, err
	}
	an, ok := plugin.(lang.Analyzer)
	if !ok {
		return nil, fmt.Errorf("source language %s: %w", l.DisplayName(), core.ErrNotImplemented)
	}
	units := map[string]string{}
	for _, u := range report.Units {
		for _, f := range u.Files {
			units[f] = u.ID
		}
	}
	every, err := an.Discover(root)
	if err != nil {
		return nil, err
	}
	// The registry starts from what the scope holds. A file it leaves out is still read when one
	// that is read imports it, and its package is still the repository's own, not a foreign one.
	ws, holds := every, func(string, bool) bool { return true }
	if opts.Scope.Active() {
		if ws, _, err = opts.Scope.Narrow(every); err != nil {
			return nil, err
		}
		if holds, err = opts.Scope.Holds(every, ws); err != nil {
			return nil, err
		}
	}
	var sources []string
	for _, f := range ws.Files {
		if f.Kind == lang.Source {
			sources = append(sources, f.Path)
		}
	}
	sort.Strings(sources)
	sources = uniq(sources)
	inventoried := map[string]bool{}
	known := map[string]bool{}
	for _, s := range sources {
		inventoried[s] = true
	}
	for _, f := range ws.Files {
		known[f.Path] = true
	}
	skipsDir := func(dir string) bool { return an.SkipsDir(root, dir) }
	rf := walkRepo(root, l, skipsDir)

	// The package names of the repository: a folder that contains an `__init__.py`.
	own := map[string]bool{}
	for _, f := range every.Files {
		if dir, ok := strings.CutSuffix(f.Path, "/__init__.py"); ok {
			own[path.Base(dir)] = true
		}
	}
	res := &resolver{root: root, lang: l, skipsDir: skipsDir, declared: map[string]bool{}, workspace: map[string]bool{}, aliases: map[string]ts.PathAliases{}}
	baseSet := map[string]bool{"": true}
	for _, p := range every.Packages {
		baseSet[p.SrcRoot] = true
		res.declared[p.Name] = true
		res.workspace[p.Name] = true
		for _, d := range append(append([]string(nil), p.Deps...), p.DevDeps...) {
			res.declared[d] = true
		}
		if len(p.Deps) > 0 || len(p.DevDeps) > 0 {
			res.hasDependencies = true
		}
	}
	if l == core.LangPython {
		for _, b := range res.packageRoots(rf.Files) {
			baseSet[b] = true
		}
	}
	for b := range baseSet {
		res.bases = append(res.bases, b)
	}
	sort.Strings(res.bases)
	rf = rf.within(holds)

	var declared []DeclaredEntry
	if report.WholeApp != nil {
		for _, e := range report.WholeApp.EntryPoints {
			d := DeclaredEntry{Path: e.Path, Evidence: e.Evidence}
			if e.Name != nil {
				d.Name = *e.Name
			}
			declared = append(declared, d)
		}
	}
	// The scripts and commands that the manifests declare, and the scripts with a shebang.
	entries := entriesOf(l, root, ws, rf.Files, declared)
	entries.Files = slices.DeleteFunc(entries.Files, func(f string) bool { return !holds(f, true) })

	detectors := DetectorsFor(l)
	inv := &inventory{recognised: map[recognisedKey]bool{}}
	rd := &reader{root: root, realRoot: realPath(root), lang: l, an: an, detectors: detectors, own: own}

	// The discovery inventory, then the closure of its literal imports: a file that discovery
	// skips (`*.config.ts`, a `testing` subpackage) but that a file already read imports is read
	// too.
	read := map[string]bool{}
	type item struct {
		path string
		d    depth
	}
	var queue []item
	for _, s := range sources {
		read[s] = true
		queue = append(queue, item{s, whole})
	}
	for _, e := range declaredSource.Entries {
		if !read[e] {
			read[e] = true
			known[e] = true
			queue = append(queue, item{e, entry})
			continue
		}
		for i := range queue {
			if queue[i].path == e {
				queue[i].d = entry
			}
		}
	}
	type foreignPkg struct {
		pkg, file string
		line      int
	}
	var foreign []foreignPkg
	unfollowedPkgs := map[string]bool{}
	configsQueued := false
	for {
		if len(queue) == 0 {
			// The configuration files that discovery skips by name and that the closure did not
			// reach: they do run (`next.config.js`), so the surface detectors read them.
			if configsQueued {
				break
			}
			configsQueued = true
			for _, c := range configFiles(l, rf.Files, read, res) {
				read[c] = true
				queue = append(queue, item{c, surfaceOnly})
			}
			for _, script := range entries.Files {
				if !read[script] {
					read[script] = true
					queue = append(queue, item{script, surfaceOnly})
				}
			}
			continue
		}
		it := queue[0]
		queue = queue[1:]
		imports := rd.read(inv, it.path, units[it.path], it.d)
		byPackage := map[string][]string{}
		for _, im := range imports {
			if p, ok := packageOf(l, im.Specifier); ok {
				byPackage[p] = append(byPackage[p], im.Specifier)
			}
		}
		for _, pk := range inv.pending {
			if !res.owns(it.path, pk.Package, byPackage[pk.Package]) {
				foreign = append(foreign, foreignPkg{pk.Package, it.path, pk.Line})
			}
		}
		inv.pending = nil
		for _, im := range imports {
			f := res.follow(it.path, im.Specifier, im.TypeOnly)
			switch f.Kind {
			case followFile:
				if !read[f.Target] {
					read[f.Target] = true
					known[f.Target] = true
					queue = append(queue, item{f.Target, whole})
				}
			case followUnfollowed:
				if p, ok := packageOf(l, im.Specifier); ok {
					unfollowedPkgs[p] = true
				}
				inv.siteAt(it.d, it.path, im.Line, f.Reason)
			}
		}
	}
	// One site per unknown package and per surface family, at the first import in (path, line)
	// order; a package that is already an "is not followed" site is covered.
	sort.Slice(foreign, func(i, j int) bool {
		a, b := foreign[i], foreign[j]
		if a.file != b.file {
			return a.file < b.file
		}
		if a.line != b.line {
			return a.line < b.line
		}
		return a.pkg < b.pkg
	})
	first := map[string]foreignPkg{}
	importers := map[string]map[string]bool{}
	var pkgs []string
	for _, f := range foreign {
		if unfollowedPkgs[f.pkg] {
			continue
		}
		if _, ok := first[f.pkg]; !ok {
			first[f.pkg] = f
			pkgs = append(pkgs, f.pkg)
			importers[f.pkg] = map[string]bool{}
		}
		importers[f.pkg][f.file] = true
	}
	sort.Strings(pkgs)
	for _, p := range pkgs {
		f := first[p]
		for _, fam := range surfaceFamilies {
			inv.site(fam, f.file, f.line, unknownPackageReason(p, len(importers[p])))
		}
	}
	inv.resolveReexports(l, known, res.bases)
	inv.declaredSource(declaredSource)
	gf := &gapFinder{root: root, lang: l, skipsDir: skipsDir, workspace: ws, sources: inventoried, read: read}
	for _, g := range gf.find(rf) {
		file, line := g.Site, 1
		if i := strings.LastIndex(g.Site, ":"); i >= 0 {
			file = g.Site[:i]
			fmt.Sscanf(g.Site[i+1:], "%d", &line)
		}
		for _, f := range g.Families {
			inv.site(f, file, line, g.Reason)
		}
	}
	for _, g := range entries.Gaps {
		file, line := g.Site, 1
		if i := strings.LastIndex(g.Site, ":"); i >= 0 {
			file = g.Site[:i]
			fmt.Sscanf(g.Site[i+1:], "%d", &line)
		}
		for _, f := range g.Families {
			inv.site(f, file, line, g.Reason)
		}
	}
	hasCLI := entries.CLI
	switch l {
	case core.LangTS:
		hasCLI = hasCLI || declaresBin(root, ws)
	case core.LangPython:
		hasCLI = hasCLI || pythonDeclaresCLI(root, rf.Files)
	}
	// The shape and the entry points are what `analyze --whole-app` says; without its report, a
	// manifest that declares an executable makes the shape a CLI.
	shape := "library"
	hasServer := false
	if w := report.WholeApp; w != nil {
		shape = w.Shape
		for _, e := range w.EntryPoints {
			hasCLI = hasCLI || e.Kind == "cli"
			hasServer = hasServer || e.Kind == "server"
		}
	}
	if len(declaredSource.Entries) > 0 {
		hasCLI = true
		if shape == "library" {
			shape = "cli"
		}
	}
	if report.WholeApp == nil && hasCLI {
		shape = "cli"
	}
	ledger := assemble(inv, &app{lang: l, shape: shape, detectors: detectors, hasCLI: hasCLI, hasServer: hasServer})
	ledger.Scope = report.Scope
	return ledger, nil
}

func uniq(in []string) []string {
	var out []string
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// packageOf is the package name of a specifier, as the detectors normalise it (`@scope/pkg` or
// `pkg` in TS, the top-level module in Python); ok is false for a relative import.
func packageOf(l core.Lang, spec string) (string, bool) {
	switch l {
	case core.LangTS:
		if !isRelative(spec) {
			return ts.PackageName(spec), true
		}
	case core.LangPython:
		if !strings.HasPrefix(spec, ".") {
			return strings.SplitN(spec, ".", 2)[0], true
		}
	}
	return "", false
}

// configFiles are the configuration files (`next.config.js`, `vite.config.ts`) that discovery skips
// by name and that nothing read, sorted. Node runs them: they may read the environment.
func configFiles(l core.Lang, files []string, read map[string]bool, r *resolver) []string {
	if l != core.LangTS {
		return nil
	}
	var out []string
	for _, f := range files {
		name := path.Base(f)
		if strings.Contains(name, ".config.") && contains(codeExts, extOf(f)) && !strings.HasSuffix(f, ".d.ts") && !read[f] && !r.skipped(f) {
			out = append(out, f)
		}
	}
	return out
}

// pythonDeclaresCLI: a manifest declares a script or a console entry point, or a package has a
// `__main__.py`.
func pythonDeclaresCLI(root string, files []string) bool {
	for _, f := range files {
		base := path.Base(f)
		if base == "__main__.py" {
			return true
		}
		if base == "pyproject.toml" || base == "setup.cfg" || base == "setup.py" {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
			if err != nil {
				continue
			}
			t := string(data)
			if strings.Contains(t, "[project.scripts]") || strings.Contains(t, "[tool.poetry.scripts]") || strings.Contains(t, "console_scripts") {
				return true
			}
		}
	}
	return false
}

// reader reads the files of the registry.
type reader struct {
	root      string
	realRoot  string
	lang      core.Lang
	an        lang.Analyzer
	detectors []Detector
	own       map[string]bool
}

type importAt struct {
	Specifier string
	TypeOnly  bool
	Line      int
}

const outsideReason = "the file is a link that leaves the repository; it is not read"

// resolvesUnder: the file of the repository is still under the root once its links are resolved. A
// missing file counts as inside: it will not be opened.
func (r *reader) resolvesUnder(p string) bool {
	full, err := filepath.EvalSymlinks(filepath.Join(r.root, filepath.FromSlash(p)))
	if err != nil {
		return true
	}
	rel, err := filepath.Rel(r.realRoot, full)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// read reads a file and returns the specifiers of its imports, for the closure.
func (r *reader) read(inv *inventory, p, unit string, d depth) []importAt {
	// Every file of the registry is opened here: a link that leads outside the repository is not
	// followed, wherever it comes from (an import, a manifest, discovery).
	if !r.resolvesUnder(p) {
		inv.siteAt(d, p, 1, outsideReason)
		return nil
	}
	data, err := os.ReadFile(filepath.Join(r.root, filepath.FromSlash(p)))
	if err != nil {
		inv.siteAt(d, p, 1, "the file could not be read as text")
		return nil
	}
	var facts *fileFacts
	switch r.lang {
	case core.LangTS:
		facts = readTS(p, data)
	case core.LangPython:
		facts = readPython(p, data, r.own)
	default:
		facts = otherFacts(r.an, r.root, p, data)
	}
	if facts.ParseErrors > 0 {
		inv.siteAt(d, p, 1, fmt.Sprintf("%d syntax error(s): what this file offers may be missing", facts.ParseErrors))
	}
	for _, u := range facts.Unreadable {
		inv.siteAt(d, p, u.Line, u.Reason)
	}
	if d != surfaceOnly {
		r.record(inv, p, unit, facts, d == whole)
	}
	if len(r.detectors) > 0 {
		f := &File{Path: p, Source: data, Lang: r.lang}
		for _, det := range r.detectors {
			r.surface(inv, p, unit, det.Detect(f))
		}
		f.close()
	}
	return r.imports(p, string(data))
}

func (r *reader) imports(p, text string) []importAt {
	switch r.lang {
	case core.LangTS, core.LangPython:
	default:
		return nil
	}
	facts := r.an.Scan(p, text)
	if facts == nil {
		return nil
	}
	lines := firstLinesWith(text, facts.Imports)
	var out []importAt
	for i, im := range facts.Imports {
		out = append(out, importAt{im.Specifier, im.TypeOnly, lines[i]})
	}
	return out
}

func firstLinesWith(text string, imports []lang.Import) []int {
	lines := strings.Split(text, "\n")
	out := make([]int, len(imports))
	for i, im := range imports {
		out[i] = 1
		for n, l := range lines {
			if strings.Contains(l, im.Specifier) {
				out[i] = n + 1
				break
			}
		}
	}
	return out
}

// record adds what the file offers; its exports only when exports is true (an executable's
// functions are not called from outside, but their error paths count).
func (r *reader) record(inv *inventory, p, unit string, f *fileFacts, exports bool) {
	if exports {
		for _, n := range f.Named {
			inv.exports = append(inv.exports, mkDraft(Export, exportID(p, n.Name), n.Name, p, n.Line, unit, n.Detail))
		}
		for _, u := range f.Unresolved {
			inv.site(Export, p, u.Line, u.Reason)
		}
	}
	for _, re := range f.RelativeReexports {
		inv.reexports = append(inv.reexports, reexportAt{p, re})
	}
	for _, rs := range f.Raises {
		stmt := rs.Statement
		inv.errors = append(inv.errors, mkDraft(ErrorPath, errorID(p, rs.Owner, stmt), rs.Owner, p, rs.Line, unit, &stmt))
	}
}

func (r *reader) surface(inv *inventory, p, unit string, s Surface) {
	for _, f := range s.Found {
		id := surfaceID(f, p)
		if id == "" {
			continue
		}
		var detail *string
		if f.Detail != "" {
			d := f.Detail
			detail = &d
		}
		inv.surface = append(inv.surface, mkDraft(f.Family, id, f.Name, p, f.Line, unit, detail))
	}
	for _, u := range s.Unresolved {
		inv.site(u.Family, p, u.Line, u.Reason)
	}
	for _, rc := range s.Recognised {
		inv.recognised[recognisedKey{rc.Family, rc.Name}] = true
	}
	inv.pending = append(inv.pending, s.UnknownPackages...)
}

// resolveReexports: an `export * from './x'` hides nothing when `./x` is inventoried: its names are
// listed there.
func (inv *inventory) resolveReexports(l core.Lang, known map[string]bool, bases []string) {
	for _, re := range inv.reexports {
		found := false
		switch l {
		case core.LangPython:
			for _, c := range pythonModules(re.file, re.Specifier, bases) {
				if known[c] {
					found = true
				}
			}
		default:
			found = tsResolves(re.file, re.Specifier, known)
		}
		if !found {
			inv.site(Export, re.file, re.Line, fmt.Sprintf("`%s` re-exports names from a file that is not in the inventory", re.Specifier))
		}
	}
	inv.reexports = nil
}

func assemble(inv *inventory, ctx *app) *Ledger {
	var drafts []draft
	drafts = append(drafts, dedupe(inv.exports)...)
	drafts = append(drafts, dedupeSurface(inv.surface)...)
	drafts = append(drafts, disambiguate(inv.errors)...)
	obligations := make([]Obligation, 0, len(drafts))
	for _, d := range drafts {
		obligations = append(obligations, d.o)
	}
	sort.SliceStable(obligations, func(i, j int) bool {
		a, b := obligations[i], obligations[j]
		if a.Family != b.Family {
			return a.Family.rank() < b.Family.rank()
		}
		return a.ID < b.ID
	})
	sites := inv.sites
	sort.SliceStable(sites, func(i, j int) bool { return sites[i].less(sites[j]) })
	unresolved := []Unresolved{}
	for i, s := range sites {
		if i > 0 && sites[i-1] == s {
			continue
		}
		unresolved = append(unresolved, Unresolved{s.family, fmt.Sprintf("%s:%d", s.file, s.line), s.reason})
	}
	reports := make([]FamilyReport, 0, len(Families))
	for _, f := range Families {
		reports = append(reports, familyReport(f, ctx, inv.recognised, obligations, unresolved))
	}
	return &Ledger{Schema: Schema, Language: ctx.lang, Shape: ctx.shape, Families: reports, Obligations: obligations, Unresolved: unresolved}
}

// libraries are the libraries recognised in use for a family, by name.
func libraries(f Family, recognised map[recognisedKey]bool) []string {
	var out []string
	for k := range recognised {
		if k.family == f {
			out = append(out, k.name)
		}
	}
	sort.Strings(out)
	return out
}

// detectorNames are the detectors that read a family.
func detectorNames(f Family, ctx *app, recognised map[recognisedKey]bool) []string {
	switch f {
	case Export:
		switch ctx.lang {
		case core.LangTS:
			return []string{"tree-sitter-exports"}
		case core.LangPython:
			return []string{"tree-sitter-exports"}
		}
		return []string{string(ctx.lang) + "-function-exports"}
	case ErrorPath:
		switch ctx.lang {
		case core.LangTS:
			return []string{"tree-sitter-throw"}
		case core.LangPython:
			return []string{"tree-sitter-raise"}
		}
		return []string{}
	}
	out := []string{}
	for _, d := range covers(ctx.lang, f, ctx.detectors) {
		out = append(out, d.Name())
	}
	return append(out, libraries(f, recognised)...)
}

func familyReport(f Family, ctx *app, recognised map[recognisedKey]bool, obligations []Obligation, unresolved []Unresolved) FamilyReport {
	var own []Unresolved
	for _, u := range unresolved {
		if u.Family == f {
			own = append(own, u)
		}
	}
	found := 0
	for _, o := range obligations {
		if o.Family == f {
			found++
		}
	}
	ev := evidence{
		recognised:  libraries(f, recognised),
		lang:        ctx.lang,
		shape:       ctx.shape,
		hasDetector: len(covers(ctx.lang, f, ctx.detectors)) > 0,
		hasCLI:      ctx.hasCLI,
		hasServer:   ctx.hasServer,
		found:       found,
		unresolved:  len(own),
	}
	if len(own) > 0 {
		ev.firstUnresolved = own[0].Site
	}
	c, reason := completeness(f, ev)
	r := FamilyReport{Family: f, Completeness: c, Count: found, Detectors: detectorNames(f, ctx, recognised)}
	if reason != "" {
		rs := reason
		r.Reason = &rs
	}
	return r
}

// evidence is what is known about a family when deciding whether it is complete.
type evidence struct {
	lang  core.Lang
	shape string
	// hasDetector: a surface detector reads this family.
	hasDetector bool
	// hasCLI: a command entry point exists (manifest or code).
	hasCLI    bool
	hasServer bool
	// recognised is what read the family. For commands and flags: the argument parsers seen in
	// use, whether or not they declare anything.
	recognised []string
	// found is the family's obligations.
	found int
	// unresolved is the unenumerated sites that concern the family, firstUnresolved the first of
	// them in line order.
	unresolved      int
	firstUnresolved string
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// fromUnresolved is `partial` (or `unknown` when nothing was found) when sites could not be
// enumerated.
func fromUnresolved(e evidence, what string) (Completeness, string, bool) {
	if e.unresolved == 0 {
		return "", "", false
	}
	c := Unknown
	if e.found > 0 {
		c = Partial
	}
	first := e.firstUnresolved
	if first == "" {
		first = "?"
	}
	return c, fmt.Sprintf("%s %s (first at %s)", plural(e.unresolved, "site", "sites"), what, first), true
}

// exportLimit is what reading the exports of a language without tree reading leaves out; "" when
// the reading covers everything the language exports.
func exportLimit(l core.Lang) string {
	switch l {
	case core.LangTS, core.LangPython:
		return ""
	}
	return fmt.Sprintf("the %s scan lists exported functions only; classes, values and types are not listed", l.DisplayName())
}

// completeness is the rule that decides whether a family is complete, without reading a single
// file.
func completeness(f Family, e evidence) (Completeness, string) {
	switch f {
	case Export:
		return exportFamily(e)
	case ErrorPath:
		return errorFamily(e)
	}
	return surfaceFamily(f, e)
}

func exportFamily(e evidence) (Completeness, string) {
	gc, greason, hasGap := fromUnresolved(e, "could not be enumerated")
	limit := exportLimit(e.lang)
	switch {
	case hasGap && limit != "":
		return gc, greason + "; " + limit
	case hasGap:
		return gc, greason
	case limit != "":
		if e.found > 0 {
			return Partial, limit
		}
		return Unknown, limit
	}
	return Complete, ""
}

// errorPathLimit is what reading the error paths of a language from the tree leaves out.
const errorPathLimit = "explicit failure statements of every inventoried file (throw/raise, exit calls, " +
	"rejected promises); errors raised by called code, error callbacks and HTTP error " +
	"responses are not followed"

func readsRaises(l core.Lang) bool { return l == core.LangTS || l == core.LangPython }

func errorFamily(e evidence) (Completeness, string) {
	if !readsRaises(e.lang) {
		return Unknown, fmt.Sprintf("no error-path detector for %s yet", e.lang.DisplayName())
	}
	if c, reason, ok := fromUnresolved(e, "could not be scanned, so error paths may be missing"); ok {
		return c, reason
	}
	// Never `complete`: what calls, error callbacks and HTTP responses raise cannot be read in a
	// statement.
	return Partial, errorPathLimit
}

// notAProof is why `enumerated` is not `complete`.
const notAProof = "what the detectors recognise is listed; another way of declaring one would not be seen"

// surfaceFamily is never `complete`: what the family contains cannot be read in full from the
// syntax.
func surfaceFamily(f Family, e evidence) (Completeness, string) {
	if !e.hasDetector {
		return Unknown, fmt.Sprintf("no %s detector for %s yet", f.Noun(), e.lang.DisplayName())
	}
	if c, reason, ok := fromUnresolved(e, "could not be enumerated"); ok {
		return c, reason
	}
	if e.found > 0 {
		return Enumerated, notAProof
	}
	// Nothing found, but an argument parser was read in full with no unenumerated site: it
	// declares nothing visible. A CLI with no subcommand or no flag is common. There is no
	// equivalent rule for routes: a framework with no recognised route is more often a way of
	// declaring them that the detector does not read.
	if (f == Command || f == Flag) && len(e.recognised) > 0 {
		return NoneFound, fmt.Sprintf("%s declares no %s", strings.Join(e.recognised, ", "), f.Noun())
	}
	// Otherwise the absence reads as `none-found` only if the entry point that would carry this
	// surface was not seen either.
	var appName string
	var present bool
	var noneFound string
	switch f {
	case Command, Flag:
		appName, present, noneFound = "CLI", e.hasCLI, "no argument parser was recognised"
	case Route:
		appName, present, noneFound = "server", e.hasServer, "no route was recognised"
	default:
		return NoneFound, "no inventoried file reads the environment"
	}
	if present {
		return Unknown, fmt.Sprintf("the app has a %s entry point but %s", appName, noneFound)
	}
	return NoneFound, fmt.Sprintf("no %s entry point in the manifests or the code (shape %s)", appName, e.shape)
}

// JSON is the ledger as `--json` and `--write` print it: indented, markup not escaped, one final
// newline.
func (l *Ledger) JSON() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(l); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Write writes the registry to go/OBLIGATIONS.json of the repository root and returns the path
// written. It refuses to write through a link that leaves the repository.
func Write(root string, l *Ledger) (string, error) {
	root, err := walk.ResolveRoot(root)
	if err != nil {
		return "", fmt.Errorf("finding %s: %w", root, err)
	}
	data, err := l.JSON()
	if err != nil {
		return "", err
	}
	target := filepath.Join(root, filepath.FromSlash(LedgerFile))
	if err := writeInRepo(root, target, data); err != nil {
		return "", err
	}
	return target, nil
}

// writeInRepo writes a file of the repository, refusing a path whose existing parts are links
// that lead outside it.
func writeInRepo(root, target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, p := range []string{dir, target} {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue // the file does not exist yet
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%s leads outside the repository: not written", p)
		}
	}
	tmp := fmt.Sprintf("%s.%d.tmp", target, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// Text is the report for a human: one line per family, the unenumerated sites, a summary.
func Text(l *Ledger) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Obligations of the original (%s, shape %s)\n\n", l.Language.DisplayName(), l.Shape)
	if line := l.Scope.Line(); line != "" {
		b.WriteString(line + "\n\n")
	}
	for _, f := range l.Families {
		detectors := "none"
		if len(f.Detectors) > 0 {
			detectors = strings.Join(f.Detectors, ", ")
		}
		reason := ""
		if f.Reason != nil {
			reason = *f.Reason
		}
		fmt.Fprintf(&b, "%s\n", strings.TrimRight(fmt.Sprintf("%-10s  %-14s  %5d  %s", f.Family.Label(), f.Completeness.Label(), f.Count, reason), " "))
		fmt.Fprintf(&b, "%-10s  detectors: %s\n", "", detectors)
	}
	if len(l.Unresolved) > 0 {
		b.WriteString("\nNot enumerated:\n")
		// A site that hides several families is written once.
		type group struct {
			site, reason string
			families     []Family
		}
		var groups []*group
		index := map[[2]string]*group{}
		for _, u := range l.Unresolved {
			key := [2]string{u.Site, u.Reason}
			if g, ok := index[key]; ok {
				g.families = append(g.families, u.Family)
				continue
			}
			g := &group{site: u.Site, reason: u.Reason, families: []Family{u.Family}}
			index[key] = g
			groups = append(groups, g)
		}
		for i, g := range groups {
			if i == shownUnresolved {
				break
			}
			who := "all"
			if len(g.families) != len(Families) {
				var names []string
				for _, f := range g.families {
					names = append(names, f.Label())
				}
				who = strings.Join(names, ",")
			}
			fmt.Fprintf(&b, "  %s  %s  %s\n", who, g.site, g.reason)
		}
		if more := len(groups) - shownUnresolved; more > 0 {
			fmt.Fprintf(&b, "  ... and %d more (see --json)\n", more)
		}
	}
	open := 0
	var unproven []string
	for _, f := range l.Families {
		if f.Completeness.IsOpen() {
			open++
		}
		if f.Completeness.NeedsAttestation() {
			unproven = append(unproven, f.Family.Label())
		}
	}
	state := "no family has a site that could not be enumerated"
	switch open {
	case 0:
	case 1:
		state = "1 family is not fully enumerated"
	default:
		state = fmt.Sprintf("%d families are not fully enumerated", open)
	}
	fmt.Fprintf(&b, "\n%s; %s\n", plural(len(l.Obligations), "obligation", "obligations"), state)
	if len(unproven) > 0 {
		fmt.Fprintf(&b, "%s rest on what the detectors recognise, which proves nothing about the rest: a person attests them\n", strings.Join(unproven, ", "))
	}
	return b.String()
}
