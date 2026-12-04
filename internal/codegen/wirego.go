package codegen

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// The binary wire (docs/wire.md, rust-anything's `wire.rs` and `codegen_tswire.rs`): a call
// whose arguments have the declared shape crosses as compact bytes, encoded and decoded by code
// generated here per function, on both sides. JSON stays the wire for what the binary one does
// not carry: a call whose arguments have another shape at run time goes through GoAnythingCall,
// so its answer is exactly what it was before.

// ABIWire is the third symbol of a port module, the binary wire:
//
//	int64_t GoAnythingWire(int64_t op, int64_t handle, const uint8_t* in, size_t len, uint8_t* out, size_t cap);
const ABIWire = "GoAnythingWire"

// WireVersion is the first line of the wire table a library answers (goany.TableText).
const WireVersion = "goany-wire/1"

// Wired reports whether a function crosses the binary wire, as rust-anything's `wire_fns`
// decides: synchronous, with no effects (a function that changes its arguments or prints answers
// with more than a result), no rest parameter, and types the wire carries in the source language.
func Wired(lang core.Lang, f Func) bool {
	if f.Export.IsAsync || f.Prints {
		return false
	}
	for _, p := range f.Params {
		if p.Rest || p.Mutated || !wireable(lang, p.Type, false) {
			return false
		}
	}
	return f.Ret.Kind == Unit || wireable(lang, f.Ret, true)
}

// wireable is whether the binary wire carries t from the source language (a parameter) or back
// (a result).
func wireable(lang core.Lang, t Type, result bool) bool {
	switch t.Kind {
	case Str, Float, Int, Bool, JSON:
		return true
	case Bytes, Path:
		return traits(lang).WireBytes()
	case Slice:
		return wireable(lang, *t.Elem, result)
	case Opt:
		switch t.Elem.Kind {
		case Unit:
			return false
		case Map:
			return result && lang != core.LangTS && wireable(lang, *t.Elem.Elem, result)
		}
		return wireable(lang, *t.Elem, result)
	case Map:
		// A TS/JS map result keeps the JSON wire, where plainObject wraps a key that looks like
		// a marker; the binary wire's reader would take it for one.
		return result && lang != core.LangTS && wireable(lang, *t.Elem, result)
	}
	return false
}

// WiredFuncs are the functions of the manifest that cross the binary wire, in manifest order:
// a function's index on the wire is its position here.
func WiredFuncs(m *core.Manifest) ([]Func, error) {
	funcs, err := Plan(m)
	if err != nil {
		return nil, err
	}
	var out []Func
	for _, f := range funcs {
		if Wired(m.Language, f) {
			out = append(out, f)
		}
	}
	return out, nil
}

// goRead is a Go expression reading a value of t from the reader r.
func goRead(lang core.Lang, t Type) string {
	switch t.Kind {
	case Str:
		return "r.String()"
	case Path:
		// A path crosses as its name's bytes: a name that is not UTF-8 keeps them.
		return "string(r.Bytes())"
	case Float:
		return "r.Float()"
	case Int:
		if traits(lang).FloatNumbers() {
			return "r.IntFromFloat()"
		}
		return "r.Int()"
	case Bool:
		return "r.Bool()"
	case Bytes:
		return "r.Bytes()"
	case Slice:
		return fmt.Sprintf("goany.ReadSlice(r, func(r *goany.Reader) %s { return %s })", GoType(*t.Elem), goRead(lang, *t.Elem))
	case Opt:
		if t.Elem.Kind == JSON {
			return "r.Value()"
		}
		return fmt.Sprintf("goany.ReadPtr(r, func(r *goany.Reader) %s { return %s })", GoType(*t.Elem), goRead(lang, *t.Elem))
	}
	return "r.Value()"
}

