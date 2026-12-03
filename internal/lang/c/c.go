// Package c is the C source-language plugin (rust-anything's `lang/c.rs`): build folders,
// `#include`s, risks, and the exported functions whose signatures a drop-in replacement with the
// original's C names can take over: scalars, `const char *` strings, byte buffers with a length
// parameter, and pointers to one scalar the function writes (`out`).
//
// The manifest's types are the TS-like dialect every language maps into, which has no C widths:
// Prototypes keeps the C types of each export, and the C wrapper and driver read them from the
// original again (core.Param has no field for a native type).
package c

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { core.RegisterPlugin(Plugin{}) }

// Plugin is C as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

func (Plugin) Lang() core.Lang                          { return core.LangC }
func (Plugin) Name() string                             { return "C" }
func (Plugin) Registry() string                         { return "system libraries" }
func (Plugin) Extensions() []string                     { return []string{"c", "h"} }
func (Plugin) Lookup(string) (modules.Match, bool)      { return modules.Match{}, false }
func (Plugin) UnitBridge(bool) core.BridgeKind          { return core.BridgeCShared }
func (Plugin) NeedsHost(platforms []lang.Platform) bool { return false }

// skipDirs are the reference's SKIP_DIRS.
var skipDirs = map[string]bool{"build": true, "dist": true, "target": true, "vendor": true, "third_party": true,
	"external": true, "fixtures": true, "examples": true, "docs": true, "node_modules": true, "go": true}

// SkipsDir reports a folder discovery leaves out by its name.
func (Plugin) SkipsDir(root, dir string) bool { return skipDirs[dir[strings.LastIndex(dir, "/")+1:]] }

// Detect scores a repository by its C files, and a build file at the root.
func (p Plugin) Detect(root string) int {
	files, err := walk.Files(root, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".c") {
			n++
		}
	}
	return n
}

// Discover finds the packages (folders with a Makefile, CMakeLists.txt or meson.build, and the
// root) and the C files. A header with an implementation file of the same name is that file's
// interface: one unit, not two.
func (p Plugin) Discover(root string) (*lang.Workspace, error) {
	all, err := walk.Files(root, func(rel string, isDir bool) bool { return !(isDir && p.SkipsDir(root, rel)) })
	if err != nil {
		return nil, err
	}
	dirs := map[string]bool{"": true}
	stems := map[string]bool{}
	var files []string
	for _, f := range all {
		name := filepath.Base(f)
		switch {
		case name == "Makefile" || name == "CMakeLists.txt" || name == "meson.build":
			dirs[lang.Dir(f)] = true
		case strings.HasSuffix(name, ".c"):
			stems[strings.TrimSuffix(name, ".c")] = true
			files = append(files, f)
		case strings.HasSuffix(name, ".h"):
			files = append(files, f)
		}
	}
	ws := &lang.Workspace{}
	var names []string
	for d := range dirs {
		names = append(names, d)
	}
	sort.Strings(names)
	for _, d := range names {
		name := d
		if d == "" {
			name = filepath.Base(root)
		}
		src := d
		if st, err := os.Stat(filepath.Join(root, d, "src")); err == nil && st.IsDir() {
			src = lang.Join(d, "src")
		}
		ws.Packages = append(ws.Packages, lang.Package{Name: name, Dir: d, SrcRoot: src})
	}
	sort.Strings(files)
	for _, f := range files {
		if strings.HasSuffix(f, ".h") && stems[strings.TrimSuffix(filepath.Base(f), ".h")] {
			continue
		}
		pkg := 0
		for i, pk := range ws.Packages {
			if pk.Dir == "" || strings.HasPrefix(f, pk.Dir+"/") {
				if len(pk.Dir) >= len(ws.Packages[pkg].Dir) {
					pkg = i
				}
			}
		}
		base := filepath.Base(f)
		kind := lang.Source
		if strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.c") || strings.Contains("/"+f, "/tests/") || strings.Contains("/"+f, "/test/") {
			kind = lang.Test
		}
		ws.Files = append(ws.Files, lang.SourceFile{Path: f, Package: pkg, Kind: kind})
	}
	return ws, nil
}

