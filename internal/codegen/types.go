// Package codegen writes the files of a port module: the stubs to port (`port/port.go`), the
// generated cgo side (`main.go`, `wire.go`), the runtime (`goany/goany.go`) and the wrapper the
// source language loads (`python/<name>/__init__.py`, `index.cjs`). It is rust-anything's
// `codegen.rs`, `codegen_py.rs` and `codegen_ffi.rs` with Go as the target.
//
// Every type is read from the TS-like dialect the language plugins write into the manifest and
// mapped to Go by the rules of rust-anything's `RType::from_ts`, with two changes Go needs:
// `Record<string, T>` is an insertion-ordered `*goany.Map[T]` (a Go map iterates in random
// order), and an optional value is a pointer.
package codegen

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Kind is what a dialect type is to the port.
type Kind int

const (
	Str   Kind = iota // string
	Float             // number: float64
	Int               // int: int64
	Bool              // boolean
	Bytes             // pybytes: []byte
	Path              // pypath: string, {"$path": ..} on the wire
	Unit              // void, undefined, None: no value
	Slice             // T[]: []T
	Opt               // T | undefined, T | null, x?: T: *T
	Map               // Record<string, T>: *goany.Map[T]
	JSON              // anything structured: goany.Value
	Uint              // uint: uint64, an unsigned 64-bit integer (Rust u64 and usize, Swift UInt64 and UInt)
	Big               // pyint: *big.Int, an int of any size, where the port chose it (bigint.go)
)

// Type is a dialect type as the port sees it.
type Type struct {
	Kind Kind
	Elem *Type // Slice, Opt, Map
	// For Opt: the union named null and not undefined, so a JS caller gets null for nil.
	Null bool
}

func (t Type) String() string {
	switch t.Kind {
	case Str:
		return "string"
	case Float:
		return "float64"
	case Int:
		return "int64"
	case Uint:
		return "uint64"
	case Big:
		return "bigint"
	case Bool:
		return "bool"
	case Bytes:
		return "[]byte"
	case Path:
		return "path"
	case Unit:
		return "unit"
	case Slice:
		return "[]" + t.Elem.String()
	case Opt:
		return "?" + t.Elem.String()
	case Map:
		return "map[" + t.Elem.String() + "]"
	}
	return "json"
}

func elem(k Kind, e Type) Type { return Type{Kind: k, Elem: &e} }

// ContainsJSON reports a JSON value anywhere in t.
func (t Type) ContainsJSON() bool {
	if t.Kind == JSON {
		return true
	}
	if t.Elem != nil {
		return t.Elem.ContainsJSON()
	}
	return false
}

// ParseType reads a dialect type, as `RType::from_ts` does.
func ParseType(ts string) Type {
	ts = strings.TrimSpace(ts)
	ts = strings.TrimSpace(strings.TrimPrefix(ts, "readonly "))
	if inner, ok := strings.CutPrefix(ts, "("); ok {
		if inner, ok := strings.CutSuffix(inner, ")"); ok && balanced(inner) {
			return ParseType(inner)
		}
	}
	if inner, ok := cutWrapper(ts, "Promise<"); ok {
		return ParseType(inner)
	}
	if parts := SplitTop(ts, '|'); len(parts) > 1 {
		var rest []string
		null, undef := false, false
		for _, p := range parts {
			switch strings.TrimSpace(p) {
			case "null":
				null = true
			case "undefined", "void":
				undef = true
			default:
				rest = append(rest, p)
			}
		}
		nullish := null || undef
		wrap := func(t Type) Type {
			if !nullish {
				return t
			}
			if t.Kind == Opt {
				t.Null = t.Null && null && !undef
				return t
			}
			return Type{Kind: Opt, Elem: &t, Null: null && !undef}
		}
		allLiterals := len(rest) > 0
		for _, p := range rest {
			allLiterals = allLiterals && isStringLiteral(p)
		}
		switch {
		case allLiterals:
			return wrap(Type{Kind: Str})
		case len(rest) == 1:
			return wrap(ParseType(rest[0]))
		case len(rest) == 0:
			return Type{Kind: Unit}
		}
		return Type{Kind: JSON}
	}
	if inner, ok := strings.CutSuffix(ts, "[]"); ok {
		inner = strings.TrimSuffix(strings.TrimPrefix(inner, "("), ")")
		return elem(Slice, ParseType(inner))
	}
	for _, w := range []string{"Array<", "ReadonlyArray<"} {
		if inner, ok := cutWrapper(ts, w); ok {
			return elem(Slice, ParseType(inner))
		}
	}
	if inner, ok := cutWrapper(ts, "Record<"); ok {
		if kv := SplitTop(inner, ','); len(kv) == 2 && strings.TrimSpace(kv[0]) == "string" {
			return elem(Map, ParseType(kv[1]))
		}
		return Type{Kind: JSON}
	}
	if strings.HasPrefix(ts, "asserts ") {
		return Type{Kind: Unit}
	}
	if subject, _, ok := strings.Cut(ts, " is "); ok && isIdent(strings.TrimSpace(subject)) {
		return Type{Kind: Bool}
	}
	switch ts {
	case "string":
		return Type{Kind: Str}
	case "number":
		return Type{Kind: Float}
	case "int":
		return Type{Kind: Int}
	case "uint":
		return Type{Kind: Uint}
	case "pyint":
		return Type{Kind: Big}
	case "boolean":
		return Type{Kind: Bool}
	case "pybytes":
		return Type{Kind: Bytes}
	case "pypath":
		return Type{Kind: Path}
	case "void", "undefined", "None":
		return Type{Kind: Unit}
	}
	if isStringLiteral(ts) {
		return Type{Kind: Str}
	}
	return Type{Kind: JSON}
}

