package obligations

import (
	"slices"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// pyNames are the names bound in one scope of a Python file: what an import brings, by its local
// name, and what the file itself defines.
type pyNames struct {
	class    bool
	imported map[string]string
	defined  map[string]bool
}

// pyCalls is the walk over a Python file that collects its calls.
type pyCalls struct {
	fileCalls
	p *pyReader
	// names are the scopes by the node that opens them. They are read first: a function can use a
	// name the file binds further down.
	names       map[uintptr]*pyNames
	open        []*pyNames
	usesPathlib bool
	scopes      []pyScope
}

// readPythonCalls reads the calls of a Python file.
func readPythonCalls(source []byte) fileCalls {
	tree, err := syntax.Parse(syntax.Python, source)
	if err != nil {
		return fileCalls{}
	}
	defer tree.Close()
	c := &pyCalls{p: &pyReader{src: source}, names: map[uintptr]*pyNames{}}
	root := tree.Root()
	c.bind(root, c.scope(root))
	c.visit(root)
	return c.fileCalls
}

func opensScope(kind string) bool {
	return kind == "function_definition" || kind == "lambda" || kind == "class_definition"
}

func (c *pyCalls) scope(n *sitter.Node) *pyNames {
	s := &pyNames{class: n.Kind() == "class_definition", imported: map[string]string{}, defined: map[string]bool{}}
	c.names[n.Id()] = s
	return s
}

// bind notes the names bound under n, whose innermost scope is in.
func (c *pyCalls) bind(n *sitter.Node, in *pyNames) {
	define := func(name *sitter.Node) {
		var names []string
		if name != nil {
			c.p.targets(name, &names, 0)
		}
		for _, x := range names {
			in.defined[x] = true
		}
	}
	switch n.Kind() {
	case "function_definition", "class_definition":
		define(n.ChildByFieldName("name"))
	case "assignment":
		define(n.ChildByFieldName("left"))
	case "import_statement", "import_from_statement":
		c.imports(n, in)
	}
	if opensScope(n.Kind()) {
		in = c.scope(n)
		if all := n.ChildByFieldName("parameters"); all != nil {
			for _, p := range syntax.NamedChildren(all) {
				name := p.ChildByFieldName("name")
				if name == nil && p.Kind() != "identifier" {
					name = firstNamed(p)
				}
				if name == nil {
					name = p
				}
				in.defined[c.p.text(name)] = true
			}
		}
	}
	for _, child := range syntax.NamedChildren(n) {
		c.bind(child, in)
	}
}

func (c *pyCalls) imports(n *sitter.Node, in *pyNames) {
	from := ""
	module := n.ChildByFieldName("module_name")
	if module != nil {
		from = c.p.text(module) + "."
	}
	for _, child := range syntax.NamedChildren(n) {
		if module != nil && child.Id() == module.Id() {
			continue
		}
		var local, path string
		switch child.Kind() {
		case "aliased_import":
			name, alias := child.ChildByFieldName("name"), child.ChildByFieldName("alias")
			if name == nil || alias == nil {
				continue
			}
			local, path = c.p.text(alias), c.p.text(name)
		case "dotted_name":
			// `import a.b` binds `a`.
			local, _, _ = strings.Cut(c.p.text(child), ".")
			path = local
		default:
			continue
		}
		in.imported[local] = from + path
		c.usesPathlib = c.usesPathlib || strings.HasPrefix(from+path, "pathlib")
	}
}

// owner is the enclosing function and, for a method, its class.
func (c *pyCalls) owner() (name, class string) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if c.scopes[i].class {
			continue
		}
		if i > 0 && c.scopes[i-1].class {
			class = c.scopes[i-1].name
			return class + "." + c.scopes[i].name, class
		}
		return c.scopes[i].name, ""
	}
	return "(module)", ""
}

