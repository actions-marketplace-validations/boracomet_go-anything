package boundaries

import (
	"math/big"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// functionKinds are the nodes of the grammars that hold a function with its own parameters.
var functionKinds = set(
	"function_declaration", "generator_function_declaration", "function_expression", "generator_function",
	"arrow_function", "method_definition", // TS/JS; function_declaration is Kotlin's and Swift's too
	"function_definition", "lambda", // Python, C and PHP
	"method", "singleton_method", // Ruby
	"method_declaration", "lambda_expression", "local_function_statement", // Java, C#, PHP
	"anonymous_function", "function_item", "closure_expression", "function_statement", // PHP, Rust, PowerShell
)

// switchKinds are the nodes that compare one subject with the labels under them.
var switchKinds = set("switch_statement", "switch_expression", "match_statement", "match_expression", "case", "when_expression")

// labelKinds are the nodes of a switch that begin with the values of one branch.
var labelKinds = set("switch_case", "case_clause", "case_statement", "when", "switch_label", "when_entry",
	"match_conditional_expression", "switch_section", "switch_expression_arm", "switch_clause_condition", "switch_entry", "match_arm")

// bindingKinds are the nodes that give a name a value.
var bindingKinds = set("variable_declarator", "assignment", "assignment_expression", "init_declarator", "enumerator", "enum_assignment",
	"property_declaration", "const_element", "const_item", "static_item", "let_declaration", "preproc_def", "enum_member_declaration")

// compareOps are the comparison operators; containOps the ones whose right side is a list, a range
// or a pattern.
var (
	compareOps = set("==", "===", "!=", "!==", "<", ">", "<=", ">=", "<=>", "<>",
		"-eq", "-ne", "-gt", "-ge", "-lt", "-le", "-ieq", "-ine", "-ceq", "-cne", "-igt", "-ige", "-ilt", "-ile")
	containOps = set("in", "not in", "!in", "is", "-in", "-notin")
	// equalCalls compare their receiver with their argument, whichever of the two is the constant.
	equalCalls = set("equals", "Equals", "equalsIgnoreCase", "eql?", "contentEquals")
	// listCalls look their argument up in their receiver.
	listCalls = set("includes", "has", "contains", "Contains", "include?")
	// lengthNames are how the languages spell the length of a string.
	lengthNames = set("length", "Length", "size", "count", "Count", "len", "strlen", "mb_strlen", "sizeof")
	listMakers  = set("listOf", "setOf", "arrayOf", "of", "asList", "Set", "frozenset", "set", "list", "tuple", "array")
)

var memberName = regexp.MustCompile(`^[$@]?[\w]+(?:(?:\.|::|\?\.|->)[$]?[\w]+)+$`)

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// ref is a parameter of the export, or one field of it.
type ref struct{ param, field string }

// env is what the names inside one function stand for.
type env struct {
	params map[string]ref
	// locals are the names bound inside the function: the value of one bound once, nil for one
	// bound more often, which has no single value.
	locals map[string]*sitter.Node
	// ords are the names Python code of this scope assigns the code point of a character to, with
	// what it is the character of.
	ords map[string]*sitter.Node
}

type scan struct {
	lang      core.Lang
	src       []byte
	consts    map[string]*sitter.Node
	functions []*sitter.Node
	byName    map[string]*sitter.Node

	seen    map[string]bool // helpers already scanned for this export
	found   map[string]bool
	current []Constant
}

func newScan(lang core.Lang, src []byte, root *sitter.Node) *scan {
	s := &scan{lang: lang, src: src, consts: map[string]*sitter.Node{}, byName: map[string]*sitter.Node{}}
	s.bindings(root, s.consts)
	syntax.Walk(root, func(n *sitter.Node) bool {
		if functionKinds[n.Kind()] && n.IsNamed() {
			s.functions = append(s.functions, n)
			if name := s.functionName(n); name != "" && s.byName[name] == nil {
				s.byName[name] = n
			}
		}
		return true
	})
	return s
}

func (s *scan) text(n *sitter.Node) string { return syntax.Text(n, s.src) }

// name is an identifier as it is looked up: without PHP's and PowerShell's `$` and scope, and in
// lower case in PowerShell.
func (s *scan) name(text string) string {
	if s.lang == core.LangPowerShell {
		text = strings.ToLower(strings.Trim(text, "${}"))
		if _, after, ok := strings.Cut(text, ":"); ok {
			text = after
		}
		return text
	}
	if s.lang == core.LangPHP {
		return strings.TrimPrefix(text, "$")
	}
	return text
}

// kids are a node's children without comments.
func kids(n *sitter.Node) []*sitter.Node {
	all := syntax.Children(n)
	out := all[:0]
	for _, c := range all {
		if !strings.Contains(c.Kind(), "comment") {
			out = append(out, c)
		}
	}
	return out
}

// unwrap goes through parentheses and nodes that only hold another one.
func unwrap(n *sitter.Node) *sitter.Node {
	for n != nil {
		if isString(n) {
			return n
		}
		cs := kids(n)
		switch {
		case len(cs) == 1 && cs[0].IsNamed():
			n = cs[0]
		case len(cs) == 3 && cs[0].Kind() == "(" && cs[2].Kind() == ")":
			n = cs[1]
		case len(cs) == 2 && cs[1].Kind() == "!", len(cs) == 3 && cs[1].Kind() == "as":
			n = cs[0] // TypeScript's `x!` and `x as T`, Rust's `x as i64`
		default:
			return n
		}
	}
	return n
}

func isString(n *sitter.Node) bool {
	k := n.Kind()
	return n.IsNamed() && (k == "string" || k == "encapsed_string" || k == "template_string" || strings.HasSuffix(k, "string_literal"))
}

func isIdentifier(n *sitter.Node) bool {
	switch n.Kind() {
	case "identifier", "simple_identifier", "constant", "name", "variable_name", "variable", "field_identifier",
		"property_identifier", "shorthand_property_identifier_pattern":
		return n.IsNamed()
	}
	return false
}

// number is the value of a number literal, with its sign.
func (s *scan) number(n *sitter.Node) (value, step *big.Rat, ok bool) {
	n = unwrap(n)
	if n == nil || isString(n) {
		return nil, nil, false
	}
	text := strings.TrimSpace(s.text(n))
	k := n.Kind()
	switch {
	case n.ChildCount() == 0 && (strings.Contains(k, "integer") || strings.Contains(k, "number") || strings.Contains(k, "float") || strings.Contains(k, "real")):
		sign := strings.HasPrefix(text, "-")
		text = strings.TrimPrefix(text, "-")
		if text == "" || !(text[0] >= '0' && text[0] <= '9' || text[0] == '.') {
			return nil, nil, false
		}
		value, step, ok = parseNumber(s.lang, text)
		if ok && sign {
			value = new(big.Rat).Neg(value)
		}
		return value, step, ok
	case k == "char_literal" && s.lang == core.LangC:
		if inner := strings.Trim(text, "'"); utf8.RuneCountInString(inner) == 1 && inner[0] < 0x80 {
			return big.NewRat(int64(inner[0]), 1), big.NewRat(1, 1), true
		}
		return nil, nil, false
	}
	if cs := kids(n); len(cs) == 2 && cs[0].Kind() == "-" {
		if value, step, ok = s.number(cs[1]); ok {
			value = new(big.Rat).Neg(value)
		}
		return value, step, ok
	}
	return nil, nil, false
}

var escapes = map[string]string{`\n`: "\n", `\t`: "\t", `\r`: "\r", `\\`: `\`, `\'`: "'", `\"`: `"`, "\\`": "`", `\0`: "\x00"}

// str is the value of a string literal that interpolates nothing.
func (s *scan) str(n *sitter.Node) (string, bool) {
	n = unwrap(n)
	if n == nil || !isString(n) || s.lang == core.LangC {
		return "", false // a C string is compared through strcmp, by pointer otherwise
	}
	var b strings.Builder
	for _, c := range kids(n) {
		k, text := c.Kind(), s.text(c)
		switch {
		case k == "string_start":
			if strings.ContainsAny(strings.ToLower(text), "br") {
				return "", false
			}
		case k == "verbatim_string_characters":
			b.WriteString(strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(text, "'"), "'"), "''", "'"))
		case isString(c):
			return s.str(c)
		case strings.Contains(k, "escape"):
			e, ok := escapes[text]
			if !ok {
				return "", false
			}
			b.WriteString(e)
		case k == "string_content" && c.ChildCount() > 0:
			return "", false // Python keeps escapes and interpolations inside it
		case strings.HasSuffix(k, "string_fragment"), strings.HasSuffix(k, "string_content"), strings.HasSuffix(k, "literal_content"), k == "line_str_text":
			b.WriteString(text)
		case !c.IsNamed(), k == "string_end":
		default:
			return "", false
		}
	}
	out := b.String()
	if len(kids(n)) == 0 { // a grammar that keeps the literal as one token
		q := s.text(n)
		if len(q) < 2 || q[0] != q[len(q)-1] || strings.ContainsAny(q, "\\$`") {
			return "", false
		}
		out = q[1 : len(q)-1]
	}
	return out, utf8.ValidString(out) && len(out) <= maxString
}

