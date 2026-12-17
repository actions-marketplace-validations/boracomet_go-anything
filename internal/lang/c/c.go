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
	"slices"
	"sort"
	"strings"
	"sync"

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

func (Plugin) Lang() core.Lang      { return core.LangC }
func (Plugin) Name() string         { return "C" }
func (Plugin) Registry() string     { return "system libraries" }
func (Plugin) Extensions() []string { return []string{"c", "h"} }

// Lookup is the Go counterpart of a system library, by its header (`<zlib.h>`).
func (Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Find("c", dep) }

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
	ownHeaders.Range(func(k, _ any) bool { ownHeaders.Delete(k); return true })
	for _, f := range files {
		if h, ok := ownHeader(root, f); ok {
			ownHeaders.Store(f, h)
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

// ownHeaders are the includes of each `.c` file's own header (`a.h` beside `a.c`, or
// `include/a.h`), by the `.c` file's path, read by the last Discover: the header is the file's
// interface, not a unit of its own, so what it includes is what the unit depends on
// (rust-anything's analyze.rs own_header).
var ownHeaders sync.Map

func ownHeader(root, file string) ([]lang.Import, bool) {
	stem, ok := strings.CutSuffix(file, ".c")
	if !ok {
		return nil, false
	}
	for _, h := range []string{stem + ".h", "include/" + filepath.Base(stem) + ".h"} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(h)))
		if err == nil {
			return Plugin{}.Scan(h, string(data)).Imports, true
		}
	}
	return nil, false
}

// Scan reads one file: lines of code, `#include`s, parse errors and the risks the reference
// flags for C.
func (Plugin) Scan(path, text string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: CodeLines(text), Risks: map[risks.Risk][]int{}}
	if h, ok := ownHeaders.Load(path); ok {
		defer func() { facts.Imports = append(facts.Imports, h.([]lang.Import)...) }()
	}
	if InArchDir(path) {
		// A file under an architecture's folder (`libavutil/x86/cpu.c`) is that target's code.
		facts.AddRisk(risks.PlatformSpecific, 1)
	}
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
		case "cast_expression":
			// A number cast to a pointer is a fixed address: a register of one target.
			if ty, v := n.ChildByFieldName("type"), n.ChildByFieldName("value"); ty != nil && v != nil && strings.Contains(tree.Text(ty), "*") && v.Kind() == "number_literal" {
				facts.AddRisk(risks.PlatformSpecific, syntax.Line(n))
			}
		case "gnu_asm_expression", "bitfield_clause", "ms_declspec_modifier":
			facts.AddRisk(risks.PlatformSpecific, syntax.Line(n))
		case "type_qualifier":
			if tree.Text(n) == "volatile" {
				facts.AddRisk(risks.PlatformSpecific, syntax.Line(n))
			}
		case "attribute_specifier", "attribute_declaration":
			for _, a := range []string{"packed", "aligned", "section", "interrupt", "naked"} {
				if strings.Contains(tree.Text(n), a) {
					facts.AddRisk(risks.PlatformSpecific, syntax.Line(n))
					break
				}
			}
		case "preproc_call":
			if t := strings.TrimSpace(tree.Text(n)); strings.HasPrefix(t, "#pragma") && strings.Contains(t, "pack") {
				facts.AddRisk(risks.PlatformSpecific, syntax.Line(n))
			}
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
			case "srand":
				facts.AddRisk(risks.ClockAndRandom, syntax.Line(n))
			default:
				if clockReads[callee] {
					facts.AddRisk(risks.ClockAndRandom, syntax.Line(n))
				} else if envReads[callee] {
					facts.AddRisk(risks.SharedState, syntax.Line(n))
				}
			}
		}
		return true
	})
	return facts
}

// archDirs are the folder names of architecture-specific code (the reference's ARCH_DIRS).
var archDirs = map[string]bool{"x86": true, "x86_64": true, "i386": true, "amd64": true, "arm": true, "arm64": true,
	"aarch64": true, "ppc": true, "powerpc": true, "mips": true, "loongarch": true, "riscv": true, "sparc": true,
	"s390": true, "alpha": true, "sh4": true, "avr32": true, "bfin": true}

