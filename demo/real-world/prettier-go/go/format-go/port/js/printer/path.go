// Port of Prettier 3.10.1 src/common/ast-path.js (AstPath).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

// frame is one step of the path: the field name (or "" for the root), the index in the field's
// list (-1 when the field is a single node) and the node there (nil for a null or a hole).
type frame struct {
	name     string
	index    int
	siblings []*ast.Node
	node     *ast.Node
	// value is set when the field is not a node (path.call(print, "value") on a non-node).
	isList bool
}

// AstPath is Prettier's AstPath over ast nodes. Prettier's stack alternates names and values;
// here each frame holds a name, an optional index and the node.
type AstPath struct {
	stack []frame
}

func newAstPath(root *ast.Node) *AstPath {
	return &AstPath{stack: []frame{{index: -1, node: root}}}
}

// Node is path.node.
func (p *AstPath) Node() *ast.Node { return p.stack[len(p.stack)-1].node }

// Key is path.key: the field name of the current node (null at the root: "").
func (p *AstPath) Key() string { return p.stack[len(p.stack)-1].name }

// Index is path.index: the index in the field's list, -1 when not in a list.
func (p *AstPath) Index() int { return p.stack[len(p.stack)-1].index }

// IsInArray is path.isInArray.
func (p *AstPath) IsInArray() bool { return p.stack[len(p.stack)-1].index >= 0 }

// Siblings is path.siblings (nil when not in a list).
func (p *AstPath) Siblings() []*ast.Node {
	f := p.stack[len(p.stack)-1]
	if f.index < 0 {
		return nil
	}
	return f.siblings
}

// Next is path.next.
func (p *AstPath) Next() *ast.Node {
	f := p.stack[len(p.stack)-1]
	if f.index < 0 || f.index+1 >= len(f.siblings) {
		return nil
	}
	return f.siblings[f.index+1]
}

// Previous is path.previous.
func (p *AstPath) Previous() *ast.Node {
	f := p.stack[len(p.stack)-1]
	if f.index <= 0 {
		return nil
	}
	return f.siblings[f.index-1]
}

// IsFirst is path.isFirst.
func (p *AstPath) IsFirst() bool { return p.stack[len(p.stack)-1].index == 0 }

// IsLast is path.isLast.
func (p *AstPath) IsLast() bool {
	f := p.stack[len(p.stack)-1]
	return f.index >= 0 && f.index == len(f.siblings)-1
}

// IsRoot is path.isRoot.
func (p *AstPath) IsRoot() bool { return len(p.stack) == 1 }

// Root is path.root.
func (p *AstPath) Root() *ast.Node { return p.stack[0].node }

// GetNode is path.getNode(count): the count-th node up (0 is the current node). Frames whose
// node is nil (null fields) still count as nodes, as in Prettier where only arrays are skipped.
func (p *AstPath) GetNode(count int) *ast.Node {
	i := len(p.stack) - 1 - count
	if i < 0 {
		return nil
	}
	return p.stack[i].node
}

// Parent is path.parent.
func (p *AstPath) Parent() *ast.Node { return p.GetNode(1) }

// Grandparent is path.grandparent.
func (p *AstPath) Grandparent() *ast.Node { return p.GetNode(2) }

// GetParentNode is path.getParentNode(count).
func (p *AstPath) GetParentNode(count int) *ast.Node { return p.GetNode(count + 1) }

// keyAt returns the name of the frame count levels up.
func (p *AstPath) keyAt(count int) (string, int) {
	i := len(p.stack) - 1 - count
	if i < 0 {
		return "", -1
	}
	return p.stack[i].name, p.stack[i].index
}

// field returns the value of field name on n: comments are n.Comments.
func field(n *ast.Node, name string) (*ast.Node, []*ast.Node, bool) {
	if n == nil {
		return nil, nil, false
	}
	if name == "comments" {
		return nil, n.Comments, true
	}
	v, _ := n.Get(name)
	switch v := v.(type) {
	case *ast.Node:
		return v, nil, false
	case []*ast.Node:
		return nil, v, true
	}
	return nil, nil, false
}

