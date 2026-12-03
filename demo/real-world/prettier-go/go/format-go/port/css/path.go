// This file ports the parts of Prettier 3.10.1 src/common/ast-path.js the CSS printer uses.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package css

// frame is one node on the path: the key it is reached by from its parent, and its siblings
// when it sits in an array.
type frame struct {
	node  *node
	key   string
	arr   []*node
	index int
	inArr bool
}

type astPath struct{ stack []frame }

func (p *astPath) node() *node { return p.stack[len(p.stack)-1].node }

func (p *astPath) getNode(count int) *node {
	i := len(p.stack) - 1 - count
	if i < 0 {
		return nil
	}
	return p.stack[i].node
}

func (p *astPath) parent() *node      { return p.getNode(1) }
func (p *astPath) grandparent() *node { return p.getNode(2) }

func (p *astPath) top() frame { return p.stack[len(p.stack)-1] }

func (p *astPath) previous() *node {
	f := p.top()
	if !f.inArr || f.index == 0 {
		return nil
	}
	return f.arr[f.index-1]
}

func (p *astPath) next() *node {
	f := p.top()
	if !f.inArr || f.index+1 >= len(f.arr) {
		return nil
	}
	return f.arr[f.index+1]
}

func (p *astPath) isLast() bool {
	f := p.top()
	return f.inArr && f.index == len(f.arr)-1
}

func (p *astPath) push(n *node, key string) { p.stack = append(p.stack, frame{node: n, key: key}) }

func (p *astPath) pushIdx(n *node, key string, arr []*node, i int) {
	p.stack = append(p.stack, frame{node: n, key: key, arr: arr, index: i, inArr: true})
}

func (p *astPath) pop() { p.stack = p.stack[:len(p.stack)-1] }

func (p *astPath) findAncestor(pred func(*node) bool) *node {
	for i := len(p.stack) - 2; i >= 0; i-- {
		if n := p.stack[i].node; n != nil && pred(n) {
			return n
		}
	}
	return nil
}

// match is AstPath#match: predicate i gets the i-th node up and the key the node below it is
// reached by.
func (p *astPath) match(preds ...func(n *node, key string) bool) bool {
	idx := len(p.stack) - 1
	key := ""
	for _, pred := range preds {
		if idx < 0 {
			return false
		}
		n := p.stack[idx].node
		if n == nil {
			return false
		}
		if pred != nil && !pred(n, key) {
			return false
		}
		key = p.stack[idx].key
		idx--
	}
	return true
}

// callParent runs f with the parent as the current node.
func (p *astPath) callParent(f func() bool) bool {
	saved := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	defer func() { p.stack = append(p.stack, saved) }()
	return f()
}
