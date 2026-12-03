package obligations

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Reading of a Python file for the registry: what it exports (functions, classes, values, names
// in `__all__`, re-exports of an `__init__.py`) and every explicit stop (`raise`, `sys.exit(...)`,
// `parser.error(...)`) with the function that contains it.

type bound struct {
	line int
	// kind: value, or an import. own: relative or from the package itself; submodule: `from . import x`.
	imported  bool
	own       bool
	submodule bool
}

// blockKinds are the nodes that contain file-level statements without opening a scope.
var blockKinds = map[string]bool{
	"if_statement": true, "elif_clause": true, "else_clause": true, "try_statement": true,
	"except_clause": true, "except_group_clause": true, "finally_clause": true, "with_statement": true,
	"for_statement": true, "while_statement": true, "match_statement": true, "case_clause": true, "block": true,
}

// readPython reads a Python file. own are the package names of the repository (a folder that
// contains an `__init__.py`).
func readPython(file string, source []byte, own map[string]bool) *fileFacts {
	facts := &fileFacts{}
	tree, err := syntax.Parse(syntax.Python, source)
	if err != nil {
		facts.ParseErrors = 1
		return facts
	}
	defer tree.Close()
	root := tree.Root()
	facts.ParseErrors = countErrors(root)
	p := &pyReader{src: source}

	functions, classes := python.FileExports(file, source)
	var covered []string
	var classNames []string
	for _, f := range functions {
		covered = append(covered, f.Name)
		facts.Named = append(facts.Named, newNamed(f.Name, f.Line, ""))
	}
	for _, c := range classes {
		classNames = append(classNames, c.Name)
		covered = append(covered, c.Name)
		if len(c.Methods) == 0 {
			facts.Named = append(facts.Named, newNamed(c.Name, c.Line, "class"))
		}
		for _, m := range c.Methods {
			facts.Named = append(facts.Named, newNamed(c.Name+"."+m.Name, m.Line, ""))
		}
	}
	p.moduleLevel(file, root, covered, own, facts)
	p.classAttributes(root, classNames, facts)
	p.failures(root, facts)
	p.dynamicImports(root, facts)
	facts.Named = dedupeLast(facts.Named)
	return facts
}

type pyReader struct{ src []byte }

func (p *pyReader) text(n *sitter.Node) string { return syntax.Text(n, p.src) }

func definitionOf(n *sitter.Node) *sitter.Node {
	if n.Kind() == "decorated_definition" {
		if d := n.ChildByFieldName("definition"); d != nil {
			return d
		}
	}
	return n
}

// targets are the names an assignment target written out in full receives; false when the
// target is deeper than the bound.
func (p *pyReader) targets(n *sitter.Node, out *[]string, depth int) bool {
	if depth >= maxDepth {
		return false
	}
	switch n.Kind() {
	case "identifier":
		*out = append(*out, p.text(n))
		return true
	case "pattern_list", "tuple_pattern", "list_pattern", "list_splat_pattern":
		ok := true
		for _, c := range syntax.NamedChildren(n) {
			ok = p.targets(c, out, depth+1) && ok
		}
		return ok
	}
	// `x.y = ...` and `x[k] = ...` change an object, they bind no name of the module.
	return true
}

const deepTarget = "an assignment target nested too deeply to read"

// fromImport is what a `from m import ...` binds: the module, the names under which they arrive,
// and whether there is a star.
func (p *pyReader) fromImport(st *sitter.Node) (module string, names []string, star bool) {
	if m := st.ChildByFieldName("module_name"); m != nil {
		module = p.text(m)
	}
	for _, c := range syntax.FieldChildren(st, "name") {
		if c.Kind() == "aliased_import" {
			if a := c.ChildByFieldName("alias"); a != nil {
				names = append(names, p.text(a))
			}
		} else {
			names = append(names, p.text(c))
		}
	}
	for _, c := range syntax.NamedChildren(st) {
		if c.Kind() == "wildcard_import" {
			star = true
		}
	}
	return
}

// isMainGuard: `if __name__ == "__main__":` (in both orders): what this block binds is the
// program, not an API.
func (p *pyReader) isMainGuard(n *sitter.Node) bool {
	if n.Kind() != "if_statement" {
		return false
	}
	c := n.ChildByFieldName("condition")
	if c == nil {
		return false
	}
	t := strings.ReplaceAll(strings.ReplaceAll(p.text(c), " ", ""), "'", `"`)
	return t == `__name__=="__main__"` || t == `"__main__"==__name__`
}

type pyModule struct {
	p           *pyReader
	own         map[string]bool
	all         []string
	hasAll      bool
	covered     map[string]bool
	bound       map[string]bound
	fallback    map[string]bool
	fromImps    []fromImp
	conditional []named
	unresolved  []siteAt
	unreadable  []siteAt
}

type fromImp struct {
	line   int
	module string
	star   bool
}

func (m *pyModule) public(name string) bool {
	if m.hasAll {
		for _, n := range m.all {
			if n == name {
				return true
			}
		}
		return false
	}
	return !strings.HasPrefix(name, "_")
}

func (m *pyModule) tooDeep(at int) {
	if len(m.unreadable) == 0 {
		m.unreadable = append(m.unreadable, siteAt{at, fmt.Sprintf("the file nests deeper than %d levels: the part below is not read", maxDepth)})
	}
}

func topOf(module string) string {
	m := strings.TrimLeft(module, ".")
	if i := strings.Index(m, "."); i >= 0 {
		return m[:i]
	}
	return m
}

func (m *pyModule) recordImport(st *sitter.Node) {
	at := syntax.Line(st)
	module, names, star := m.p.fromImport(st)
	own := strings.HasPrefix(module, ".") || m.own[topOf(module)]
	submodule := module != "" && strings.Trim(module, ".") == ""
	for _, n := range names {
		m.bound[n] = bound{line: at, imported: true, own: own, submodule: submodule}
	}
	m.fromImps = append(m.fromImps, fromImp{at, module, star})
}

// recordPlainImport: `import a.b` binds `a`, `import a.b as c` binds `c`.
func (m *pyModule) recordPlainImport(st *sitter.Node) {
	at := syntax.Line(st)
	for _, c := range syntax.NamedChildren(st) {
		whole := m.p.text(c)
		var name string
		if c.Kind() == "aliased_import" {
			if a := c.ChildByFieldName("alias"); a != nil {
				name = m.p.text(a)
			}
		} else {
			name = strings.SplitN(whole, ".", 2)[0]
		}
		if name == "" {
			continue
		}
		top := strings.SplitN(whole, ".", 2)[0]
		m.bound[name] = bound{line: at, imported: true, own: m.own[top]}
	}
}

// dynamic: what makes module names without a way to list them.
func (m *pyModule) dynamic(st *sitter.Node) {
	namespace := func(n *sitter.Node) bool {
		if n == nil || n.Kind() != "call" {
			return false
		}
		f := n.ChildByFieldName("function")
		if f == nil {
			return false
		}
		switch m.p.text(f) {
		case "globals", "vars", "locals":
			return true
		}
		return false
	}
	for _, n := range syntax.NamedChildren(st) {
		if n.Kind() == "call" {
			if f := n.ChildByFieldName("function"); f != nil && m.p.text(f) == "exec" {
				m.unresolved = append(m.unresolved, siteAt{syntax.Line(n), "`exec` runs code from a string at the module's level: the names it binds are not listed"})
				continue
			}
		}
		hit := false
		switch n.Kind() {
		case "assignment":
			if l := n.ChildByFieldName("left"); l != nil && l.Kind() == "subscript" {
				hit = namespace(l.ChildByFieldName("value"))
			}
		case "call":
			f := n.ChildByFieldName("function")
			setattr := false
			if f != nil && m.p.text(f) == "setattr" {
				if a := n.ChildByFieldName("arguments"); a != nil {
					if cs := syntax.NamedChildren(a); len(cs) > 0 && strings.Contains(m.p.text(cs[0]), "sys.modules") {
						setattr = true
					}
				}
			}
			update := f != nil && f.Kind() == "attribute" && namespace(f.ChildByFieldName("object"))
			hit = setattr || update
		}
		if hit {
			m.unresolved = append(m.unresolved, siteAt{syntax.Line(n), "the module's names are assigned dynamically (`globals()[...]`, `setattr(sys.modules[...])`): they are not listed"})
		}
	}
}

func (m *pyModule) assignments(st *sitter.Node, top bool) {
	for _, n := range syntax.NamedChildren(st) {
		if n.Kind() != "assignment" || n.ChildByFieldName("right") == nil {
			continue
		}
		var names []string
		for link := n; link != nil && link.Kind() == "assignment"; link = link.ChildByFieldName("right") {
			if left := link.ChildByFieldName("left"); left != nil && !m.p.targets(left, &names, 0) {
				m.unresolved = append(m.unresolved, siteAt{syntax.Line(n), deepTarget})
			}
		}
		for _, name := range names {
			if top {
				m.bound[name] = bound{line: syntax.Line(st)}
			} else if m.public(name) && !m.covered[name] {
				m.conditional = append(m.conditional, newNamed(name, syntax.Line(n), "conditional value"))
			}
		}
	}
}

func (m *pyModule) branchImports(n *sitter.Node, depth int, out *[]struct {
	name string
	own  bool
}) {
	if depth >= maxDepth {
		return
	}
	for _, c := range syntax.NamedChildren(n) {
		switch c.Kind() {
		case "import_from_statement":
			module, names, _ := m.p.fromImport(c)
			own := strings.HasPrefix(module, ".") || m.own[topOf(module)]
			for _, nm := range names {
				*out = append(*out, struct {
					name string
					own  bool
				}{nm, own})
			}
		case "block", "except_clause", "except_group_clause":
			m.branchImports(c, depth+1, out)
		}
	}
}

// fallbacks: `try: from ._speedups import parse` / `except ImportError: from ._pure import parse`.
func (m *pyModule) fallbacks(st *sitter.Node) {
	type seenT struct {
		n   int
		own bool
	}
	seen := map[string]*seenT{}
	for _, c := range syntax.NamedChildren(st) {
		switch c.Kind() {
		case "block", "except_clause", "except_group_clause":
		default:
			continue
		}
		var names []struct {
			name string
			own  bool
		}
		m.branchImports(c, 0, &names)
		inBranch := map[string]bool{}
		for _, nm := range names {
			e := seen[nm.name]
			if e == nil {
				e = &seenT{}
				seen[nm.name] = e
			}
			if !inBranch[nm.name] {
				inBranch[nm.name] = true
				e.n++
			}
			e.own = e.own || nm.own
		}
	}
	for name, e := range seen {
		if e.n >= 2 && e.own {
			m.fallback[name] = true
		}
	}
}

// block: the definitions, assignments and imports under an `if`, a `try`...: they exist under a
// condition, and are named all the same.
func (m *pyModule) block(n *sitter.Node, depth int) {
	if depth >= maxDepth {
		m.tooDeep(syntax.Line(n))
		return
	}
	if n.Kind() == "try_statement" {
		m.fallbacks(n)
	}
	for _, c := range syntax.NamedChildren(n) {
		def := definitionOf(c)
		switch def.Kind() {
		case "function_definition", "class_definition":
			id := def.ChildByFieldName("name")
			if id == nil {
				continue
			}
			name := m.p.text(id)
			if name == "__getattr__" {
				m.getattr(def)
			} else if m.public(name) && !m.covered[name] {
				m.conditional = append(m.conditional, newNamed(name, syntax.Line(def), "conditional definition"))
			}
		case "expression_statement":
			m.assignments(def, false)
			m.dynamic(def)
		case "import_from_statement":
			m.recordImport(def)
		case "import_statement":
			m.recordPlainImport(def)
		case "type_alias_statement":
			m.typeAlias(def, false)
		default:
			if blockKinds[def.Kind()] && !m.p.isMainGuard(def) {
				m.block(def, depth+1)
			}
		}
	}
}

func firstIdentifier(n *sitter.Node) *sitter.Node {
	if n.Kind() == "identifier" {
		return n
	}
	for _, c := range syntax.NamedChildren(n) {
		if id := firstIdentifier(c); id != nil {
			return id
		}
	}
	return nil
}

func (m *pyModule) typeAlias(st *sitter.Node, top bool) {
	left := st.ChildByFieldName("left")
	if left == nil {
		return
	}
	id := firstIdentifier(left)
	if id == nil {
		return
	}
	name := m.p.text(id)
	if top {
		m.bound[name] = bound{line: syntax.Line(st)}
	} else if m.public(name) && !m.covered[name] {
		m.conditional = append(m.conditional, newNamed(name, syntax.Line(st), "conditional value"))
	}
}

func (m *pyModule) getattr(def *sitter.Node) {
	m.unresolved = append(m.unresolved, siteAt{syntax.Line(def), "a module-level `__getattr__` provides names that are not listed"})
}

// dunderAll reads a module's `__all__` when its top level sets it from string literals only
// (`__all__ = [...]`, `__all__ += [...]`); dynamic is true when `__all__` is mentioned in any
// other way, so the caller falls back to the names without a leading underscore.
func (p *pyReader) dunderAll(root *sitter.Node) (names []string, have bool, dynamicAt int) {
	for _, st := range syntax.NamedChildren(root) {
		switch st.Kind() {
		case "function_definition", "class_definition", "decorated_definition":
			continue
		case "expression_statement":
			handled := false
			for _, n := range syntax.NamedChildren(st) {
				if n.Kind() != "assignment" && n.Kind() != "augmented_assignment" {
					continue
				}
				left := n.ChildByFieldName("left")
				if left == nil || p.text(left) != "__all__" {
					continue
				}
				right := n.ChildByFieldName("right")
				if right == nil {
					handled = true
					continue
				}
				listed, ok := p.stringList(right)
				op := n.ChildByFieldName("operator")
				if !ok || (op != nil && p.text(op) != "+=") {
					return nil, false, syntax.Line(st)
				}
				if op == nil {
					names = listed
				} else {
					names = append(names, listed...)
				}
				have, handled = true, true
			}
			if !handled && strings.Contains(p.text(st), "__all__") {
				return nil, false, syntax.Line(st)
			}
		default:
			if strings.Contains(p.text(st), "__all__") {
				return nil, false, syntax.Line(st)
			}
		}
	}
	return names, have, 0
}

// stringList reads a list or tuple of plain string literals.
func (p *pyReader) stringList(n *sitter.Node) ([]string, bool) {
	if n.Kind() != "list" && n.Kind() != "tuple" {
		return nil, false
	}
	var out []string
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() != "string" {
			return nil, false
		}
		t := p.text(c)
		if strings.ContainsAny(strings.SplitN(t, `"`, 2)[0], "fFbB") || strings.Contains(t, "{") && strings.HasPrefix(t, "f") {
			return nil, false
		}
		var content string
		for _, sc := range syntax.NamedChildren(c) {
			if sc.Kind() == "string_content" {
				content += p.text(sc)
			} else if sc.Kind() == "interpolation" {
				return nil, false
			}
		}
		out = append(out, content)
	}
	return out, true
}