// push descends along names (strings for fields, ints for list indexes).
func (p *AstPath) push(names []any) {
	for i := 0; i < len(names); i++ {
		name := names[i].(string)
		node, list, isList := field(p.Node(), name)
		if isList && i+1 < len(names) {
			if idx, ok := names[i+1].(int); ok {
				i++
				var c *ast.Node
				if idx >= 0 && idx < len(list) {
					c = list[idx]
				}
				p.stack = append(p.stack, frame{name: name, index: idx, siblings: list, node: c, isList: true})
				continue
			}
		}
		p.stack = append(p.stack, frame{name: name, index: -1, node: node})
	}
}

// Call is path.call(callback, ...names).
func (p *AstPath) Call(fn func() any, names ...any) any {
	n := len(p.stack)
	p.push(names)
	defer func() { p.stack = p.stack[:n] }()
	return fn()
}

// CallNode is Call for callbacks that do not return anything.
func (p *AstPath) Do(fn func(), names ...any) {
	n := len(p.stack)
	p.push(names)
	defer func() { p.stack = p.stack[:n] }()
	fn()
}

// Each is path.each(callback, ...names): the last name must be a list field.
func (p *AstPath) Each(fn func(i int), names ...any) {
	n := len(p.stack)
	defer func() { p.stack = p.stack[:n] }()
	last := names[len(names)-1].(string)
	p.push(names[:len(names)-1])
	_, list, _ := field(p.Node(), last)
	for i, c := range list {
		p.stack = append(p.stack, frame{name: last, index: i, siblings: list, node: c, isList: true})
		fn(i)
		p.stack = p.stack[:len(p.stack)-1]
	}
}

// Map is path.map(callback, ...names).
func (p *AstPath) Map(fn func(i int) any, names ...any) []any {
	var out []any
	p.Each(func(i int) { out = append(out, fn(i)) }, names...)
	return out
}

// CallParent is path.callParent(callback, count).
func (p *AstPath) CallParent(fn func() any, count int) any {
	i := len(p.stack) - 1 - (count + 1)
	saved := append([]frame(nil), p.stack[i+1:]...)
	p.stack = p.stack[:i+1]
	defer func() { p.stack = append(p.stack, saved...) }()
	return fn()
}

// MatchPredicate is a predicate of path.match. As in Prettier, the predicate for the i-th node
// up (0 is the current node) gets that node and the field name (and list index, -1 if none)
// under which the (i-1)-th node sits in it; the first predicate gets "" and -1.
type MatchPredicate func(node *ast.Node, name string, index int) bool

// Match is path.match(...predicates). A nil predicate matches anything.
func (p *AstPath) Match(preds ...MatchPredicate) bool {
	i := len(p.stack) - 1
	name, index := "", -1
	for _, pred := range preds {
		if i < 0 {
			return false
		}
		f := p.stack[i]
		if f.node == nil {
			return false
		}
		if pred != nil && !pred(f.node, name, index) {
			return false
		}
		name, index = f.name, f.index
		i--
	}
	return true
}

// Ancestors yields the ancestors, nearest first.
func (p *AstPath) Ancestors() []*ast.Node {
	var out []*ast.Node
	for i := len(p.stack) - 2; i >= 0; i-- {
		out = append(out, p.stack[i].node)
	}
	return out
}

// FindAncestor is path.findAncestor(predicate).
func (p *AstPath) FindAncestor(pred func(*ast.Node) bool) *ast.Node {
	for i := len(p.stack) - 2; i >= 0; i-- {
		if pred(p.stack[i].node) {
			return p.stack[i].node
		}
	}
	return nil
}

// HasAncestor is path.hasAncestor(predicate).
func (p *AstPath) HasAncestor(pred func(*ast.Node) bool) bool {
	return p.FindAncestor(pred) != nil
}