// Scan reads one file: lines of code, `#include`s, parse errors and the risks the reference
// flags for C.
func (Plugin) Scan(path, text string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: CodeLines(text), Risks: map[risks.Risk][]int{}}
	tree, err := syntax.Parse(syntax.C, []byte(text))
	if err != nil {
		return facts
	}
	defer tree.Close()
	if tree.HasError() {
		facts.ParseErrors = 1
	}
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "preproc_include":
			if p := n.ChildByFieldName("path"); p != nil {
				raw := tree.Text(p)
				spec := strings.Trim(raw, `"`)
				if !strings.HasPrefix(raw, `"`) {
					spec = "<" + strings.Trim(raw, "<>") + ">"
				}
				facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
			}
		case "binary_expression":
			if op := n.ChildByFieldName("operator"); op != nil && (op.Kind() == "/" || op.Kind() == "%") {
				facts.AddRisk(risks.DivisionSemantics, syntax.Line(n))
			}
		case "for_statement", "while_statement", "do_statement":
			facts.Loops++
		case "pointer_expression", "pointer_declarator":
			facts.AddRisk(risks.Pointers, syntax.Line(n))
		case "call_expression":
			callee := ""
			if f := n.ChildByFieldName("function"); f != nil {
				callee = tree.Text(f)
			}
			switch callee {
			case "malloc", "calloc", "realloc", "free", "memcpy", "memmove":
				facts.AddRisk(risks.Pointers, syntax.Line(n))
			case "strlen", "strcpy", "strncpy", "strcat", "strcmp", "strchr", "strstr", "sprintf", "snprintf":
				facts.AddRisk(risks.StringOffsets, syntax.Line(n))
			case "pthread_create", "pthread_mutex_lock", "atomic_fetch_add":
				facts.AddRisk(risks.Concurrency, syntax.Line(n))
			case "setjmp", "longjmp", "signal", "exit", "abort":
				facts.AddRisk(risks.Exceptions, syntax.Line(n))
			case "rand", "srand", "time", "clock":
				facts.AddRisk(risks.ClockAndRandom, syntax.Line(n))
			}
		}
		return true
	})
	return facts
}

// Resolve: `"local.h"` is the project's, beside the including file or from the root; `<stdio.h>`
// is the system's.
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	if strings.HasPrefix(spec, "<") {
		return lang.Resolution{Kind: lang.ToPlatform, Name: spec}
	}
	for _, cand := range []string{lang.Join(lang.Dir(from), spec), spec} {
		if p, ok := lang.Normalize(cand); ok {
			if i, ok := ix.Files[p]; ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
			// A header with an implementation file is that file.
			if strings.HasSuffix(p, ".h") {
				if i, ok := ix.Files[strings.TrimSuffix(p, ".h")+".c"]; ok {
					return lang.Resolution{Kind: lang.ToFile, File: i}
				}
			}
		}
	}
	return lang.Resolution{Kind: lang.Unresolved, Name: spec}
}

// CodeLines counts the lines that are neither blank nor only a comment (`//`, `/* */`).
func CodeLines(text string) int {
	n := 0
	inBlock := false
	for _, line := range strings.Split(text, "\n") {
		code := false
		s := strings.TrimSpace(line)
		for len(s) > 0 {
			if inBlock {
				end := strings.Index(s, "*/")
				if end < 0 {
					s = ""
					break
				}
				s, inBlock = strings.TrimSpace(s[end+2:]), false
				continue
			}
			if strings.HasPrefix(s, "//") {
				break
			}
			if strings.HasPrefix(s, "/*") {
				s, inBlock = s[2:], true
				continue
			}
			code = true
			break
		}
		if code {
			n++
		}
	}
	return n
}

// ---- exports ---------------------------------------------------------------------------------