func (p *pyReader) moduleLevel(file string, root *sitter.Node, coveredList []string, own map[string]bool, facts *fileFacts) {
	covered := map[string]bool{}
	for _, c := range coveredList {
		covered[c] = true
	}
	names, hasAll, dynAt := p.dunderAll(root)
	m := &pyModule{p: p, own: own, all: names, hasAll: hasAll, covered: covered, bound: map[string]bound{}, fallback: map[string]bool{}}
	init := file == "__init__.py" || strings.HasSuffix(file, "/__init__.py")
	allLine := 1
	if hasAll {
		for _, st := range syntax.NamedChildren(root) {
			if strings.Contains(p.text(st), "__all__") && st.Kind() == "expression_statement" {
				allLine = syntax.Line(st)
			}
		}
	}
	for _, st := range syntax.NamedChildren(root) {
		def := definitionOf(st)
		switch def.Kind() {
		case "function_definition":
			if id := def.ChildByFieldName("name"); id != nil && p.text(id) == "__getattr__" {
				m.getattr(def)
			}
			continue
		case "class_definition":
			continue
		}
		if p.isMainGuard(st) {
			continue
		}
		switch st.Kind() {
		case "expression_statement":
			m.assignments(st, true)
			m.dynamic(st)
		case "import_from_statement":
			m.recordImport(st)
		case "import_statement":
			m.recordPlainImport(st)
		case "type_alias_statement":
			m.typeAlias(st, true)
		default:
			if blockKinds[st.Kind()] {
				m.block(st, 0)
			}
		}
	}
	if dynAt > 0 {
		facts.Unresolved = append(facts.Unresolved, siteAt{dynAt, "`__all__` is built or changed in a way the scan cannot follow, so the public names are taken from the names without a leading underscore"})
	}
	// The stars: the names come from elsewhere. They are read in the target file if it is in the
	// inventory, otherwise they cannot be named.
	if !m.hasAll {
		for _, f := range m.fromImps {
			if !f.star {
				continue
			}
			if strings.HasPrefix(f.module, ".") {
				facts.RelativeReexports = append(facts.RelativeReexports, reexport{f.line, f.module})
			} else {
				facts.Unresolved = append(facts.Unresolved, siteAt{f.line, fmt.Sprintf("`from %s import *` re-exports names this scan does not list", f.module)})
			}
		}
	}
	var listed []named
	if m.hasAll {
		for _, name := range m.all {
			if covered[name] {
				continue
			}
			if b, ok := m.bound[name]; ok {
				if b.imported {
					listed = append(listed, newNamed(name, b.line, "re-export"))
				} else {
					listed = append(listed, newNamed(name, b.line, "value"))
				}
			} else {
				listed = append(listed, newNamed(name, allLine, "listed in __all__"))
			}
		}
	} else {
		for name, b := range m.bound {
			if strings.HasPrefix(name, "_") || covered[name] {
				continue
			}
			if !b.imported {
				listed = append(listed, newNamed(name, b.line, "value"))
				continue
			}
			// Only an `__init__.py` re-exports through its imports, and only those of the package
			// itself; the fallback import of a `try` counts everywhere.
			if (init && b.own && !b.submodule) || m.fallback[name] {
				listed = append(listed, newNamed(name, b.line, "re-export"))
			}
		}
	}
	var kept []named
	for _, n := range listed {
		if m.public(n.Name) {
			kept = append(kept, n)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].Line != kept[j].Line {
			return kept[i].Line < kept[j].Line
		}
		return kept[i].Name < kept[j].Name
	})
	facts.Named = append(facts.Named, kept...)
	facts.Named = append(facts.Named, m.conditional...)
	facts.Unresolved = append(facts.Unresolved, m.unresolved...)
	facts.Unreadable = append(facts.Unreadable, m.unreadable...)
}

