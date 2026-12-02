package ts

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/lang"
)

// LocalType is a top-level interface or type alias.
type LocalType struct {
	Name string
	// Text is the whole interface, or the right-hand side of a type alias.
	Text string
	// Alias is set for a type alias without type parameters: its uses can be replaced by Text.
	Alias bool
}

// localTypes reads the interfaces and type aliases declared at the top level of a file.
func localTypes(path, source string) []LocalType {
	f := parseFile(path, source)
	if f == nil {
		return nil
	}
	defer f.close()
	var out []LocalType
	for _, st := range named(f.root()) {
		decl := st
		if st.Kind() == "export_statement" {
			if hasChildKind(st, "default") {
				continue
			}
			decl = st.ChildByFieldName("declaration")
			if decl == nil {
				continue
			}
		}
		if decl.Kind() == "ambient_declaration" {
			if inner := named(decl); len(inner) > 0 {
				decl = inner[0]
			}
		}
		switch decl.Kind() {
		case "interface_declaration":
			out = append(out, LocalType{Name: f.text(decl.ChildByFieldName("name")), Text: f.text(decl)})
		case "type_alias_declaration":
			out = append(out, LocalType{
				Name:  f.text(decl.ChildByFieldName("name")),
				Text:  f.text(decl.ChildByFieldName("value")),
				Alias: decl.ChildByFieldName("type_parameters") == nil,
			})
		}
	}
	return out
}

// dataTypes are types a bridge carries as data though they are not declared in the project.
var dataTypes = set("Array", "ReadonlyArray", "Record", "Partial", "Required", "Readonly", "Pick",
	"Omit", "NonNullable", "Exclude", "Extract", "Promise", "Awaited", "Map", "Set", "ReadonlyMap",
	"ReadonlySet", "Date", "Uint8Array", "Uint8ClampedArray", "Int8Array", "Int16Array",
	"Uint16Array", "Int32Array", "Uint32Array", "Float32Array", "Float64Array", "BigInt64Array",
	"BigUint64Array", "ArrayBuffer", "Buffer", "Error", "Object", "String", "Number", "Boolean",
	"BigInt", "NaN", "Infinity", "Uppercase", "Lowercase", "Capitalize", "Uncapitalize")

func isIdentChar(c rune) bool { return isIdentRune(c) }

// typesByName holds the local types by name, so that following a type's mentions is a lookup,
// not a scan of every type in scope (a file importing generated code can have thousands). It
// implements lang.TypeEnv.
type typesByName struct {
	byName map[string]*LocalType
	// walkSteps counts the types has-functions visited: what a timing test cannot give.
	walkSteps int
}

var _ lang.TypeEnv = (*typesByName)(nil)

// newTypesByName indexes the types; the first type of each name is the one that counts.
func newTypesByName(types []LocalType) *typesByName {
	m := make(map[string]*LocalType, len(types))
	for i := range types {
		if _, dup := m[types[i].Name]; !dup {
			m[types[i].Name] = &types[i]
		}
	}
	return &typesByName{byName: m}
}

// Opaque says why `word`, a name in a type, is not known to be data: a capitalized name that is
// neither a built-in data type nor declared in the project (`Logger`, a class, a library's
// type), or a project type that mentions one. "" for anything else, lowercase words included.
func (t *typesByName) Opaque(word string) string {
	name, ok := t.opaqueIn(word, map[string]bool{})
	if !ok {
		return ""
	}
	if name == word {
		return "uses `" + word + "`, a type the bridge cannot see through: a class or library type crosses as a plain JSON object"
	}
	return "uses `" + word + "`, which mentions `" + name + "`, a class or library type"
}

func isASCIIUpper(c byte) bool { return c >= 'A' && c <= 'Z' }

