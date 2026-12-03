// Package python holds the surface detectors of Python: one file per detector, each registering
// itself with obligations.RegisterDetector from init.
//
// env.go is the worked example of a detector: the environment variables a file reads through
// `os.environ` (and `os.environb`, `posix.environ`), `os.getenv` and `os.getenvb`. rust-anything's
// `python/env.rs` also reads pydantic `BaseSettings` classes; that part waits for the session that
// ports the rest of the Python detectors.
package python

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

const (
	wholeMapping = "the whole environment is read, not named variables"
	notLiteral   = "environment variable name is not a string literal"
)

type env struct{}

func (env) Name() string                   { return "python-env" }
func (env) Lang() core.Lang                { return core.LangPython }
func (env) Families() []obligations.Family { return []obligations.Family{obligations.Env} }

func init() { obligations.RegisterDetector(env{}) }

// isEnvironment: the qualified names that denote the environment dictionary.
func isEnvironment(q string) bool {
	switch q {
	case "os.environ", "os.environb", "posix.environ", "posix.environb", "nt.environ":
		return true
	}
	return false
}

// isGetenv: the qualified names of the functions that read a named variable.
func isGetenv(q string) bool { return q == "os.getenv" || q == "os.getenvb" }

type envRead struct {
	src      []byte
	names    map[string]string // local name -> qualified name
	surface  obligations.Surface
	recorded bool
}

func (e *envRead) text(n *sitter.Node) string { return syntax.Text(n, e.src) }

func (env) Detect(f *obligations.File) obligations.Surface {
	tree, err := f.Tree()
	if err != nil {
		return obligations.Surface{}
	}
	e := &envRead{src: f.Source, names: map[string]string{}}
	root := tree.Root()
	e.imports(root)
	e.aliases(root)
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "import_statement", "import_from_statement":
			return false
		case "call":
			e.call(n)
		case "identifier", "attribute":
			if q := e.qualify(n); q != "" && isEnvironment(q) {
				e.use(n)
				return false
			}
		}
		return true
	})
	return e.surface
}

// imports binds the local names of the modules and names that matter: `import os as o`,
// `from os import environ as e`.
func (e *envRead) imports(root *sitter.Node) {
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "import_statement":
			for _, c := range syntax.NamedChildren(n) {
				switch c.Kind() {
				case "dotted_name":
					top := strings.SplitN(e.text(c), ".", 2)[0]
					if e.text(c) == top {
						e.names[top] = top
					}
				case "aliased_import":
					if name, alias := c.ChildByFieldName("name"), c.ChildByFieldName("alias"); name != nil && alias != nil {
						e.names[e.text(alias)] = e.text(name)
					}
				}
			}
			return false
		case "import_from_statement":
			module := e.text(n.ChildByFieldName("module_name"))
			for _, c := range syntax.FieldChildren(n, "name") {
				switch c.Kind() {
				case "aliased_import":
					if name, alias := c.ChildByFieldName("name"), c.ChildByFieldName("alias"); name != nil && alias != nil {
						e.names[e.text(alias)] = module + "." + e.text(name)
					}
				default:
					e.names[e.text(c)] = module + "." + e.text(c)
				}
			}
			return false
		}
		return true
	})
}

// aliases follows `env = os.environ`: the alias reads like the dictionary.
func (e *envRead) aliases(root *sitter.Node) {
	syntax.Walk(root, func(n *sitter.Node) bool {
		if n.Kind() != "assignment" {
			return true
		}
		left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
		if left != nil && right != nil && left.Kind() == "identifier" {
			if q := e.qualify(right); q != "" && (isEnvironment(q) || isGetenv(q)) {
				e.names[e.text(left)] = q
			}
		}
		return true
	})
}

// qualify is the dotted name a node stands for, through the imports; "" when it is not a name.
func (e *envRead) qualify(n *sitter.Node) string {
	switch n.Kind() {
	case "identifier":
		if q, ok := e.names[e.text(n)]; ok {
			return q
		}
		return e.text(n)
	case "attribute":
		o, a := n.ChildByFieldName("object"), n.ChildByFieldName("attribute")
		if o == nil || a == nil {
			return ""
		}
		if q := e.qualify(o); q != "" {
			return q + "." + e.text(a)
		}
	}
	return ""
}

func (e *envRead) recognise() {
	if !e.recorded {
		e.recorded = true
		e.surface.Recognised = append(e.surface.Recognised, obligations.Recognised{Family: obligations.Env, Name: "os"})
	}
}

func (e *envRead) unresolved(line int, reason string) {
	e.surface.Unresolved = append(e.surface.Unresolved, obligations.UnresolvedInFile{Family: obligations.Env, Line: line, Reason: reason})
}

// literalName is the name a string literal gives, `b"X"` included; ok is false for any other
// expression, and for an f-string with a hole.
func (e *envRead) literalName(n *sitter.Node) (string, bool) {
	if n == nil || n.Kind() != "string" {
		return "", false
	}
	var b strings.Builder
	for _, c := range syntax.NamedChildren(n) {
		switch c.Kind() {
		case "string_content":
			b.WriteString(e.text(c))
		case "interpolation":
			return "", false
		}
	}
	return b.String(), true
}