// classAttributes are the public class attributes and nested classes of the exported classes:
// they are named `Class.name` like the methods.
func (p *pyReader) classAttributes(root *sitter.Node, exported []string, facts *fileFacts) {
	isExported := map[string]bool{}
	for _, e := range exported {
		isExported[e] = true
	}
	for _, item := range syntax.NamedChildren(root) {
		def := definitionOf(item)
		if def.Kind() != "class_definition" {
			continue
		}
		id := def.ChildByFieldName("name")
		if id == nil || !isExported[p.text(id)] {
			continue
		}
		name := p.text(id)
		body := def.ChildByFieldName("body")
		if body == nil {
			continue
		}
		for _, st := range syntax.NamedChildren(body) {
			inner := definitionOf(st)
			switch inner.Kind() {
			case "class_definition":
				if nid := inner.ChildByFieldName("name"); nid != nil && !strings.HasPrefix(p.text(nid), "_") {
					facts.Named = append(facts.Named, newNamed(name+"."+p.text(nid), syntax.Line(inner), "nested class"))
				}
			case "expression_statement":
				for _, n := range syntax.NamedChildren(st) {
					if n.Kind() != "assignment" {
						continue
					}
					var names []string
					for link := n; link != nil && link.Kind() == "assignment"; link = link.ChildByFieldName("right") {
						if left := link.ChildByFieldName("left"); left != nil && !p.targets(left, &names, 0) {
							facts.Unresolved = append(facts.Unresolved, siteAt{syntax.Line(n), deepTarget})
						}
					}
					for _, a := range names {
						if !strings.HasPrefix(a, "_") {
							facts.Named = append(facts.Named, newNamed(name+"."+a, syntax.Line(n), "class attribute"))
						}
					}
				}
			}
		}
	}
}

