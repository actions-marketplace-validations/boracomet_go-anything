package python

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
	"github.com/boracomet/go-anything/internal/walk"
)

// skipDirs are folders discovery never enters: dependency trees, virtual environments, build
// output, fixtures and docs.
var skipDirs = []string{
	"node_modules", "venv", ".venv", "env", "__pycache__", "build", "dist", "site-packages",
	".tox", ".nox", "target", "fixtures", "examples", "docs",
}

// SkipDirs lists the folder names Python discovery skips.
func SkipDirs() []string { return append([]string(nil), skipDirs...) }

func skipsName(name string) bool { return contains(skipDirs, name) }

// discover finds the Python packages (a folder with `pyproject.toml`, `setup.py` or
// `setup.cfg`) and source files under root.
func discover(root string) (*lang.Workspace, error) {
	rels, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && skipsName(rel[strings.LastIndex(rel, "/")+1:]))
	})
	if err != nil {
		return nil, err
	}
	var manifests []string
	type file struct {
		path string
		kind lang.FileKind
	}
	var files []file
	for _, rel := range rels {
		name := rel[strings.LastIndex(rel, "/")+1:]
		switch {
		case name == "pyproject.toml" || name == "setup.py" || name == "setup.cfg":
			dir := ""
			if i := strings.LastIndex(rel, "/"); i >= 0 {
				dir = rel[:i]
			}
			if !contains(manifests, dir) {
				manifests = append(manifests, dir)
			}
			// `setup.py` is a manifest, not a source file.
			if name == "setup.py" {
				continue
			}
		}
		if (strings.HasSuffix(name, ".py") && name != "setup.py" && name != "conftest.py") || lang.Shebang(root, rel) == core.LangPython {
			isTest := strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py")
			for _, p := range strings.Split(rel, "/") {
				if p == "tests" || p == "test" || p == "testing" {
					isTest = true
				}
			}
			kind := lang.Source
			if isTest {
				kind = lang.Test
			}
			files = append(files, file{rel, kind})
		}
	}
	var packages []lang.Package
	for _, dir := range manifests {
		packages = append(packages, readPackage(root, dir))
	}
	hasRoot := false
	for _, p := range packages {
		hasRoot = hasRoot || p.Dir == ""
	}
	if !hasRoot {
		packages = append(packages, readPackage(root, ""))
	}
	sort.SliceStable(packages, func(i, j int) bool { return packages[i].Dir < packages[j].Dir })
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	ws := &lang.Workspace{Packages: packages}
	for _, f := range files {
		best, bestLen := 0, -1
		for i, p := range packages {
			if (p.Dir == "" || strings.HasPrefix(f.path, p.Dir+"/")) && len(p.Dir) > bestLen {
				best, bestLen = i, len(p.Dir)
			}
		}
		ws.Files = append(ws.Files, lang.SourceFile{Path: f.path, Package: best, Kind: f.kind})
	}
	return ws, nil
}

func readPackage(root, dir string) lang.Package {
	join := func(name string) string { return lang.Join(dir, name) }
	name := ""
	var deps []string
	if data, err := os.ReadFile(filepath.Join(root, join("pyproject.toml"))); err == nil {
		doc := parseTOML(strings.TrimPrefix(string(data), "\ufeff"))
		if v, ok := doc.value("project", "name"); ok {
			if s, ok := tomlString(v); ok {
				name = normalizedName(s)
			}
		}
		if name == "" {
			if v, ok := doc.value("tool.poetry", "name"); ok {
				if s, ok := tomlString(v); ok {
					name = normalizedName(s)
				}
			}
		}
		if v, ok := doc.value("project", "dependencies"); ok {
			for _, s := range tomlStrings(v) {
				if n, ok := requirementName(s); ok {
					deps = append(deps, n)
				}
			}
		}
		deps = append(deps, dynamicSetuptoolsFiles(root, dir, doc)...)
		for _, k := range doc.keys("tool.poetry.dependencies") {
			if n := normalizedName(k); n != "python" {
				deps = append(deps, n)
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, join("setup.cfg"))); err == nil {
		deps = append(deps, setupCfgRequirements(strings.TrimPrefix(string(data), "\ufeff"))...)
	}
	if data, err := os.ReadFile(filepath.Join(root, join("setup.py"))); err == nil {
		deps = append(deps, setupPyRequirements(strings.TrimPrefix(string(data), "\ufeff"))...)
	}
	rootCanon := canon(root)
	deps = requirementsFrom(rootCanon, filepath.Join(root, join("requirements.txt")), deps, map[string]bool{})
	src := join("src")
	srcRoot := dir
	if st, err := os.Stat(filepath.Join(root, src)); err == nil && st.IsDir() {
		srcRoot = src
	}
	if name == "" {
		if dir == "" {
			name = filepath.Base(root)
			if name == "" || name == "." || name == string(filepath.Separator) {
				name = "root"
			}
		} else {
			name = dir
		}
	}
	return lang.Package{Name: name, Dir: dir, SrcRoot: srcRoot, Deps: deps}
}

// dynamicSetuptoolsFiles reads the requirement files that `dynamic = ["dependencies"]` points at
// through `[tool.setuptools.dynamic] dependencies = {file = ...}`: a string or an array of
// paths relative to the package folder.
func dynamicSetuptoolsFiles(root, dir string, doc *tomlDoc) []string {
	dynamic, ok := doc.value("project", "dynamic")
	if !ok || !slices.Contains(tomlStrings(dynamic), "dependencies") {
		return nil
	}
	var file string
	if v, ok := doc.value("tool.setuptools.dynamic.dependencies", "file"); ok {
		file = v
	} else if v, ok := doc.value("tool.setuptools.dynamic", "dependencies"); ok {
		i := strings.Index(v, "file")
		if i < 0 {
			return nil
		}
		eq := strings.Index(v[i:], "=")
		if eq < 0 {
			return nil
		}
		file = strings.TrimSpace(v[i+eq+1:])
		if bracketDepth(file) < 0 || strings.HasSuffix(file, "}") {
			file = strings.TrimSpace(strings.TrimSuffix(file, "}"))
		}
	} else {
		return nil
	}
	var paths []string
	if p, ok := tomlString(file); ok {
		paths = []string{p}
	} else {
		paths = tomlStrings(file)
	}
	rootCanon := canon(root)
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		if p != "" && !filepath.IsAbs(p) {
			out = requirementsFrom(rootCanon, filepath.Join(root, lang.Join(dir, p)), out, seen)
		}
	}
	return out
}

