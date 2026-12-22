package recording

import (
	"strconv"
	"strings"
	"unicode"
)

// ShapeKind is the kind of a Shape.
type ShapeKind int

const (
	ShAny ShapeKind = iota
	ShStr
	ShNum
	ShInt
	ShBigInt
	ShBool
	ShBytes
	ShPath
	ShNull
	ShUndefined
	ShDate
	ShSet
	ShMap
	ShUint8Array
	ShLitStr
	ShLitNum
	ShLitBigInt
	ShLitBool
	ShUnion
	ShArray
	ShTuple
	ShObject
	ShRef
)

// Prop is a named property of an object shape.
type Prop struct {
	Name     string
	Optional bool
	Shape    Shape
}

// Shape is a type as written in TS source, for generating values that fit it (rust-anything's
// `ts::shape::Shape`).
type Shape struct {
	Kind  ShapeKind
	Str   string  // LitStr, Ref's name
	Num   float64 // LitNum
	Bool  bool    // LitBool
	Items []Shape // Union, Tuple, Ref's type arguments
	Elem  *Shape  // Array
	Props []Prop  // Object
	Index *Shape  // Object's index signature
}

// ParseShape reads a TS type. What it does not model is Any.
func ParseShape(text string) Shape {
	p := &shapeParser{toks: tokenize(text)}
	s := p.union()
	if p.pos != len(p.toks) {
		return Shape{Kind: ShAny}
	}
	return s
}

// ResolveShape is the shape a named type stands for. Without the original's own types (the
// language plugins hold those), a name this module does not know is Any.
func ResolveShape(name string, args []Shape) Shape { return resolveShape(name, args, nil) }

// ResolveShapeIn is ResolveShape with the types the function's file can name in scope.
func ResolveShapeIn(name string, args []Shape, types []LocalType) Shape {
	return resolveShape(name, args, types)
}

// resolveShape is ResolveShape that also knows the types a file declares (rust-anything's
// `shape::resolve`): an alias stands for its text, an interface for its body.
func resolveShape(name string, args []Shape, types []LocalType) Shape {
	// A user-declared local type (e.g., a Python dataclass named `Uint8Array`) takes precedence
	// over JS built-in container shapes.
	for _, t := range types {
		if t.Name != name {
			continue
		}
		if t.Alias {
			return ParseShape(t.Text)
		}
		if i := strings.IndexByte(t.Text, '{'); i >= 0 {
			return ParseShape(t.Text[i:])
		}
		return Shape{Kind: ShAny}
	}
	switch {
	case (name == "Array" || name == "ReadonlyArray") && len(args) == 1:
		return Shape{Kind: ShArray, Elem: &args[0]}
	case (name == "Set" || name == "ReadonlySet") && len(args) == 1:
		return Shape{Kind: ShSet, Elem: &args[0]}
	case (name == "Map" || name == "ReadonlyMap") && len(args) == 2:
		return Shape{Kind: ShMap, Items: []Shape{args[0], args[1]}}
	case name == "Date" && len(args) == 0:
		return Shape{Kind: ShDate}
	case name == "Uint8Array" && len(args) == 0:
		return Shape{Kind: ShUint8Array}
	case name == "Record" && len(args) == 2:
		return Shape{Kind: ShObject, Index: &args[1]}
	case (name == "Readonly" || name == "Promise" || name == "NonNullable") && len(args) == 1:
		return args[0]
	case name == "Partial" && len(args) == 1:
		inner := args[0]
		if inner.Kind == ShObject {
			props := make([]Prop, len(inner.Props))
			for i, pr := range inner.Props {
				props[i] = Prop{pr.Name, true, pr.Shape}
			}
			return Shape{Kind: ShObject, Props: props, Index: inner.Index}
		}
		return inner
	case (name == "int" || name == "uint" || name == "pyint") && len(args) == 0:
		return Shape{Kind: ShInt}
	case name == "pybytes" && len(args) == 0:
		return Shape{Kind: ShBytes}
	case name == "pypath" && len(args) == 0:
		return Shape{Kind: ShPath}
	}
	return Shape{Kind: ShAny}
}

