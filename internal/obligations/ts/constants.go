package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// What the file binds once and for all, read before the visit: text constants (`const API_PREFIX
// = "/api/v1"`), function and class names, and routing methods detached from their object (`const
// get = app.get.bind(app)`, `const { get } = app`). Read ahead, because a function written above
// the constant uses it too. A name bound more than once is never resolved here: the caller checks
// bindings.isAmbiguous. rust-anything's `ts/constants.rs`.

// detached is a method of an object detached from it: `get` in `const get = app.get.bind(app)`.
type detached struct {
	// method is the method name (`get`, `post`, `route`...).
	method string
	// object is the variable it comes from (`app`), when it is a plain name.
	object string
	// boundPath is the argument bound ahead by `bind` after `this`: the path at most. hasBound is
	// set when there is one; boundPath is "" and boundLiteral false for one that is not a literal.
	hasBound     bool
	boundLiteral bool
	boundPath    string
}

type constantSet struct {
	// strings: `const NAME = "text"` (literal true), or a computed text (literal false: template
	// with expressions, concatenation, `let`/`var` initialized with a text, which can change).
	strings   map[string]constString
	functions map[string]bool
	detached  map[string]detached
	// bindSpans are the `x.m.bind(...)` calls that initialize a variable read here.
	bindSpans map[uintptr]bool
	// routeVars: `const doc = app.route("/doc")`: the path whose verbs called on the variable
	// declare the route; literal false when it is not a literal.
	routeVars map[string]constString
}

type constString struct {
	literal bool
	value   string
}

// text of a constant: known false when the name holds no known text; literal false when computed.
func (k *constantSet) stringOf(name string) (value string, literal, known bool) {
	s, ok := k.strings[name]
	return s.value, s.literal, ok
}

func (k *constantSet) isFunction(name string) bool { return k.functions[name] }

func (k *constantSet) detachedOf(name string) (detached, bool) {
	d, ok := k.detached[name]
	return d, ok
}

// isTrackedBind: the `bind` call that starts at node initializes a tracked variable.
func (k *constantSet) isTrackedBind(n *sitter.Node) bool { return k.bindSpans[n.Id()] }

func (k *constantSet) routeVar(name string) (path string, literal, known bool) {
	s, ok := k.routeVars[name]
	return s.value, s.literal, ok
}

func (c *collector) readConstants(root *sitter.Node) *constantSet {
	k := &constantSet{strings: map[string]constString{}, functions: map[string]bool{}, detached: map[string]detached{}, bindSpans: map[uintptr]bool{}, routeVars: map[string]constString{}}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "lexical_declaration", "variable_declaration":
			isConst := n.Kind() == "lexical_declaration" && hasToken(n, "const")
			for _, d := range children(n) {
				if d.Kind() != "variable_declarator" {
					continue
				}
				if init := field(d, "value"); init != nil {
					c.declare(k, isConst, field(d, "name"), init)
				}
			}
		case "function_declaration", "generator_function_declaration", "function_expression", "generator_function", "class_declaration", "abstract_class_declaration", "class":
			if id := field(n, "name"); id != nil {
				k.functions[c.nodeText(id)] = true
			}
		}
		return true
	})
	return k
}

func (c *collector) declare(k *constantSet, isConst bool, pattern, init *sitter.Node) {
	if pattern == nil {
		return
	}
	switch pattern.Kind() {
	case "identifier":
		name := c.nodeText(pattern)
		in := inner(init)
		if in != nil && (isFunction(in) || in.Kind() == "class") {
			k.functions[name] = true
		}
		if value, literal, ok := c.textValue(init); ok {
			k.strings[name] = constString{literal: literal && isConst, value: value}
			if !isConst {
				k.strings[name] = constString{}
			}
		}
		if arg := c.chainRouteArg(init); arg != nil {
			path, ok := c.text(arg)
			k.routeVars[name] = constString{literal: ok, value: path}
		}
		if d, ok := c.detach(k, init); ok {
			k.detached[name] = d
		}
	case "object_pattern":
		// `const { get, post: p } = app`: each method taken from the object.
		source, ok := c.ident(init)
		if !ok {
			return
		}
		for _, p := range children(pattern) {
			switch p.Kind() {
			case "shorthand_property_identifier_pattern":
				n := c.nodeText(p)
				k.detached[n] = detached{method: n, object: source}
			case "pair_pattern":
				key, ok := c.keyName(field(p, "key"))
				var names []string
				c.bindingNames(field(p, "value"), &names, 0)
				if ok && len(names) > 0 {
					k.detached[names[0]] = detached{method: key, object: source}
				}
			}
		}
	}
}

// detach reads `app.get.bind(app, ...)` or `app.get` alone.
func (c *collector) detach(k *constantSet, init *sitter.Node) (detached, bool) {
	if call := asCall(init); call != nil {
		if m, _ := c.method(call); m != "bind" {
			return detached{}, false
		}
		target := receiver(call)
		member := asMember(target)
		if member == nil {
			return detached{}, false
		}
		name, ok := c.memberName(member)
		if !ok {
			return detached{}, false
		}
		k.bindSpans[call.Id()] = true
		d := detached{method: name}
		d.object, _ = c.ident(object(member))
		if a := args(call); len(a) > 1 {
			d.hasBound = true
			d.boundPath, d.boundLiteral = c.text(a[1])
		}
		return d, true
	}
	member := asMember(init)
	if member == nil {
		return detached{}, false
	}
	name, ok := c.memberName(member)
	obj, ok2 := c.ident(object(member))
	if !ok || !ok2 {
		return detached{}, false
	}
	return detached{method: name, object: obj}, true
}

// textValue: a text. literal true: a literal; literal false: a template with expressions or a
// concatenation; ok false: not a text.
func (c *collector) textValue(n *sitter.Node) (value string, literal, ok bool) {
	if t, ok := c.text(n); ok {
		return t, true, true
	}
	if c.isText(n, 0) {
		return "", false, true
	}
	return "", false, false
}

// isText: does the expression return a text (template, or concatenation with a text on one
// side)? Beyond the depth bound, the answer is yes: a computed text is a site, never a silence.
func (c *collector) isText(n *sitter.Node, depth int) bool {
	if depth > maxDepth {
		return true
	}
	n = inner(n)
	if n == nil {
		return false
	}
	switch n.Kind() {
	case "string", "template_string":
		return true
	case "binary_expression":
		if op := field(n, "operator"); op != nil && op.Kind() == "+" {
			return c.isText(field(n, "left"), depth+1) || c.isText(field(n, "right"), depth+1)
		}
	}
	return false
}
