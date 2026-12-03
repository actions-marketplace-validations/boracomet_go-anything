package python

// Small helpers over Python's tree-sitter tree: imports, literals, call arguments. The port of
// rust-anything's `python/ast.rs`.

import (
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// starNames are the names that a `from m import *` binds and that the detector reads, for the
// standard library modules whose exports it knows.
var starNames = []struct {
	module string
	names  []string
}{
	{"os", []string{"environ", "environb", "getenv", "getenvb", "get_exec_path", "system", "popen", "path", "putenv", "unsetenv"}},
	{"posix", []string{"environ", "environb", "system", "putenv", "unsetenv"}},
	{"nt", []string{"environ", "system", "putenv", "unsetenv"}},
	{"sys", []string{"argv"}},
	{"os.path", []string{"expandvars", "expanduser"}},
	{"posixpath", []string{"expandvars", "expanduser"}},
	{"ntpath", []string{"expandvars", "expanduser"}},
	{"subprocess", []string{"run", "Popen", "call", "check_call", "check_output", "getoutput", "getstatusoutput"}},
	{"getpass", []string{"getuser"}},
	{"tempfile", []string{"gettempdir", "gettempdirb", "mkstemp", "mkdtemp", "mktemp", "TemporaryFile", "NamedTemporaryFile", "SpooledTemporaryFile", "TemporaryDirectory"}},
	{"shutil", []string{"get_terminal_size", "which"}},
	{"webbrowser", []string{"open", "open_new", "open_new_tab", "get"}},
	{"gettext", []string{"find", "translation", "install"}},
	{"locale", []string{"getdefaultlocale", "setlocale"}},
	{"pathlib", []string{"Path", "PosixPath", "WindowsPath"}},
}

// hasStarNames reports whether the module's star exports are known.
func hasStarNames(module string) bool {
	for _, s := range starNames {
		if s.module == module {
			return true
		}
	}
	return false
}

// star is a `from m import *`: the module as written and the line.
type star struct {
	module string
	line   int
}

// imports is what the `import`s of a file bind: local name to qualified name.
type imports struct {
	names map[string]string
	// modules is the head module of each import, with the line of the first.
	modules map[string]int
	stars   []star
}

func readImports(root *sitter.Node, src []byte) *imports {
	im := &imports{names: map[string]string{}, modules: map[string]int{}}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "import_statement":
			im.plain(n, src)
		case "import_from_statement":
			im.from(n, src)
		}
		return true
	})
	return im
}

func (im *imports) firstLine(module string, line int) {
	if _, ok := im.modules[module]; !ok {
		im.modules[module] = line
	}
}

// plain: `import a.b` binds `a`; `import a.b as c` binds `c` to `a.b`.
func (im *imports) plain(n *sitter.Node, src []byte) {
	for _, item := range syntax.FieldChildren(n, "name") {
		module, alias := splitAlias(item, src)
		h := strings.SplitN(module, ".", 2)[0]
		im.firstLine(h, syntax.Line(n))
		if alias != "" {
			im.names[alias] = module
		} else {
			im.names[h] = h
		}
	}
}

// from: `from a.b import c as d` binds `d` to `a.b.c`.
func (im *imports) from(n *sitter.Node, src []byte) {
	mod := n.ChildByFieldName("module_name")
	if mod == nil {
		return
	}
	module := compact(syntax.Text(mod, src))
	if !strings.HasPrefix(module, ".") {
		im.firstLine(strings.SplitN(module, ".", 2)[0], syntax.Line(n))
	}
	for _, item := range syntax.FieldChildren(n, "name") {
		name, alias := splitAlias(item, src)
		local := alias
		if local == "" {
			local = name
		}
		im.names[local] = module + "." + name
	}
	// `from os import *`: the names that the detector reads are bound as by a named import.
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == "wildcard_import" {
			for _, s := range starNames {
				if s.module == module {
					for _, name := range s.names {
						im.names[name] = module + "." + name
					}
				}
			}
			im.stars = append(im.stars, star{module, syntax.Line(n)})
			break
		}
	}
}

// lineOf is the line of the first import whose head module is `module`.
func (im *imports) lineOf(module string) (int, bool) {
	l, ok := im.modules[module]
	return l, ok
}

// moduleList are the head modules imported as absolute, sorted, with the line of the first.
func (im *imports) moduleList() []moduleAt {
	out := make([]moduleAt, 0, len(im.modules))
	for m, l := range im.modules {
		out = append(out, moduleAt{m, l})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].module < out[j].module })
	return out
}

type moduleAt struct {
	module string
	line   int
}

// resolve is the qualified name that a local name stands for through an import.
func (im *imports) resolve(local string) (string, bool) {
	q, ok := im.names[local]
	return q, ok
}

