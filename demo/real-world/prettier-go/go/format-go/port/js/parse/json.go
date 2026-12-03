// ToJSON serializes a parsed program the way JSON.stringify prints Prettier's typescript AST
// (without `loc` and `tokens`): ranges in UTF-16 units, bigint values as {"$bigint": digits},
// RegExp values as {}.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package parse

import (
	"math"
	"strconv"
	"unicode/utf8"

	"format_go/port/js/ast"
)

// ToJSON returns the JSON of p (Program with `comments`).
func ToJSON(p *ast.Program) ([]byte, error) {
	w := &jsonWriter{u16: ast.UTF16Offsets(p.Text)}
	w.node(p.Root, p.Comments)
	return w.buf, nil
}

type jsonWriter struct {
	buf []byte
	u16 []int
}

func (w *jsonWriter) off(i int) int {
	if i < 0 {
		return i
	}
	if i >= len(w.u16) {
		return w.u16[len(w.u16)-1] + i - (len(w.u16) - 1)
	}
	return w.u16[i]
}

func (w *jsonWriter) node(n *ast.Node, comments []*ast.Node) {
	w.buf = append(w.buf, '{')
	first := true
	key := func(k string) {
		if !first {
			w.buf = append(w.buf, ',')
		}
		first = false
		w.str(k)
		w.buf = append(w.buf, ':')
	}
	if n.Type != "" {
		key("type")
		w.str(n.Type)
		key("range")
		w.buf = append(w.buf, '[')
		w.buf = strconv.AppendInt(w.buf, int64(w.off(n.Start)), 10)
		w.buf = append(w.buf, ',')
		w.buf = strconv.AppendInt(w.buf, int64(w.off(n.End)), 10)
		w.buf = append(w.buf, ']')
	}
	if n.IsComment() {
		key("value")
		w.str(n.Value)
	}
	for _, f := range n.Fields() {
		key(f.Key)
		if f.Key == "__contentEnd" {
			if v, ok := f.Value.(float64); ok {
				w.buf = strconv.AppendInt(w.buf, int64(w.off(int(v))), 10)
				continue
			}
		}
		w.value(f.Value)
	}
	if comments != nil {
		key("comments")
		w.buf = append(w.buf, '[')
		for i, c := range comments {
			if i > 0 {
				w.buf = append(w.buf, ',')
			}
			w.node(c, nil)
		}
		w.buf = append(w.buf, ']')
	}
	w.buf = append(w.buf, '}')
}

func (w *jsonWriter) value(v any) {
	switch v := v.(type) {
	case nil:
		w.buf = append(w.buf, "null"...)
	case *ast.Node:
		if v == nil {
			w.buf = append(w.buf, "null"...)
		} else {
			w.node(v, nil)
		}
	case []*ast.Node:
		w.buf = append(w.buf, '[')
		for i, c := range v {
			if i > 0 {
				w.buf = append(w.buf, ',')
			}
			w.value(c)
		}
		w.buf = append(w.buf, ']')
	case string:
		w.str(v)
	case bool:
		w.buf = strconv.AppendBool(w.buf, v)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			w.buf = append(w.buf, "null"...)
		} else {
			w.buf = strconv.AppendFloat(w.buf, v, 'g', -1, 64)
		}
	case *ast.Regex:
		w.buf = append(w.buf, "{}"...)
	case *ast.BigInt:
		w.buf = append(w.buf, `{"$bigint":`...)
		w.str(v.Digits)
		w.buf = append(w.buf, '}')
	default:
		w.buf = append(w.buf, "null"...)
	}
}

const hexDigits = "0123456789abcdef"

func (w *jsonWriter) esc(r int) {
	w.buf = append(w.buf, '\\', 'u', hexDigits[r>>12&15], hexDigits[r>>8&15], hexDigits[r>>4&15], hexDigits[r&15])
}

// str writes s (WTF-8: lone surrogates become \udXXX escapes).
func (w *jsonWriter) str(s string) {
	w.buf = append(w.buf, '"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x80 {
			switch {
			case c == '"' || c == '\\':
				w.buf = append(w.buf, '\\', c)
			case c == '\n':
				w.buf = append(w.buf, '\\', 'n')
			case c == '\r':
				w.buf = append(w.buf, '\\', 'r')
			case c == '\t':
				w.buf = append(w.buf, '\\', 't')
			case c < 0x20:
				w.esc(int(c))
			default:
				w.buf = append(w.buf, c)
			}
			i++
			continue
		}
		if c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xBF {
			r := 0xD000 | int(s[i+1]&0x3F)<<6 | int(s[i+2]&0x3F)
			w.esc(r)
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			w.esc(0xFFFD)
		} else {
			w.buf = append(w.buf, s[i:i+size]...)
		}
		i += size
	}
	w.buf = append(w.buf, '"')
}
