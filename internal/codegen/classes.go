package codegen

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
)

// Class is one class of the unit as the generated code sees it: a Go type in port.go with a
// constructor `New<Type>` and one method per method of the original. Its objects live in Go;
// the caller's wrapper holds each by a handle (docs/wire.md).
type Class struct {
	Class   core.Class
	GoName  string // the Go type, e.g. TextStats
	NewName string // its constructor, e.g. NewTextStats
	Recv    string // the receiver's name in port.go, e.g. t
	Ctor    Func   // the constructor's parameters, GoName NewName; Ret is unused
	Methods []Func // GoName is the Go method name
}

// receiverName is the receiver's name for a Go type: its first letter in lower case, as Go
// writes receivers (`self` and `this` are what staticcheck refuses).
func receiverName(goType string) string {
	r := []rune(goType)
	if len(r) == 0 {
		return "o"
	}
	return string(unicode.ToLower(r[0]))
}

// ConstructorGoName is the Go function that ports the constructor of the class name.
func ConstructorGoName(name string) string { return "New" + GoExported(name) }

// PlanClasses maps every class of the manifest to its Go type, refusing names that collide
// with each other or with the functions, and methods the generated side cannot carry: a method
// that changes an argument or prints is recorded by its results only, so it cannot be checked.
func PlanClasses(m *core.Manifest) ([]Class, error) {
	funcs, err := Plan(m)
	if err != nil {
		return nil, err
	}
	taken := map[string]string{}
	for _, f := range funcs {
		taken[f.GoName] = "the function `" + f.Export.Name + "`"
	}
	var out []Class
	for _, c := range m.Classes {
		goName := GoExported(c.Name)
		cl := Class{Class: c, GoName: goName, NewName: ConstructorGoName(c.Name), Recv: receiverName(goName)}
		for _, n := range []string{cl.GoName, cl.NewName} {
			if other, dup := taken[n]; dup {
				return nil, fmt.Errorf("class `%s` needs the Go name %s, which %s has: keep one of them in the original (bridge --keep)", c.Name, n, other)
			}
			taken[n] = "class `" + c.Name + "`"
		}
		params := c.Constructor
		if params == nil {
			params = []core.Param{}
		}
		ctor, err := planFunc(core.Export{Name: c.Name, File: c.File, Line: c.Line, Params: params, Returns: "void"}, cl.NewName, nil)
		if err != nil {
			return nil, err
		}
		cl.Ctor = ctor
		byGo := map[string]string{}
		for _, e := range c.Methods {
			if len(e.Mutates) > 0 || e.Prints {
				return nil, fmt.Errorf("`%s.%s` changes an argument or prints, which a method's recording does not see: keep class `%s` in the original (bridge --keep %s)", c.Name, e.Name, c.Name, c.Name)
			}
			f, err := planFunc(e, GoExported(e.Name), []string{cl.Recv})
			if err != nil {
				return nil, err
			}
			if other, dup := byGo[f.GoName]; dup {
				return nil, fmt.Errorf("`%s.%s` and `%s.%s` both become the Go method %s: keep class `%s` in the original (bridge --keep %s)", c.Name, other, c.Name, e.Name, f.GoName, c.Name, c.Name)
			}
			byGo[f.GoName] = e.Name
			cl.Methods = append(cl.Methods, f)
		}
		out = append(out, cl)
	}
	return out, nil
}

// portClasses writes the stubs of the classes into port.go.
func portClasses(b *strings.Builder, classes []Class) {
	for _, c := range classes {
		k := c.Class
		fmt.Fprintf(b, "\n// %s is the port of class `%s` (%s:%d). Give it the state the original's\n// instances keep; the caller's wrapper holds each one by a handle.\ntype %s struct{}\n",
			c.GoName, k.Name, k.File, k.Line, c.GoName)
		fmt.Fprintf(b, "\n// %s is the port of the constructor of `%s` (%s:%d).\n", c.NewName, k.Name, k.File, k.Line)
		defaultsDoc(b, c.Ctor)
		fmt.Fprintf(b, "func %s(%s) (*%s, error) {\n\tpanic(%q)\n}\n", c.NewName, paramList(c.Ctor), c.GoName, core.StubMarker+": "+k.Name)
		for _, f := range c.Methods {
			e := f.Export
			fmt.Fprintf(b, "\n// %s is the port of `%s.%s` (%s:%d).\n", f.GoName, k.Name, e.Name, e.File, e.Line)
			defaultsDoc(b, f)
			fmt.Fprintf(b, "func (%s *%s) %s(%s) %s {\n\tpanic(%q)\n}\n", c.Recv, c.GoName, f.GoName, paramList(f), results(f), core.StubMarker+": "+k.Name+"."+e.Name)
		}
	}
}

