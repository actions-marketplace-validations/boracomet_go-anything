package ts

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
)

// callable is a top-level function, declared or assigned to a variable.
type callable struct {
	node *sitter.Node
}

// params are the plain identifier parameters of the function (not destructured, not rest).
func (c callable) params(f *file) []string {
	return plainParams(f, c.node)
}

func plainParams(f *file, fn *sitter.Node) []string {
	var out []string
	if p := fn.ChildByFieldName("parameter"); p != nil && p.Kind() == "identifier" {
		return []string{f.text(p)}
	}
	list := fn.ChildByFieldName("parameters")
	if list == nil {
		return nil
	}
	for _, p := range named(list) {
		switch p.Kind() {
		case "identifier":
			out = append(out, f.text(p))
		case "assignment_pattern":
			if l := p.ChildByFieldName("left"); l != nil && l.Kind() == "identifier" {
				out = append(out, f.text(l))
			}
		case "required_parameter", "optional_parameter":
			if pat := p.ChildByFieldName("pattern"); pat != nil && pat.Kind() == "identifier" {
				out = append(out, f.text(pat))
			}
		}
	}
	return out
}

func isCallableValue(n *sitter.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind() {
	case "function_expression", "arrow_function", "generator_function":
		return true
	}
	return false
}

// callablesOf lists the `const name = (...) => ...` declarations of a `const`, `let` or `var`
// statement, in order.
func callablesOf(f *file, decl *sitter.Node) (names []string, fns []*sitter.Node) {
	for _, d := range named(decl) {
		if d.Kind() != "variable_declarator" {
			continue
		}
		name := d.ChildByFieldName("name")
		val := d.ChildByFieldName("value")
		if name == nil || name.Kind() != "identifier" || !isCallableValue(val) {
			continue
		}
		names = append(names, f.text(name))
		fns = append(fns, val)
	}
	return
}

func isVarDecl(n *sitter.Node) bool {
	return n.Kind() == "lexical_declaration" || n.Kind() == "variable_declaration"
}

// decodedParams lists a Decoded for every exported function of a module: `export function`,
// `export const f =`, and a local function named in `export { f as g }`.
func decodedParams(f *file) []lang.Decoded {
	local := map[string]*sitter.Node{}
	type exp struct {
		name string
		fn   *sitter.Node
	}
	var exported []exp
	for _, st := range named(f.root()) {
		switch {
		case st.Kind() == "function_declaration":
			if id := st.ChildByFieldName("name"); id != nil {
				local[f.text(id)] = st
			}
		case isVarDecl(st):
			names, fns := callablesOf(f, st)
			for i := range names {
				local[names[i]] = fns[i]
			}
		case st.Kind() == "export_statement" && !hasChildKind(st, "default"):
			d := st.ChildByFieldName("declaration")
			if d == nil {
				continue
			}
			switch {
			case d.Kind() == "function_declaration":
				if id := d.ChildByFieldName("name"); id != nil {
					exported = append(exported, exp{f.text(id), d})
				}
			case isVarDecl(d):
				names, fns := callablesOf(f, d)
				for i := range names {
					exported = append(exported, exp{names[i], fns[i]})
				}
			}
		}
	}
	for _, st := range named(f.root()) {
		if st.Kind() != "export_statement" || st.ChildByFieldName("source") != nil || hasChildKind(st, "type") {
			continue
		}
		for _, clause := range named(st) {
			if clause.Kind() != "export_clause" {
				continue
			}
			for _, spec := range named(clause) {
				if spec.Kind() != "export_specifier" || hasChildKind(spec, "type") {
					continue
				}
				nameNode := spec.ChildByFieldName("name")
				if nameNode == nil {
					continue
				}
				exportedName := f.text(nameNode)
				if a := spec.ChildByFieldName("alias"); a != nil {
					exportedName = f.text(a)
				}
				if fn, ok := local[f.text(nameNode)]; ok {
					exported = append(exported, exp{exportedName, fn})
				}
			}
		}
	}
	var found []lang.Decoded
	for _, e := range exported {
		params := plainParams(f, e.fn)
		if len(params) == 0 {
			continue
		}
		finder := &decodeFinder{f: f, params: params, locals: map[string]string{}}
		finder.visit(e.fn)
		for _, h := range finder.hits {
			found = append(found, lang.Decoded{
				Function: e.name,
				Param:    h.param,
				Call:     oneLine(f.text(h.node)),
				Line:     line(h.node),
			})
		}
	}
	return found
}