// Kind is what a C parameter is to the bridge.
type Kind int

const (
	Scalar Kind = iota // an integer, float or bool, by value
	Str                // const char *: a NUL-terminated string
	Bytes              // a const byte pointer followed by its length
	Buffer             // a byte pointer the function writes, with its length
	Len                // the length of the Bytes or Buffer at Of
	Out                // a pointer to one scalar the function reads and writes
)

// CParam is one parameter of a C prototype.
type CParam struct {
	Name  string
	CType string // as declared, typedefs resolved: `const char*`, `unsigned int`, `int*`
	Kind  Kind
	// Of is, for Len, the index of its buffer; for Bytes and Buffer, the index of its length.
	Of int
	// Scalar is the scalar C type: the parameter's for Scalar and Len, the pointee's for Out.
	Scalar string
}

// Proto is one exported C function.
type Proto struct {
	Name, File string
	Line       int
	Ret        string // the scalar return type, "void" for none
	Params     []CParam
	Blocker    string // why it stays in C, "" when it crosses
}

// ScalarInfo is what the bridge knows of a C scalar type.
type ScalarInfo struct {
	Dialect string // int, number, boolean, void
	Ctypes  string // its ctypes name, for the driver
	Bits    int    // 0 for float, double, bool and void
	Signed  bool
}

var scalars = map[string]ScalarInfo{
	"int": {"int", "c_int", 32, true}, "unsigned int": {"int", "c_uint", 32, false},
	"short": {"int", "c_short", 16, true}, "unsigned short": {"int", "c_ushort", 16, false},
	"long": {"int", "c_long", 64, true}, "unsigned long": {"int", "c_ulong", 64, false},
	"long long": {"int", "c_longlong", 64, true}, "unsigned long long": {"int", "c_ulonglong", 64, false},
	"char": {"int", "c_byte", 8, true}, "signed char": {"int", "c_byte", 8, true}, "unsigned char": {"int", "c_ubyte", 8, false},
	"int8_t": {"int", "c_int8", 8, true}, "int16_t": {"int", "c_int16", 16, true}, "int32_t": {"int", "c_int32", 32, true},
	"int64_t": {"int", "c_int64", 64, true}, "uint8_t": {"int", "c_uint8", 8, false}, "uint16_t": {"int", "c_uint16", 16, false},
	"uint32_t": {"int", "c_uint32", 32, false}, "uint64_t": {"int", "c_uint64", 64, false},
	"size_t": {"int", "c_size_t", 64, false}, "ssize_t": {"int", "c_ssize_t", 64, true}, "ptrdiff_t": {"int", "c_ssize_t", 64, true},
	"intptr_t": {"int", "c_ssize_t", 64, true}, "uintptr_t": {"int", "c_size_t", 64, false},
	"float": {"number", "c_float", 0, true}, "double": {"number", "c_double", 0, true},
	"bool": {"boolean", "c_bool", 0, false}, "_Bool": {"boolean", "c_bool", 0, false},
	"void": {"void", "None", 0, false},
}

var qualifiers = map[string]bool{"const": true, "volatile": true, "restrict": true}

// spelling is a scalar type in the table's order: sign, size, base (`long unsigned int` is
// `unsigned long`), with an implied `int` dropped.
func spelling(c string) string {
	var words []string
	for _, w := range strings.Fields(c) {
		if !qualifiers[w] {
			words = append(words, w)
		}
	}
	rank := func(w string) int {
		switch w {
		case "signed", "unsigned":
			return 0
		case "short", "long":
			return 1
		case "int", "char", "double", "float", "void", "_Bool", "bool":
			return 2
		}
		return 3
	}
	sort.SliceStable(words, func(i, j int) bool { return rank(words[i]) < rank(words[j]) })
	s := strings.Join(words, " ")
	if _, ok := scalars[s]; !ok {
		if t, cut := strings.CutSuffix(s, " int"); cut && t != "" {
			s = t
		}
	}
	if s == "signed" {
		s = "int"
	}
	if t, cut := strings.CutPrefix(s, "signed "); cut && t != "char" {
		s = t
	}
	return s
}

