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
	byGo := map[string]string{}
	for _, e := range m.Exports {
		f := Func{Export: e, GoName: GoExported(e.Name), Ret: ParseType(e.Returns), Prints: e.Prints}
		if other, dup := byGo[f.GoName]; dup {
			return nil, fmt.Errorf("`%s` and `%s` both become the Go function %s: keep one of them in the original (bridge --keep)", other, e.Name, f.GoName)
		}
		byGo[f.GoName] = e.Name
		mutates := map[string]bool{}
		for _, n := range e.Mutates {
			mutates[n] = true
		}
		used := map[string]bool{}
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
				return nil, fmt.Errorf("`%s` changes `%s` in place, which is not one of its parameters", e.Name, n)
			}
		}
		funcs = append(funcs, f)
	}
	return funcs, nil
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

func title(w string) string {
	rs := []rune(strings.ToLower(w))
	rs[0] = unicode.ToUpper(rs[0])
	return string(rs)
}

// GoExported is an export's Go name: `word_counts` and `wordCounts` are WordCounts.
func GoExported(name string) string {
	ws := words(name)
	if len(ws) == 0 {
		return "Fn"
	}
	var b strings.Builder
	for _, w := range ws {
		b.WriteString(title(w))
	}
	out := b.String()
	if unicode.IsDigit([]rune(out)[0]) {
		out = "Fn" + out
	}
	return out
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