// InArchDir reports a file under a folder of architecture-specific code.
func InArchDir(path string) bool {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return false
	}
	for _, seg := range strings.Split(path[:i], "/") {
		if archDirs[seg] {
			return true
		}
	}
	return false
}

// Resolve: `"local.h"` is the project's, beside the including file or from the root; `<stdio.h>`
// is the system's.
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	if strings.HasPrefix(spec, "<") {
		return lang.Resolution{Kind: lang.ToPlatform, Name: spec}
	}
	candidates := []string{lang.Join(lang.Dir(from), spec), spec, lang.Join("include", spec), lang.Join("src", spec)}
	// `#include "libavutil/base64.h"` read from inside libavutil: the first folder is the
	// analyzed folder itself when no file of the project is under that name.
	if first, rest, ok := strings.Cut(spec, "/"); ok {
		under := false
		for f := range ix.Files {
			if strings.HasPrefix(f, first+"/") {
				under = true
				break
			}
		}
		if !under {
			candidates = append(candidates, rest)
		}
	}
	for _, cand := range candidates {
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
	// A typedef of a typedef (`typedef Checksum Alias;`) is followed to its base, a bounded number
	// of steps so that a cycle ends.
	for step := 0; step < 16; step++ {
		if strings.HasPrefix(bare, "enum ") {
			bare = "int"
			break
		}
		d, ok := defs[bare]
		if !ok || d == bare {
			break
		}
		bare = d
		for _, q := range []string{"const ", "volatile "} {
			if t, cut := strings.CutPrefix(bare, q); cut {
				bare, isConst = t, isConst || q == "const "
			}
		}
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
	defs2 := topFunctions(tree.Root(), tree)
	badPrints := helperEffects(defs2, tree, prints)
	badEnv := helperEffects(defs2, tree, envReads)
	badClock := helperEffects(defs2, tree, clockReads)
	for _, top := range defs2 {
		n := top.node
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
					// `const char text[]` is a `const char *`: an unsized array parameter decays.
					if d.Kind() == "array_declarator" && d.ChildByFieldName("size") == nil && pb != "" &&
						(pb == "const char" || pb == "char const" || pb == "char") {
						if inner := d.ChildByFieldName("declarator"); inner != nil && inner.Kind() == "identifier" {
							cType = pb + "*"
						}
					}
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
		if p.Blocker == "" && top.conditional {
			p.Blocker = "is under `#if`/`#ifdef`, so the recorded library may not compile it"
		}
		if p.Blocker == "" && printsOutput(n, tree) {
			p.Blocker = "prints to standard output, which the C bridge does not record (C records its `out` and `buffer` arguments, not printed text)"
		}
		if p.Blocker == "" {
			if h := firstCallIn(n, tree, badPrints); h != "" {
				p.Blocker = fmt.Sprintf("prints to standard output through `%s`, which the C bridge does not record", h)
			}
		}
		if p.Blocker == "" {
			if what := firstCall(n, tree, envReads); what != "" {
				p.Blocker = fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
			} else if h := firstCallIn(n, tree, badEnv); h != "" {
				p.Blocker = fmt.Sprintf("reads the environment through `%s`: the recording would hold this machine's value", h)
			}
		}
		if p.Blocker == "" && len(p.Params) == 0 {
			if what := firstCall(n, tree, clockReads); what != "" {
				p.Blocker = fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
			} else if h := firstCallIn(n, tree, badClock); h != "" {
				p.Blocker = fmt.Sprintf("takes nothing and reads the clock or randomness through `%s`: one recorded case is one moment", h)
			}
		}
		// A void function is seen through the `out` and `buffer` arguments it writes; without
		// one, nothing it does is recorded (rust-anything's bridge.rs `unobserved_reason`).
		if p.Blocker == "" && p.Ret == "void" && !writesBack(p.Params) {
			p.Blocker = lang.ReturnsNothingReason
		}
		out = append(out, p)
	}
	return out
}

// topFn is a function definition of the file; conditional when it sits under an `#if` that is not
// an include guard or `#if 1` (the recorded library may not compile it).
type topFn struct {
	node        *sitter.Node
	conditional bool
}

// topFunctions lists the function definitions at the top of a file, and those inside include
// guards, `#if`/`#ifdef` blocks and `extern "C"` (upstream #1957).
func topFunctions(root *sitter.Node, tree *syntax.Tree) []topFn {
	var out []topFn
	var walk func(n *sitter.Node, cond bool)
	walk = func(n *sitter.Node, cond bool) {
		for _, c := range syntax.NamedChildren(n) {
			switch c.Kind() {
			case "function_definition":
				out = append(out, topFn{c, cond})
			case "linkage_specification":
				walk(c, cond)
			case "preproc_ifdef", "preproc_if":
				inner := cond
				if c.Kind() == "preproc_if" {
					if cd := c.ChildByFieldName("condition"); cd == nil || strings.TrimSpace(tree.Text(cd)) != "1" {
						inner = true
					}
				} else if !isIncludeGuard(c, tree) {
					inner = true
				}
				walk(c, inner)
			case "declaration_list", "compound_statement":
				walk(c, cond)
			}
		}
	}
	walk(root, false)
	return out
}

// isIncludeGuard is an `#ifndef NAME` whose first line inside is `#define NAME`.
func isIncludeGuard(n *sitter.Node, tree *syntax.Tree) bool {
	if !strings.HasPrefix(strings.TrimSpace(tree.Text(n)), "#ifndef") {
		return false
	}
	name := n.ChildByFieldName("name")
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == "preproc_def" {
			d := c.ChildByFieldName("name")
			return name != nil && d != nil && tree.Text(d) == tree.Text(name)
		}
	}
	return false
}