func defaultsDoc(b *strings.Builder, f Func) {
	for _, p := range f.Params {
		switch {
		case p.Default != "" && HasLiteralDefault(p.Param):
			fmt.Fprintf(b, "//\n// %s defaults to %s in the original; the caller's wrapper fills it in.\n", p.GoName, p.Default)
		case p.Default != "":
			fmt.Fprintf(b, "//\n// %s defaults to %s in the original: nil means the caller left it out.\n", p.GoName, p.Default)
		}
	}
}

func paramList(f Func) string {
	var params []string
	for _, p := range f.Params {
		params = append(params, p.GoName+" "+p.GoParamType())
	}
	if f.Prints {
		params = append(params, "stdout *strings.Builder")
	}
	return strings.Join(params, ", ")
}

func results(f Func) string {
	if t := GoType(f.Ret); t != "" {
		return "(" + t + ", error)"
	}
	return "error"
}

// decodeArgs writes the decoding of f's arguments into arg0, arg1, ..., returning on a bad one
// with fail(err).
func decodeArgs(b *strings.Builder, f Func, fail string) []string {
	var call []string
	for i, p := range f.Params {
		fmt.Fprintf(b, "\targ%d, err := goany.Arg(a, %d, %s, %s)\n\tif err != nil {\n\t\treturn %s\n\t}\n",
			i, i, strconv.Quote(p.Name), decoder(p.Type), fail)
		if p.Mutated && !strings.HasPrefix(p.GoParamType(), "*goany.Map[") {
			call = append(call, fmt.Sprintf("&arg%d", i))
		} else {
			call = append(call, fmt.Sprintf("arg%d", i))
		}
	}
	return call
}

// wireClasses writes the class table and its functions into wire.go.
func wireClasses(b *strings.Builder, lang core.Lang, classes []Class) {
	b.WriteString("\n// classes are the classes GoAnythingCall constructs and calls, by the original's names.\nvar classes = map[string]goany.Class{\n")
	for _, c := range classes {
		fmt.Fprintf(b, "\t%q: {New: new%s, Methods: map[string]goany.Method{\n", c.Class.Name, c.GoName)
		for _, f := range c.Methods {
			fmt.Fprintf(b, "\t\t%q: method%s_%s,\n", f.Export.Name, c.GoName, f.GoName)
		}
		b.WriteString("\t}},\n")
	}
	b.WriteString("}\n")
	for _, c := range classes {
		fmt.Fprintf(b, "\nfunc new%s(a *goany.Args) (any, error) {\n", c.GoName)
		call := decodeArgs(b, c.Ctor, "nil, err")
		fmt.Fprintf(b, "\treturn port.%s(%s)\n}\n", c.NewName, strings.Join(call, ", "))
		for _, f := range c.Methods {
			fmt.Fprintf(b, "\nfunc method%s_%s(object any, a *goany.Args) goany.Answer {\n", c.GoName, f.GoName)
			fmt.Fprintf(b, "\tself := object.(*port.%s)\n", c.GoName)
			call := decodeArgs(b, f, "goany.Fail(err)")
			target := fmt.Sprintf("self.%s(%s)", f.GoName, strings.Join(call, ", "))
			if GoType(f.Ret) == "" {
				assign := ":="
				if len(f.Params) > 0 {
					assign = "="
				}
				fmt.Fprintf(b, "\terr %s %s\n\treturn goany.Return(%s, err)\n}\n", assign, target, none(lang, f.Ret))
				continue
			}
			fmt.Fprintf(b, "\tout, err := %s\n\treturn goany.Return(%s(out), err)\n}\n", target, encoder(lang, f.Ret))
		}
	}
}