// Scalar is the table entry of a C scalar type.
func ScalarOf(c string) (ScalarInfo, bool) {
	if strings.Contains(c, "*") {
		return ScalarInfo{}, false
	}
	s, ok := scalars[spelling(c)]
	return s, ok
}

// Spelled is a scalar type as the table spells it (`unsigned long`).
func Spelled(c string) string { return spelling(c) }

var byteTypes = map[string]bool{"uint8_t": true, "unsigned char": true, "char": true, "signed char": true, "int8_t": true, "void": true}

// pointee is the pointee of a one-star pointer type, without qualifiers, and whether it is const.
func pointee(c string) (string, bool, bool) {
	c = strings.ReplaceAll(c, "char const", "const char")
	if strings.Count(c, "*") != 1 || strings.Contains(c, "(fn)") {
		return "", false, false
	}
	base := strings.TrimSpace(strings.TrimRight(c, "* "))
	isConst := false
	for _, w := range strings.Fields(base) {
		isConst = isConst || w == "const"
	}
	return spelling(base), isConst, true
}

func isInteger(c string) bool {
	s, ok := ScalarOf(c)
	return ok && s.Dialect == "int"
}

func lengthy(name string) bool {
	n := strings.ToLower(name)
	return n == "nmemb" || strings.Contains(n, "len") || strings.Contains(n, "size") || strings.Contains(n, "count")
}

