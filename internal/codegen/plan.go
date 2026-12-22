package codegen

import (
	"fmt"
	"go/token"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
)

// Func is one export as the generated code sees it.
type Func struct {
	Export core.Export
	GoName string // the exported Go function in port.go
	Params []Param
	Ret    Type
	Prints bool // takes `stdout *strings.Builder`
}

// Param is one parameter of a Func.
type Param struct {
	core.Param
	GoName  string
	Type    Type
	Mutated bool // the original changes it in place: a pointer in port.go
}

// GoParamType is the parameter's type in port.go.
func (p Param) GoParamType() string {
	t := GoType(p.Type)
	if p.Mutated && !strings.HasPrefix(t, "*goany.Map[") {
		return "*" + t
	}
	return t
}

// LibName is the module's name as Go, Python and the shared library spell it: `textkit-go`
// becomes `textkit_go`.
func LibName(m *core.Manifest) string { return strings.ReplaceAll(m.ModuleName, "-", "_") }

// Plan maps every export of the manifest to its Go function, refusing two exports that would
// become one Go name (`fooBar` and `foo_bar`).
func Plan(m *core.Manifest) ([]Func, error) {
	var funcs []Func
	byGo := map[string]core.Export{}
	for _, e := range m.Exports {
		f, err := planFunc(e, ExportGoName(m, e.Name), nil)
		if err != nil {
			return nil, err
		}
		if other, dup := byGo[f.GoName]; dup {
			return nil, nameClash(m.Language, other, e, f.GoName)
		}
		byGo[f.GoName] = e
		funcs = append(funcs, f)
	}
	return funcs, nil
}

// nameClash refuses two exports that become one Go function, naming both where they are and the
// `--keep` that leaves the second in the original, quoted so a shell does not expand a `$` in
// it (rust-anything's message for two exports that become one Rust name, bridge.rs).
func nameClash(lang core.Lang, a, b core.Export, goName string) error {
	original := "the original"
	if lang != "" {
		original = lang.ShortName()
	}
	return fmt.Errorf("`%s` (%s:%d) and `%s` (%s:%d) both become `%s` in Go, so the module would define it twice. "+
		"Keep one of them in %s with `--keep '%s'`, or bridge the file you want on its own (`%s bridge <root> <that file>`)",
		a.Name, a.File, a.Line, b.Name, b.File, b.Line, goName, original, b.Name, core.Name)
}

// planFunc maps one function, method or constructor to Go. reserved names are taken already
// (a method's receiver), so a parameter of that name gets a `_`.
func planFunc(e core.Export, goName string, reserved []string) (Func, error) {
	f := Func{Export: e, GoName: goName, Ret: ParseType(e.Returns), Prints: e.Prints}
	mutates := map[string]bool{}
	for _, n := range e.Mutates {
		mutates[n] = true
	}
	used := map[string]bool{}
	for _, r := range reserved {
		used[r] = true
	}
	if f.Prints {
		used["stdout"] = true
	}
	for _, p := range e.Params {
		name := GoLocal(p.Name)
		for used[name] {
			name += "_"
		}
		used[name] = true
		f.Params = append(f.Params, Param{Param: p, GoName: name, Type: ParamType(p), Mutated: mutates[p.Name]})
	}
	for n := range mutates {
		found := false
		for _, p := range e.Params {
			found = found || p.Name == n
		}
		if !found {
			return Func{}, fmt.Errorf("`%s` changes `%s` in place, which is not one of its parameters", e.Name, n)
		}
	}
	return f, nil
}

// words splits a name at underscores, non-alphanumerics and camelCase boundaries.
func words(name string) []string {
	var out []string
	var cur []rune
	rs := []rune(name)
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = nil
		}
	}
	for i, r := range rs {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && len(cur) > 0 {
			prev := rs[i-1]
			next := rune(0)
			if i+1 < len(rs) {
				next = rs[i+1]
			}
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && unicode.IsLower(next)) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

// title capitalizes a word and keeps the rest of it as written, so an initialism stays one.
func title(w string) string {
	rs := []rune(w)
	rs[0] = unicode.ToUpper(rs[0])
	return string(rs)
}

// GoExported is an export's Go name: `word_counts` and `wordCounts` are WordCounts, the rest of
// each word kept as written (`parseHTTP` is ParseHTTP); a name that would not start with an upper
// case letter gets an X: a digit, or a letter that has no upper case (`名前` is X名前), which Go
// does not export. It is the rule gate's `api` check looks the stubs up by (gate.GoName).
func GoExported(name string) string {
	ws := words(name)
	var b strings.Builder
	for _, w := range ws {
		b.WriteString(title(w))
	}
	out := b.String()
	if out == "" || !unicode.IsUpper([]rune(out)[0]) {
		out = "X" + out
	}
	return out
}

// ExportGoName is the Go function that ports the top-level export name of m: GoExported(name),
// except in a C unit where two exports spell one name two ways (`fooBar` and `foo_bar`). C
// keeps its own names (rust-anything ports both under their C names), so each of those keeps its
// C spelling with the first letter upper-cased: `FooBar` and `Foo_bar`. Other languages refuse
// the pair (Plan's nameClash), as the reference does.
func ExportGoName(m *core.Manifest, name string) string {
	goName := GoExported(name)
	if m == nil || m.Language != core.LangC {
		return goName
	}
	for _, e := range m.Exports {
		if e.Name != name && GoExported(e.Name) == goName {
			return cExported(name)
		}
	}
	return goName
}

// cExported is a C name made exported in Go: its first letter upper-cased, the rest as written.
func cExported(name string) string {
	r := []rune(name)
	if len(r) == 0 || !unicode.IsUpper(unicode.ToUpper(r[0])) {
		return "X" + name
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// GoLocal is a parameter's Go name: `max_length` is maxLength; a Go keyword gets a `_`.
func GoLocal(name string) string {
	ws := words(name)
	if len(ws) == 0 {
		return "arg"
	}
	var b strings.Builder
	b.WriteString(strings.ToLower(ws[0]))
	for _, w := range ws[1:] {
		b.WriteString(title(w))
	}
	out := b.String()
	if unicode.IsDigit([]rune(out)[0]) {
		out = "v" + out
	}
	if token.IsKeyword(out) {
		out += "_"
	}
	return out
}
