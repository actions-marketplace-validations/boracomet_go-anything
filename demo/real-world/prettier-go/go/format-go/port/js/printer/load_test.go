package printer

// Test helper: turns the JSON of prettier.__debug.parse(text, {parser: "typescript"}) into ast
// nodes (key order kept, `range` UTF-16 offsets converted to byte offsets, loc dropped).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"format_go/port/js/ast"
)

type astLoader struct {
	dec    *json.Decoder
	u16    []int // UTF-16 offset -> byte offset
	maxU16 int
}

func newU16ToByte(text string) []int {
	offs := ast.UTF16Offsets(text)
	m := make([]int, offs[len(text)]+1)
	for i := range m {
		m[i] = -1
	}
	for b := len(text); b >= 0; b-- {
		m[offs[b]] = b
	}
	// fill gaps (inside surrogate pairs) with the next valid one
	for i := len(m) - 1; i >= 0; i-- {
		if m[i] < 0 && i+1 < len(m) {
			m[i] = m[i+1]
		}
	}
	return m
}

// loadProgram converts the AST JSON (raw) for text.
func loadProgram(raw json.RawMessage, text string) (*ast.Program, error) {
	l := &astLoader{dec: json.NewDecoder(bytes.NewReader(raw)), u16: newU16ToByte(text)}
	l.dec.UseNumber()
	v, err := l.value()
	if err != nil {
		return nil, err
	}
	root, ok := v.(*ast.Node)
	if !ok {
		return nil, fmt.Errorf("root is not a node")
	}
	p := &ast.Program{Root: root, Text: text}
	if c, ok := root.Get("comments"); ok {
		p.Comments, _ = c.([]*ast.Node)
		root.Delete("comments")
	}
	for _, c := range p.Comments {
		c.Value = c.S("value")
		c.IsBlock = c.Type == "Block"
	}
	return p, nil
}

func (l *astLoader) off(n json.Number) int {
	i, _ := n.Int64()
	if int(i) < len(l.u16) {
		return l.u16[i]
	}
	return int(i)
}

func (l *astLoader) value() (any, error) {
	t, err := l.dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := t.(type) {
	case json.Delim:
		switch t {
		case '[':
			var list []*ast.Node
			var other []any
			isNodes := true
			for l.dec.More() {
				v, err := l.value()
				if err != nil {
					return nil, err
				}
				switch v := v.(type) {
				case *ast.Node:
					list = append(list, v)
				case nil:
					list = append(list, nil)
				default:
					isNodes = false
				}
				other = append(other, v)
			}
			l.dec.Token()
			if !isNodes {
				return other, nil
			}
			if list == nil {
				list = []*ast.Node{}
			}
			return list, nil
		case '{':
			n := &ast.Node{}
			for l.dec.More() {
				kt, err := l.dec.Token()
				if err != nil {
					return nil, err
				}
				key := kt.(string)
				if key == "range" {
					var r [2]json.Number
					if _, err := l.dec.Token(); err != nil {
						return nil, err
					}
					for i := 0; i < 2; i++ {
						x, _ := l.dec.Token()
						r[i] = x.(json.Number)
					}
					l.dec.Token()
					n.Start, n.End = l.off(r[0]), l.off(r[1])
					continue
				}
				v, err := l.value()
				if err != nil {
					return nil, err
				}
				switch key {
				case "type":
					n.Type = v.(string)
					continue
				case "loc", "start", "end", "tokens":
					continue
				case "__contentEnd":
					if i := int(v.(float64)); i < len(l.u16) {
						v = float64(l.u16[i])
					}
				}
				n.Set(key, v)
			}
			l.dec.Token()
			if n.Type == "Literal" {
				if r := n.N("regex"); r != nil {
					n.Set("value", &ast.Regex{Pattern: r.S("pattern"), Flags: r.S("flags")})
				} else if b := n.S("bigint"); b != "" {
					n.Set("value", &ast.BigInt{Digits: b})
				}
			}
			return n, nil
		}
	case json.Number:
		f, _ := t.Float64()
		return f, nil
	case string, bool:
		return t, nil
	case nil:
		return nil, nil
	}
	return nil, io.ErrUnexpectedEOF
}