func arrayish(name string) bool {
	n := strings.ToLower(name)
	if len(n) > 1 && strings.HasSuffix(n, "s") {
		return true
	}
	for _, k := range []string{"arr", "buf", "data", "list", "vec", "elem", "items", "values", "src", "dst"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}

// classify sorts the parameters (rust-anything's classify_params, without `char **` and structs
// by value, which stay in C here): it returns their kinds, or why the function stays in C.
func classify(params []CParam) ([]CParam, string) {
	done := make([]bool, len(params))
	lengthFollows := func(i int) bool {
		if i+1 >= len(params) || !isInteger(params[i+1].CType) {
			return false
		}
		n := strings.ToLower(params[i+1].Name)
		return lengthy(params[i+1].Name) || (n == "n" || n == "cap" || n == "num" || n == "total") && arrayish(params[i].Name)
	}
	free := func(j int) bool { return !done[j] && isInteger(params[j].CType) }
	for i := range params {
		if base, isConst, ok := pointee(params[i].CType); ok && isConst && base == "char" {
			params[i].Kind, done[i] = Str, true
		}
	}
	for i := range params {
		if base, isConst, ok := pointee(params[i].CType); !done[i] && ok && isConst && byteTypes[base] && i+1 < len(params) && free(i+1) {
			params[i].Kind, params[i].Of, done[i] = Bytes, i+1, true
			params[i+1].Kind, params[i+1].Of, params[i+1].Scalar, done[i+1] = Len, i, spelling(params[i+1].CType), true
		}
	}
	for i := range params {
		base, isConst, ok := pointee(params[i].CType)
		if done[i] || !ok || isConst || !byteTypes[base] {
			continue
		}
		partner := -1
		if i+1 < len(params) && free(i+1) {
			partner = i + 1
		} else {
			for j := range params {
				n := strings.ToLower(params[j].Name)
				if j != i && free(j) && (strings.Contains(n, "size") || strings.Contains(n, "len") || n == "n" || n == "cap") {
					partner = j
					break
				}
			}
		}
		if partner >= 0 {
			params[i].Kind, params[i].Of, done[i] = Buffer, partner, true
			params[partner].Kind, params[partner].Of, params[partner].Scalar, done[partner] = Len, i, spelling(params[partner].CType), true
		}
	}
	// A string and its length (`const char *s, size_t len`), the length not a buffer's: the
	// original reads `len` bytes, which need not end at the NUL, and an independent random length
	// reads past the literal.
	for i := range params {
		if params[i].Kind == Str && lengthFollows(i) && !done[i+1] {
			return nil, fmt.Sprintf("passes a string (`%s`) and its length (`%s`) as separate parameters", params[i].CType, params[i+1].Name)
		}
	}
	for i := range params {
		if done[i] {
			continue
		}
		p := &params[i]
		if base, isConst, ok := pointee(p.CType); ok {
			switch {
			case isConst && byteTypes[base]:
				return nil, fmt.Sprintf("passes a pointer (`%s`) with no length parameter after it", p.CType)
			case byteTypes[base]:
				return nil, fmt.Sprintf("writes to a buffer (`%s`) whose size is not a parameter", p.CType)
			}
			if s, ok := scalars[base]; ok && s.Dialect != "void" && !isConst {
				if lengthFollows(i) {
					return nil, fmt.Sprintf("passes an array (`%s`) and its length (`%s`) as separate parameters", p.CType, params[i+1].Name)
				}
				p.Kind, p.Scalar = Out, base
				continue
			}
		}
		if strings.Contains(p.CType, "(fn)") {
			return nil, "takes a function pointer"
		}
		if strings.Contains(p.CType, "*") || strings.Contains(p.CType, "[]") {
			return nil, fmt.Sprintf("passes a pointer (`%s`): ownership must be designed", p.CType)
		}
		s, ok := ScalarOf(p.CType)
		if !ok || s.Dialect == "void" {
			if strings.HasPrefix(p.CType, "struct") || strings.HasPrefix(p.CType, "union") {
				return nil, fmt.Sprintf("passes `%s` by value, and not all of its fields are scalars", p.CType)
			}
			return nil, fmt.Sprintf("uses `%s`, which is not a C scalar the bridge knows", p.CType)
		}
		p.Kind, p.Scalar = Scalar, spelling(p.CType)
	}
	return params, ""
}

// typedefs are a file's `typedef <scalar> Name;` and enums, by name.
func typedefs(tree *syntax.Tree) map[string]string {
	out := map[string]string{}
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() != "type_definition" {
			continue
		}
		t := n.ChildByFieldName("type")
		if t == nil {
			continue
		}
		base := tree.Text(t)
		for _, d := range syntax.FieldChildren(n, "declarator") {
			if d.Kind() == "type_identifier" {
				if strings.HasPrefix(base, "enum") {
					base = "int"
				}
				out[tree.Text(d)] = base
			}
		}
	}
	return out
}

func baseType(n *sitter.Node, tree *syntax.Tree) string {
	var parts []string
	for _, c := range syntax.NamedChildren(n) {
		switch c.Kind() {
		case "type_qualifier", "primitive_type", "sized_type_specifier", "type_identifier", "struct_specifier", "enum_specifier", "union_specifier":
			parts = append(parts, tree.Text(c))
		}
	}
	return strings.Join(parts, " ")
}

// declared is the C type of a declarator (base plus `*`, `[]`, `(fn)`) and its name.
func declared(n *sitter.Node, base string, tree *syntax.Tree) (string, string) {
	ty, name := base, ""
	for cur := n; cur != nil; {
		switch cur.Kind() {
		case "pointer_declarator", "abstract_pointer_declarator":
			ty += "*"
		case "identifier":
			name = tree.Text(cur)
			return ty, name
		case "array_declarator":
			ty += "[]"
		case "function_declarator":
			ty += "(fn)"
		}
		cur = cur.ChildByFieldName("declarator")
	}
	return ty, name
}

func resolveType(c string, defs map[string]string) string {
	stars := strings.Count(c, "*")
	base := strings.TrimSpace(strings.TrimRight(c, "* "))
	isConst := false
	var words []string
	for _, w := range strings.Fields(base) {
		if w == "const" {
			isConst = true
		}
		if !qualifiers[w] {
			words = append(words, w)
		}
	}
	bare := strings.Join(words, " ")
	if strings.HasPrefix(bare, "enum ") {
		bare = "int"
	} else if d, ok := defs[bare]; ok {
		bare = d
	}
	if isConst {
		bare = "const " + bare
	}
	return bare + strings.Repeat("*", stars)
}

