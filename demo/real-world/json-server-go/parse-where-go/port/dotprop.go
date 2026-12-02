package port

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"

	"parse_where_go/goany"
)

// node is a value `setProperty` builds and walks: a plain object (keys in insertion order), an
// array (nil items are holes, written as null), a primitive, or a place JSON never shows: a
// function inherited from Object.prototype, or a named property of an array. Writes through
// such a place happen in JavaScript but reach no output, so here they go nowhere.
type node struct {
	kind  nodeKind
	keys  []string
	props map[string]*node
	items []*node
	prim  goany.Value
}

type nodeKind uint8

const (
	objectNode nodeKind = iota
	arrayNode
	primNode
	hiddenNode
)

func newObject() *node { return &node{kind: objectNode, props: map[string]*node{}} }

// inherited are the names an object reads from Object.prototype: all functions, which
// `setProperty` walks into instead of replacing.
var inherited = []string{"__defineGetter__", "__defineSetter__", "hasOwnProperty", "__lookupGetter__",
	"__lookupSetter__", "isPrototypeOf", "propertyIsEnumerable", "toString", "valueOf", "toLocaleString"}

// segment is one step of a dot-prop path: a property name, or a number (an array index).
type segment struct {
	key   string
	index int
	isNum bool
}

func (s segment) String() string {
	if s.isNum {
		return strconv.Itoa(s.index)
	}
	return s.key
}

const maxArrayIndex = 1_000_000

// coerce is dot-prop's `shouldCoerceToNumber`: "0", or digits without a leading zero up to
// MAX_ARRAY_INDEX.
func coerce(s string) (int, bool) {
	if s == "" || (s[0] == '0' && s != "0") || len(s) > 7 {
		return 0, false
	}
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n <= maxArrayIndex
}

// parsePath is dot-prop's `parsePath`: nil (and no error) when a segment is `__proto__`,
// `prototype` or `constructor`; an error with dot-prop's message for a malformed index.
func parsePath(path string) ([]segment, error) {
	var parts []segment
	var cur []rune
	part := "start"
	escaping := false
	push := func(s string) bool {
		if s == "__proto__" || s == "prototype" || s == "constructor" {
			return false
		}
		if n, ok := coerce(s); ok {
			parts = append(parts, segment{index: n, isNum: true})
		} else {
			parts = append(parts, segment{key: s})
		}
		return true
	}
	position := 0
	for _, c := range path {
		position++
		if escaping {
			cur, escaping = append(cur, c), false
			continue
		}
		inIndex := func() error {
			return fmt.Errorf("Error: Invalid character '%c' in an index at position %d", c, position)
		}
		afterIndex := func() error {
			return fmt.Errorf("Error: Invalid character '%c' after an index at position %d", c, position)
		}
		switch {
		case c == '\\':
			if part == "index" {
				return nil, inIndex()
			}
			if part == "indexEnd" {
				return nil, afterIndex()
			}
			escaping = true
			if part == "start" {
				part = "property"
			}
		case c == '.':
			switch part {
			case "index":
				return nil, inIndex()
			case "indexEnd":
				part = "property"
			default:
				if !push(string(cur)) {
					return nil, nil
				}
				cur, part = cur[:0], "property"
			}
		case c == '[':
			switch part {
			case "index":
				return nil, inIndex()
			case "indexEnd":
				part = "index"
			default:
				if (len(cur) > 0 || part == "property") && !push(string(cur)) {
					return nil, nil
				}
				cur, part = cur[:0], "index"
			}
		case c == ']' && part == "index":
			if len(cur) == 0 {
				// `[]` takes back the last segment as a name: `parts.pop() || ''`, so a 0 is ''.
				last := ""
				if n := len(parts); n > 0 {
					if p := parts[n-1]; !p.isNum || p.index != 0 {
						last = p.String()
					}
					parts = parts[:n-1]
				}
				cur, part = []rune(last+"[]"), "property"
			} else {
				if n, ok := coerce(string(cur)); ok {
					parts = append(parts, segment{index: n, isNum: true})
				} else {
					parts = append(parts, segment{key: string(cur)})
				}
				cur, part = cur[:0], "indexEnd"
			}
		case part == "indexEnd":
			return nil, afterIndex()
		case part == "index" && (c < '0' || c > '9'):
			return nil, inIndex()
		default:
			if part == "start" {
				part = "property"
			}
			cur = append(cur, c)
		}
	}
	if escaping {
		cur = append(cur, '\\')
	}
	switch part {
	case "property":
		if !push(string(cur)) {
			return nil, nil
		}
	case "index":
		return nil, errors.New("Error: Index was not closed")
	case "start":
		parts = append(parts, segment{})
	}
	return parts, nil
}