func (c *pyCalls) visit(n *sitter.Node) {
	if names := c.names[n.Id()]; names != nil {
		c.open = append(c.open, names)
		defer func() { c.open = c.open[:len(c.open)-1] }()
	}
	kind := n.Kind()
	if id := n.ChildByFieldName("name"); id != nil && (kind == "function_definition" || kind == "class_definition") {
		c.scopes = append(c.scopes, pyScope{kind == "class_definition", c.p.text(id)})
		defer func() { c.scopes = c.scopes[:len(c.scopes)-1] }()
		name := c.p.text(id)
		if kind == "function_definition" {
			name, _ = c.owner()
		}
		c.bodies = append(c.bodies, body{name, syntax.Line(n)})
	}
	if kind == "call" {
		c.call(n)
	}
	for _, child := range syntax.NamedChildren(n) {
		c.visit(child)
	}
}

func (c *pyCalls) call(n *sitter.Node) {
	function := n.ChildByFieldName("function")
	if function == nil {
		return
	}
	owner, class := c.owner()
	made := call{owner: owner, line: syntax.Line(n), target: c.resolve(function)}
	modeAt := 1
	switch function.Kind() {
	case "identifier":
		name := c.p.text(function)
		made.names = append(made.names, name, name+".__init__")
	case "attribute":
		object, attribute := function.ChildByFieldName("object"), function.ChildByFieldName("attribute")
		if object == nil || attribute == nil {
			break
		}
		member := c.p.text(attribute)
		if made.target == "" && c.usesPathlib &&
			(slices.Contains(pathWrites, member) || slices.Contains(pathOnly, member) && c.isPath(object)) {
			made.target, modeAt = "pathlib."+member, 0
		}
		if of := c.p.text(object); class != "" && (of == "self" || of == "cls" || of == class) {
			made.names = append(made.names, class+"."+member)
		}
		if of := object.ChildByFieldName("function"); object.Kind() == "call" && of != nil && of.Kind() == "identifier" {
			made.names = append(made.names, c.p.text(of)+"."+member)
		}
	}
	var args []*sitter.Node
	if a := n.ChildByFieldName("arguments"); a != nil {
		args = slices.DeleteFunc(syntax.NamedChildren(a), func(x *sitter.Node) bool { return x.Kind() == "comment" })
	}
	for _, a := range args {
		if a.Kind() == "identifier" {
			made.names = append(made.names, c.p.text(a))
		}
	}
	made.mode = c.mode(args, modeAt)
	c.calls = append(c.calls, made)
}

// mode is the mode a file is opened with: the `mode` keyword, else the argument at `at`.
func (c *pyCalls) mode(args []*sitter.Node, at int) openMode {
	var mode *sitter.Node
	spread, position := false, 0
	for _, a := range args {
		switch {
		case a.Kind() == "keyword_argument":
			if name := a.ChildByFieldName("name"); name != nil && c.p.text(name) == "mode" {
				mode = a.ChildByFieldName("value")
			}
			continue
		case strings.Contains(a.Kind(), "splat"):
			spread = true
		}
		if position == at && mode == nil {
			mode = a
		}
		position++
	}
	switch {
	case mode == nil:
		return openMode{computed: spread}
	case mode.Kind() == "string" && !hasChild(mode, "interpolation"):
		return openMode{written: strings.Trim(c.p.text(mode), `"'`)}
	}
	return openMode{computed: true}
}

// resolve follows a callee through the imports to its dotted name; "" when it is not one.
func (c *pyCalls) resolve(callee *sitter.Node) string {
	first := callee
	for first.Kind() == "attribute" {
		if first = first.ChildByFieldName("object"); first == nil {
			return ""
		}
	}
	if first.Kind() != "identifier" {
		return ""
	}
	name := c.p.text(first)
	path, bound := "", false
	for i := len(c.open) - 1; i >= 0 && !bound; i-- {
		in := c.open[i]
		// The body of a class sees its names; the functions inside it do not.
		if in.class && i != len(c.open)-1 {
			continue
		}
		if in.defined[name] {
			return ""
		}
		path, bound = in.imported[name]
	}
	if !bound {
		if name != "open" || first.Id() != callee.Id() {
			return ""
		}
		path = "open"
	}
	rest := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, string(c.p.src[first.EndByte():callee.EndByte()]))
	return path + rest
}

// isPath: the object is a `Path(...)`.
func (c *pyCalls) isPath(object *sitter.Node) bool {
	f := object.ChildByFieldName("function")
	return object.Kind() == "call" && f != nil && c.resolve(f) == "pathlib.Path"
}