// lookup is the node a name or a member (`Limits.FREE`) is bound to, when it is bound once.
func (s *scan) lookup(n *sitter.Node, e *env) *sitter.Node {
	text := s.text(n)
	if isIdentifier(n) {
		name := s.name(text)
		if e != nil {
			if v, ok := e.locals[name]; ok {
				return v
			}
			if _, ok := e.params[name]; ok {
				return nil
			}
		}
		return s.consts[name]
	}
	if len(text) < 200 && memberName.MatchString(text) {
		cut := strings.LastIndexAny(text, ".:>")
		first := s.name(text[:strings.IndexAny(text, ".:?-")])
		if e != nil {
			if _, ok := e.params[first]; ok {
				return nil
			}
			if _, ok := e.locals[first]; ok {
				return nil
			}
		}
		return s.consts[s.name(text[cut+1:])]
	}
	return nil
}

// constant is the value of an expression made of literals and the file's constants.
func (s *scan) constant(n *sitter.Node, e *env, depth int) (Constant, bool) {
	n = unwrap(n)
	if n == nil || depth > 8 {
		return Constant{}, false
	}
	if text, ok := s.str(n); ok {
		return Constant{Text: text}, true
	}
	if v, step, ok := s.number(n); ok {
		return Constant{Number: v, Step: step}, true
	}
	if n.Kind() == "preproc_arg" { // the text of a #define, which the grammar does not parse
		if v, step, ok := parseNumber(s.lang, strings.Trim(strings.TrimSpace(s.text(n)), "()")); ok {
			return Constant{Number: v, Step: step}, true
		}
		return Constant{}, false
	}
	if v := s.lookup(n, e); v != nil {
		return s.constant(v, e, depth+1)
	}
	// `24 * 60 * 60`
	if cs := kids(n); len(cs) == 3 && !cs[1].IsNamed() {
		op := cs[1].Kind()
		if op != "*" && op != "+" && op != "-" {
			return Constant{}, false
		}
		a, ok := s.constant(cs[0], e, depth+1)
		if !ok || a.IsString() {
			return Constant{}, false
		}
		b, ok := s.constant(cs[2], e, depth+1)
		if !ok || b.IsString() {
			return Constant{}, false
		}
		v := new(big.Rat)
		switch op {
		case "*":
			v.Mul(a.Number, b.Number)
		case "+":
			v.Add(a.Number, b.Number)
		case "-":
			v.Sub(a.Number, b.Number)
		}
		step := big.NewRat(1, 1)
		if !v.IsInt() {
			step = a.Step
			if b.Step.Cmp(step) < 0 {
				step = b.Step
			}
		}
		return Constant{Number: v, Step: step}, true
	}
	return Constant{}, false
}