// importers are the functions that load a module by its name at run time.
var importers = map[string]bool{"__import__": true, "importlib.import_module": true, "import_module": true, "importlib.__import__": true}

// dynamicImports: a module loaded by `importlib.import_module(...)` or `__import__(...)`: the
// import scanner does not list it, so the closure does not follow it, literal name or not.
func (p *pyReader) dynamicImports(root *sitter.Node, facts *fileFacts) {
	syntax.Walk(root, func(n *sitter.Node) bool {
		if n.Kind() != "call" {
			return true
		}
		f := n.ChildByFieldName("function")
		if f == nil || !importers[p.text(f)] {
			return true
		}
		var first *sitter.Node
		if a := n.ChildByFieldName("arguments"); a != nil {
			if cs := syntax.NamedChildren(a); len(cs) > 0 {
				first = cs[0]
			}
		}
		callee := p.text(f)
		reason := fmt.Sprintf("`%s(...)` loads a module whose name is not a literal: it is not read", callee)
		if first != nil && first.Kind() == "string" {
			reason = fmt.Sprintf("`%s` loads a module by name: it is not followed", collapse(p.text(n)))
		}
		facts.Unreadable = append(facts.Unreadable, siteAt{syntax.Line(n), reason})
		return true
	})
}

// argparseParsers are the names (`parser`, `self.parser`, `sub`) that receive an argparse parser
// built in the file.
func (p *pyReader) argparseParsers(root *sitter.Node) map[string]bool {
	out := map[string]bool{}
	syntax.Walk(root, func(n *sitter.Node) bool {
		if n.Kind() != "assignment" {
			return true
		}
		left, right := n.ChildByFieldName("left"), n.ChildByFieldName("right")
		if left == nil || right == nil || right.Kind() != "call" {
			return true
		}
		if f := right.ChildByFieldName("function"); f != nil {
			t := p.text(f)
			if strings.HasSuffix(t, "ArgumentParser") || strings.HasSuffix(t, ".add_parser") {
				out[p.text(left)] = true
			}
		}
		return true
	})
	return out
}

