package python

// Python scopes: a name is looked up in the function that binds it, then in the functions that
// enclose it, then in the module (`global` and `nonlocal` included). Tracked variables are filed
// under their scope, so two functions that reuse a name do not hide each other.
//
// Everything is read in a single walk, without recursion; a reference is then resolved by table
// lookups, without climbing the tree. The port of rust-anything's `python/scope.rs`.

import (
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// nesting is how many enclosing scopes are crossed, at most, to resolve a name.
const nesting = 256

// branches are the nodes that may run zero or several times: the order of a call relative to the
// others is not proven there.
var branches = map[string]bool{
	"if_statement": true, "for_statement": true, "while_statement": true, "try_statement": true,
	"match_statement": true, "conditional_expression": true, "boolean_operator": true,
	"list_comprehension": true, "dictionary_comprehension": true, "set_comprehension": true,
	"generator_expression": true,
}

type scope struct {
	parent    uintptr
	hasParent bool
	class     bool
	// bound are the names bound here by an assignment, a parameter, a definition or a loop.
	bound map[string]bool
	// imported are the names bound here by an `import`.
	imported  map[string]bool
	globals   map[string]bool
	nonlocals map[string]bool
}

func newScope() *scope {
	return &scope{bound: map[string]bool{}, imported: map[string]bool{}, globals: map[string]bool{}, nonlocals: map[string]bool{}}
}

// pos is where a call runs: its scope, its position, and whether it is in a branch or a loop.
type pos struct {
	scope  uintptr
	byte   int
	branch bool
	line   int
}

// order is the order of two calls, when the source proves it.
type order int

const (
	orderBefore order = iota
	orderAfter
	orderUnknown
)

type callInfo struct {
	scope  uintptr
	branch bool
}

type scopes struct {
	root   uintptr
	scopes map[uintptr]*scope
	// of is the scope of each identifier of the file.
	of map[uintptr]uintptr
	// calls is the scope of each call, and whether it is in a branch.
	calls map[uintptr]callInfo
	// localNames are the names bound (other than by import) in a function or a class: the only
	// ones that can hide a module name.
	localNames map[string]bool
	// dynamic is the line of the first `exec` or `globals()[...] = ...`: names bound at run time.
	// 0 when there is none.
	dynamic int
	// firstLoadCall is the start of the first module call that can run a function of the file
	// during loading (`main()`, `register(handler)`): before it, the module code runs alone.
	firstLoadCall    int
	hasFirstLoadCall bool
}

type scopeWork struct {
	node   *sitter.Node
	scope  uintptr
	branch bool
}

// readScopes reads the scopes of a file in one walk.
func readScopes(root *sitter.Node, src []byte) *scopes {
	out := &scopes{
		root: root.Id(), scopes: map[uintptr]*scope{}, of: map[uintptr]uintptr{},
		calls: map[uintptr]callInfo{}, localNames: map[string]bool{},
	}
	out.scopes[root.Id()] = newScope()
	stack := []scopeWork{{root, root.Id(), false}}
	var loadCalls []*sitter.Node
	defs := map[string]bool{}
	for len(stack) > 0 {
		w := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node, sc, branch := w.node, w.scope, w.branch
		inner := sc
		innerBranch := branch || branches[node.Kind()]
		var outerName uintptr
		hasOuterName := false
		switch node.Kind() {
		case "identifier":
			out.of[node.Id()] = sc
		case "call":
			out.calls[node.Id()] = callInfo{sc, branch}
			if sc == root.Id() {
				loadCalls = append(loadCalls, node)
			}
			out.dynamicCall(node, src)
		case "function_definition", "lambda", "class_definition":
			class := node.Kind() == "class_definition"
			if name := node.ChildByFieldName("name"); name != nil {
				defs[syntax.Text(name, src)] = true
				out.bind(sc, syntax.Text(name, src))
				outerName, hasOuterName = name.Id(), true
			}
			ns := newScope()
			ns.parent, ns.hasParent, ns.class = sc, true, class
			if !class {
				for _, p := range parameterNames(node, src) {
					ns.bound[p] = true
					out.localNames[p] = true
				}
			}
			out.scopes[node.Id()] = ns
			inner = node.Id()
			innerBranch = false
		case "assignment", "augmented_assignment", "for_statement", "for_in_clause":
			if left := node.ChildByFieldName("left"); left != nil {
				out.bindTargets(sc, left, src)
			}
		case "named_expression":
			if name := node.ChildByFieldName("name"); name != nil {
				out.bind(sc, syntax.Text(name, src))
			}
		case "as_pattern_target":
			out.bindTargets(sc, node, src)
		case "global_statement", "nonlocal_statement":
			global := node.Kind() == "global_statement"
			for _, name := range syntax.NamedChildren(node) {
				n := syntax.Text(name, src)
				if s := out.scopes[sc]; s != nil {
					if global {
						s.globals[n] = true
					} else {
						s.nonlocals[n] = true
					}
				}
			}
		case "import_statement", "import_from_statement":
			for _, item := range syntax.FieldChildren(node, "name") {
				var local string
				if alias := item.ChildByFieldName("alias"); alias != nil {
					local = syntax.Text(alias, src)
				} else {
					name := item.ChildByFieldName("name")
					if name == nil {
						name = item
					}
					t := syntax.Text(name, src)
					local = strings.TrimSpace(strings.SplitN(t, ".", 2)[0])
				}
				if s := out.scopes[sc]; s != nil {
					s.imported[local] = true
				}
			}
		}
		children := syntax.Children(node)
		for i := len(children) - 1; i >= 0; i-- {
			c := children[i]
			// The name of a definition is bound in the scope that encloses it.
			if hasOuterName && c.Id() == outerName {
				stack = append(stack, scopeWork{c, sc, branch})
			} else {
				stack = append(stack, scopeWork{c, inner, innerBranch})
			}
		}
	}
	for _, call := range loadCalls {
		if runsFileCode(call, defs, src) {
			if b := int(call.StartByte()); !out.hasFirstLoadCall || b < out.firstLoadCall {
				out.firstLoadCall, out.hasFirstLoadCall = b, true
			}
		}
	}
	return out
}

// order says whether `added` runs before `created`. Proven within one scope outside any branch
// or loop, and for module code outside a branch that precedes every call able to run a function
// of the file during loading: a function then runs only after it.
func (s *scopes) order(added, created pos) order {
	if added.branch || (created.branch && added.scope == created.scope) {
		return orderUnknown
	}
	if added.scope == created.scope {
		if added.byte < created.byte {
			return orderBefore
		}
		return orderAfter
	}
	early := !s.hasFirstLoadCall || added.byte < s.firstLoadCall
	// A class body runs at load time, in place: only a function waits.
	sc := s.scopes[created.scope]
	deferred := sc != nil && !sc.class
	if added.scope == s.root && early && deferred {
		return orderBefore
	}
	return orderUnknown
}

func (s *scopes) bind(sc uintptr, name string) {
	if sc != s.root {
		s.localNames[name] = true
	}
	if x := s.scopes[sc]; x != nil {
		x.bound[name] = true
	}
}

// bindTargets binds the names that an assignment target binds: `a`, `a, b`, `[a, *b]`; not `x.y`
// or `x[0]`.
func (s *scopes) bindTargets(sc uintptr, target *sitter.Node, src []byte) {
	stack := []*sitter.Node{target}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch n.Kind() {
		case "identifier":
			s.bind(sc, syntax.Text(n, src))
		case "pattern_list", "tuple_pattern", "list_pattern", "tuple", "list", "parenthesized_expression",
			"list_splat_pattern", "as_pattern_target":
			stack = append(stack, syntax.NamedChildren(n)...)
		}
	}
}