func (t *typesByName) opaqueIn(word string, seen map[string]bool) (string, bool) {
	if word == "" || !isASCIIUpper(word[0]) || dataTypes[word] {
		return "", false
	}
	lt, ok := t.byName[word]
	if !ok {
		return word, true
	}
	if seen[word] {
		return "", false
	}
	seen[word] = true
	// The type's own type parameters (`interface Box<T>`) are not mentions.
	header, _, _ := strings.Cut(lt.Text, "\n")
	var params []string
	if _, rest, ok := strings.Cut(header, "<"); ok {
		if p, _, ok := strings.Cut(rest, ">"); ok {
			params = strings.FieldsFunc(p, func(r rune) bool { return !isIdentChar(r) })
		}
	}
	body := withoutLiterals(lt.Text)
	offset := 0
	for {
		rest := body[offset:]
		start := strings.IndexFunc(rest, func(r rune) bool { return r >= 'A' && r <= 'Z' })
		if start < 0 {
			return "", false
		}
		offset += start
		rest = body[offset:]
		end := strings.IndexFunc(rest, func(r rune) bool { return !isIdentChar(r) })
		if end < 0 {
			end = len(rest)
		}
		name, after := rest[:end], rest[end:]
		beforeOK := true
		if r, ok := lastRune(body[:offset]); ok {
			beforeOK = !(isIdentChar(r) || r == '.')
		}
		trimmed := strings.TrimLeft(after, " \t\r\n")
		// A property called `Name:` or `Name?:` is a key, not a type.
		key := strings.HasPrefix(trimmed, ":") || strings.HasPrefix(trimmed, "?:")
		offset += end
		if beforeOK && !key && len(name) > 2 && name != word && !contains(params, name) {
			if found, ok := t.opaqueIn(name, seen); ok {
				return found, true
			}
		}
	}
}

// HasFunctions reports whether values of the local type `name` can hold functions: the type has
// a function or method member, or extends or mentions a type that does.
func (t *typesByName) HasFunctions(name string) bool {
	return t.walk(name, map[string]bool{})
}

func (t *typesByName) walk(name string, seen map[string]bool) bool {
	if seen[name] {
		return false
	}
	seen[name] = true
	t.walkSteps++
	lt, ok := t.byName[name]
	if !ok {
		return false
	}
	text := lt.Text
	// Members are split by line and by `;`, the declaration's own head (`interface A {`) is
	// dropped, so a one-line `interface Svc { run(x: number): number }` is read too.
	_, body, _ := strings.Cut(text, "{")
	method := false
	if strings.Contains(body, "(") {
		for _, l := range strings.FieldsFunc(body, func(r rune) bool { return r == '\n' || r == ';' }) {
			l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "readonly "))
			head, _, ok := strings.Cut(l, "(")
			if !ok {
				continue
			}
			// A call or construct signature (`(x: number): number`, `new (x: number): T`), or a
			// method (`run(x)`, `map<T>(x: T)`, `m?(x)`).
			head = strings.TrimSpace(head)
			genericEnd := len(head)
			if i := strings.Index(head, "<"); i >= 0 {
				genericEnd = i
			}
			nm := strings.TrimRight(strings.TrimSpace(head[:genericEnd]), "?")
			// `"run"(x: number): number`: a quoted method name is a method too.
			quoted := len(nm) > 1 && (nm[0] == '"' || nm[0] == '\'') && (nm[len(nm)-1] == '"' || nm[len(nm)-1] == '\'')
			plain := nm != ""
			for _, r := range nm {
				if !isIdentChar(r) {
					plain = false
				}
			}
			if head == "" || head == "new" || quoted || plain {
				method = true
				break
			}
		}
	}
	if strings.Contains(text, "=>") || method {
		return true
	}
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !isIdentChar(r) }) {
		if w != name && t.walk(w, seen) {
			return true
		}
	}
	return false
}

// aliasIndex holds the `type X = …` aliases by name, so resolving a word is a lookup instead of
// a scan of every type in scope. The first alias of a name wins: a later duplicate never
// shadows it, and a type that is not an alias is never in the map.
type aliasIndex struct{ byName map[string]*LocalType }

func newAliasIndex(types []LocalType) *aliasIndex {
	m := map[string]*LocalType{}
	for i := range types {
		if types[i].Alias {
			if _, dup := m[types[i].Name]; !dup {
				m[types[i].Name] = &types[i]
			}
		}
	}
	return &aliasIndex{m}
}

func (a *aliasIndex) len() int { return len(a.byName) }

