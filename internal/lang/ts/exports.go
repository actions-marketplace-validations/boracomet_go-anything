package ts

import (
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

// exportedFn is an exported function as the plugin reads it: parameter and return types as
// written, in the TS dialect.
type exportedFn = lang.Fn

// tsClass is an exported class: its constructor and public instance methods, or why it must
// stay in the original (Class.Blocker). The methods are also kept as Fns because the effects
// that keep a method (printing, changing an argument) are not part of core.Export.
type tsClass struct {
	lang.Class
	fns []lang.Fn
}

// reason says why the class has to stay in the original: its own blocker, else the first
// method or the constructor that cannot cross; "" when it can be bridged.
func (c *tsClass) reason(env lang.TypeEnv) string {
	if c.Blocker != nil {
		return *c.Blocker
	}
	ctor := lang.Fn{Export: core.Export{
		Name: c.Name + " constructor", File: c.File, Line: c.Line, Params: c.Constructor, Returns: "void",
	}}
	for _, fn := range append([]lang.Fn{ctor}, c.fns...) {
		if r := lang.SignatureReason(&fn, env); r != "" {
			return "`" + fn.Name + "`: " + r
		}
	}
	return ""
}

// rawParam is one parameter of a function, before its type is worked out.
type rawParam struct {
	node     *sitter.Node // the whole parameter
	pattern  *sitter.Node // the binding pattern
	typ      *sitter.Node // the type annotation, if any
	init     *sitter.Node // the default value, if any
	optional bool         // `x?: T`
	rest     bool
}

// rawParams lists the parameters of a function node, `this` left out (a TS `this` parameter is
// a type, not an argument).
func rawParams(fn *sitter.Node) []rawParam {
	var out []rawParam
	if p := fn.ChildByFieldName("parameter"); p != nil {
		return []rawParam{{node: p, pattern: p}}
	}
	list := fn.ChildByFieldName("parameters")
	if list == nil {
		return nil
	}
	for _, p := range named(list) {
		r := rawParam{node: p, pattern: p}
		switch p.Kind() {
		case "required_parameter", "optional_parameter":
			r.pattern = p.ChildByFieldName("pattern")
			r.typ = p.ChildByFieldName("type")
			r.init = p.ChildByFieldName("value")
			r.optional = p.Kind() == "optional_parameter"
			if r.pattern == nil {
				continue
			}
			if r.pattern.Kind() == "this" {
				continue
			}
		case "assignment_pattern":
			r.pattern = p.ChildByFieldName("left")
			r.init = p.ChildByFieldName("right")
		case "identifier", "object_pattern", "array_pattern", "rest_pattern":
		default:
			continue
		}
		if r.pattern != nil && r.pattern.Kind() == "rest_pattern" {
			r.rest = true
		}
		out = append(out, r)
	}
	return out
}

// bindingName is the name a binding pattern declares, "" for a destructuring pattern.
func (f *file) bindingName(p *sitter.Node) string {
	if p != nil && p.Kind() == "identifier" {
		return f.text(p)
	}
	return ""
}

// annotation is the TS type written in a type annotation node (`: T`), or "unknown".
func (f *file) annotation(n *sitter.Node) string {
	if n == nil {
		return "unknown"
	}
	t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(f.text(n)), ":"))
	if t == "" {
		return "unknown"
	}
	return t
}

// typeParamsOf lists type parameters as `T`, or `T extends <constraint>` when constrained.
func (f *file) typeParamsOf(fn *sitter.Node) []string {
	tp := fn.ChildByFieldName("type_parameters")
	if tp == nil {
		return nil
	}
	var out []string
	for _, p := range named(tp) {
		if p.Kind() != "type_parameter" {
			continue
		}
		name := f.text(p.ChildByFieldName("name"))
		if c := p.ChildByFieldName("constraint"); c != nil {
			if inner := named(c); len(inner) > 0 {
				out = append(out, name+" extends "+f.text(inner[0]))
				continue
			}
		}
		out = append(out, name)
	}
	return out
}

func usesInstanceof(code string) bool {
	for _, w := range strings.FieldsFunc(code, func(r rune) bool { return !isIdentRune(r) }) {
		if w == "instanceof" {
			return true
		}
	}
	return false
}