// goWrite is a Go statement writing x, of type t, to the writer w.
func goWrite(lang core.Lang, t Type, x string) string {
	inner := func(e Type) string {
		return fmt.Sprintf("func(w *goany.Writer, x %s) { %s }", GoType(e), goWrite(lang, e, "x"))
	}
	switch t.Kind {
	case Str:
		return "w.String(" + x + ")"
	case Path:
		return "w.WriteBytes([]byte(" + x + "))"
	case Float:
		return "w.Float(" + x + ")"
	case Int:
		if traits(lang).FloatNumbers() {
			return "w.IntAsFloat(" + x + ")"
		}
		return "w.Int(" + x + ")"
	case Bool:
		return "w.Bool(" + x + ")"
	case Bytes:
		return "w.WriteBytes(" + x + ")"
	case Slice:
		return fmt.Sprintf("goany.WriteSlice(w, %s, %s)", x, inner(*t.Elem))
	case Opt:
		switch t.Elem.Kind {
		case JSON:
			return "w.Value(" + x + ")"
		case Map:
			return fmt.Sprintf("goany.WriteOptMap(w, %s, %s)", x, inner(*t.Elem.Elem))
		}
		return fmt.Sprintf("goany.WritePtr(w, %s, %s)", x, inner(*t.Elem))
	case Map:
		return fmt.Sprintf("goany.WriteMap(w, %s, %s)", x, inner(*t.Elem))
	}
	return "w.Value(" + x + ")"
}

// wireGoFuncs writes the binary wire's side of wire.go: one function per wired export and the
// table GoAnythingWire answers from.
func wireGoFuncs(b *strings.Builder, m *core.Manifest, batches []BatchPlan) error {
	wired, err := WiredFuncs(m)
	if err != nil {
		return err
	}
	for _, f := range wired {
		fmt.Fprintf(b, "\n// wire%s is `%s` over the binary wire.\nfunc wire%s(r *goany.Reader, w *goany.Writer) error {\n", f.GoName, f.Export.Name, f.GoName)
		var args []string
		for i, p := range f.Params {
			fmt.Fprintf(b, "\targ%d := %s\n", i, goRead(m.Language, p.Type))
			args = append(args, fmt.Sprintf("arg%d", i))
		}
		b.WriteString("\tif r.Finish() != nil {\n\t\treturn goany.ErrFallback\n\t}\n")
		call := fmt.Sprintf("port.%s(%s)", f.GoName, strings.Join(args, ", "))
		if GoType(f.Ret) == "" {
			fmt.Fprintf(b, "\treturn %s\n}\n", call)
			continue
		}
		fmt.Fprintf(b, "\tout, err := %s\n\tif err != nil {\n\t\treturn err\n\t}\n\t%s\n\treturn nil\n}\n", call, goWrite(m.Language, f.Ret, "out"))
	}
	b.WriteString("\n// wireTable is what GoAnythingWire answers: the functions that cross the binary wire, by\n// index, and the batch classes.\nvar wireTable = &goany.WireTable{\n\tFuncs: []goany.WireFunc{")
	for _, f := range wired {
		fmt.Fprintf(b, "wire%s, ", f.GoName)
	}
	b.WriteString("},\n\tNames: []string{")
	for _, f := range wired {
		fmt.Fprintf(b, "%q, ", f.Export.Name)
	}
	b.WriteString("},\n\tBatches: []goany.BatchClass{")
	for _, p := range batches {
		fmt.Fprintf(b, "{Name: %q, New: new%s}, ", p.Class, p.Class)
	}
	b.WriteString("},\n}\n")
	for _, p := range batches {
		wireGoBatch(b, m.Language, p)
	}
	return nil
}

// WireTableText is what the library built from m answers to OpTable (goany.TableText): the
// wrappers compare it with what they were generated with before they call anything by index.
func WireTableText(m *core.Manifest) (string, error) {
	wired, err := WiredFuncs(m)
	if err != nil {
		return "", err
	}
	batches, err := PlanBatches(m)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(WireVersion + "\n")
	for _, f := range wired {
		b.WriteString(f.Export.Name + "\n")
	}
	b.WriteString(";\n")
	for _, p := range batches {
		b.WriteString(p.Class + "\n")
	}
	return b.String(), nil
}