// dynamicCall: `exec(...)`, `globals()[...] = ...`, `setattr(module, ...)`: a name can be bound
// there without the source showing it.
func (s *scopes) dynamicCall(call *sitter.Node, src []byte) {
	f := call.ChildByFieldName("function")
	if f == nil {
		return
	}
	dyn := false
	switch syntax.Text(f, src) {
	case "exec":
		dyn = true
	case "globals", "locals", "vars":
		if p := call.Parent(); p != nil && p.Kind() == "subscript" {
			if a := p.Parent(); a != nil && (a.Kind() == "assignment" || a.Kind() == "augmented_assignment") {
				if l := a.ChildByFieldName("left"); l != nil && l.Id() == p.Id() {
					dyn = true
				}
			}
		}
	}
	if dyn && s.dynamic == 0 {
		s.dynamic = syntax.Line(call)
	}
}

// resolve is the scope that binds `name` seen from `sc`: the scope itself, an enclosing function
// (not a class), or the module.
func (s *scopes) resolve(sc uintptr, name string) uintptr {
	cur := sc
	first := true
	for i := 0; i < nesting; i++ {
		if cur == s.root {
			return s.root
		}
		info := s.scopes[cur]
		if info == nil {
			return s.root
		}
		if info.globals[name] {
			return s.root
		}
		visible := first || !info.class
		if visible && !info.nonlocals[name] && (info.bound[name] || info.imported[name]) {
			return cur
		}
		first = false
		if !info.hasParent {
			return s.root
		}
		cur = info.parent
	}
	return s.root
}