func (im *imports) has(module string) bool { _, ok := im.modules[module]; return ok }

// qualify is the qualified name that an expression stands for through the imports: `o.environ`
// gives `os.environ` after `import os as o`. "" for anything that does not come from an import.
func (im *imports) qualify(n *sitter.Node, src []byte) string {
	base, names, ok := chain(n, src)
	if !ok {
		return ""
	}
	q, ok := im.names[base]
	if !ok {
		return ""
	}
	for i := len(names) - 1; i >= 0; i-- {
		q += "." + names[i]
	}
	return q
}

// maxDepth is the depth beyond which a chain of attributes or parentheses is no longer read.
const maxChain = 64

// chain is the base of a chain `a.b.c` and its attributes, from the outermost to the innermost;
// ok is false if the chain is not made of identifiers or exceeds maxChain.
func chain(n *sitter.Node, src []byte) (string, []string, bool) {
	var names []string
	cur := n
	for {
		switch cur.Kind() {
		case "identifier":
			return syntax.Text(cur, src), names, true
		case "attribute":
			if len(names) >= maxChain {
				return "", nil, false
			}
			a := cur.ChildByFieldName("attribute")
			o := cur.ChildByFieldName("object")
			if a == nil || o == nil {
				return "", nil, false
			}
			names = append(names, syntax.Text(a, src))
			cur = o
		default:
			return "", nil, false
		}
	}
}