// oneLine is a call's source on one line, cut to a length that fits a note.
func oneLine(code string) string {
	const max = 80
	line := strings.Join(strings.Fields(code), " ")
	r := []rune(line)
	if len(r) <= max {
		return line
	}
	return string(r[:max-3]) + "..."
}

type hit struct {
	param string
	node  *sitter.Node
}

// decodeFinder finds the decoding calls that one function's parameters reach.
type decodeFinder struct {
	f      *file
	params []string
	// locals are the locals assigned from an expression that names a parameter, with that
	// parameter.
	locals map[string]string
	// hits are the first decoding call each parameter reaches.
	hits []hit
}

func (d *decodeFinder) isParam(name string) bool {
	for _, p := range d.params {
		if p == name {
			return true
		}
	}
	return false
}

// names lists the identifiers an expression reads, outside functions nested in it.
func (d *decodeFinder) names(n *sitter.Node) []string {
	var out []string
	var rec func(*sitter.Node)
	rec = func(n *sitter.Node) {
		switch n.Kind() {
		case "function_declaration", "function_expression", "arrow_function", "generator_function",
			"generator_function_declaration":
			return
		case "identifier", "shorthand_property_identifier":
			if isReference(n) {
				out = append(out, d.f.text(n))
			}
		}
		for i := uint(0); i < n.ChildCount(); i++ {
			rec(n.Child(i))
		}
	}
	rec(n)
	return out
}

// reached lists the parameters an expression names, directly or through a local.
func (d *decodeFinder) reached(arg *sitter.Node) []string {
	var params []string
	for _, name := range d.names(arg) {
		p := ""
		if d.isParam(name) {
			p = name
		} else if lp, ok := d.locals[name]; ok {
			p = lp
		}
		if p != "" && !contains(params, p) {
			params = append(params, p)
		}
	}
	return params
}

func contains(s []string, x string) bool {
	for _, v := range s {
		if v == x {
			return true
		}
	}
	return false
}

// decodes notes each parameter `arg` reaches; false when it reaches none.
func (d *decodeFinder) decodes(arg, call *sitter.Node) bool {
	if arg == nil {
		return false
	}
	reached := d.reached(arg)
	for _, p := range reached {
		seen := false
		for _, h := range d.hits {
			if h.param == p {
				seen = true
			}
		}
		if !seen {
			d.hits = append(d.hits, hit{p, call})
		}
	}
	return len(reached) > 0
}

func (d *decodeFinder) visit(n *sitter.Node) {
	switch n.Kind() {
	case "variable_declarator":
		name, val := n.ChildByFieldName("name"), n.ChildByFieldName("value")
		if name != nil && name.Kind() == "identifier" && val != nil {
			for _, nm := range d.names(val) {
				if d.isParam(nm) {
					d.locals[d.f.text(name)] = nm
					break
				}
			}
		}
	case "call_expression":
		callee := n.ChildByFieldName("function")
		var args []*sitter.Node
		if a := n.ChildByFieldName("arguments"); a != nil {
			args = named(a)
		}
		decoder := false
		if callee != nil {
			switch callee.Kind() {
			case "identifier":
				t := d.f.text(callee)
				decoder = t == "atob" || t == "decodeURIComponent"
			case "member_expression":
				obj, prop := callee.ChildByFieldName("object"), callee.ChildByFieldName("property")
				if obj != nil && prop != nil && obj.Kind() == "identifier" {
					o, p := d.f.text(obj), d.f.text(prop)
					switch {
					case o == "JSON" && p == "parse":
						decoder = true
					case o == "Buffer" && p == "from" && len(args) > 1:
						if enc, ok := d.f.stringValue(args[1]); ok {
							decoder = enc == "base64" || enc == "base64url" || enc == "hex"
						}
					}
				}
			}
		}
		// The outermost decode is the one named: `atob(raw)` inside `JSON.parse(atob(raw))` is
		// not a second hit.
		if decoder && len(args) > 0 && d.decodes(args[0], n) {
			return
		}
	case "new_expression":
		ctor := n.ChildByFieldName("constructor")
		if ctor != nil && ctor.Kind() == "identifier" && d.f.text(ctor) == "URLSearchParams" {
			if a := n.ChildByFieldName("arguments"); a != nil {
				if args := named(a); len(args) > 0 && d.decodes(args[0], n) {
					return
				}
			}
		}
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		d.visit(n.Child(i))
	}
}