// resolveAliases replaces simple type aliases (`type KeyString = string`) by what they stand for.
func resolveAliases(ts string, types []LocalType) string {
	return resolveAliasesWith(ts, newAliasIndex(types))
}

// resolveAliasesWith is resolveAliases against an index built once, for the hot path.
func resolveAliasesWith(ts string, index *aliasIndex) string {
	out := ts
	for pass := 0; pass < 4; pass++ {
		changed := false
		var next, word strings.Builder
		flush := func() {
			w := word.String()
			if t, ok := index.byName[w]; ok && w != "" {
				text := strings.TrimSpace(t.Text)
				if strings.Contains(text, "|") {
					next.WriteString("(" + text + ")")
				} else {
					next.WriteString(text)
				}
				changed = true
			} else {
				next.WriteString(w)
			}
			word.Reset()
		}
		for _, c := range out {
			if isIdentChar(c) {
				word.WriteRune(c)
			} else {
				flush()
				next.WriteRune(c)
			}
		}
		flush()
		out = next.String()
		if !changed {
			break
		}
	}
	return out
}

func replaceWord(text, word, with string) string {
	var out, cur strings.Builder
	flush := func() {
		if cur.String() == word {
			out.WriteString(with)
		} else {
			out.WriteString(cur.String())
		}
		cur.Reset()
	}
	for _, c := range text {
		if isIdentChar(c) {
			cur.WriteRune(c)
		} else {
			flush()
			out.WriteRune(c)
		}
	}
	flush()
	return out.String()
}

// substituteConstraints: `f<T extends string>(s: T)` takes a string: type parameters with a
// simple constraint are replaced by it. The rest stay listed, and keep the function in the
// original.
func substituteConstraints(f *lang.Fn, types []LocalType) {
	var remaining []string
	var by *typesByName
	for _, tp := range f.TypeParams {
		name, constraint, ok := strings.Cut(tp, " extends ")
		if !ok {
			remaining = append(remaining, tp)
			continue
		}
		constraint = resolveAliases(constraint, types)
		// Data constraints (`string`, `string | readonly string[]`) are substituted; anything
		// that could hold a function keeps the type parameter, and the function stays.
		openEnded := strings.Contains(constraint, "=>")
		if !openEnded {
			for _, w := range strings.FieldsFunc(constraint, func(r rune) bool { return !(isIdentRune(r) && r != '$') }) {
				if w == "Function" || w == "object" || w == "unknown" || w == "any" {
					openEnded = true
					break
				}
				if by == nil {
					by = newTypesByName(types)
				}
				if by.HasFunctions(w) {
					openEnded = true
					break
				}
			}
		}
		if openEnded {
			remaining = append(remaining, name)
			continue
		}
		replacement := "(" + constraint + ")"
		for i := range f.Params {
			f.Params[i].TSType = replaceWord(f.Params[i].TSType, name, replacement)
		}
		f.Returns = replaceWord(f.Returns, name, replacement)
	}
	f.TypeParams = nonNilStrings(remaining)
}

// tsFunctions reads the exported functions of a TS/JS `file` with the types `bridge` judges them
// by: a sibling `.d.ts` applied, aliases resolved and generic constraints substituted.
func tsFunctions(root, file, text string, types []LocalType) []lang.Fn {
	fns := ExportedFunctions(file, text)
	applyDeclarations(root, file, fns)
	aliases := newAliasIndex(types)
	for i := range fns {
		f := &fns[i]
		for j := range f.Params {
			f.Params[j].TSType = resolveAliasesWith(f.Params[j].TSType, aliases)
		}
		f.Returns = resolveAliasesWith(f.Returns, aliases)
		substituteConstraints(f, types)
	}
	return fns
}

// typeCache holds the parsed files of one run of typesInScope calls. A file's import closure is
// the same for every file that reaches it, so a run over many files (a package that imports a
// barrel or another workspace package) parses each file once, not once per importer. Keep one
// cache per run: it never notices a file changing.
type typeCache struct {
	files    map[string]*scopedFile
	packages map[string]string
	loaded   bool
	// parses counts the files parsed (hits not counted): what the tests check the sharing against.
	parses int
}

