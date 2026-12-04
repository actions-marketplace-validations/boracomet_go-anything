package rust

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// Type is a Rust type as a signature writes it, read from the tree-sitter tree.
type Type struct {
	// Name is the type's last path segment: `String`, `str`, `i32`, `Vec`, `Option`, `Result`,
	// `HashMap`, `BTreeMap`, `Box`, `dyn`; `()` for the unit type, `[]` for a slice `[T]`, `?`
	// for a type this package does not read (a tuple, an array, a function pointer, `impl`).
	Name string
	// Ref is a `&` reference, Mut a `&mut` one.
	Ref, Mut bool
	// Args are the type arguments: `Vec<T>` has one, `Result<T, E>` two.
	Args []*Type
	// Text is the type as written.
	Text string
}

var ints = map[string]bool{"i8": true, "i16": true, "i32": true, "i64": true, "isize": true,
	"u8": true, "u16": true, "u32": true, "u64": true, "usize": true}

// IsInt is an integer type the wire carries (`i128` and `u128` are not).
func (t *Type) IsInt() bool { return !t.Ref && ints[t.Name] }

// IsFloat is `f32` or `f64`.
func (t *Type) IsFloat() bool { return !t.Ref && (t.Name == "f32" || t.Name == "f64") }

// IsString is `String`, `&str` or `&String`.
func (t *Type) IsString() bool {
	return (t.Name == "String" && !t.Mut) || (t.Name == "str" && t.Ref && !t.Mut)
}

// IsMap is `HashMap` or `BTreeMap` (by value or `&`).
func (t *Type) IsMap() bool { return (t.Name == "HashMap" || t.Name == "BTreeMap") && len(t.Args) == 2 }

// IsSeq is `Vec<T>`, `&Vec<T>` or `&[T]`.
func (t *Type) IsSeq() bool {
	return (t.Name == "Vec" && len(t.Args) == 1) || (t.Name == "[]" && t.Ref && len(t.Args) == 1)
}

// ErrorRebuilt is an error type the wrapper can rebuild from the port's error text: `String`,
// or a `Box<dyn Error>` (with `Send` and `Sync` or not).
func (t *Type) ErrorRebuilt() bool {
	if t.Name == "String" && !t.Ref {
		return true
	}
	if t.Name == "Box" && len(t.Args) == 1 && t.Args[0].Name == "dyn" {
		return strings.Contains(t.Args[0].Text, "Error")
	}
	return false
}

// readType reads a type node.
func readType(n *sitter.Node, src []byte) *Type {
	t := &Type{Text: syntax.Text(n, src)}
	switch n.Kind() {
	case "primitive_type", "type_identifier":
		t.Name = t.Text
	case "scoped_type_identifier":
		if name := syntax.Field(n, "name"); name != nil {
			t.Name = syntax.Text(name, src)
		}
	case "unit_type":
		t.Name = "()"
	case "reference_type":
		inner := readType(syntax.Field(n, "type"), src)
		mut := false
		for _, c := range syntax.Children(n) {
			if c.Kind() == "mutable_specifier" {
				mut = true
			}
		}
		if inner.Ref {
			// `&&T` and the like are not read.
			return &Type{Name: "?", Text: t.Text}
		}
		inner.Ref, inner.Mut, inner.Text = true, mut, t.Text
		return inner
	case "array_type":
		if syntax.Field(n, "length") != nil {
			t.Name = "?"
			break
		}
		t.Name = "[]"
		t.Args = []*Type{readType(syntax.Field(n, "element"), src)}
	case "generic_type":
		base := readType(syntax.Field(n, "type"), src)
		t.Name = base.Name
		if args := syntax.Field(n, "type_arguments"); args != nil {
			for _, a := range syntax.NamedChildren(args) {
				switch a.Kind() {
				case "lifetime", "line_comment", "block_comment":
					continue
				}
				t.Args = append(t.Args, readType(a, src))
			}
		}
	case "dynamic_type":
		t.Name = "dyn"
	default:
		t.Name = "?"
	}
	return t
}

// Dialect is the type in the TS-like dialect of the manifest (docs/wire.md, "Types"), or why it
// cannot cross the bridge. result is true for a return type, where `()` is `void` and a `Result`
// is its `Ok` type with the `Err` as the error path.
func Dialect(t *Type, result bool) (string, string) {
	if t.Mut {
		return "", "takes a `&mut` reference: the port cannot change the caller's value through the bridge yet"
	}
	switch {
	case t.IsString():
		return "string", ""
	case t.IsInt() && (t.Name == "u64" || t.Name == "usize"):
		// Above i64::MAX: the port takes uint64, which keeps the whole range (rust-anything's
		// go_unsigned.rs gives its port u64 and usize for Go's uint64, uint and uintptr).
		return "uint", ""
	case t.IsInt():
		return "int", ""
	case t.IsFloat():
		return "number", ""
	case t.Name == "bool" && !t.Ref:
		return "boolean", ""
	case t.IsSeq():
		elem, why := Dialect(t.Args[0], false)
		if why != "" {
			return "", why
		}
		return wrapUnion(elem) + "[]", ""
	case t.Name == "Option" && len(t.Args) == 1 && !t.Ref:
		inner, why := Dialect(t.Args[0], false)
		if why != "" {
			return "", why
		}
		return inner + " | null", ""
	case t.IsMap():
		if !t.Args[0].IsString() || t.Args[0].Ref {
			return "", fmt.Sprintf("`%s` has keys that are not strings: a map crosses as an object", t.Text)
		}
		val, why := Dialect(t.Args[1], false)
		if why != "" {
			return "", why
		}
		return "Record<string, " + val + ">", ""
	case result && t.Name == "()":
		return "void", ""
	case result && t.Name == "Result" && len(t.Args) == 2:
		if !t.Args[1].ErrorRebuilt() {
			return "", fmt.Sprintf("returns `Result<_, %s>`: the wrapper rebuilds an error only as a `String` or a `Box<dyn Error>`", t.Args[1].Text)
		}
		return Dialect(t.Args[0], true)
	case t.Name == "char":
		return "", "takes or returns a `char`, which crosses no bridge yet"
	case t.Name == "i128" || t.Name == "u128":
		return "", fmt.Sprintf("uses `%s`, wider than the 64-bit integers the wire carries", t.Name)
	}
	return "", fmt.Sprintf("uses `%s`, a type that does not cross the bridge (a struct, tuple, array or trait of the crate stays in Rust)", t.Text)
}

func wrapUnion(s string) string {
	if strings.Contains(s, " | ") {
		return "(" + s + ")"
	}
	return s
}