type shapeParser struct {
	toks []string
	pos  int
}

func tokenize(s string) []string {
	var out []string
	rs := []rune(s)
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case unicode.IsSpace(r):
			i++
		case r == '\'' || r == '"' || r == '`':
			j := i + 1
			for j < len(rs) && rs[j] != r {
				if rs[j] == '\\' {
					j++
				}
				j++
			}
			if j < len(rs) {
				j++
			}
			out = append(out, string(rs[i:j]))
			i = j
		case r == '=' && i+1 < len(rs) && rs[i+1] == '>':
			out = append(out, "=>")
			i += 2
		case r == '.' && i+2 < len(rs) && rs[i+1] == '.' && rs[i+2] == '.':
			out = append(out, "...")
			i += 3
		case unicode.IsLetter(r) || r == '_' || r == '$' || unicode.IsDigit(r) || (r == '-' && i+1 < len(rs) && unicode.IsDigit(rs[i+1])):
			j := i + 1
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '_' || rs[j] == '$' || (rs[j] == '.' && unicode.IsDigit(r))) {
				j++
			}
			out = append(out, string(rs[i:j]))
			i = j
		default:
			out = append(out, string(r))
			i++
		}
	}
	return out
}

func (p *shapeParser) peek() string {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return ""
}

func (p *shapeParser) eat(t string) bool {
	if p.peek() == t {
		p.pos++
		return true
	}
	return false
}

func (p *shapeParser) union() Shape {
	p.eat("|")
	var items []Shape
	for {
		items = append(items, p.intersection())
		if !p.eat("|") {
			break
		}
	}
	if len(items) == 1 {
		return items[0]
	}
	return Shape{Kind: ShUnion, Items: items}
}

func (p *shapeParser) intersection() Shape {
	p.eat("&")
	first := p.postfix()
	if p.peek() != "&" {
		return first
	}
	parts := []Shape{first}
	for p.eat("&") {
		parts = append(parts, p.postfix())
	}
	var props []Prop
	var index *Shape
	for _, part := range parts {
		if part.Kind != ShObject {
			return part
		}
		props = append(props, part.Props...)
		if index == nil {
			index = part.Index
		}
	}
	return Shape{Kind: ShObject, Props: props, Index: index}
}

func (p *shapeParser) postfix() Shape {
	if p.eat("readonly") || p.eat("keyof") || p.eat("unique") {
		return p.postfix()
	}
	s := p.primary()
	for p.peek() == "[" && p.pos+1 < len(p.toks) && p.toks[p.pos+1] == "]" {
		p.pos += 2
		elem := s
		s = Shape{Kind: ShArray, Elem: &elem}
	}
	return s
}