// helperEffects are the functions of the file (static or not) that reach one of names directly or
// through another function of the file: an export calling one has the effect too (upstream #1640).
func helperEffects(fns []topFn, tree *syntax.Tree, names map[string]bool) map[string]bool {
	byName := map[string]*sitter.Node{}
	for _, f := range fns {
		d := f.node.ChildByFieldName("declarator")
		for d != nil && d.Kind() != "function_declarator" {
			d = d.ChildByFieldName("declarator")
		}
		if d != nil {
			if id := d.ChildByFieldName("declarator"); id != nil {
				byName[tree.Text(id)] = f.node
			}
		}
	}
	bad := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for name, n := range byName {
			if bad[name] {
				continue
			}
			if firstCall(n, tree, names) != "" || firstCallIn(n, tree, bad) != "" {
				bad[name] = true
				changed = true
			}
		}
	}
	return bad
}

// firstCallIn is firstCall for a set of helper names.
func firstCallIn(n *sitter.Node, tree *syntax.Tree, names map[string]bool) string {
	if len(names) == 0 {
		return ""
	}
	return firstCall(n, tree, names)
}

// writesBack reports a parameter the C bridge records back after the call.
func writesBack(params []CParam) bool {
	for _, q := range params {
		if q.Kind == Buffer || q.Kind == Out {
			return true
		}
	}
	return false
}

// prints are the calls that write to standard output (or to a stream or descriptor that may be
// it). A member call through a pointer (`ops->putc(c)`) is not one of them.
var prints = map[string]bool{
	"printf": true, "vprintf": true, "puts": true, "putchar": true, "putc": true, "fputc": true,
	"fputs": true, "fprintf": true, "vfprintf": true, "dprintf": true, "vdprintf": true, "fwrite": true,
	"write": true, "putchar_unlocked": true, "putc_unlocked": true, "fputc_unlocked": true,
	"fputs_unlocked": true, "fwrite_unlocked": true, "putwchar": true, "putwc": true, "fputwc": true,
	"fputws": true, "wprintf": true, "fwprintf": true, "vwprintf": true, "vfwprintf": true,
}

// envReads are the calls that read this machine's environment: variables, host, process and user.
var envReads = map[string]bool{
	"getenv": true, "secure_getenv": true, "gethostname": true, "getpid": true, "getppid": true,
	"getlogin": true, "getlogin_r": true, "getuid": true, "geteuid": true, "getgid": true, "getegid": true, "getcwd": true, "uname": true,
	"realpath": true, "sysconf": true, "getgroups": true,
}