type scopedFile struct {
	types   []LocalType
	imports []string
}

func newTypeCache() *typeCache { return &typeCache{files: map[string]*scopedFile{}} }

func (c *typeCache) file(root, file string, text *string) *scopedFile {
	if hit, ok := c.files[file]; ok {
		return hit
	}
	var src string
	if text != nil {
		src = *text
	} else {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			return nil
		}
		src = string(data)
	}
	s := &scopedFile{types: localTypes(file, src), imports: c.importedFiles(root, file, src)}
	c.parses++
	c.files[file] = s
	return s
}

// typesInScope collects the types declared in `file` and in the files it imports or re-exports,
// a few levels deep (`./types` -> `types/index.ts` -> `export * from './host'`).
func (c *typeCache) typesInScope(root, file, text string) []LocalType {
	var types []LocalType
	seen := map[string]bool{}
	c.collect(root, file, &text, 0, seen, &types)
	return types
}

func (c *typeCache) collect(root, file string, text *string, depth int, seen map[string]bool, types *[]LocalType) {
	if depth > 4 || seen[file] {
		return
	}
	seen[file] = true
	s := c.file(root, file, text)
	if s == nil {
		return
	}
	*types = append(*types, s.types...)
	for _, found := range s.imports {
		c.collect(root, found, nil, depth+1, seen, types)
	}
}

// importedFiles lists the files `file` imports or re-exports that exist, root-relative and in
// import order.
func (c *typeCache) importedFiles(root, file, text string) []string {
	dir := lang.Dir(file)
	var found []string
	for _, imp := range ScanFile(file, text).Imports {
		spec := imp.Specifier
		var base string
		if strings.HasPrefix(spec, ".") {
			b, ok := lang.Normalize(lang.Join(dir, spec))
			if !ok {
				continue
			}
			base = b
		} else {
			// Workspace packages (`@x18n/core`) are followed to their source entry.
			if !c.loaded {
				c.packages = workspacePackages(root)
				c.loaded = true
			}
			name := PackageName(spec)
			pkgDir, ok := c.packages[name]
			if !ok {
				continue
			}
			sub := strings.TrimLeft(spec[len(name):], "/")
			src := pkgDir
			if isDir(filepath.Join(root, filepath.FromSlash(pkgDir), "src")) {
				src = pkgDir + "/src"
			}
			src = strings.TrimLeft(src, "/")
			if sub == "" {
				base = src + "/index"
			} else {
				base = src + "/" + sub
			}
		}
		stem := base
		for strings.HasSuffix(stem, ".js") {
			stem = strings.TrimSuffix(stem, ".js")
		}
		for _, cand := range []string{stem + ".ts", stem + ".mts", stem + ".d.ts", stem + "/index.ts", base} {
			if isFile(filepath.Join(root, filepath.FromSlash(cand))) {
				found = append(found, cand)
				break
			}
		}
	}
	return found
}

// workspacePackages maps workspace package names to their root-relative folders.
func workspacePackages(root string) map[string]string {
	out := map[string]string{}
	ws, err := Discover(root)
	if err != nil {
		return out
	}
	for _, p := range ws.Packages {
		out[p.Name] = p.Dir
	}
	return out
}

// withoutLiterals blanks the insides of string literals (`'A' | 'B'` names no type `A`).
func withoutLiterals(t string) string {
	var b strings.Builder
	var quote rune
	for _, c := range t {
		switch {
		case quote == 0 && (c == '\'' || c == '"' || c == '`'):
			quote = c
			b.WriteByte(' ')
		case quote != 0 && c == quote:
			quote = 0
			b.WriteByte(' ')
		case quote != 0:
			b.WriteByte(' ')
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// LocalTypes reads the interfaces and type aliases declared at the top level of a file.
func LocalTypes(path, source string) []LocalType { return localTypes(path, source) }

// TypesInScope collects the types declared in `file` and in the files it imports or re-exports,
// a few levels deep, with workspace packages followed to their source entry. Use one call per
// file; Exports and CountExports share a cache across a unit's files.
func TypesInScope(root, file, text string) []LocalType {
	return newTypeCache().typesInScope(root, file, text)
}