func compact(name string) string {
	var b strings.Builder
	for _, r := range name {
		if !strings.ContainsRune(" \t\r\n", r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// splitAlias is the dotted name of an import and its alias, if any.
func splitAlias(item *sitter.Node, src []byte) (name, alias string) {
	if item.Kind() == "aliased_import" {
		if n := item.ChildByFieldName("name"); n != nil {
			name = compact(syntax.Text(n, src))
		}
		if a := item.ChildByFieldName("alias"); a != nil {
			alias = syntax.Text(a, src)
		}
		return
	}
	return compact(syntax.Text(item, src)), ""
}

// last is the last segment of a qualified name: `flask.app.Flask` gives `Flask`.
func last(q string) string {
	if i := strings.LastIndex(q, "."); i >= 0 {
		return q[i+1:]
	}
	return q
}

// head is the first segment of a qualified name: `flask.app.Flask` gives `flask`.
func head(q string) string { return strings.SplitN(q, ".", 2)[0] }

// literalString is the value of a string literal without interpolation or `b` prefix.
func literalString(n *sitter.Node, src []byte) (string, bool) {
	for i := 0; i < maxChain; i++ {
		if n.Kind() != "parenthesized_expression" {
			break
		}
		cs := syntax.NamedChildren(n)
		if len(cs) == 0 {
			return "", false
		}
		n = cs[0]
	}
	switch n.Kind() {
	case "string":
		return stringBody(n, src)
	case "concatenated_string":
		var b strings.Builder
		for _, c := range syntax.NamedChildren(n) {
			if c.Kind() == "comment" {
				continue
			}
			s, ok := stringBody(c, src)
			if !ok {
				return "", false
			}
			b.WriteString(s)
		}
		return b.String(), true
	}
	return "", false
}

// literalName is the name of an environment variable: a string literal, or an ASCII bytes literal
// without escapes (`b"HOME"`, key of `os.environb`).
func literalName(n *sitter.Node, src []byte) (string, bool) {
	if s, ok := literalString(n, src); ok {
		return s, true
	}
	return literalBytes(n, src)
}

func hasInterpolation(n *sitter.Node) bool {
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == "interpolation" {
			return true
		}
	}
	return false
}

func quoteSplit(raw string) (prefix, body string, quote int, ok bool) {
	start := strings.IndexAny(raw, "\"'")
	if start < 0 {
		return "", "", 0, false
	}
	body = raw[start:]
	quote = 1
	if strings.HasPrefix(body, `"""`) || strings.HasPrefix(body, "'''") {
		quote = 3
	}
	return raw[:start], body, quote, true
}

func literalBytes(n *sitter.Node, src []byte) (string, bool) {
	if n.Kind() != "string" || hasInterpolation(n) {
		return "", false
	}
	prefix, body, q, ok := quoteSplit(syntax.Text(n, src))
	if !ok || !strings.ContainsAny(prefix, "bB") || len(body) < 2*q {
		return "", false
	}
	inner := body[q : len(body)-q]
	for _, r := range inner {
		if r > 127 || r == '\\' {
			return "", false
		}
	}
	return inner, true
}

func stringBody(n *sitter.Node, src []byte) (string, bool) {
	if n.Kind() != "string" || hasInterpolation(n) {
		return "", false
	}
	prefix, body, q, ok := quoteSplit(syntax.Text(n, src))
	if !ok || strings.ContainsAny(prefix, "bB") || len(body) < 2*q {
		return "", false
	}
	return body[q : len(body)-q], true
}

// literalStrings are the strings of a list, tuple or set of literals; ok is false if an element
// is not one.
func literalStrings(n *sitter.Node, src []byte) ([]string, bool) {
	switch n.Kind() {
	case "list", "tuple", "set":
		out := []string{}
		for _, c := range syntax.NamedChildren(n) {
			if c.Kind() == "comment" {
				continue
			}
			s, ok := literalString(c, src)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	if s, ok := literalString(n, src); ok {
		return []string{s}, true
	}
	return nil, false
}

// keyword is a keyword argument.
type keyword struct {
	name  string
	value *sitter.Node
}

// args are the arguments of a call.
type args struct {
	positional []*sitter.Node
	keywords   []keyword
	// splat: a `*args` or a `**kwargs` may hide other arguments.
	splat bool
}

func readArgs(call *sitter.Node, src []byte) args {
	var a args
	list := call.ChildByFieldName("arguments")
	if list == nil {
		return a
	}
	if list.Kind() != "argument_list" {
		a.splat = true
		return a
	}
	for _, c := range syntax.NamedChildren(list) {
		switch c.Kind() {
		case "comment":
		case "keyword_argument":
			if name, v := c.ChildByFieldName("name"), c.ChildByFieldName("value"); name != nil && v != nil {
				a.keywords = append(a.keywords, keyword{syntax.Text(name, src), v})
			}
		case "list_splat", "dictionary_splat":
			a.splat = true
		default:
			a.positional = append(a.positional, c)
		}
	}
	return a
}

// keyword is the value of the keyword argument `name`, nil when absent.
func (a args) keyword(name string) *sitter.Node {
	for _, k := range a.keywords {
		if k.name == name {
			return k.value
		}
	}
	return nil
}

// get is the argument at position `index` or, failing that, the keyword `name`.
func (a args) get(index int, name string) *sitter.Node {
	if index < len(a.positional) {
		return a.positional[index]
	}
	return a.keyword(name)
}

// key is `a` or `self.parser`: the key under which a variable is tracked; "" when the node is not
// a chain of names.
func key(n *sitter.Node, src []byte) string {
	base, names, ok := chain(n, src)
	if !ok {
		return ""
	}
	k := base
	for i := len(names) - 1; i >= 0; i-- {
		k += "." + names[i]
	}
	return k
}

// methodCall is the receiver and the method name of a call `receiver.method(...)`.
func methodCall(call *sitter.Node, src []byte) (receiver *sitter.Node, name string, ok bool) {
	f := call.ChildByFieldName("function")
	if f == nil || f.Kind() != "attribute" {
		return nil, "", false
	}
	a, o := f.ChildByFieldName("attribute"), f.ChildByFieldName("object")
	if a == nil || o == nil {
		return nil, "", false
	}
	return o, syntax.Text(a, src), true
}

// isReference: an identifier that is a reference to a variable, not an attribute name, a
// parameter name, a keyword or a part of an `import`.
func isReference(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return true
	}
	switch p.Kind() {
	case "attribute":
		return isField(p, "object", n)
	case "keyword_argument":
		return isField(p, "value", n)
	case "dotted_name", "aliased_import", "import_statement", "import_from_statement", "parameters",
		"lambda_parameters", "typed_parameter", "list_splat_pattern", "dictionary_splat_pattern",
		"function_definition", "class_definition":
		return false
	case "default_parameter", "typed_default_parameter":
		return isField(p, "value", n)
	}
	return true
}

// parameterNames are the parameter names of a function definition.
func parameterNames(fn *sitter.Node, src []byte) []string {
	params := fn.ChildByFieldName("parameters")
	if params == nil {
		return nil
	}
	var out []string
	for _, p := range syntax.NamedChildren(params) {
		switch p.Kind() {
		case "identifier":
			out = append(out, syntax.Text(p, src))
		case "typed_parameter":
			for _, c := range syntax.NamedChildren(p) {
				if c.Kind() == "identifier" {
					out = append(out, syntax.Text(c, src))
					break
				}
			}
		case "default_parameter", "typed_default_parameter":
			if c := p.ChildByFieldName("name"); c != nil {
				out = append(out, syntax.Text(c, src))
			}
		}
	}
	return out
}

// maxAncestors is how many ancestors are looked at, at most, to find the function that contains
// a node.
const maxAncestors = 256

// enclosingFunctions are the function definitions that contain n, the nearest first.
func enclosingFunctions(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	cur := n.Parent()
	for i := 0; cur != nil && i < maxAncestors; i++ {
		if cur.Kind() == "function_definition" {
			out = append(out, cur)
		}
		cur = cur.Parent()
	}
	return out
}