// constants are the values of a list, a range, a switch label or a single constant.
func (s *scan) constants(n *sitter.Node, e *env, depth int) []Constant {
	n = unwrap(n)
	if n == nil || depth > 6 {
		return nil
	}
	if c, ok := s.constant(n, e, 0); ok {
		return []Constant{c}
	}
	if v := s.lookup(n, e); v != nil {
		return s.constants(v, e, depth+1)
	}
	k := n.Kind()
	if name, args, _ := s.call(n); args != nil && listMakers[name] {
		return s.each(args, e, depth)
	}
	if k == "new_expression" && s.text(syntax.Field(n, "constructor")) == "Set" {
		if args := syntax.Field(n, "arguments"); args != nil {
			return s.each(args, e, depth)
		}
	}
	for _, part := range []string{"array", "list", "tuple", "set", "range", "pattern", "condition", "argument", "collection", "initializer", "slice", "reference_expression"} {
		if strings.Contains(k, part) {
			return s.each(n, e, depth)
		}
	}
	return nil
}

func (s *scan) each(n *sitter.Node, e *env, depth int) []Constant {
	var out []Constant
	for _, c := range kids(n) {
		if c.IsNamed() {
			out = append(out, s.constants(c, e, depth+1)...)
		}
	}
	return out
}