var quotedInclude = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*include[ \t]*"([^"]+)"`)

// includedTypedefs are the typedefs of the project headers a file includes with quotes, found
// beside it or from the root.
func includedTypedefs(root, path string, src []byte) map[string]string {
	out := map[string]string{}
	for _, m := range quotedInclude.FindAllSubmatch(src, -1) {
		for _, base := range []string{filepath.Dir(filepath.Join(root, path)), root} {
			data, err := os.ReadFile(filepath.Join(base, string(m[1])))
			if err != nil {
				continue
			}
			if tree, err := syntax.Parse(syntax.C, data); err == nil {
				for k, v := range typedefs(tree) {
					out[k] = v
				}
				tree.Close()
			}
			break
		}
	}
	return out
}

// Prototypes are the non-`static` function definitions of a `.c` file, with their kinds; root,
// when not "", is where the headers it includes are looked up for their typedefs.
func Prototypes(root, path string, src []byte) []Proto {
	tree, err := syntax.Parse(syntax.C, src)
	if err != nil {
		return nil
	}
	defer tree.Close()
	defs := map[string]string{}
	if root != "" {
		defs = includedTypedefs(root, path, src)
	}
	for k, v := range typedefs(tree) {
		defs[k] = v
	}
	var out []Proto
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() != "function_definition" {
			continue
		}
		static := false
		for _, c := range syntax.NamedChildren(n) {
			static = static || c.Kind() == "storage_class_specifier" && tree.Text(c) == "static"
		}
		if static {
			continue
		}
		base := baseType(n, tree)
		fn := n.ChildByFieldName("declarator")
		ret := base
		for fn != nil && fn.Kind() == "pointer_declarator" {
			ret += "*"
			fn = fn.ChildByFieldName("declarator")
		}
		if fn == nil || fn.Kind() != "function_declarator" {
			continue
		}
		name := ""
		if d := fn.ChildByFieldName("declarator"); d != nil {
			name = tree.Text(d)
		}
		if name == "" || name == "main" {
			continue
		}
		p := Proto{Name: name, File: path, Line: syntax.Line(n), Ret: resolveType(ret, defs)}
		var params []CParam
		if list := fn.ChildByFieldName("parameters"); list != nil {
			for i, prm := range syntax.NamedChildren(list) {
				if prm.Kind() == "variadic_parameter" {
					p.Blocker = "is variadic"
					continue
				}
				if prm.Kind() != "parameter_declaration" {
					continue
				}
				pb := baseType(prm, tree)
				cType, pname := pb, ""
				if d := prm.ChildByFieldName("declarator"); d != nil {
					cType, pname = declared(d, pb, tree)
				}
				if cType == "void" && pname == "" {
					continue
				}
				if pname == "" {
					pname = fmt.Sprintf("arg%d", i)
				}
				params = append(params, CParam{Name: pname, CType: resolveType(cType, defs)})
			}
		}
		if p.Blocker == "" {
			kinds, why := classify(params)
			if why != "" {
				p.Blocker = why
			} else {
				params = kinds
			}
		}
		p.Params = params
		if p.Blocker == "" {
			if strings.Contains(p.Ret, "*") {
				p.Blocker = fmt.Sprintf("returns a pointer (`%s`): who frees it must be designed", p.Ret)
			} else if s, ok := ScalarOf(p.Ret); !ok {
				p.Blocker = fmt.Sprintf("uses `%s`, which is not a C scalar the bridge knows", p.Ret)
			} else {
				p.Ret = spelling(p.Ret)
				_ = s
			}
		}
		if p.Blocker == "" && printsOutput(n, tree) {
			p.Blocker = "prints to standard output, which the C bridge does not record (C records its `out` and `buffer` arguments, not printed text)"
		}
		out = append(out, p)
	}
	return out
}