// arrayIndex reports a key JavaScript treats as an array index: canonical digits below 2^32-1.
func arrayIndex(key string) (int, bool) {
	if key == "" || (key[0] == '0' && key != "0") || len(key) > 10 {
		return 0, false
	}
	n, err := strconv.ParseUint(key, 10, 64)
	return int(n), err == nil && n < 1<<32-1
}

// setProperty is dot-prop's `setProperty(root, path, value)` on the nodes.
func setProperty(root *node, path string, value *node) error {
	parts, err := parsePath(path)
	if err != nil {
		return err
	}
	cur := root
	for i, seg := range parts {
		last := i == len(parts)-1
		nextIsNum := !last && parts[i+1].isNum
		fresh := func() *node {
			if nextIsNum {
				return &node{kind: arrayNode}
			}
			return newObject()
		}
		key := seg.String()
		switch cur.kind {
		case objectNode:
			child, own := cur.props[key]
			switch {
			case last:
				cur.set(key, value)
			case own && (child.kind == objectNode || child.kind == arrayNode):
				cur = child
			case !own && slices.Contains(inherited, key):
				cur = &node{kind: hiddenNode}
			default:
				child = fresh()
				cur.set(key, child)
				cur = child
			}
		case arrayNode:
			n, isIndex := seg.index, seg.isNum
			if !isIndex {
				n, isIndex = arrayIndex(key)
			}
			switch {
			case isIndex:
				for len(cur.items) <= n {
					cur.items = append(cur.items, nil)
				}
				child := cur.items[n]
				switch {
				case last:
					cur.items[n] = value
				case child != nil && (child.kind == objectNode || child.kind == arrayNode):
					cur = child
				default:
					cur.items[n] = fresh()
					cur = cur.items[n]
				}
			case key == "length" && !last && !nextIsNum:
				// `array.length = {}`: ToNumber({}) is NaN.
				return errors.New("RangeError: Invalid array length")
			case key == "length" && !last:
				// `array.length = []` is 0, which empties the array; the walk then writes the
				// next index into the number 0, which strict mode refuses.
				cur.items = nil
				return fmt.Errorf("TypeError: Cannot create property '%s' on number '0'", parts[i+1])
			default:
				// A named property of an array is not part of its JSON.
				cur = &node{kind: hiddenNode}
			}
		default:
			return nil
		}
		if last {
			break
		}
	}
	return nil
}

func (n *node) set(key string, v *node) {
	if _, ok := n.props[key]; !ok {
		n.keys = append(n.keys, key)
	}
	n.props[key] = v
}

// value is the node as the wire carries it; an object lists its array-index keys first, in
// numeric order, as JavaScript does.
func (n *node) value() goany.Value {
	if n == nil {
		return goany.Null()
	}
	switch n.kind {
	case objectNode:
		keys := slices.Clone(n.keys)
		sort.SliceStable(keys, func(a, b int) bool {
			x, xok := arrayIndex(keys[a])
			y, yok := arrayIndex(keys[b])
			return xok && (!yok || x < y)
		})
		members := make([]goany.Member, len(keys))
		for i, k := range keys {
			members[i] = goany.Member{Key: k, Value: n.props[k].value()}
		}
		return goany.Object(members...)
	case arrayNode:
		items := make([]goany.Value, len(n.items))
		for i, it := range n.items {
			items[i] = it.value()
		}
		return goany.Array(items...)
	}
	return n.prim
}