func canon(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// requirementName reads the package of a requirement: `requests>=2.0; python_version>"3"` ->
// `requests`. ok is false when the line points at a VCS checkout, an archive URL or a local
// file. Those are not packages a registry serves: reading the first run of letters names
// `git+https://...` as `git` and `./vendor/foo.whl` as `.`.
func requirementName(spec string) (string, bool) {
	spec = strings.TrimSpace(spec)
	end := 0
	for i, c := range spec {
		if !(unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune("-_.", c)) {
			break
		}
		end = i + len(string(c))
	}
	name := spec[:end]
	if name == "" || !isASCIIAlnum(name[0]) {
		return "", false
	}
	rest := strings.TrimLeft(spec[end:], " \t\r\n")
	// A trailing `# comment` after the name leaves the name intact.
	if rest == "" || strings.ContainsRune("[(=<>!~;,@#", rune(rest[0])) {
		return normalizedName(name), true
	}
	return "", false
}

func isASCIIAlnum(c byte) bool {
	return (c >= '0' && c <= '9') || isASCIIAlpha(c)
}

// normalizedName is a distribution name as pip compares it (PEP 503): `Core_Lib.x` ->
// `core-lib-x`.
func normalizedName(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	return strings.ToLower(strings.Join(parts, "-"))
}

// setupCfgRequirements reads `install_requires` under `[options]` in a `setup.cfg`: a single
// value on the `=` line, indented continuation lines, or both. Comments (`#` or `;`) and blank
// lines inside the block do not end it; `[options.extras_require]` and other sections are
// ignored.
func setupCfgRequirements(text string) []string {
	text = strings.TrimPrefix(text, "\ufeff")
	var out []string
	inOptions, inInstall := false, false
	for _, raw := range strings.Split(text, "\n") {
		raw = strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		indented := strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")
		if !indented && strings.HasPrefix(trimmed, "[") {
			if end := strings.Index(trimmed, "]"); end >= 0 {
				inOptions = strings.TrimSpace(trimmed[1:end]) == "options"
				inInstall = false
				continue
			}
		}
		if !inOptions {
			continue
		}
		if indented {
			if inInstall {
				if n, ok := requirementName(trimmed); ok {
					out = append(out, n)
				}
			}
			continue
		}
		if i := strings.IndexAny(raw, "=:"); i >= 0 && strings.TrimSpace(raw[:i]) == "install_requires" {
			inInstall = true
			value := strings.TrimSpace(raw[i+1:])
			if value != "" && !strings.HasPrefix(value, "#") && !strings.HasPrefix(value, ";") {
				if n, ok := requirementName(value); ok {
					out = append(out, n)
				}
			}
		} else {
			inInstall = false
		}
	}
	return out
}

// setupPyRequirements are the string literals inside `install_requires=[...]` of a `setup(...)`
// call in `setup.py`.
func setupPyRequirements(raw string) []string {
	source := []byte(strings.TrimPrefix(raw, "\ufeff"))
	tree, err := syntax.Parse(syntax.Python, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	s := src{source}
	var out []string
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		if n.Kind() != "call" {
			return true
		}
		f := syntax.Field(n, "function")
		if f == nil {
			return true
		}
		if name := s.text(f); name != "setup" && !strings.HasSuffix(name, ".setup") {
			return true
		}
		args := syntax.Field(n, "arguments")
		if args == nil {
			return true
		}
		for _, arg := range syntax.NamedChildren(args) {
			if arg.Kind() != "keyword_argument" {
				continue
			}
			kn, val := syntax.Field(arg, "name"), syntax.Field(arg, "value")
			if kn == nil || val == nil || s.text(kn) != "install_requires" {
				continue
			}
			if val.Kind() != "list" && val.Kind() != "tuple" {
				continue
			}
			for _, item := range syntax.NamedChildren(val) {
				if v, ok := plainStringLiteral(item, s); ok {
					if n, ok := requirementName(v); ok {
						out = append(out, n)
					}
				}
			}
		}
		return true
	})
	return out
}