// ParamType is a parameter's type for the port: a rest parameter is a slice, an optional one is
// an Opt (undefined when left out), unless its default is a literal the wrapper fills in, in
// which case the port always gets a value (rust-anything's `port_param_type`). A Record is a
// goany.Value here: `record` hands a structured parameter values of other shapes too, as a
// caller may, and the port has to answer what the original answers to them. A Record the port
// itself typed (p.Typed, written by `refresh`) stays a *goany.Map, as rust-anything's refresh
// keeps the port's own `HashMap` parameter.
func ParamType(p core.Param) Type {
	base := ParseType(p.TSType)
	if !p.Typed {
		base = withoutMaps(base)
	}
	if p.Rest && base.Kind != Slice {
		base = elem(Slice, base)
	}
	if p.Optional && !HasLiteralDefault(p) && base.Kind != Opt && base.Kind != Unit {
		return Type{Kind: Opt, Elem: &base}
	}
	return base
}

func withoutMaps(t Type) Type {
	switch t.Kind {
	case Map:
		return Type{Kind: JSON}
	case Slice, Opt:
		e := withoutMaps(*t.Elem)
		t.Elem = &e
	}
	return t
}

// HasLiteralDefault reports a parameter whose default the wrapper can write as it is: a boolean,
// a number or a plain quoted string (rust-anything's `has_literal_default`).
func HasLiteralDefault(p core.Param) bool {
	return p.Optional && p.Default != "" && literalDefault(p.Default)
}

func literalDefault(d string) bool {
	d = strings.TrimSpace(d)
	switch d {
	case "True", "true", "False", "false":
		return true
	case "None", "":
		return false
	}
	digits := strings.ReplaceAll(d, "_", "")
	if isNumber(digits) {
		return true
	}
	q := d[0]
	if (q != '"' && q != '\'') || len(d) < 2 || d[len(d)-1] != q {
		return false
	}
	inner := d[1 : len(d)-1]
	return !strings.ContainsAny(inner, "\\\"'")
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	s = strings.TrimPrefix(s, "-")
	digits, dot, exp := 0, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '.' && !dot && !exp:
			dot = true
		case (c == 'e' || c == 'E') && !exp && digits > 0:
			exp = true
			if i+1 < len(s) && (s[i+1] == '-' || s[i+1] == '+') {
				i++
			}
		default:
			return false
		}
	}
	return digits > 0
}

func cutWrapper(ts, prefix string) (string, bool) {
	inner, ok := strings.CutPrefix(ts, prefix)
	if !ok {
		return "", false
	}
	return strings.CutSuffix(inner, ">")
}

func isStringLiteral(ts string) bool {
	ts = strings.TrimSpace(ts)
	return len(ts) >= 2 && ((ts[0] == '\'' && ts[len(ts)-1] == '\'') || (ts[0] == '"' && ts[len(ts)-1] == '"') || (ts[0] == '`' && ts[len(ts)-1] == '`'))
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r == '_' || r == '$' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127) {
			return false
		}
	}
	return true
}