// bindingID is the scope where the identifier is bound; ok is false for the module (and for a
// node the walk did not see).
func (s *scopes) bindingID(n *sitter.Node, src []byte) (uintptr, bool) {
	sc, ok := s.of[n.Id()]
	if !ok {
		return 0, false
	}
	r := s.resolve(sc, syntax.Text(n, src))
	return r, r != s.root
}

// binding is the scope where the identifier is bound, written as the suffix of a scope key
// (`parser@<scope>`); ok is false for the module.
func (s *scopes) binding(n *sitter.Node, src []byte) (string, bool) {
	id, ok := s.bindingID(n, src)
	if !ok {
		return "", false
	}
	return strconv.FormatUint(uint64(id), 10), true
}

// shadowsImport reports whether a module name (an import) is hidden at this place by a local
// name of the same name.
func (s *scopes) shadowsImport(n *sitter.Node, src []byte) bool {
	name := syntax.Text(n, src)
	if !s.localNames[name] {
		return false
	}
	id, ok := s.bindingID(n, src)
	if !ok {
		return false
	}
	sc := s.scopes[id]
	return sc != nil && (!sc.imported[name] || sc.bound[name])
}

// position is where the call runs.
func (s *scopes) position(call *sitter.Node) pos {
	info, ok := s.calls[call.Id()]
	if !ok {
		info = callInfo{s.root, true}
	}
	return pos{scope: info.scope, byte: int(call.StartByte()), branch: info.branch, line: syntax.Line(call)}
}

// runsFileCode: a call that can run a function of the file: it calls a function or a class of the
// file, or passes it one (or a lambda).
func runsFileCode(call *sitter.Node, defs map[string]bool, src []byte) bool {
	local := func(n *sitter.Node) bool {
		return n.Kind() == "lambda" || (n.Kind() == "identifier" && defs[syntax.Text(n, src)])
	}
	if f := call.ChildByFieldName("function"); f != nil && local(f) {
		return true
	}
	if args := call.ChildByFieldName("arguments"); args != nil {
		for _, a := range syntax.NamedChildren(args) {
			if local(a) {
				return true
			}
			if a.Kind() == "keyword_argument" {
				if v := a.ChildByFieldName("value"); v != nil && local(v) {
					return true
				}
			}
		}
	}
	return false
}

// baseIdentifier is the head identifier of a chain `a.b.c`, nil when the node is not one.
func baseIdentifier(n *sitter.Node) *sitter.Node {
	cur := n
	for i := 0; i < maxChain; i++ {
		switch cur.Kind() {
		case "identifier":
			return cur
		case "attribute":
			cur = cur.ChildByFieldName("object")
			if cur == nil {
				return nil
			}
		default:
			return nil
		}
	}
	return nil
}