// functionParams builds the parameters of a top-level function, typed from the annotation, the
// JSDoc tag, or the default value.
func (f *file) functionParams(fn *sitter.Node, doc *JsDoc) []core.Param {
	var out []core.Param
	idx := 0
	for _, r := range rawParams(fn) {
		if r.rest {
			name := "rest"
			if inner := named(r.pattern); len(inner) > 0 && inner[0].Kind() == "identifier" {
				name = f.text(inner[0])
			}
			tag := doc.Param(name)
			var ts string
			if r.typ == nil && tag != nil && tag.HasType {
				ts = tag.TSType
			} else {
				ts = f.annotation(r.typ)
			}
			out = append(out, core.Param{Name: name, TSType: ts, Optional: true, Rest: true})
			continue
		}
		name := f.bindingName(r.pattern)
		if name == "" {
			name = "arg" + itoa(idx)
		}
		idx++
		tag := doc.Param(name)
		var ts string
		switch {
		case r.typ != nil:
			ts = f.annotation(r.typ)
		case tag != nil && tag.HasType:
			ts = tag.TSType
		// `namespaced = true`: the type comes from the default value.
		case r.init != nil && (r.init.Kind() == "true" || r.init.Kind() == "false"):
			ts = "boolean"
		case r.init != nil && isNumberInit(r.init, f):
			ts = "number"
		case r.init != nil && (r.init.Kind() == "string" || r.init.Kind() == "template_string"):
			ts = "string"
		default:
			ts = "unknown"
		}
		out = append(out, core.Param{
			Name:     name,
			TSType:   ts,
			Optional: r.optional || r.init != nil || (r.typ == nil && tag != nil && tag.Optional),
		})
	}
	return out
}