// requirementsFrom appends the packages a requirements file names, following `-r` /
// `--requirement` includes: a file that is reached twice is read once, and a cycle stops
// instead of recursing. `pip` resolves an include against the directory of the file that names
// it, not the project root.
func requirementsFrom(rootCanon, file string, out []string, seen map[string]bool) []string {
	key, err := filepath.EvalSymlinks(file)
	if err != nil {
		return out
	}
	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}
	if !(key == rootCanon || strings.HasPrefix(key, rootCanon+string(filepath.Separator))) || seen[key] {
		return out
	}
	seen[key] = true
	data, err := os.ReadFile(key)
	if err != nil {
		return out
	}
	dir := filepath.Dir(key)
	text := strings.TrimPrefix(string(data), "\ufeff")
	var continued string
	for _, physical := range strings.Split(text, "\n") {
		physical = strings.TrimSuffix(physical, "\r")
		// A trailing backslash joins the next line, except on a comment line.
		if prefix, ok := strings.CutSuffix(physical, "\\"); ok && !strings.HasPrefix(strings.TrimSpace(physical), "#") {
			continued += prefix
			continue
		}
		line := strings.TrimSpace(continued + physical)
		continued = ""
		rest, ok := strings.CutPrefix(line, "--requirement")
		if !ok {
			rest, ok = strings.CutPrefix(line, "-r")
		}
		if ok {
			included := strings.TrimLeft(rest, "= \t")
			// Pip starts an inline comment only when whitespace precedes the hash.
			if i := commentStart(included); i >= 0 {
				included = included[:i]
			}
			included = unquotePath(strings.TrimSpace(included))
			if included != "" && !filepath.IsAbs(included) {
				out = requirementsFrom(rootCanon, filepath.Join(dir, included), out, seen)
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		// Pip treats a bare archive argument as a file, even without a directory prefix.
		// An explicit project requirement such as `local.whl==1.0` still names a package.
		candidate := line
		if i := commentStart(candidate); i >= 0 {
			candidate = strings.TrimRight(candidate[:i], " \t")
		}
		candidate = strings.ToLower(candidate)
		if !strings.ContainsAny(candidate, " \t") && !strings.Contains(candidate, "@") && isArchive(candidate) {
			continue
		}
		if n, ok := requirementName(line); ok {
			out = append(out, n)
		}
	}
	return out
}

var archiveSuffixes = []string{".zip", ".whl", ".tar.bz2", ".tbz", ".tar.gz", ".tgz", ".tar", ".tar.xz", ".txz", ".tlz", ".tar.lz", ".tar.lzma"}

func isArchive(name string) bool {
	for _, ext := range archiveSuffixes {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// commentStart is where a requirements-file comment begins in text: a `#` at the start or after
// whitespace; a `#` inside a name (`more#deps.txt`) is part of it. -1 when there is none.
func commentStart(text string) int {
	for i := 0; i < len(text); i++ {
		if text[i] == '#' && (i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
			return i
		}
	}
	return -1
}

// unquotePath reads a quoted include path as a shell would (`"local deps.txt"`,
// `'a b'`, `"adjacent"deps.txt`, `"a\"b"`). Anything that is not one word keeps the simple
// quoted spelling; an unquoted path is returned as written, so Windows separators survive.
func unquotePath(path string) string {
	if path == "" || (path[0] != '"' && path[0] != '\'') {
		return path
	}
	var word strings.Builder
	for i := 0; i < len(path); i++ {
		switch c := path[i]; c {
		case '"':
			for i++; i < len(path) && path[i] != '"'; i++ {
				if path[i] == '\\' && i+1 < len(path) && strings.IndexByte("\"\\$`", path[i+1]) >= 0 {
					i++
				}
				word.WriteByte(path[i])
			}
		case '\'':
			for i++; i < len(path) && path[i] != '\''; i++ {
				word.WriteByte(path[i])
			}
		case ' ', '\t':
			return simpleQuoted(path)
		case '\\':
			if i+1 < len(path) {
				i++
			}
			word.WriteByte(path[i])
		default:
			word.WriteByte(c)
		}
	}
	return word.String()
}

func simpleQuoted(path string) string {
	rest, ok := strings.CutSuffix(path[1:], path[:1])
	if !ok {
		return ""
	}
	return rest
}