// refOf is the parameter an expression is, unchanged; length is true for its length.
func (s *scan) refOf(n *sitter.Node, e *env, depth int) (r ref, length, ok bool) {
	n = unwrap(n)
	if n == nil || depth > 8 {
		return ref{}, false, false
	}
	if isIdentifier(n) {
		name := s.name(s.text(n))
		if v, bound := e.locals[name]; bound {
			if v == nil {
				return ref{}, false, false
			}
			return s.refOf(v, e, depth+1)
		}
		r, ok = e.params[name]
		return r, false, ok
	}
	if name, args, receiver := s.call(n); name != "" {
		if !lengthNames[name] {
			return ref{}, false, false
		}
		of := receiver
		if receiver != nil && args != nil && args.NamedChildCount() > 0 {
			return ref{}, false, false // Python's `xs.count(x)`
		}
		if receiver == nil {
			if args == nil {
				return ref{}, false, false
			}
			named := syntax.NamedChildren(args)
			if len(named) != 1 {
				return ref{}, false, false
			}
			of = named[0]
		}
		r, length, ok = s.refOf(of, e, depth+1)
		return r, true, ok && !length
	}
	object, field := s.member(n)
	if object == nil {
		return ref{}, false, false
	}
	r, length, ok = s.refOf(object, e, depth+1)
	if !ok || length {
		return ref{}, false, false
	}
	if lengthNames[field] {
		return r, true, true
	}
	if r.field != "" {
		return ref{}, false, false
	}
	return ref{r.param, field}, false, true
}

// member reads `object.field` and `object["field"]`.
func (s *scan) member(n *sitter.Node) (object *sitter.Node, field string) {
	cs := kids(n)
	if len(cs) == 2 && strings.Contains(cs[1].Kind(), "suffix") { // Swift
		return cs[0], strings.TrimLeft(s.text(cs[1]), ".?")
	}
	if len(cs) == 3 {
		switch s.text(cs[1]) {
		case ".", "?.", "->", "&.":
			return cs[0], s.name(s.text(cs[2]))
		}
	}
	if len(cs) == 4 && cs[1].Kind() == "[" && cs[3].Kind() == "]" {
		if key, ok := s.str(cs[2]); ok {
			return cs[0], key
		}
	}
	return nil, ""
}