// args are the positional and keyword arguments of a call.
func (e *envRead) args(call *sitter.Node) (positional []*sitter.Node, keyword map[string]*sitter.Node) {
	keyword = map[string]*sitter.Node{}
	a := call.ChildByFieldName("arguments")
	if a == nil {
		return
	}
	for _, c := range syntax.NamedChildren(a) {
		if c.Kind() == "keyword_argument" {
			if name, v := c.ChildByFieldName("name"), c.ChildByFieldName("value"); name != nil && v != nil {
				keyword[e.text(name)] = v
			}
			continue
		}
		if c.Kind() == "comment" {
			continue
		}
		positional = append(positional, c)
	}
	return
}

func pick(pos []*sitter.Node, kw map[string]*sitter.Node, i int, name string) *sitter.Node {
	if i < len(pos) {
		return pos[i]
	}
	return kw[name]
}

func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "..."
	}
	return s
}

// read is a read of the variable named by key.
func (e *envRead) read(key, def *sitter.Node, at int) {
	e.recognise()
	name, ok := e.literalName(key)
	if !ok {
		e.unresolved(at, notLiteral)
		return
	}
	detail := ""
	if def != nil {
		detail = "default " + clip(e.text(def))
	}
	e.surface.Found = append(e.surface.Found, obligations.Found{Family: obligations.Env, Name: name, Line: at, Detail: detail})
}

// call reads `os.getenv("NAME"[, default])` and `os.getenvb(b"NAME")`.
func (e *envRead) call(call *sitter.Node) {
	f := call.ChildByFieldName("function")
	if f == nil {
		return
	}
	if q := e.qualify(f); q == "" || !isGetenv(q) {
		return
	}
	pos, kw := e.args(call)
	e.read(pick(pos, kw, 0, "key"), pick(pos, kw, 1, "default"), syntax.Line(call))
}

func isField(parent *sitter.Node, field string, n *sitter.Node) bool {
	f := parent.ChildByFieldName(field)
	return f != nil && f.Id() == n.Id()
}

// use: node denotes `os.environ`; what the surrounding code does decides what it is.
func (e *envRead) use(n *sitter.Node) {
	p := n.Parent()
	if p == nil {
		return
	}
	at := syntax.Line(n)
	switch p.Kind() {
	case "attribute":
		if isField(p, "object", n) {
			e.method(p, at)
			return
		}
	case "subscript":
		if isField(p, "value", n) {
			e.item(p, at)
			return
		}
	case "comparison_operator":
		e.membership(n, at)
		return
	case "assignment", "augmented_assignment":
		if isField(p, "left", n) {
			return
		}
		// `env = os.environ`: the alias is followed, its reads are named.
		if l := p.ChildByFieldName("left"); p.Kind() == "assignment" && l != nil && l.Kind() == "identifier" {
			return
		}
	}
	e.whole(n, at)
}

func (e *envRead) whole(n *sitter.Node, at int) {
	e.recognise()
	if !e.forwarded(n) {
		e.unresolved(at, wholeMapping)
	}
}

// forwarded: the dictionary is handed to a program that is launched (`subprocess.run(cmd,
// env=os.environ)`): it reads nothing here.
func (e *envRead) forwarded(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil || p.Kind() != "keyword_argument" {
		return false
	}
	if name := p.ChildByFieldName("name"); name == nil || e.text(name) != "env" {
		return false
	}
	args := p.Parent()
	if args == nil || args.Kind() != "argument_list" {
		return false
	}
	call := args.Parent()
	if call == nil || call.Kind() != "call" {
		return false
	}
	f := call.ChildByFieldName("function")
	if f == nil {
		return false
	}
	q := e.qualify(f)
	return strings.HasPrefix(q, "subprocess.") || q == "os.execve" || q == "os.execvpe" || q == "os.spawnve"
}

// method: `os.environ.get(...)` and the other methods of the dictionary.
func (e *envRead) method(attribute *sitter.Node, at int) {
	m := attribute.ChildByFieldName("attribute")
	if m == nil {
		return
	}
	var call *sitter.Node
	if p := attribute.Parent(); p != nil && p.Kind() == "call" && isField(p, "function", attribute) {
		call = p
	}
	switch name := e.text(m); {
	case call != nil && (name == "get" || name == "setdefault" || name == "pop"):
		pos, kw := e.args(call)
		e.read(pick(pos, kw, 0, "key"), pick(pos, kw, 1, "default"), at)
	case call != nil && (name == "update" || name == "clear" || name == "popitem" || name == "__setitem__" || name == "__delitem__"):
	case call != nil && name == "copy":
		e.whole(call, at)
	default:
		e.whole(attribute, at)
	}
}

// item: `os.environ["NAME"]`, except when it is written or deleted.
func (e *envRead) item(sub *sitter.Node, at int) {
	if p := sub.Parent(); p != nil {
		switch p.Kind() {
		case "assignment", "augmented_assignment":
			if isField(p, "left", sub) {
				return
			}
		case "delete_statement":
			return
		}
	}
	e.read(sub.ChildByFieldName("subscript"), nil, at)
}

// membership: `"NAME" in os.environ`.
func (e *envRead) membership(n *sitter.Node, at int) {
	op := n.PrevSibling()
	left := n.PrevNamedSibling()
	if op != nil && left != nil && (op.Kind() == "in" || op.Kind() == "not in") {
		e.read(left, nil, at)
		return
	}
	e.whole(n, at)
}
