package python

// The entry points that Python manifests declare: `scripts=` and `entry_points=` of `setup.py`,
// `[options] scripts` and `[options.entry_points]` of `setup.cfg`, `[tool.setuptools]
// script-files`, `[project.entry-points.console_scripts]` and `[project.gui-scripts]` of
// `pyproject.toml`, and extensionless scripts whose first line runs Python. The port of
// rust-anything's `python/manifest.rs`.
//
// `[project.scripts]` (and `[tool.poetry.scripts]`) of the root `pyproject.toml` are not read
// again here: `analyze --whole-app` already reads them, and the registry passes its entry points
// in (ManifestEntries' `declared`).
//
// A Python script, or the module of a command, that exists in the repository is returned to be
// read for its surface; what cannot be read (a shell script, a missing module, a computed value)
// becomes a site on the commands, the flags and the environment.
//
// The registry core does not call this yet: it is the API it will call (the reference calls
// `python::manifest::entries` while it builds the inventory).

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
	toml "github.com/pelletier/go-toml/v2"
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	pylang "github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// commandFamilies is what an installed executable can read and its declaration does not say.
var commandFamilies = []obligations.Family{obligations.Command, obligations.Flag, obligations.Env}

// scriptGroups are the entry point groups that install a command.
var scriptGroups = []string{"console_scripts", "gui_scripts"}

// testDirs are the folders that discovery treats as tests: a script that lives there is not the
// application.
var testDirs = []string{"tests", "test", "testing"}

// ManifestGap is a place a manifest declares that cannot be read, and the families it may hide.
type ManifestGap struct {
	Families []obligations.Family
	Site     string
	Reason   string
}

// ManifestEntries is what the manifests declare.
type ManifestEntries struct {
	// Files are the Python files to read for their surface, sorted: scripts, command modules,
	// files with a Python shebang.
	Files []string
	// Gaps are what cannot be read.
	Gaps []ManifestGap
	// CLI is set when a manifest or a shebang declares at least one command.
	CLI bool
}

// DeclaredEntry is an entry point `analyze --whole-app` already read.
type DeclaredEntry struct {
	Name     string
	Path     string
	Evidence string
}

// spec is a command declared by `name = module:attribute`.
type spec struct {
	// field is the manifest field, for the message (`entry_points` `console_scripts`).
	field string
	// site is the manifest and the line of the declaration.
	site string
	text string
}

// script is a script declared by its path, relative to the manifest.
type script struct {
	field string
	site  string
	path  string
}

// collect is the reading of the manifests of one package.
type collect struct {
	root    string
	pkg     lang.Package
	scripts []script
	specs   []spec
	gaps    []ManifestGap
}

// ManifestEntries reads the entry points declared by the manifests of ws. files are all the
// files of the repository, declared those that `analyze --whole-app` read.
func ReadManifestEntries(root string, ws *lang.Workspace, files []string, declared []DeclaredEntry) ManifestEntries {
	var out ManifestEntries
	read := map[string]bool{}
	for _, pkg := range ws.Packages {
		c := &collect{root: root, pkg: pkg}
		c.setupPy()
		c.setupCfg()
		c.pyproject()
		if pkg.Dir == "" && mfStaysInside(root, "pyproject.toml") {
			// `[project.scripts]` of the root `pyproject.toml`, as whole-app read it. One that a
			// link takes out of the repository is already a site (`pyproject`).
			for _, e := range declared {
				if e.Evidence != "pyproject.toml scripts" {
					continue
				}
				site := "pyproject.toml:" + mfItoa(lineWith(root, "pyproject.toml", e.Name))
				if e.Path == "" {
					c.gaps = append(c.gaps, ManifestGap{commandFamilies, site,
						"`[project.scripts]` entry `" + e.Name + "` is not a string: its target is not known"})
					continue
				}
				c.specs = append(c.specs, spec{"`[project.scripts]`", site, e.Name + " = " + e.Path})
			}
		}
		out.CLI = out.CLI || len(c.scripts) > 0 || len(c.specs) > 0 || len(c.gaps) > 0
		c.resolve(read)
		out.Gaps = append(out.Gaps, c.gaps...)
	}
	for _, f := range shebangScripts(root, files) {
		out.CLI = true
		read[f] = true
	}
	for f := range read {
		out.Files = append(out.Files, f)
	}
	sort.Strings(out.Files)
	return out
}

func mfItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func (c *collect) path(name string) string {
	if c.pkg.Dir == "" {
		return name
	}
	return c.pkg.Dir + "/" + name
}

func (c *collect) gap(site, reason string) {
	c.gaps = append(c.gaps, ManifestGap{commandFamilies, site, reason})
}

// source is the text of the manifest `manifest`, if it exists. A manifest that a link takes out
// of the repository is not opened: what it declares stays a site.
func (c *collect) source(manifest string) (string, bool) {
	if !mfStaysInside(c.root, manifest) {
		c.gap(manifest+":1", "`"+manifest+"` is a link that leaves the repository: the commands it declares are not read")
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(manifest)))
	if err != nil {
		return "", false
	}
	return string(data), true
}

// setupPy reads `setup(scripts=[...], entry_points={...})`.
func (c *collect) setupPy() {
	manifest := c.path("setup.py")
	source, ok := c.source(manifest)
	if !ok {
		return
	}
	src := []byte(source)
	tree, err := syntax.Parse(syntax.Python, src)
	if err != nil {
		return
	}
	defer tree.Close()
	var calls []*sitter.Node
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		if n.Kind() == "call" {
			if f := n.ChildByFieldName("function"); f != nil {
				callee := syntax.Text(f, src)
				if callee == "setup" || strings.HasSuffix(callee, ".setup") {
					calls = append(calls, n)
				}
			}
		}
		return true
	})
	for _, call := range calls {
		c.setupCall(manifest, call, src)
	}
}

func (c *collect) setupCall(manifest string, call *sitter.Node, src []byte) {
	a := readArgs(call, src)
	at := func(n *sitter.Node) string { return manifest + ":" + mfItoa(syntax.Line(n)) }
	if a.splat && (a.keyword("scripts") == nil || a.keyword("entry_points") == nil) {
		c.gap(at(call), "setup() takes *args or **kwargs: the scripts and entry points it declares are not known")
	}
	if v := a.keyword("scripts"); v != nil {
		if paths, ok := literalStrings(v, src); ok {
			for _, p := range paths {
				c.scripts = append(c.scripts, script{"setup() `scripts`", at(v), p})
			}
		} else {
			c.gap(at(v), "setup() `scripts` is not a list of string literals: the scripts it installs are not known")
		}
	}
	if v := a.keyword("entry_points"); v != nil {
		c.entryPoints(manifest, v, src)
	}
}

const notLiteralEntryPoints = "setup() `entry_points` is not a literal: the commands it declares are not known"

// entryPoints reads `entry_points={"console_scripts": ["x = pkg.cli:main"]}`, or the same text
// in INI format.
func (c *collect) entryPoints(manifest string, value *sitter.Node, src []byte) {
	at := func(n *sitter.Node) string { return manifest + ":" + mfItoa(syntax.Line(n)) }
	if ini, ok := literalString(value, src); ok {
		base := syntax.Line(value)
		for _, e := range iniEntries(ini) {
			if e.section == "console_scripts" || e.section == "gui_scripts" {
				for _, v := range e.values {
					// The line of the value in the string, counted from the literal's.
					l := base + e.line + v.offset - 2
					if l < 0 {
						l = 0
					}
					c.specs = append(c.specs, spec{
						field: "setup() `entry_points` `" + e.section + "`",
						site:  manifest + ":" + mfItoa(l),
						text:  e.key + " = " + v.text,
					})
				}
			}
		}
		return
	}
	if value.Kind() != "dictionary" {
		c.gap(at(value), notLiteralEntryPoints)
		return
	}
	for _, pair := range syntax.NamedChildren(value) {
		switch pair.Kind() {
		case "comment":
		case "pair":
			k, v := pair.ChildByFieldName("key"), pair.ChildByFieldName("value")
			if k == nil || v == nil {
				continue
			}
			group, ok := literalString(k, src)
			if !ok {
				c.gap(at(pair), notLiteralEntryPoints)
				continue
			}
			if group != "console_scripts" && group != "gui_scripts" {
				continue
			}
			if specs, ok := literalStrings(v, src); ok {
				for _, s := range specs {
					c.specs = append(c.specs, spec{"setup() `entry_points` `" + group + "`", at(v), s})
				}
			} else {
				c.gap(at(v), "setup() `entry_points` `"+group+"` is not a list of string literals: the commands it declares are not known")
			}
		default:
			// `**others`, or a form that the reading does not know.
			c.gap(at(pair), notLiteralEntryPoints)
		}
	}
}