// call reads a call: the called name, its arguments node, and what it is called on.
func (s *scan) call(n *sitter.Node) (name string, args, receiver *sitter.Node) {
	k := n.Kind()
	if k == "command" { // PowerShell
		return s.text(syntax.Field(n, "command_name")), syntax.Field(n, "command_elements"), nil
	}
	if !strings.Contains(k, "call") && !strings.Contains(k, "invocation") {
		return "", nil, nil
	}
	cs := kids(n)
	for _, c := range cs {
		if k := c.Kind(); k == "arguments" || k == "argument_list" || k == "value_arguments" || k == "call_suffix" {
			args = c
		}
	}
	if args != nil && args.Kind() == "call_suffix" {
		args = unwrap(args)
	}
	for _, f := range []string{"object", "receiver"} {
		receiver = syntax.Field(n, f)
		if receiver != nil {
			break
		}
	}
	for _, f := range []string{"name", "method"} {
		if c := syntax.Field(n, f); c != nil {
			return s.text(c), args, receiver
		}
	}
	if len(cs) == 0 || args == nil {
		return "", nil, nil
	}
	callee := unwrap(cs[0])
	if isIdentifier(callee) {
		return s.text(callee), args, nil
	}
	if object, field := s.member(callee); object != nil {
		return field, args, object
	}
	return "", nil, nil
}

// functionName is the name a function is declared with, "" for an anonymous one.
func (s *scan) functionName(n *sitter.Node) string {
	if c := syntax.Field(n, "name"); c != nil {
		return s.name(s.text(c))
	}
	for _, c := range kids(n) {
		if c.Kind() == "function_name" {
			return s.name(s.text(c))
		}
	}
	if d := syntax.Field(n, "declarator"); d != nil { // C
		if id := firstIdentifier(d); id != nil {
			return s.text(id)
		}
	}
	if p := n.Parent(); p != nil && bindingKinds[p.Kind()] {
		if name, _ := s.binding(p); name != "" {
			return name
		}
	}
	return ""
}

func firstIdentifier(n *sitter.Node) *sitter.Node {
	var found *sitter.Node
	syntax.Walk(n, func(c *sitter.Node) bool {
		if found == nil && isIdentifier(c) {
			found = c
		}
		return found == nil
	})
	return found
}

// parameters are the names of a function's parameters in order, "" for one that is destructured.
func (s *scan) parameters(n *sitter.Node) []string {
	var list []*sitter.Node
	if p := syntax.Field(n, "parameter"); p != nil {
		return []string{s.name(s.text(p))}
	}
	holder := syntax.Field(n, "parameters")
	if holder == nil {
		syntax.Walk(n, func(c *sitter.Node) bool {
			if holder == nil && (c.Kind() == "parameter_list" || c.Kind() == "function_value_parameters") {
				holder = c
			}
			return holder == nil && (c.Id() == n.Id() || !functionKinds[c.Kind()])
		})
	}
	if holder == nil {
		holder = n // Swift
	}
	for _, c := range syntax.NamedChildren(holder) {
		k := c.Kind()
		if strings.Contains(k, "comment") || strings.HasSuffix(k, "modifiers") || holder == n && !strings.Contains(k, "parameter") {
			continue
		}
		list = append(list, c)
	}
	var out []string
	for _, p := range list {
		if isIdentifier(p) {
			out = append(out, s.name(s.text(p)))
			continue
		}
		name := ""
		for _, f := range []string{"name", "pattern", "declarator"} {
			if c := syntax.Field(p, f); c != nil {
				if k := c.Kind(); k != "object_pattern" && k != "array_pattern" {
					if id := firstIdentifier(c); id != nil {
						name = s.name(s.text(id))
					}
				}
				break
			}
		}
		if name == "" {
			for _, c := range syntax.NamedChildren(p) {
				if isIdentifier(c) {
					name = s.name(s.text(c))
					break
				}
			}
		}
		out = append(out, name)
	}
	return out
}

// binding is the name and the value a declaration or an assignment gives it; the value is nil for
// a name that is declared or changed without one that can be read.
func (s *scan) binding(n *sitter.Node) (string, *sitter.Node) {
	var target *sitter.Node
	for _, f := range []string{"name", "left", "declarator", "pattern"} {
		if target = syntax.Field(n, f); target != nil {
			break
		}
	}
	cs := kids(n)
	if target == nil {
		for _, c := range cs {
			if c.IsNamed() && !strings.Contains(c.Kind(), "modifier") {
				target = c
				break
			}
		}
	}
	if target == nil {
		return "", nil
	}
	id := unwrap(target)
	if !isIdentifier(id) {
		if strings.Contains(id.Kind(), "declarator") {
			id = firstIdentifier(id)
		} else if k := id.Kind(); k != "variable_declaration" && k != "mut_pattern" {
			return "", nil // a member, an index or a destructuring
		} else {
			id = firstIdentifier(id)
		}
		if id == nil {
			return "", nil
		}
	}
	name := s.name(s.text(id))
	if n.Kind() == "preproc_def" {
		return name, syntax.Field(n, "value")
	}
	for i, c := range cs {
		if strings.TrimSpace(s.text(c)) == "=" && i+1 < len(cs) {
			return name, cs[i+1]
		}
	}
	return name, nil
}