// printsOutput reports a body that writes to standard output.
func printsOutput(n *sitter.Node, tree *syntax.Tree) bool {
	found := false
	syntax.Walk(n, func(c *sitter.Node) bool {
		if c.Kind() == "call_expression" {
			if f := c.ChildByFieldName("function"); f != nil {
				switch tree.Text(f) {
				case "printf", "puts", "putchar", "fputs", "fprintf", "fwrite", "write", "vprintf":
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// Export is the manifest export of a prototype that crosses: its length parameters left out (the
// port takes a []byte), strings and buffers as bytes, the parameters it writes in Mutates.
func Export(p Proto) core.Export {
	e := core.Export{Name: p.Name, File: p.File, Line: p.Line, Params: []core.Param{}, TypeParams: []string{}, Returns: "void"}
	if p.Ret != "void" {
		s, _ := ScalarOf(p.Ret)
		e.Returns = s.Dialect
	}
	for _, q := range p.Params {
		switch q.Kind {
		case Len:
			continue
		case Str, Bytes:
			e.Params = append(e.Params, core.Param{Name: q.Name, TSType: "pybytes"})
		case Buffer:
			e.Params = append(e.Params, core.Param{Name: q.Name, TSType: "pybytes"})
			e.Mutates = append(e.Mutates, q.Name)
		case Out:
			s := scalars[q.Scalar]
			e.Params = append(e.Params, core.Param{Name: q.Name, TSType: s.Dialect})
			e.Mutates = append(e.Mutates, q.Name)
		default:
			s, _ := ScalarOf(q.Scalar)
			e.Params = append(e.Params, core.Param{Name: q.Name, TSType: s.Dialect})
		}
	}
	return e
}

// UnitPrototypes are the prototypes of every `.c` file of the unit (a file, or a folder's files).
func UnitPrototypes(root, unit string) ([]Proto, []string, error) {
	unit = strings.TrimPrefix(unit, "./")
	var files []string
	full := filepath.Join(root, unit)
	st, err := os.Stat(full)
	if err != nil {
		return nil, nil, err
	}
	if st.IsDir() {
		entries, err := os.ReadDir(full)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".c") {
				files = append(files, filepath.ToSlash(filepath.Join(unit, e.Name())))
			}
		}
	} else {
		files = []string{filepath.ToSlash(unit)}
	}
	var out []Proto
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			return nil, nil, err
		}
		out = append(out, Prototypes(root, f, src)...)
	}
	return out, files, nil
}

// Exports reads one unit: the functions that cross, and those that stay in C with the reason.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	protos, files, err := UnitPrototypes(root, unit)
	if err != nil {
		return nil, err
	}
	ux := &core.UnitExports{Files: files}
	for _, p := range protos {
		if p.Blocker != "" {
			ux.Kept = append(ux.Kept, core.Kept{Name: p.Name, File: p.File, Line: p.Line, Reason: p.Blocker})
			continue
		}
		ux.Exports = append(ux.Exports, Export(p))
	}
	return ux, nil
}

// ProtoMap is the unit's crossing prototypes by name, read from the original at root.
func ProtoMap(root string, m *core.Manifest) (map[string]Proto, error) {
	out := map[string]Proto{}
	seen := map[string]bool{}
	for _, e := range m.Exports {
		if seen[e.File] {
			continue
		}
		seen[e.File] = true
		src, err := os.ReadFile(filepath.Join(root, e.File))
		if err != nil {
			return nil, err
		}
		for _, p := range Prototypes(root, e.File, src) {
			if p.Blocker == "" {
				out[p.Name] = p
			}
		}
	}
	for _, e := range m.Exports {
		if _, ok := out[e.Name]; !ok {
			return nil, fmt.Errorf("%s: `%s` is no longer a C function the bridge can take over: run bridge --force", e.File, e.Name)
		}
	}
	return out, nil
}
