// Package ast is the syntax tree the JavaScript/TypeScript port parses into and prints from:
// ESTree as typescript-estree 8 builds it and Prettier 3.10.1's typescript parser hands it to
// the printer (after src/language-js/parse/postprocess). Prettier's printer reads nodes as
// JavaScript objects (`node.type`, `node.body`, ...), so a Node here is the same thing: a type,
// a source range and an ordered list of named fields.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package ast

// Node is one ESTree node, or a comment (Type "Block" or "Line").
//
// Field values are one of: *Node, []*Node (an array of nodes, possibly with nil holes as in
// `[a, , b]`), string, bool, float64, nil (JSON null), or *Regex / *BigInt for literal values.
// Fields keep the order they were set in.
type Node struct {
	Type string
	// Start and End are byte offsets into the parsed text (UTF-8), End exclusive. ESTree's
	// `range` is [Start, End] in UTF-16 units; see ast.UTF16Offsets.
	Start, End int
	fields     []Field

	// Comments attached by Prettier's comment algorithm (node.comments).
	Comments []*Node

	// For comments only.
	Value       string // the text between the delimiters
	Leading     bool
	Trailing    bool
	Printed     bool
	Placement   string // "ownLine", "endOfLine" or "remaining"
	Enclosing   *Node
	Preceding   *Node
	Following   *Node
	IsBlock     bool // Type == "Block"
	Unignore    bool
	InlineToken bool
}

// Field is one named field.
type Field struct {
	Key   string
	Value any
}

// Regex is a regular expression literal's value: {pattern, flags}.
type Regex struct{ Pattern, Flags string }

// BigInt is a bigint literal's value (the digits, as typescript-estree's `bigint` field).
type BigInt struct{ Digits string }

// New returns a node of type t over [start, end).
func New(t string, start, end int) *Node { return &Node{Type: t, Start: start, End: end} }

// Fields returns the fields in order (do not modify the slice).
func (n *Node) Fields() []Field { return n.fields }

// Set sets field key to v, keeping its position when it exists. It returns n.
func (n *Node) Set(key string, v any) *Node {
	for i := range n.fields {
		if n.fields[i].Key == key {
			n.fields[i].Value = v
			return n
		}
	}
	n.fields = append(n.fields, Field{key, v})
	return n
}

// Delete removes field key.
func (n *Node) Delete(key string) {
	for i := range n.fields {
		if n.fields[i].Key == key {
			n.fields = append(n.fields[:i], n.fields[i+1:]...)
			return
		}
	}
}

// Get returns field key and whether it is set (a field set to nil is set: JSON null).
func (n *Node) Get(key string) (any, bool) {
	if n == nil {
		return nil, false
	}
	for i := range n.fields {
		if n.fields[i].Key == key {
			return n.fields[i].Value, true
		}
	}
	return nil, false
}

// Has reports whether field key is set.
func (n *Node) Has(key string) bool { _, ok := n.Get(key); return ok }

// N returns field key as a node (nil when unset, null or not a node).
func (n *Node) N(key string) *Node {
	v, _ := n.Get(key)
	c, _ := v.(*Node)
	return c
}

// L returns field key as a node list (nil when unset or not a list).
func (n *Node) L(key string) []*Node {
	v, _ := n.Get(key)
	l, _ := v.([]*Node)
	return l
}

// S returns field key as a string ("" when unset or not a string).
func (n *Node) S(key string) string {
	v, _ := n.Get(key)
	s, _ := v.(string)
	return s
}

// B returns field key as a bool (false when unset or not a bool): JavaScript truthiness of
// a boolean field.
func (n *Node) B(key string) bool {
	v, _ := n.Get(key)
	b, _ := v.(bool)
	return b
}

// F returns field key as a number (0 when unset).
func (n *Node) F(key string) float64 {
	v, _ := n.Get(key)
	f, _ := v.(float64)
	return f
}

// Is reports whether n is non-nil and of one of the types.
func (n *Node) Is(types ...string) bool {
	if n == nil {
		return false
	}
	for _, t := range types {
		if n.Type == t {
			return true
		}
	}
	return false
}

// IsComment reports whether n is a comment.
func (n *Node) IsComment() bool { return n != nil && (n.Type == "Block" || n.Type == "Line") }

// Children calls fn for every node held directly in n's fields (lists flattened, nil holes
// skipped), in field order. Comments are not fields and are not visited.
func (n *Node) Children(fn func(key string, index int, child *Node)) {
	for _, f := range n.fields {
		switch v := f.Value.(type) {
		case *Node:
			if v != nil {
				fn(f.Key, -1, v)
			}
		case []*Node:
			for i, c := range v {
				if c != nil {
					fn(f.Key, i, c)
				}
			}
		}
	}
}

// Program is what the parser returns: the Program node and every comment in source order.
type Program struct {
	Root     *Node
	Comments []*Node
	Text     string
}

// UTF16Offsets maps byte offsets of text to UTF-16 offsets (for comparing ranges with
// JavaScript's). Index i of the result is the UTF-16 offset of byte i; one extra entry for len.
func UTF16Offsets(text string) []int {
	out := make([]int, len(text)+1)
	u := 0
	for i := 0; i < len(text); {
		c := text[i]
		size, units := 1, 1
		switch {
		case c < 0x80:
		case c < 0xE0:
			size = 2
		case c < 0xF0:
			size = 3
		default:
			size, units = 4, 2
		}
		for k := 0; k < size && i+k < len(text); k++ {
			out[i+k] = u
		}
		u += units
		i += size
	}
	out[len(text)] = u
	return out
}