// bindings collects what the names bound under root stand for, outside the functions under it. A
// name bound twice has no single value and is kept as nil.
func (s *scan) bindings(root *sitter.Node, into map[string]*sitter.Node) {
	bind := func(name string, v *sitter.Node) {
		if _, again := into[name]; again {
			v = nil
		}
		into[name] = v
	}
	syntax.Walk(root, func(n *sitter.Node) bool {
		k := n.Kind()
		if n.Id() != root.Id() && functionKinds[k] {
			return false
		}
		switch {
		case bindingKinds[k]:
			if name, v := s.binding(n); name != "" {
				bind(name, v)
			}
		case strings.Contains(k, "assign") && n.IsNamed(), k == "update_expression", strings.Contains(k, "postfix"):
			// `x += 1`, `x++`: the name is not what it was. A node that holds the assignment
			// (PowerShell's left side) has no identifier of its own here.
			for _, c := range kids(n) {
				if id := unwrap(c); c.IsNamed() && isIdentifier(id) {
					if len(kids(n)) > 1 {
						bind(s.name(s.text(id)), nil)
						into[s.name(s.text(id))] = nil
					}
					break
				}
			}
		case k == "function_call_expression" && strings.HasPrefix(s.text(n), "define("): // PHP
			if _, args, _ := s.call(n); args != nil {
				if named := syntax.NamedChildren(args); len(named) >= 2 {
					if name, ok := s.str(named[0]); ok {
						bind(name, named[1])
					}
				}
			}
		}
		return true
	})
}

// export scans one export with the helpers it calls.
func (s *scan) export(x core.Export) Function {
	fn := s.find(x)
	if fn == nil {
		return Function{}
	}
	s.seen, s.found, s.current = map[string]bool{}, map[string]bool{}, nil
	params := map[string]ref{}
	for _, p := range x.Params {
		if !p.Rest {
			params[s.name(p.Name)] = ref{param: p.Name}
		}
	}
	s.function(fn, params, nil, 0)
	out := Function{Constants: s.current}
	// What is compared with a parameter as it came in goes first: it is what a case can hit.
	sort.SliceStable(out.Constants, func(i, j int) bool {
		return out.Constants[i].Param != "" && out.Constants[j].Param == ""
	})
	if n := len(out.Constants) - MaxPerFunction; n > 0 {
		out.Constants, out.Dropped = out.Constants[:MaxPerFunction], n
	}
	return out
}

// find is the function an export names: the one of that name around its line, the one that
// begins on its line, or the only one of that name.
func (s *scan) find(x core.Export) *sitter.Node {
	name := x.Name
	if i := strings.LastIndexAny(name, ".:"); i >= 0 {
		name = name[i+1:]
	}
	name = s.name(name)
	var onLine *sitter.Node
	for _, f := range s.functions {
		holds := syntax.Line(f) <= x.Line && x.Line <= int(f.EndPosition().Row)+1
		if holds && s.functionName(f) == name {
			return f
		}
		if onLine == nil && syntax.Line(f) == x.Line {
			onLine = f
		}
	}
	if onLine != nil {
		return onLine
	}
	return s.byName[name]
}

// function scans a function whose parameters stand for params; outer are the local names of the
// function around it.
func (s *scan) function(fn *sitter.Node, params map[string]ref, outer map[string]*sitter.Node, depth int) {
	e := &env{params: params, locals: map[string]*sitter.Node{}}
	s.bindings(fn, e.locals)
	e.ords = s.codePoints(fn)
	for name, v := range outer {
		if _, own := e.locals[name]; !own {
			e.locals[name] = v
		}
	}
	s.walk(fn, fn, e, depth)
}