func balanced(ts string) bool {
	depth := 0
	for _, c := range ts {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

// SplitTop splits on sep outside brackets; the `>` of an arrow (`=>`) closes nothing.
func SplitTop(ts string, sep rune) []string {
	var out []string
	depth, start := 0, 0
	var prev rune
	for i, c := range ts {
		arrow := c == '>' && prev == '='
		prev = c
		switch {
		case arrow:
		case c == '<' || c == '(' || c == '[' || c == '{':
			depth++
		case c == '>' || c == ')' || c == ']' || c == '}':
			depth--
		case c == sep && depth == 0:
			out = append(out, strings.TrimSpace(ts[start:i]))
			start = i + len(string(c))
		}
	}
	out = append(out, strings.TrimSpace(ts[start:]))
	kept := out[:0]
	for _, p := range out {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return kept
}

// GoType is t as written in port.go.
func GoType(t Type) string {
	switch t.Kind {
	case Str, Path:
		return "string"
	case Float:
		return "float64"
	case Int:
		return "int64"
	case Uint:
		return "uint64"
	case Big:
		return "*big.Int"
	case Bool:
		return "bool"
	case Bytes:
		return "[]byte"
	case Unit:
		return ""
	case Slice:
		return "[]" + GoType(*t.Elem)
	case Opt:
		switch t.Elem.Kind {
		case Map, JSON, Big:
			// nil (a map, a *big.Int) or null/undefined (a value) already says "none".
			return GoType(*t.Elem)
		case Unit:
			return ""
		}
		return "*" + GoType(*t.Elem)
	case Map:
		return "*goany.Map[" + GoType(*t.Elem) + "]"
	}
	return "goany.Value"
}

// usesGoany reports a goany type in t.
func usesGoany(t Type) bool {
	return t.Kind == Map || t.Kind == JSON || (t.Elem != nil && usesGoany(*t.Elem))
}

// none is how nil crosses back: Python's None is null; JS gets undefined unless the type said null.
func none(lang core.Lang, t Type) string {
	if traits(lang).NoneIsNull() || t.Null {
		return "goany.Null()"
	}
	return "goany.Undefined()"
}

// decoder is the goany decoder expression for t.
func decoder(t Type) string {
	switch t.Kind {
	case Str:
		return "goany.String"
	case Float:
		return "goany.Float64"
	case Int:
		return "goany.Int64"
	case Uint:
		return "goany.Uint64"
	case Big:
		return "goany.BigInt"
	case Bool:
		return "goany.Boolean"
	case Bytes:
		return "goany.Bytes"
	case Path:
		return "goany.Path"
	case Slice:
		return "goany.Slice(" + decoder(*t.Elem) + ")"
	case Opt:
		switch t.Elem.Kind {
		case JSON:
			return "goany.JSON"
		case Big:
			return "goany.OptBigInt"
		case Map:
			return "goany.OptMap(" + decoder(*t.Elem.Elem) + ")"
		}
		return "goany.Ptr(" + decoder(*t.Elem) + ")"
	case Map:
		return "goany.MapOf(" + decoder(*t.Elem) + ")"
	}
	return "goany.JSON"
}

// PlainObject is the function wire.go defines, for a TS/JS unit whose results include a typed
// map, to wrap an object that looks like a JS marker.
const PlainObject = "plainObject"

// plainObjectGo is that function: the markers are the JS wrapper's (node.go's MARKERS).
const plainObjectGo = `
// plainObject wraps an object whose one key is a JS marker's, so the caller gets the plain
// object back and not a Map, a Date or a Set.
func plainObject(v goany.Value) goany.Value {
	if ms := v.Members(); len(ms) == 1 {
		switch ms[0].Key {
		case "$undefined", "$num", "$bigint", "$utf16", "$map", "$set", "$date", "$bytes", "$buffer", "$typed", "$object":
			return goany.Object(goany.Member{Key: "$object", Value: v})
		}
	}
	return v
}
`

// encoder is the goany encoder expression for t.
func encoder(lang core.Lang, t Type) string {
	switch t.Kind {
	case Str:
		return "goany.EncString"
	case Float:
		return "goany.EncFloat"
	case Int:
		return "goany.EncInt"
	case Uint:
		return "goany.EncUint"
	case Big:
		return "goany.EncBigInt"
	case Bool:
		return "goany.EncBool"
	case Bytes:
		return "goany.EncBytes"
	case Path:
		return "goany.EncPath"
	case Slice:
		return "goany.EncSlice(" + encoder(lang, *t.Elem) + ")"
	case Opt:
		switch t.Elem.Kind {
		case JSON:
			return "goany.EncJSON"
		case Big:
			return "goany.EncBigInt"
		case Map:
			if lang == core.LangTS {
				return fmt.Sprintf("func(m *goany.Map[%s]) goany.Value {\n\tif m == nil {\n\t\treturn %s\n\t}\n\treturn %s(goany.EncMap(%s)(m))\n}",
					GoType(*t.Elem.Elem), none(lang, t), PlainObject, encoder(lang, *t.Elem.Elem))
			}
			return "goany.EncOptMap(" + encoder(lang, *t.Elem.Elem) + ", " + none(lang, t) + ")"
		}
		return "goany.EncPtr(" + encoder(lang, *t.Elem) + ", " + none(lang, t) + ")"
	case Map:
		if lang == core.LangTS {
			// A JS object whose one key is a marker's (`$map`, `$date`, ...) is plain data: it
			// crosses wrapped as {"$object": ...}, as the original recorded it (rust-anything's
			// js::to_plain_json).
			return fmt.Sprintf("func(m *goany.Map[%s]) goany.Value { return %s(goany.EncMap(%s)(m)) }", GoType(*t.Elem), PlainObject, encoder(lang, *t.Elem))
		}
		return "goany.EncMap(" + encoder(lang, *t.Elem) + ")"
	}
	return "goany.EncJSON"
}