// isFailure: a call that stops the program on an error: `sys.exit(x)`, `exit(x)`, `quit(x)`,
// `os._exit(x)` (except `0`, `None` or nothing) and `parser.error(...)` of an argparse parser.
func (p *pyReader) isFailure(call *sitter.Node, parsers map[string]bool) bool {
	f := call.ChildByFieldName("function")
	if f == nil {
		return false
	}
	exiting := false
	switch f.Kind() {
	case "identifier":
		t := p.text(f)
		exiting = t == "exit" || t == "quit"
	case "attribute":
		t := p.text(f)
		exiting = t == "sys.exit" || t == "os._exit"
	}
	if exiting {
		var first *sitter.Node
		if a := call.ChildByFieldName("arguments"); a != nil {
			if cs := syntax.NamedChildren(a); len(cs) > 0 {
				first = cs[0]
			}
		}
		if first == nil {
			return false
		}
		return !(first.Kind() == "none" || (first.Kind() == "integer" && p.text(first) == "0"))
	}
	if f.Kind() == "attribute" {
		a, o := f.ChildByFieldName("attribute"), f.ChildByFieldName("object")
		return a != nil && o != nil && p.text(a) == "error" && parsers[p.text(o)]
	}
	return false
}

type pyScope struct {
	class bool
	name  string
}