func (p *shapeParser) primary() Shape {
	t := p.peek()
	switch {
	case t == "":
		return Shape{Kind: ShAny}
	case t == "(":
		// A parenthesized type, or a function type `(a: T) => U`.
		start := p.pos
		p.pos++
		inner := p.union()
		if p.eat(")") && p.peek() != "=>" {
			return inner
		}
		p.pos = start
		p.skipFunction()
		return Shape{Kind: ShAny}
	case t == "{":
		p.pos++
		return p.object()
	case t == "[":
		p.pos++
		var items []Shape
		for p.peek() != "]" && p.peek() != "" {
			p.eat("...")
			if p.pos+1 < len(p.toks) && p.toks[p.pos+1] == ":" || p.pos+2 < len(p.toks) && p.toks[p.pos+1] == "?" && p.toks[p.pos+2] == ":" {
				p.pos++ // a named tuple member
				p.eat("?")
				p.eat(":")
			}
			item := p.union()
			p.eat("?")
			items = append(items, item)
			if !p.eat(",") {
				break
			}
		}
		p.eat("]")
		return Shape{Kind: ShTuple, Items: items}
	case t[0] == '\'' || t[0] == '"':
		p.pos++
		return Shape{Kind: ShLitStr, Str: unquote(t)}
	case t[0] == '`':
		p.pos++
		return Shape{Kind: ShStr}
	case t[0] == '-' || unicode.IsDigit(rune(t[0])):
		p.pos++
		if strings.HasSuffix(t, "n") {
			digits := strings.TrimSuffix(t, "n")
			if digits != "" && digits != "-" {
				return Shape{Kind: ShLitBigInt, Str: digits}
			}
			return Shape{Kind: ShAny}
		}
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return Shape{Kind: ShAny}
		}
		return Shape{Kind: ShLitNum, Num: f}
	}
	p.pos++
	switch t {
	case "string":
		return Shape{Kind: ShStr}
	case "number":
		return Shape{Kind: ShNum}
	case "bigint":
		return Shape{Kind: ShBigInt}
	case "boolean":
		return Shape{Kind: ShBool}
	case "null":
		return Shape{Kind: ShNull}
	case "undefined", "void":
		return Shape{Kind: ShUndefined}
	case "true", "false":
		return Shape{Kind: ShLitBool, Bool: t == "true"}
	case "any", "unknown", "never", "object", "symbol", "this":
		return Shape{Kind: ShAny}
	case "typeof", "new":
		p.union()
		return Shape{Kind: ShAny}
	}
	if !isName(t) {
		return Shape{Kind: ShAny}
	}
	qualified := false
	for p.peek() == "." {
		p.pos += 2
		qualified = true
	}
	var args []Shape
	if p.eat("<") {
		for p.peek() != ">" && p.peek() != "" {
			args = append(args, p.union())
			if !p.eat(",") {
				break
			}
		}
		p.eat(">")
	}
	if qualified {
		return Shape{Kind: ShAny}
	}
	return Shape{Kind: ShRef, Str: t, Items: args}
}

func (p *shapeParser) skipFunction() {
	depth := 0
	for p.pos < len(p.toks) {
		switch p.toks[p.pos] {
		case "(":
			depth++
		case ")":
			depth--
		}
		p.pos++
		if depth == 0 {
			break
		}
	}
	if p.eat("=>") {
		p.union()
	}
}

func (p *shapeParser) object() Shape {
	obj := Shape{Kind: ShObject}
	for p.peek() != "}" && p.peek() != "" {
		p.eat("readonly")
		t := p.peek()
		switch {
		case t == "[":
			// [key: string]: T
			p.pos++
			for p.peek() != "]" && p.peek() != "" {
				p.pos++
			}
			p.eat("]")
			p.eat("?")
			if p.eat(":") {
				v := p.union()
				obj.Index = &v
			}
		case isName(t) || t != "" && (t[0] == '\'' || t[0] == '"') || t != "" && unicode.IsDigit(rune(t[0])):
			p.pos++
			name := t
			if t[0] == '\'' || t[0] == '"' {
				name = unquote(t)
			}
			optional := p.eat("?")
			switch {
			case p.eat(":"):
				obj.Props = append(obj.Props, Prop{name, optional, p.union()})
			case p.peek() == "(" || p.peek() == "<":
				p.skipFunction()
				if p.eat(":") {
					p.union()
				}
			default:
				obj.Props = append(obj.Props, Prop{name, optional, Shape{Kind: ShAny}})
			}
		default:
			p.pos++
		}
		for p.eat(";") || p.eat(",") {
		}
	}
	p.eat("}")
	return obj
}

func isName(t string) bool {
	if t == "" {
		return false
	}
	for i, r := range t {
		if !(unicode.IsLetter(r) || r == '_' || r == '$' || (i > 0 && unicode.IsDigit(r))) {
			return false
		}
	}
	return true
}

func unquote(t string) string {
	if len(t) < 2 {
		return t
	}
	inner := t[1 : len(t)-1]
	if t[0] == '"' {
		if s, err := strconv.Unquote(t); err == nil {
			return s
		}
	}
	return strings.ReplaceAll(inner, "\\'", "'")
}