// clockReads are the calls that read the clock or a random source (rust-anything's effects.rs
// clock list for C): a function that takes nothing and calls one gives a different answer each
// call.
var clockReads = map[string]bool{
	"time": true, "rand": true, "clock": true, "clock_gettime": true, "gettimeofday": true,
	"timespec_get": true, "random": true, "arc4random": true, "arc4random_uniform": true,
	"arc4random_buf": true, "drand48": true, "erand48": true, "lrand48": true, "nrand48": true,
	"mrand48": true, "jrand48": true, "rand_r": true, "getentropy": true, "getrandom": true,
	"mkstemp": true, "mkdtemp": true,
}

// printsOutput reports a body that writes to standard output.
func printsOutput(n *sitter.Node, tree *syntax.Tree) bool { return firstCall(n, tree, prints) != "" }

// firstCall is the name of the first plain call in n to one of names, or "". The tree has the
// callee apart from its arguments, so `getenv ("HOME")` is the call it reads.
func firstCall(n *sitter.Node, tree *syntax.Tree, names map[string]bool) string {
	found := ""
	syntax.Walk(n, func(c *sitter.Node) bool {
		if c.Kind() == "call_expression" {
			if f := c.ChildByFieldName("function"); f != nil && f.Kind() == "identifier" && names[tree.Text(f)] {
				found = tree.Text(f)
			}
		}
		return found == ""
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
		src, err := lang.ReadSource(filepath.Join(root, f))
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

// CalledImplementations are the project's `.c` files, beside the headers unit includes with
// quotes, that define a function one of ported calls: a port replaces those too, since Go
// cannot call back into them. Calls from functions kept in C do not count (rust-anything's
// called_implementations).
func CalledImplementations(root, unit string, ported []string) []string {
	src, err := os.ReadFile(filepath.Join(root, unit))
	if err != nil {
		return nil
	}
	tree, err := syntax.Parse(syntax.C, src)
	if err != nil {
		return nil
	}
	defer tree.Close()
	isPorted := map[string]bool{}
	for _, p := range ported {
		isPorted[p] = true
	}
	callees := map[string]bool{}
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() != "function_definition" {
			continue
		}
		d := n.ChildByFieldName("declarator")
		for d != nil && d.Kind() != "function_declarator" {
			d = d.ChildByFieldName("declarator")
		}
		if d == nil || d.ChildByFieldName("declarator") == nil || !isPorted[tree.Text(d.ChildByFieldName("declarator"))] {
			continue
		}
		syntax.Walk(n, func(c *sitter.Node) bool {
			if c.Kind() == "call_expression" {
				if f := c.ChildByFieldName("function"); f != nil {
					callees[tree.Text(f)] = true
				}
			}
			return true
		})
	}
	var headers []string
	syntax.Walk(tree.Root(), func(c *sitter.Node) bool {
		if c.Kind() == "preproc_include" {
			if p := c.ChildByFieldName("path"); p != nil && p.Kind() == "string_literal" {
				headers = append(headers, strings.Trim(tree.Text(p), `"`))
			}
		}
		return true
	})
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if r, err := filepath.EvalSymlinks(rootAbs); err == nil {
		rootAbs = r
	}
	unitAbs, _ := filepath.EvalSymlinks(filepath.Join(root, unit))
	dir := filepath.Dir(unit)
	var out []string
	for _, h := range headers {
		stem, ok := strings.CutSuffix(h, ".h")
		if !ok || filepath.IsAbs(stem) {
			continue
		}
		candidates := []string{filepath.Join(dir, stem+".c"), stem + ".c"}
		if _, rest, ok := strings.Cut(stem, "/"); ok {
			candidates = append(candidates, rest+".c")
		}
		file := ""
		for _, c := range candidates {
			abs, err := filepath.EvalSymlinks(filepath.Join(root, c))
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(rootAbs, abs)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			if st, err := os.Stat(abs); err == nil && !st.IsDir() {
				file = filepath.ToSlash(rel)
				break
			}
		}
		if file == "" || slices.Contains(out, file) {
			continue
		}
		if abs, err := filepath.EvalSymlinks(filepath.Join(root, file)); err == nil && abs == unitAbs {
			continue
		}
		text, _ := os.ReadFile(filepath.Join(root, file))
		for _, p := range Prototypes("", file, text) {
			if callees[p.Name] {
				out = append(out, file)
				break
			}
		}
	}
	return out
}