// failures: a `raise` or a stop call with the named function that contains it.
func (p *pyReader) failures(root *sitter.Node, facts *fileFacts) {
	parsers := p.argparseParsers(root)
	var scopes []pyScope
	deep := 0
	owner := func() string {
		for i := len(scopes) - 1; i >= 0; i-- {
			if !scopes[i].class {
				if i > 0 && scopes[i-1].class {
					return scopes[i-1].name + "." + scopes[i].name
				}
				return scopes[i].name
			}
		}
		return "(module)"
	}
	var visit func(n *sitter.Node, depth int)
	visit = func(n *sitter.Node, depth int) {
		if depth >= maxDepth {
			if deep == 0 {
				deep = syntax.Line(n)
			}
			return
		}
		kind := n.Kind()
		var scope *pyScope
		if kind == "function_definition" || kind == "class_definition" {
			if id := n.ChildByFieldName("name"); id != nil {
				scope = &pyScope{kind == "class_definition", p.text(id)}
			}
		}
		if kind == "raise_statement" || (kind == "call" && p.isFailure(n, parsers)) {
			facts.Raises = append(facts.Raises, raise{Owner: owner(), Line: syntax.Line(n), Statement: collapse(p.text(n))})
		}
		if scope != nil {
			scopes = append(scopes, *scope)
		}
		for _, c := range syntax.NamedChildren(n) {
			visit(c, depth+1)
		}
		if scope != nil {
			scopes = scopes[:len(scopes)-1]
		}
	}
	visit(root, 0)
	if deep > 0 {
		facts.Unreadable = append(facts.Unreadable, siteAt{deep, fmt.Sprintf("the file nests deeper than %d levels: the part below is not read", maxDepth)})
	}
}