func isNumberInit(n *sitter.Node, f *file) bool {
	if n.Kind() == "number" {
		return true
	}
	if n.Kind() == "unary_expression" {
		op := n.ChildByFieldName("operator")
		arg := n.ChildByFieldName("argument")
		return op != nil && arg != nil && (f.text(op) == "-" || f.text(op) == "+") && arg.Kind() == "number"
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// simpleParams is the parameter list of a class member: no JSDoc, no defaults typing, and a
// rest parameter is not part of the bridged signature (the second result says there was one).
func (f *file) simpleParams(fn *sitter.Node) ([]core.Param, bool) {
	var out []core.Param
	hasRest := false
	idx := 0
	for _, r := range rawParams(fn) {
		if r.rest {
			hasRest = true
			continue
		}
		name := f.bindingName(r.pattern)
		if name == "" {
			name = "arg" + itoa(idx)
		}
		idx++
		out = append(out, core.Param{
			Name: name, TSType: f.annotation(r.typ), Optional: r.optional || r.init != nil,
		})
	}
	return out, hasRest
}

// inferredReturns is the return type of a function with no annotation: `void` when its block
// body never returns a value, so `bridge` keeps it (the recording only compares return values).
func inferredReturns(returns, code string, generator, blockBody bool) string {
	if returns == "unknown" && blockBody && !generator && !hasValueReturn(code) {
		return "void"
	}
	return returns
}

// effectBlocker says why a function cannot be checked by its return value even though it
// returns one: it calls a parameter, prints, or changes an argument in place.
func effectBlocker(params []core.Param, code string) string {
	names := make([]string, len(params))
	var untyped []string
	for i, p := range params {
		names[i] = p.Name
		// An untyped parameter that the body calls is a function.
		if p.TSType == "unknown" && !p.Rest {
			untyped = append(untyped, p.Name)
		}
	}
	if why := calledParam(untyped, code); why != "" {
		return why
	}
	return functionReason(names, code)
}

// observedEffects are the effects `record` sees in a top-level function: what it changes in
// place and whether it prints. Only parameters that can change in place count (a string or a
// number cannot).
func observedEffects(params []core.Param, code string) ([]string, bool) {
	var names []string
	for _, p := range params {
		switch p.TSType {
		case "string", "number", "boolean", "bigint":
		default:
			names = append(names, p.Name)
		}
	}
	return observed(names, code)
}

func (f *file) hasBody(fn *sitter.Node) bool { return fn.ChildByFieldName("body") != nil }

func isFunctionDecl(k string) bool {
	return k == "function_declaration" || k == "generator_function_declaration" || k == "function_signature"
}

// functionEntry reads a declared function; exportedAs renames it (`export { f as g }`).
func (f *file) functionEntry(path string, fn *sitter.Node, doc *JsDoc, exportedAs string) (exportedFn, bool) {
	id := fn.ChildByFieldName("name")
	if id == nil {
		return exportedFn{}, false
	}
	params := f.functionParams(fn, doc)
	code := f.text(fn)
	generator := fn.Kind() == "generator_function_declaration"
	var annotated string
	if rt := fn.ChildByFieldName("return_type"); rt != nil {
		annotated = f.annotation(rt)
	} else if doc != nil && doc.HasReturns {
		annotated = doc.Returns
	} else {
		annotated = "unknown"
	}
	returns := inferredReturns(annotated, code, generator, f.hasBody(fn))
	blocker := ""
	if f.hasBody(fn) {
		blocker = effectBlocker(params, code)
	}
	mutates, prints := observedEffects(params, code)
	name := f.text(id)
	if exportedAs != "" {
		name = exportedAs
	}
	return exportedFn{
		Export: core.Export{
			Name: name, File: path, Line: line(fn), Params: nonNilParams(params), Returns: returns,
			IsAsync: hasChildKind(fn, "async"), IsGenerator: generator,
			TypeParams: nonNilStrings(f.typeParamsOf(fn)), UsesInstanceof: usesInstanceof(code),
			Mutates: mutates, Prints: prints,
		},
		Blocker: blocker,
	}, true
}

func nonNilParams(p []core.Param) []core.Param {
	if p == nil {
		return []core.Param{}
	}
	return p
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// declaratorEntry reads `const name = (...) => ...` (or a function expression).
func (f *file) declaratorEntry(path string, d *sitter.Node, doc *JsDoc, exportedAs string) (exportedFn, bool) {
	nameNode := d.ChildByFieldName("name")
	val := d.ChildByFieldName("value")
	if nameNode == nil || nameNode.Kind() != "identifier" || val == nil {
		return exportedFn{}, false
	}
	var generator bool
	switch val.Kind() {
	case "arrow_function":
	case "function_expression":
	case "generator_function":
		generator = true
	default:
		return exportedFn{}, false
	}
	params := f.functionParams(val, doc)
	code := f.text(val)
	var annotated string
	if rt := val.ChildByFieldName("return_type"); rt != nil {
		annotated = f.annotation(rt)
	} else if doc != nil && doc.HasReturns {
		annotated = doc.Returns
	} else {
		annotated = "unknown"
	}
	blockBody := true
	if val.Kind() == "arrow_function" {
		if b := val.ChildByFieldName("body"); b != nil {
			blockBody = b.Kind() == "statement_block"
		}
	}
	returns := inferredReturns(annotated, code, generator, blockBody)
	mutates, prints := observedEffects(params, code)
	name := f.text(nameNode)
	if exportedAs != "" {
		name = exportedAs
	}
	return exportedFn{
		Export: core.Export{
			Name: name, File: path, Line: line(val), Params: nonNilParams(params), Returns: returns,
			IsAsync: hasChildKind(val, "async"), IsGenerator: generator,
			TypeParams: nonNilStrings(f.typeParamsOf(val)), UsesInstanceof: usesInstanceof(code),
			Mutates: mutates, Prints: prints,
		},
		Blocker: effectBlocker(params, code),
	}, true
}

// ExportedFunctions reads the top-level `export function f()` and `export const f = () => ...`
// declarations of a TS/JS file, plus `export { f as g }` lists and CommonJS exports.
func ExportedFunctions(path, source string) []lang.Fn {
	f := parseFile(path, source)
	if f == nil {
		return nil
	}
	defer f.close()
	return f.functions(path, source, false)
}

// declaredFunctions reads the bodyless declarations (overload signatures, `declare function`).
func declaredFunctions(path, source string) []lang.Fn {
	f := parseFile(path, source)
	if f == nil {
		return nil
	}
	defer f.close()
	return f.functions(path, source, true)
}

type localDef struct {
	fn   *sitter.Node
	decl *sitter.Node
	doc  *JsDoc
}

func (f *file) functions(path, source string, declarations bool) []lang.Fn {
	var out []lang.Fn
	local := map[string]localDef{}
	type listed struct{ local, exported string }
	var lists []listed
	for _, st := range named(f.root()) {
		doc := leadingDoc(source, int(st.StartByte()))
		switch st.Kind() {
		case "export_statement":
			decl := st.ChildByFieldName("declaration")
			if hasChildKind(st, "default") {
				continue
			}
			if decl == nil {
				if declarations || hasChildKind(st, "type") || st.ChildByFieldName("source") != nil {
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
						exp := f.text(nameNode)
						if a := spec.ChildByFieldName("alias"); a != nil {
							exp = f.text(a)
						}
						lists = append(lists, listed{f.text(nameNode), exp})
					}
				}
				continue
			}
			if decl.Kind() == "ambient_declaration" {
				if inner := named(decl); len(inner) > 0 {
					decl = inner[0]
				}
			}
			switch {
			// Overload signatures have no body: the implementation signature follows them.
			case isFunctionDecl(decl.Kind()) && f.hasBody(decl) != declarations:
				if e, ok := f.functionEntry(path, decl, doc, ""); ok {
					out = append(out, e)
				}
			case isVarDecl(decl) && !declarations:
				for _, d := range named(decl) {
					if d.Kind() == "variable_declarator" {
						if e, ok := f.declaratorEntry(path, d, doc, ""); ok {
							out = append(out, e)
						}
					}
				}
			}
		case "expression_statement":
			if !declarations {
				for _, l := range f.commonJSExports(st) {
					lists = append(lists, listed{l[0], l[1]})
				}
			}
		case "function_declaration", "generator_function_declaration":
			if f.hasBody(st) {
				if id := st.ChildByFieldName("name"); id != nil {
					local[f.text(id)] = localDef{fn: st, doc: doc}
				}
			}
		case "lexical_declaration", "variable_declaration":
			for _, d := range named(st) {
				if d.Kind() != "variable_declarator" {
					continue
				}
				if name := f.bindingName(d.ChildByFieldName("name")); name != "" {
					local[name] = localDef{decl: d, doc: doc}
				}
			}
		}
	}
	for _, l := range lists {
		def, ok := local[l.local]
		if !ok {
			continue
		}
		if def.fn != nil {
			if e, ok := f.functionEntry(path, def.fn, def.doc, l.exported); ok {
				out = append(out, e)
			}
		} else if e, ok := f.declaratorEntry(path, def.decl, def.doc, l.exported); ok {
			out = append(out, e)
		}
	}
	return out
}

func (f *file) isModuleExports(n *sitter.Node) bool {
	if n == nil || n.Kind() != "member_expression" {
		return false
	}
	p, o := n.ChildByFieldName("property"), n.ChildByFieldName("object")
	return p != nil && f.text(p) == "exports" && o != nil && o.Kind() == "identifier" && f.text(o) == "module"
}

// commonJSExports lists (local, exported) pairs of a CommonJS assignment: `module.exports =
// { a, b: c }`, `module.exports.name = f`, `exports.name = f`.
func (f *file) commonJSExports(st *sitter.Node) [][2]string {
	if len(named(st)) == 0 {
		return nil
	}
	assign := named(st)[0]
	if assign.Kind() != "assignment_expression" {
		return nil
	}
	left, right := assign.ChildByFieldName("left"), assign.ChildByFieldName("right")
	if left == nil || right == nil || left.Kind() != "member_expression" {
		return nil
	}
	prop, obj := left.ChildByFieldName("property"), left.ChildByFieldName("object")
	var exported string
	moduleExports := false
	switch {
	case f.isModuleExports(left):
		moduleExports = true
	case f.isModuleExports(obj) || (obj != nil && obj.Kind() == "identifier" && f.text(obj) == "exports"):
		exported = f.text(prop)
	default:
		return nil
	}
	switch {
	case !moduleExports && right.Kind() == "identifier":
		return [][2]string{{f.text(right), exported}}
	case moduleExports && right.Kind() == "object":
		var out [][2]string
		for _, p := range named(right) {
			switch p.Kind() {
			case "shorthand_property_identifier":
				out = append(out, [2]string{f.text(p), f.text(p)})
			case "pair":
				key, val := p.ChildByFieldName("key"), p.ChildByFieldName("value")
				if key == nil || val == nil || val.Kind() != "identifier" {
					continue
				}
				switch key.Kind() {
				case "property_identifier":
					out = append(out, [2]string{f.text(val), f.text(key)})
				case "string":
					if s, ok := f.stringValue(key); ok {
						out = append(out, [2]string{f.text(val), s})
					}
				}
			}
		}
		return out
	}
	return nil
}

// constructorField is an assignment to a field of `this`, not to a private (`#x`) one.
var constructorField = regexp.MustCompile(`\bthis\.([A-Za-z_$][\w$]*)\s*(?:\*\*|<<|>>>?|\?\?|&&|\|\||[-+*/%&|^])?=[^=>]`)

// exportedClasses reads the top-level `export class` declarations.
func exportedClasses(path, source string) []tsClass {
	f := parseFile(path, source)
	if f == nil {
		return nil
	}
	defer f.close()
	return f.classes(path)
}

func (f *file) hiddenMember(m *sitter.Node, name *sitter.Node) bool {
	if name != nil && name.Kind() == "private_property_identifier" {
		return true
	}
	for _, c := range named(m) {
		if c.Kind() == "accessibility_modifier" {
			t := f.text(c)
			return t == "private" || t == "protected"
		}
	}
	return false
}

func (f *file) classes(path string) []tsClass {
	var out []tsClass
	// Top-level classes that are not exported where they are declared, for `export { Name }` and
	// `export { Local as Public }`.
	localClasses := map[string]*sitter.Node{}
	type candidate struct {
		class    *sitter.Node
		exported string // the name callers see; "" is the class's own
	}
	var candidates []candidate
	isClass := func(n *sitter.Node) bool {
		return n != nil && (n.Kind() == "class_declaration" || n.Kind() == "abstract_class_declaration")
	}
	for _, st := range named(f.root()) {
		if isClass(st) {
			if id := st.ChildByFieldName("name"); id != nil {
				localClasses[f.text(id)] = st
			}
			continue
		}
		if st.Kind() != "export_statement" || hasChildKind(st, "default") {
			continue
		}
		class := st.ChildByFieldName("declaration")
		if class == nil {
			continue
		}
		if isClass(class) {
			candidates = append(candidates, candidate{class, ""})
		}
	}
	for _, st := range named(f.root()) {
		if st.Kind() != "export_statement" || hasChildKind(st, "default") || hasChildKind(st, "type") ||
			st.ChildByFieldName("declaration") != nil || st.ChildByFieldName("source") != nil {
			continue
		}
		for _, clause := range named(st) {
			if clause.Kind() != "export_clause" {
				continue
			}
			for _, spec := range named(clause) {
				nameNode := spec.ChildByFieldName("name")
				if spec.Kind() != "export_specifier" || hasChildKind(spec, "type") || nameNode == nil {
					continue
				}
				class := localClasses[f.text(nameNode)]
				if class == nil {
					continue
				}
				exp := f.text(nameNode)
				if a := spec.ChildByFieldName("alias"); a != nil {
					exp = f.text(a)
				}
				candidates = append(candidates, candidate{class, exp})
			}
		}
	}
	for _, cand := range candidates {
		class := cand.class
		id := class.ChildByFieldName("name")
		if id == nil {
			continue
		}
		var blockers []string
		for _, ch := range named(class) {
			if ch.Kind() != "class_heritage" {
				continue
			}
			for _, h := range named(ch) {
				if h.Kind() != "implements_clause" {
					blockers = append(blockers, "extends another class")
					break
				}
			}
		}
		className := f.text(id)
		if cand.exported != "" {
			className = cand.exported
		}
		var constructor []core.Param
		var methods []core.Export
		var methodFns []lang.Fn
		body := class.ChildByFieldName("body")
		var members []*sitter.Node
		if body != nil {
			members = named(body)
		}
		// Fields declared private or protected stay out of reach, so assigning them is no public field.
		hiddenFields := map[string]bool{}
		for _, m := range members {
			if m.Kind() == "public_field_definition" || m.Kind() == "field_definition" {
				nameNode := m.ChildByFieldName("name")
				if nameNode == nil {
					nameNode = m.ChildByFieldName("property")
				}
				if nameNode != nil && f.hiddenMember(m, nameNode) {
					hiddenFields[strings.TrimPrefix(f.text(nameNode), "#")] = true
				}
			}
		}
		for _, m := range members {
			switch m.Kind() {
			case "method_definition":
				nameNode := m.ChildByFieldName("name")
				name := ""
				if nameNode != nil && nameNode.Kind() != "computed_property_name" {
					name = f.text(nameNode)
					if nameNode.Kind() == "string" {
						name, _ = f.stringValue(nameNode)
					}
				}
				if name == "constructor" && nameNode != nil && nameNode.Kind() == "property_identifier" {
					params, rest := f.simpleParams(m)
					constructor = params
					ctorNames := make([]string, len(params))
					for i, p := range params {
						ctorNames[i] = p.Name
					}
					// `this.x = x` in a constructor makes `x` a public field, as a declaration does.
					seen := map[string]bool{}
					for _, hit := range constructorField.FindAllStringSubmatch(blank(f.text(m)), -1) {
						if !seen[hit[1]] && !hiddenFields[hit[1]] {
							seen[hit[1]] = true
							blockers = append(blockers, "public field `"+hit[1]+"`")
						}
					}
					if why := constructorReason(ctorNames, f.text(m)); why != "" {
						blockers = append(blockers, "`constructor`: "+why)
					}
					if rest {
						blockers = append(blockers, "the constructor takes a rest parameter")
					}
					// `constructor(public data)`: a parameter property is a public field.
					for _, r := range rawParams(m) {
						if r.node.Kind() != "required_parameter" && r.node.Kind() != "optional_parameter" {
							continue
						}
						acc, readonly := "", hasChildKind(r.node, "readonly")
						for _, c := range named(r.node) {
							if c.Kind() == "accessibility_modifier" {
								acc = f.text(c)
							}
						}
						if acc == "public" || (readonly && acc == "") {
							blockers = append(blockers, "public parameter properties")
							break
						}
					}
					continue
				}
				if f.hiddenMember(m, nameNode) {
					continue
				}
				if hasChildKind(m, "get") || hasChildKind(m, "set") {
					blockers = append(blockers, "accessor `"+name+"`")
					continue
				}
				if hasChildKind(m, "static") {
					blockers = append(blockers, "static method `"+name+"`")
					continue
				}
				if name == "" {
					blockers = append(blockers, "computed method name")
					continue
				}
				params, rest := f.simpleParams(m)
				// A rest parameter is not part of the bridged signature: keep the class.
				if rest {
					blockers = append(blockers, "method `"+name+"` takes a rest parameter")
				}
				// Printing or changing an argument is not seen by the recording (a method that
				// returns nothing is seen through the calls after it).
				names := make([]string, len(params))
				for i, p := range params {
					names[i] = p.Name
				}
				code := f.text(m)
				blocker := reasonText(names, code)
				fn := lang.Fn{
					Export: core.Export{
						Name: name, File: path, Line: line(m), Params: nonNilParams(params),
						Returns: f.annotation(m.ChildByFieldName("return_type")), IsAsync: hasChildKind(m, "async"),
						IsGenerator: hasChildKind(m, "*"), TypeParams: []string{}, UsesInstanceof: usesInstanceof(code),
					},
					Blocker: blocker,
				}
				methodFns = append(methodFns, fn)
				methods = append(methods, fn.Export)
			case "public_field_definition", "field_definition":
				nameNode := m.ChildByFieldName("name")
				if nameNode == nil {
					nameNode = m.ChildByFieldName("property")
				}
				if !f.hiddenMember(m, nameNode) {
					n := ""
					if nameNode != nil && nameNode.Kind() != "computed_property_name" {
						n = f.text(nameNode)
					}
					blockers = append(blockers, "public field `"+n+"`")
				}
			case "class_static_block":
				blockers = append(blockers, "static block")
			}
		}
		for _, m := range methods {
			if m.IsAsync || m.IsGenerator {
				blockers = append(blockers, "async or generator method `"+m.Name+"`")
			}
			for _, w := range strings.FieldsFunc(m.Returns, func(r rune) bool { return !(isIdentRune(r) && r != '$') }) {
				if w == className || w == f.text(id) || w == "this" {
					blockers = append(blockers, "method `"+m.Name+"` returns an instance")
					break
				}
			}
		}
		var blocker *string
		if len(blockers) > 0 {
			b := strings.Join(blockers, ", ")
			blocker = &b
		}
		out = append(out, tsClass{Class: lang.Class{Class: core.Class{
			Name: className, File: path, Line: line(class), Constructor: nonNilParams(constructor),
			Methods: nonNilExports(methods), Blocker: blocker,
		}}, fns: methodFns})
	}
	return out
}

func nonNilExports(e []core.Export) []core.Export {
	if e == nil {
		return []core.Export{}
	}
	return e
}