func (s *scan) walk(n, fn *sitter.Node, e *env, depth int) {
	k := n.Kind()
	if n.Id() != fn.Id() && functionKinds[k] && n.IsNamed() {
		// A function inside this one sees its names, except the ones it declares itself.
		inner := map[string]ref{}
		for name, r := range e.params {
			if _, rebound := e.locals[name]; !rebound {
				inner[name] = r
			}
		}
		own := s.parameters(n)
		for _, p := range own {
			delete(inner, p)
		}
		outer := map[string]*sitter.Node{}
		for name, v := range e.locals {
			outer[name] = v
		}
		for _, p := range own {
			delete(outer, p)
		}
		s.function(n, inner, outer, depth)
		return
	}
	if !n.IsNamed() || isString(n) {
		return
	}
	if !strings.HasPrefix(k, "for") && k != "foreach_statement" {
		s.comparison(n, e)
	}
	if switchKinds[k] {
		s.labels(n, e)
	}
	if name, args, receiver := s.call(n); args != nil {
		s.lookupCall(n, name, args, receiver, e)
		if receiver == nil || isOwner(s.text(receiver)) {
			s.helper(name, args, e, depth)
		}
	}
	for _, c := range kids(n) {
		s.walk(c, fn, e, depth)
	}
}

// isOwner reports a receiver that can be the class or module the code is in.
func isOwner(text string) bool {
	switch text {
	case "self", "this", "cls", "Self":
		return true
	}
	return text != "" && text[0] >= 'A' && text[0] <= 'Z'
}

// comparison reads `a >= 5`, `0 < a <= FREE` and `kind in ("x", "y")` at n.
func (s *scan) comparison(n *sitter.Node, e *env) {
	cs := kids(n)
	for i := 1; i+1 < len(cs); i++ {
		if cs[i].ChildCount() > 0 && cs[i].IsNamed() && !strings.Contains(cs[i].Kind(), "operator") {
			continue
		}
		op := strings.ToLower(strings.TrimSpace(s.text(cs[i])))
		left, right := cs[i-1], cs[i+1]
		switch {
		case compareOps[op]:
			// tree-sitter-swift reads `a >= LIMIT || b` as `a >= (LIMIT || b)`.
			for strings.HasPrefix(right.Kind(), "conjunction") || strings.HasPrefix(right.Kind(), "disjunction") {
				right = right.Child(0)
			}
			for strings.HasPrefix(left.Kind(), "conjunction") || strings.HasPrefix(left.Kind(), "disjunction") {
				left = left.Child(left.ChildCount() - 1)
			}
			if c, ok := s.constant(right, e, 0); ok {
				s.add(left, e, c, n)
			} else if c, ok := s.constant(left, e, 0); ok {
				s.add(right, e, c, n)
			}
		case containOps[op]:
			if c, ok := s.constant(right, e, 0); ok && c.IsString() && op != "is" {
				continue // Python's `ch in "aeiou"` searches a string
			}
			for _, c := range s.constants(right, e, 0) {
				s.add(left, e, c, n)
			}
		}
	}
}

// labels reads the values of a switch's branches. The walk goes on into the branches, so only
// this switch's own labels are read here.
func (s *scan) labels(n *sitter.Node, e *env) {
	var subject *sitter.Node
	for _, f := range []string{"value", "condition", "subject", "expr"} {
		if subject = syntax.Field(n, f); subject != nil {
			break
		}
	}
	if subject == nil {
		for _, c := range kids(n) {
			if c.IsNamed() && !labelKinds[c.Kind()] && !strings.HasSuffix(c.Kind(), "body") {
				subject = c
				break
			}
		}
	}
	if subject == nil {
		return // Kotlin's `when { a > 3 -> .. }`: its branches are comparisons of their own
	}
	syntax.Walk(n, func(c *sitter.Node) bool {
		if c.Id() != n.Id() && switchKinds[c.Kind()] && c.IsNamed() {
			return false
		}
		if !labelKinds[c.Kind()] || !c.IsNamed() {
			return true
		}
		label := true
		for _, part := range kids(c) {
			switch part.Kind() {
			case ":", "->", "=>", "then":
				label = false
			case "case": // C# keeps several labels in one section
				label = true
			}
			if label && part.IsNamed() {
				for _, v := range s.constants(part, e, 0) {
					s.add(subject, e, v, part)
				}
			}
		}
		return true
	})
}