// setupCfg reads `[options] scripts =` and `[options.entry_points]` of `setup.cfg`.
func (c *collect) setupCfg() {
	manifest := c.path("setup.cfg")
	source, ok := c.source(manifest)
	if !ok {
		return
	}
	for _, e := range iniEntries(source) {
		site := manifest + ":" + mfItoa(e.line)
		scriptList := e.section == "options" && e.key == "scripts"
		entryList := e.section == "options.entry_points" && mfContains(scriptGroups, e.key)
		if !scriptList && !entryList {
			continue
		}
		field := "setup.cfg `[options] scripts`"
		if !scriptList {
			field = "setup.cfg `[options.entry_points] " + e.key + "`"
		}
		first := ""
		if len(e.values) > 0 {
			first = e.values[0].text
		}
		if strings.HasPrefix(first, "file:") || strings.HasPrefix(first, "attr:") {
			c.gap(site, field+" is read from `"+first+"`: what it declares is not known")
			continue
		}
		for _, v := range e.values {
			at := manifest + ":" + mfItoa(e.line+v.offset-1)
			if scriptList {
				for _, p := range strings.Split(v.text, ",") {
					if p = strings.TrimSpace(p); p != "" {
						c.scripts = append(c.scripts, script{field, at, p})
					}
				}
			} else {
				c.specs = append(c.specs, spec{field, at, v.text})
			}
		}
	}
}

func mfContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// table digs `a.b.c` out of a decoded TOML document.
func mfTable(doc map[string]any, path ...string) (any, bool) {
	var cur any = doc
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func mfSortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// pyproject reads `[tool.setuptools] script-files`, `[project.entry-points.console_scripts]` and
// `[project.gui-scripts]`.
func (c *collect) pyproject() {
	manifest := c.path("pyproject.toml")
	source, ok := c.source(manifest)
	if !ok {
		return
	}
	var doc map[string]any
	if err := toml.Unmarshal([]byte(source), &doc); err != nil {
		return
	}
	at := func(key string) string { return manifest + ":" + mfItoa(keyLine(source, key)) }
	if files, ok := mfTable(doc, "tool", "setuptools", "script-files"); ok {
		field := "`[tool.setuptools] script-files`"
		if list, ok := files.([]any); ok {
			for _, item := range list {
				if p, ok := item.(string); ok {
					c.scripts = append(c.scripts, script{field, at("script-files"), p})
				} else {
					c.gap(at("script-files"), field+" holds a value that is not a string: the scripts it installs are not known")
				}
			}
		} else {
			c.gap(at("script-files"), field+" is not a list of strings: the scripts it installs are not known")
		}
	}
	groups := []struct {
		field string
		path  []string
	}{
		{"`[project.entry-points.console_scripts]`", []string{"project", "entry-points", "console_scripts"}},
		{"`[project.entry-points.gui_scripts]`", []string{"project", "entry-points", "gui_scripts"}},
		{"`[project.gui-scripts]`", []string{"project", "gui-scripts"}},
	}
	for _, g := range groups {
		v, ok := mfTable(doc, g.path...)
		if !ok {
			continue
		}
		t, ok := v.(map[string]any)
		if !ok {
			c.gap(at(strings.Trim(g.field, "`[]")), g.field+" is not a table: the commands it declares are not known")
			continue
		}
		for _, name := range mfSortedKeys(t) {
			if target, ok := t[name].(string); ok {
				c.specs = append(c.specs, spec{g.field, at(name), name + " = " + target})
			} else {
				c.gap(at(name), g.field+" entry `"+name+"` is not a string: its target is not known")
			}
		}
	}
}

// resolve returns the files to read (into read), and a site for what cannot be read.
func (c *collect) resolve(read map[string]bool) {
	scripts, specs := c.scripts, c.specs
	c.scripts, c.specs = nil, nil
	for _, s := range scripts {
		// Judged as written, before it is brought back to the root: behind the package folder,
		// `/usr/bin/x` would look like a file of the repository. A manifest has no business making
		// us read a file of the machine.
		p, ok := repoPath(c.pkg.Dir, s.path)
		if !ok || !mfStaysInside(c.root, p) {
			c.gap(s.site, s.field+" lists `"+s.path+"`, which is outside the repository: it is not read")
			continue
		}
		full := filepath.Join(c.root, filepath.FromSlash(p))
		switch info, err := os.Stat(full); {
		case err != nil || info.IsDir():
			c.gap(s.site, s.field+" lists `"+p+"`, which is not in the repository: the command it installs is not read")
		case strings.HasSuffix(p, ".py") || pythonShebang(c.root, p):
			read[p] = true
		default:
			c.gap(s.site, s.field+" lists `"+p+"`, which is not Python: the commands, flags and environment variables it reads are not read")
		}
	}
	for _, sp := range specs {
		name, target, found := strings.Cut(sp.text, "=")
		if !found {
			c.gap(sp.site, sp.field+" entry `"+sp.text+"` is not `name = module:attribute`: its target is not known")
			continue
		}
		name, target = strings.TrimSpace(name), strings.TrimSpace(target)
		module := target
		if i := strings.IndexAny(module, "[ \t"); i >= 0 {
			module = module[:i]
		}
		module = strings.SplitN(module, ":", 2)[0]
		if !validModulePath(module) {
			c.gap(sp.site, sp.field+" entry `"+name+"` points at `"+target+"`, which is not a module path: its target is not known")
			continue
		}
		if file, ok := c.moduleFile(module); ok {
			read[file] = true
		} else {
			c.gap(sp.site, sp.field+" entry `"+name+"` points at `"+target+"`, whose module `"+module+"` is not in the repository")
		}
	}
}

func validModulePath(module string) bool {
	if module == "" {
		return false
	}
	for _, part := range strings.Split(module, ".") {
		rs := []rune(part)
		if len(rs) == 0 || !(unicode.IsLetter(rs[0]) || rs[0] == '_') {
			return false
		}
		for _, r := range rs {
			if !(unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_') {
				return false
			}
		}
	}
	return true
}

// moduleFile is the file of the module `module`, under the package's source root or its folder.
func (c *collect) moduleFile(module string) (string, bool) {
	relative := strings.ReplaceAll(module, ".", "/")
	bases := []string{c.pkg.SrcRoot}
	if c.pkg.Dir != c.pkg.SrcRoot {
		bases = append(bases, c.pkg.Dir)
	}
	sort.Strings(bases)
	for _, base := range bases {
		b := relative
		if base != "" {
			b = base + "/" + relative
		}
		for _, cand := range []string{b + ".py", b + "/__init__.py"} {
			// A module that a link takes out of the repository is not a module of the repository.
			if info, err := os.Stat(filepath.Join(c.root, filepath.FromSlash(cand))); err == nil && !info.IsDir() && mfStaysInside(c.root, cand) {
				return cand, true
			}
		}
	}
	return "", false
}

// iniValue is a value line, with its rank counted from 1 at the key.
type iniValue struct {
	text   string
	offset int
}

// iniEntry is a key of an INI file, with its value lines.
type iniEntry struct {
	section string
	key     string
	line    int
	values  []iniValue
}

// iniEntries reads the keys of an INI text as `configparser` does: `key = value` or `key: value`,
// an indented line continues the value, `#` and `;` at the start of a line comment. Key names are
// lowercased.
func iniEntries(source string) []iniEntry {
	var out []iniEntry
	section := ""
	open := false // the open key can receive continuation lines
	for i, raw := range strings.Split(source, "\n") {
		raw = strings.TrimSuffix(raw, "\r")
		number := i + 1
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		indented := strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")
		if indented && open {
			if n := len(out); n > 0 {
				offset := number - out[n-1].line + 1
				out[n-1].values = append(out[n-1].values, iniValue{trimmed, offset})
			}
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			section = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			open = false
			continue
		}
		split := strings.IndexAny(trimmed, "=:")
		if split < 0 {
			open = false
			continue
		}
		key := strings.ToLower(strings.TrimSpace(trimmed[:split]))
		value := strings.TrimSpace(trimmed[split+1:])
		var values []iniValue
		if value != "" {
			values = append(values, iniValue{value, 1})
		}
		out = append(out, iniEntry{section, key, number, values})
		open = true
	}
	return out
}

// keyLine is the line of source that assigns the key (`key =`, `"key" =`), else the first that
// contains it, 1 by default.
func keyLine(source, key string) int {
	lines := strings.Split(source, "\n")
	for i, l := range lines {
		l = strings.TrimLeft(l, " \t\r\n\f\v")
		l = strings.TrimLeft(l, `"'`)
		if rest, ok := strings.CutPrefix(l, key); ok {
			rest = strings.TrimLeft(rest, `"'`)
			rest = strings.TrimLeft(rest, " \t\r\n\f\v")
			if strings.HasPrefix(rest, "=") {
				return i + 1
			}
		}
	}
	for i, l := range lines {
		if strings.Contains(l, key) {
			return i + 1
		}
	}
	return 1
}

// lineWith is keyLine in the file `file` of the repository.
func lineWith(root, file, key string) int {
	data, ok := mfReadInside(root, file)
	if !ok {
		return 1
	}
	return keyLine(data, key)
}

// repoPath is the path `written` of a manifest in the folder `dir`, brought back to the
// repository root (`/` separators, no `.` or `..`); ok is false if it is absolute, has a drive
// prefix or climbs above the root.
func repoPath(dir, written string) (string, bool) {
	var parts []string
	for _, p := range strings.Split(dir, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if strings.HasPrefix(written, "/") || strings.HasPrefix(written, `\`) || (len(written) >= 2 && written[1] == ':' && unicode.IsLetter(rune(written[0]))) {
		return "", false
	}
	for _, c := range strings.Split(written, "/") {
		switch c {
		case "", ".":
		case "..":
			if len(parts) == 0 {
				return "", false
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, "/"), true
}

// pythonShebang: the first line of the file runs Python (`#!/usr/bin/env python3`,
// `#!/usr/bin/python`).
func pythonShebang(root, path string) bool {
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return false
	}
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return false
	}
	first := string(head)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	if !strings.HasPrefix(first, "#!") {
		return false
	}
	for _, w := range strings.FieldsFunc(first, func(r rune) bool { return r == '/' || r == ' ' || r == '\t' }) {
		if strings.HasPrefix(strings.TrimSpace(w), "python") {
			return true
		}
	}
	return false
}

// shebangScripts are the extensionless files, outside skipped folders and test folders, whose
// first line runs Python: an executable script that discovery, which takes only `.py` files,
// leaves out.
func shebangScripts(root string, files []string) []string {
	skip := pylang.SkipDirs()
	var out []string
	for _, p := range files {
		parts := strings.Split(p, "/")
		name := parts[len(parts)-1]
		dirs := parts[:len(parts)-1]
		if strings.Contains(name, ".") {
			continue
		}
		skipped := false
		for _, d := range dirs {
			if mfContains(skip, d) || mfContains(testDirs, d) {
				skipped = true
				break
			}
		}
		if !skipped && pythonShebang(root, p) {
			out = append(out, p)
		}
	}
	return out
}

// staysInside reports whether the file `path` of the repository is still under root once its
// links are resolved. A missing file counts as inside: it will not be opened.
func mfStaysInside(root, path string) bool {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return true
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return true
	}
	return full == real || strings.HasPrefix(full, real+string(filepath.Separator))
}

// readInside is the text of the file `path` of the repository, if it can be read and stays under
// root once its links are resolved: a link that leaves the repository is not opened.
func mfReadInside(root, path string) (string, bool) {
	if !mfStaysInside(root, path) {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return "", false
	}
	return string(data), true
}

func init() {
	obligations.RegisterEntryReader(core.LangPython, func(root string, ws *lang.Workspace, files []string, declared []obligations.DeclaredEntry) obligations.Entries {
		var d []DeclaredEntry
		for _, e := range declared {
			d = append(d, DeclaredEntry{Name: e.Name, Path: e.Path, Evidence: e.Evidence})
		}
		m := ReadManifestEntries(root, ws, files, d)
		out := obligations.Entries{Files: m.Files, CLI: m.CLI}
		for _, g := range m.Gaps {
			out.Gaps = append(out.Gaps, obligations.EntryGap{Families: g.Families, Site: g.Site, Reason: g.Reason})
		}
		return out
	})
}