// lookupCall reads `ALLOWED.includes(kind)`, `"gift".equals(kind)` and `in_array($kind, [..])`.
func (s *scan) lookupCall(n *sitter.Node, name string, args, receiver *sitter.Node, e *env) {
	named := syntax.NamedChildren(args)
	if len(named) == 0 {
		return
	}
	switch {
	case receiver != nil && equalCalls[name]:
		if c, ok := s.constant(named[0], e, 0); ok {
			s.add(receiver, e, c, n)
		} else if c, ok := s.constant(receiver, e, 0); ok {
			s.add(named[0], e, c, n)
		}
	case receiver != nil && listCalls[name]:
		if _, text := s.str(receiver); text {
			return // a substring search
		}
		for _, c := range s.constants(receiver, e, 0) {
			s.add(named[0], e, c, n)
		}
	case receiver == nil && name == "in_array" && len(named) >= 2:
		for _, c := range s.constants(named[1], e, 0) {
			s.add(named[0], e, c, n)
		}
	}
}

// helper scans a function of the same file that is called, with its parameters standing for the
// arguments that are parameters of the export.
func (s *scan) helper(name string, args *sitter.Node, e *env, depth int) {
	fn := s.byName[s.name(name)]
	if fn == nil || depth >= maxDepth {
		return
	}
	names := s.parameters(fn)
	params := map[string]ref{}
	key := name
	at := 0
	for _, a := range syntax.NamedChildren(args) {
		if strings.Contains(a.Kind(), "comment") || a.Kind() == "command_argument_sep" {
			continue
		}
		if a.Kind() == "command_parameter" { // PowerShell's -Name value: the order says nothing
			params = map[string]ref{}
			break
		}
		to, value := "", a
		if at < len(names) {
			to = names[at]
		}
		at++
		if a.Kind() == "keyword_argument" {
			to, value = s.text(syntax.Field(a, "name")), syntax.Field(a, "value")
		} else if v := syntax.Field(a, "value"); v != nil && a.Kind() == "value_argument" {
			value = v
		}
		if r, length, ok := s.refOf(value, e, 0); ok && !length && to != "" {
			params[to] = r
			key += "|" + to + "=" + r.param + "." + r.field
		}
	}
	if s.seen[key] {
		return
	}
	s.seen[key] = true
	s.function(fn, params, nil, depth+1)
}

// add keeps a constant compared with subject.
func (s *scan) add(subject *sitter.Node, e *env, c Constant, at *sitter.Node) {
	if _, both := s.constant(subject, e, 0); both {
		return
	}
	c.Line = syntax.Line(at)
	if of := s.codePointOf(subject, e); of != nil {
		if c.CodePoint = true; c.IsString() {
			return
		}
		if _, ok := c.Rune(); !ok {
			return
		}
		if r, length, ok := s.refOf(of, e, 0); ok && !length {
			c.Param, c.Field = r.param, r.field
		}
	} else if r, length, ok := s.refOf(subject, e, 0); ok {
		c.Param, c.Field, c.Length = r.param, r.field, length
	} else if strings.Contains(strings.ToLower(s.text(subject)), "typeof") {
		return // `typeof x === "string"` compares the name of a type
	}
	if c.Length && (c.IsString() || !c.Number.IsInt() || c.Number.Sign() < 0 || c.Number.Cmp(big.NewRat(maxLength, 1)) > 0) {
		return
	}
	if !s.found[c.Key()] {
		s.found[c.Key()] = true
		s.current = append(s.current, c)
	}
}
