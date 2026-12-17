package kotlin

import (
	"fmt"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Decl is one JVM-visible function as the wrapper and the driver need it: where it lives on the
// JVM and in Kotlin, its parameters and return type as Kotlin writes them, and where its body is
// in the file (the wrapper replaces the body, and keeps the rest of the file).
type Decl struct {
	Name string
	Line int
	// Owner is the JVM class that holds the static method: `com.example.text.StringsKt` for a
	// top-level function (or the `@file:JvmName`), `com.example.text.Nums` for an `object`,
	// the enclosing class for a `companion object`, `a.C$N` for a nested object.
	Owner string
	// Path is how Kotlin code names the function from anywhere: `com.example.text.slugify`,
	// `com.example.text.Nums.gcd`, `a.C.k` (through the companion).
	Path    string
	Package string
	Params  []DeclParam
	// Return is the Kotlin return type; `Unit` when the declaration has none.
	Return string
	// BodyStart and BodyEnd are the byte offsets of the function's body (`{ ... }` or `= expr`).
	BodyStart, BodyEnd uint
}

// DeclParam is one parameter: its name, its Kotlin type and its default as written ("" if none).
type DeclParam struct {
	Name, Type, Default string
}

// Read reads the JVM-visible functions of a Kotlin file: top-level functions, and `@JvmStatic`
// functions of an `object`, a `companion object` or a nested object (rust-anything's
// `kotlin::exports`). Each comes with the reason it stays in Kotlin, if any.
func Read(path string, source []byte) ([]lang.Fn, []Decl) {
	if !strings.HasSuffix(path, ".kt") {
		return nil, nil
	}
	tree, err := syntax.Parse(syntax.Kotlin, source)
	if err != nil {
		return nil, nil
	}
	defer tree.Close()
	root := tree.Root()
	pkg := packageName(root, source)
	stem := path[strings.LastIndex(path, "/")+1:]
	stem = strings.TrimSuffix(stem, ".kt")
	top := fileJvmName(root, source)
	if top == "" {
		// Kotlin capitalizes the file's first letter for the default JVM facade: `app.kt` in
		// package `p` becomes `p.AppKt`.
		r := []rune(stem)
		if len(r) > 0 {
			r[0] = unicode.ToUpper(r[0])
		}
		top = string(r) + "Kt"
	}
	qualify := func(s string) string {
		if pkg == "" {
			return s
		}
		return pkg + "." + s
	}
	r := &reader{path: path, src: source, pkg: pkg, state: mutableState(root, source, pkg)}
	for _, child := range syntax.NamedChildren(root) {
		switch child.Kind() {
		case "function_declaration":
			r.collect(child, qualify(top), qualify(""), "", true)
		case "object_declaration":
			if name := syntax.Field(child, "name"); name != nil {
				n := syntax.Text(name, source)
				r.collect(child, qualify(n), qualify(n+"."), n, false)
			}
		case "class_declaration":
			name := syntax.Field(child, "name")
			if name == nil {
				continue
			}
			class := syntax.Text(name, source)
			for _, member := range syntax.NamedChildren(child) {
				if member.Kind() != "class_body" {
					continue
				}
				for _, decl := range syntax.NamedChildren(member) {
					switch decl.Kind() {
					case "object_declaration":
						// A nested object has its own JVM class; only a companion object's
						// statics live on the enclosing class.
						if nested := syntax.Field(decl, "name"); nested != nil {
							n := syntax.Text(nested, source)
							r.collect(decl, qualify(class+"$"+n), qualify(class+"."+n+"."), class+"."+n, false)
						}
					case "companion_object":
						owner := class + ".Companion"
						if n := syntax.Field(decl, "name"); n != nil {
							owner = class + "." + syntax.Text(n, source)
						}
						r.collect(decl, qualify(class), qualify(class+"."), owner, false)
					}
				}
			}
		}
	}
	// The driver and the wrapper name a function by its name alone: an overload would pick an
	// arbitrary signature. Every export sharing a name stays.
	counts := map[string]int{}
	for _, f := range r.fns {
		counts[f.Name]++
	}
	for i := range r.fns {
		if counts[r.fns[i].Name] > 1 {
			r.fns[i].Blocker = lang.Overloaded
		}
		owner := r.decls[i].Owner
		simple := owner[strings.LastIndex(owner, ".")+1:]
		if !isJavaIdentifier(strings.ReplaceAll(simple, "$", "_")) && r.fns[i].Blocker == "" {
			r.fns[i].Blocker = fmt.Sprintf("JVM class `%s` is not a valid Java name; add `@file:JvmName`", owner)
		}
	}
	return r.fns, r.decls
}

type reader struct {
	path  string
	src   []byte
	pkg   string
	state []mutVar
	fns   []lang.Fn
	decls []Decl
}

// collect reads the functions of one container: a top-level function_declaration (itself), or
// an object's, a companion's members. defaultStatic is true at the top level, where every public
// function is a JVM static; inside an object only `@JvmStatic` ones are.
func (r *reader) collect(container *sitter.Node, owner, pathPrefix, object string, defaultStatic bool) {
	var candidates []*sitter.Node
	if container.Kind() == "function_declaration" {
		candidates = []*sitter.Node{container}
	} else {
		for _, c := range syntax.NamedChildren(container) {
			if c.Kind() != "class_body" {
				continue
			}
			for _, m := range syntax.NamedChildren(c) {
				if m.Kind() == "function_declaration" {
					candidates = append(candidates, m)
				}
			}
		}
	}
	s := r.src
	for _, fn := range candidates {
		mods := modifiers(fn, s)
		words := modifierWords(mods)
		if words["private"] || words["protected"] || words["internal"] {
			continue
		}
		if !defaultStatic && !words["@JvmStatic"] {
			continue
		}
		nameNode := syntax.Field(fn, "name")
		if nameNode == nil {
			continue
		}
		name := syntax.Text(nameNode, s)
		blocker := ""
		set := func(why string) {
			if blocker == "" {
				blocker = why
			}
		}
		// `fun Foo.bar()` needs a dispatched receiver; the JVM owner would not be the file class.
		if strings.HasSuffix(strings.TrimSpace(string(s[fn.StartByte():nameNode.StartByte()])), ".") {
			set("extension functions need a receiver")
		}
		if hasWord(mods, "suspend") {
			blocker = "suspend functions keep their continuation in Kotlin"
		}
		if hasWord(mods, "inline") {
			set("inline functions are not callable from the wrapper")
		}
		if strings.Contains(mods, "JvmName") {
			set("renames the JVM method with `@JvmName`")
		}
		if strings.Contains(mods, "JvmOverloads") {
			set("generates overloaded JVM methods with `@JvmOverloads`")
		}
		kids := syntax.NamedChildren(fn)
		for _, k := range kids {
			if k.Kind() == "type_parameters" {
				set("generic: erased types cannot be recovered")
			}
		}
		decl := Decl{Name: name, Line: syntax.Line(fn), Owner: owner, Path: pathPrefix + name, Package: r.pkg, Return: "Unit"}
		var params []core.Param
		var collections []string
		for _, k := range kids {
			if k.Kind() != "function_value_parameters" {
				continue
			}
			plist := syntax.NamedChildren(k)
			for i, p := range plist {
				if p.Kind() == "parameter_modifiers" {
					if t := syntax.Text(p, s); strings.Contains(t, "vararg") || strings.Contains(t, "noinline") {
						set("is variadic or takes an inline function")
					}
					continue
				}
				if p.Kind() != "parameter" {
					continue
				}
				pkids := syntax.NamedChildren(p)
				pname := ""
				ptype := "Any"
				for _, c := range pkids {
					if c.Kind() == "identifier" && pname == "" {
						pname = syntax.Text(c, s)
					}
					if isTypeNode(c.Kind()) {
						ptype = typeText(c, s)
					}
				}
				def := ""
				// A default is the next sibling that is not a parameter or its modifiers.
				if i+1 < len(plist) && plist[i+1].Kind() != "parameter" && plist[i+1].Kind() != "parameter_modifiers" {
					def = syntax.Text(plist[i+1], s)
				}
				ts := "unknown"
				if t, err := ParseType(ptype, true); err != nil {
					set(err.Error())
				} else {
					ts = t.TS()
					if t.IsCollection() {
						collections = append(collections, pname)
					}
				}
				params = append(params, core.Param{Name: pname, TSType: ts, Optional: def != "", Default: def})
				decl.Params = append(decl.Params, DeclParam{Name: pname, Type: ptype, Default: def})
			}
		}
		var body *sitter.Node
		for _, k := range kids {
			if k.Kind() == "function_body" {
				body = k
			}
		}
		var retNode *sitter.Node
		for _, k := range kids {
			if k.StartByte() > nameNode.EndByte() && isTypeNode(k.Kind()) {
				retNode = k
			}
		}
		if retNode != nil {
			decl.Return = typeText(retNode, s)
		} else if body != nil && strings.HasPrefix(strings.TrimSpace(syntax.Text(body, s)), "=") {
			set("expression body has no explicit return type")
		}
		if body == nil {
			set("has no body")
		} else {
			decl.BodyStart, decl.BodyEnd = body.StartByte(), body.EndByte()
		}
		returns := "unknown"
		if t, err := ParseType(decl.Return, false); err != nil {
			set(err.Error())
		} else {
			returns = t.TS()
		}
		calls := callsOf(fn, s)
		for _, c := range calls {
			if IsSingletonCall(c) {
				set(lang.ReadsAppState("`" + c + "`"))
			}
		}
		if why := touchedState(r.state, fn, s, object); why != "" {
			set(why)
		}
		code := syntax.Text(fn, s)
		var names []string
		for _, p := range params {
			names = append(names, p.Name)
		}
		if why := functionReason(names, code); why != "" {
			set(why)
		}
		mutates, prints := observed(collections, code)
		r.fns = append(r.fns, lang.Fn{
			Export: core.Export{
				Name: name, File: r.path, Line: decl.Line, Params: params, Returns: returns,
				Mutates: mutates, Prints: prints,
			},
			Blocker:   blocker,
			Calls:     calls,
			Qualified: decl.Path,
		})
		r.decls = append(r.decls, decl)
	}
}

func packageName(root *sitter.Node, s []byte) string {
	for _, c := range syntax.NamedChildren(root) {
		if c.Kind() != "package_header" {
			continue
		}
		for _, q := range syntax.NamedChildren(c) {
			if q.Kind() == "qualified_identifier" || q.Kind() == "identifier" {
				return strings.Join(strings.Fields(syntax.Text(q, s)), "")
			}
		}
	}
	return ""
}

// fileJvmName is `@file:JvmName("Utils")`, which renames the class a file's top-level functions
// live on.
func fileJvmName(root *sitter.Node, s []byte) string {
	for _, c := range syntax.NamedChildren(root) {
		if c.Kind() != "file_annotation" {
			continue
		}
		t := syntax.Text(c, s)
		i := strings.Index(t, "JvmName")
		if i < 0 {
			continue
		}
		rest := t[i:]
		a := strings.Index(rest, `"`)
		if a < 0 {
			continue
		}
		b := strings.Index(rest[a+1:], `"`)
		if b < 0 {
			continue
		}
		return rest[a+1 : a+1+b]
	}
	return ""
}

func isJavaIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, c := range name {
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// modifiers is the text of a declaration's modifiers and annotations, space-separated.
func modifiers(node *sitter.Node, s []byte) string {
	var parts []string
	for _, c := range syntax.NamedChildren(node) {
		switch c.Kind() {
		case "modifiers", "annotation", "function_modifier", "member_modifier", "visibility_modifier", "class_modifier", "parameter_modifier":
			parts = append(parts, syntax.Text(c, s))
		}
	}
	return strings.Join(parts, " ")
}

// modifierWords are the words of the modifiers outside parentheses (an annotation's arguments
// are not modifiers).
func modifierWords(mods string) map[string]bool {
	out := map[string]bool{}
	depth := 0
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out[cur.String()] = true
			cur.Reset()
		}
	}
	for _, c := range mods {
		switch {
		case c == '(':
			flush()
			depth++
		case c == ')':
			depth--
		case depth > 0:
		case unicode.IsSpace(c):
			flush()
		default:
			cur.WriteRune(c)
		}
	}
	flush()
	return out
}

func hasWord(mods, w string) bool {
	for _, x := range strings.Fields(mods) {
		if x == w {
			return true
		}
	}
	return false
}

func isTypeNode(kind string) bool {
	switch kind {
	case "type", "user_type", "nullable_type", "non_nullable_type", "parenthesized_type", "function_type":
		return true
	}
	return false
}

// typeText is a type's text with whitespace runs collapsed: spaces stay between words (`out T`),
// not next to punctuation.
// withoutComments is the text of n with each comment node inside it replaced by a space, so
// `kotlin/* note */.String` reads as `kotlin .String`. A line comment's node ends before its line
// break, so the break stays and the comment cannot swallow the next line.
func withoutComments(n *sitter.Node, s []byte) string {
	var spans [][2]uint
	syntax.Walk(n, func(c *sitter.Node) bool {
		if k := c.Kind(); k == "line_comment" || k == "block_comment" || k == "multiline_comment" {
			spans = append(spans, [2]uint{c.StartByte(), c.EndByte()})
			return false
		}
		return true
	})
	var out []byte
	at := n.StartByte()
	for _, sp := range spans {
		if sp[0] < at {
			continue
		}
		out = append(out, s[at:sp[0]]...)
		out = append(out, ' ')
		at = sp[1]
	}
	out = append(out, s[at:n.EndByte()]...)
	return string(out)
}

func typeText(n *sitter.Node, s []byte) string {
	var out strings.Builder
	pending := false
	last := ' '
	for _, ch := range withoutComments(n, s) {
		if unicode.IsSpace(ch) {
			pending = out.Len() > 0
			continue
		}
		if pending {
			if !strings.ContainsRune("<,.([?", last) && !strings.ContainsRune("<>,.)]?[", ch) {
				out.WriteByte(' ')
			}
			pending = false
		}
		out.WriteRune(ch)
		last = ch
	}
	return out.String()
}

// callsOf lists the functions a declaration's body calls: `name`, or `Owner.name`.
func callsOf(fn *sitter.Node, s []byte) []string {
	var out []string
	seen := map[string]bool{}
	syntax.Walk(fn, func(n *sitter.Node) bool {
		if n.Kind() != "call_expression" {
			return true
		}
		kids := syntax.NamedChildren(n)
		if len(kids) == 0 {
			return true
		}
		call := strings.Join(strings.Fields(syntax.Text(kids[0], s)), "")
		ok := call != ""
		for _, c := range call {
			if !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '.') {
				ok = false
			}
		}
		if ok && !seen[call] {
			seen[call] = true
			out = append(out, call)
		}
		return true
	})
	return out
}

// mutVar is mutable state a Kotlin file declares: a top-level `var`, or an `object`'s (or
// companion's) `var`. It is one value the original owns and changes, which a port cannot share.
type mutVar struct {
	name      string // the name as written; "" for a qualified-only entry
	qualified string // `Object.name`, `pkg.name`
	owner     string // the object that owns it, "" at the top level
}

func isVar(prop *sitter.Node, s []byte) bool {
	line, _, _ := strings.Cut(syntax.Text(prop, s), "\n")
	words := strings.FieldsFunc(line, func(c rune) bool { return !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_') })
	hasVar, hasVal := false, false
	for _, w := range words {
		hasVar = hasVar || w == "var"
		hasVal = hasVal || w == "val"
	}
	return hasVar && !hasVal
}

// propertyName is the name a property_declaration declares.
func propertyName(prop *sitter.Node, s []byte) string {
	for _, c := range syntax.NamedChildren(prop) {
		if c.Kind() == "variable_declaration" {
			for _, k := range syntax.NamedChildren(c) {
				if k.Kind() == "identifier" {
					return syntax.Text(k, s)
				}
			}
		}
	}
	found := ""
	syntax.Walk(prop, func(n *sitter.Node) bool {
		if found != "" || n.Kind() == "annotation" {
			return false
		}
		if n.Kind() == "identifier" {
			found = syntax.Text(n, s)
		}
		return true
	})
	return found
}

func mutableState(root *sitter.Node, s []byte, pkg string) []mutVar {
	var vars []mutVar
	type valProp struct {
		name string
		body string
		node *sitter.Node
	}
	var vals []valProp
	for _, c := range syntax.NamedChildren(root) {
		switch c.Kind() {
		case "property_declaration":
			n := propertyName(c, s)
			if n == "" {
				continue
			}
			if isVar(c, s) {
				vars = append(vars, mutVar{name: n, qualified: n})
				if pkg != "" {
					vars = append(vars, mutVar{qualified: pkg + "." + n})
				}
			} else {
				vals = append(vals, valProp{name: n, body: syntax.Text(c, s), node: c})
			}
		case "object_declaration", "class_declaration":
			vars = objectState(c, s, pkg, "", vars)
		}
	}
	// A `val` property whose getter or initializer reads the clock, environment, or another
	// stateful property (transitively: `val a get() = b; val b get() = System.currentTimeMillis()`)
	// holds machine/dynamic state too.
	added := map[string]bool{}
	for _, v := range vars {
		if v.name != "" && v.owner == "" {
			added[v.name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, vp := range vals {
			if added[vp.name] {
				continue
			}
			effectful := functionReason(nil, vp.body) != ""
			if !effectful {
				// Check whether the property body references any already-known stateful property.
				if touchedState(vars, vp.node, s, "") != "" {
					effectful = true
				}
			}
			if effectful {
				added[vp.name] = true
				vars = append(vars, mutVar{name: vp.name, qualified: vp.name})
				if pkg != "" {
					vars = append(vars, mutVar{qualified: pkg + "." + vp.name})
				}
				changed = true
			}
		}
	}
	return vars
}

func objectState(container *sitter.Node, s []byte, pkg, outer string, vars []mutVar) []mutVar {
	own := ""
	if n := syntax.Field(container, "name"); n != nil {
		own = syntax.Text(n, s)
	} else if container.Kind() == "companion_object" {
		own = "Companion"
	}
	path := own
	if outer != "" {
		path = outer + "." + own
	}
	isObject := container.Kind() == "object_declaration" || container.Kind() == "companion_object"
	for _, member := range syntax.NamedChildren(container) {
		if member.Kind() != "class_body" {
			continue
		}
		for _, item := range syntax.NamedChildren(member) {
			switch item.Kind() {
			case "property_declaration":
				if !isObject || !isVar(item, s) {
					continue
				}
				field := propertyName(item, s)
				if field == "" {
					continue
				}
				paths := []string{path}
				if container.Kind() == "companion_object" && outer != "" {
					paths = append(paths, outer)
				}
				for _, p := range paths {
					vars = append(vars, mutVar{name: field, qualified: p + "." + field, owner: path})
					if pkg != "" {
						vars = append(vars, mutVar{qualified: pkg + "." + p + "." + field, owner: path})
					}
				}
			case "object_declaration", "companion_object", "class_declaration":
				vars = objectState(item, s, pkg, path, vars)
			}
		}
	}
	return vars
}

// touchedState is why a function that reads or writes the file's mutable state stays in the
// original (`reads app state (...)`), or "". A parameter hides the file's value for the whole
// body; a local declaration from its own offset on. object is the object the function is declared
// in, whose own `var`s it reaches by bare name.
func touchedState(vars []mutVar, fn *sitter.Node, s []byte, object string) string {
	if len(vars) == 0 {
		return ""
	}
	var params []string
	type local struct {
		name string
		at   uint
	}
	var locals []local
	syntax.Walk(fn, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "parameter":
			for _, c := range syntax.NamedChildren(n) {
				if c.Kind() == "identifier" {
					params = append(params, syntax.Text(c, s))
					break
				}
			}
		case "property_declaration":
			if name := propertyName(n, s); name != "" {
				locals = append(locals, local{name, n.StartByte()})
			}
		case "lambda_parameters":
			syntax.Walk(n, func(p *sitter.Node) bool {
				if p.Kind() == "identifier" {
					locals = append(locals, local{syntax.Text(p, s), p.StartByte()})
				}
				return true
			})
		}
		return true
	})
	hides := func(name string, at uint) bool {
		for _, p := range params {
			if p == name {
				return true
			}
		}
		for _, l := range locals {
			if l.name == name && l.at < at {
				return true
			}
		}
		return false
	}
	hit := ""
	syntax.Walk(fn, func(n *sitter.Node) bool {
		if hit != "" {
			return false
		}
		switch n.Kind() {
		case "navigation_expression":
			written := strings.Join(strings.Fields(syntax.Text(n, s)), "")
			recv, field, ok := strings.Cut(written, ".")
			if !ok {
				return true
			}
			if recv == "this" {
				for _, v := range vars {
					if v.name == field && v.owner != "" && v.owner == object {
						hit = lang.ReadsAppState("`" + v.qualified + "`")
						return false
					}
				}
			}
			if hides(recv, n.StartByte()) {
				return true
			}
			for _, v := range vars {
				if v.qualified == written {
					hit = lang.ReadsAppState("`" + v.qualified + "`")
					return false
				}
			}
		case "identifier":
			p := n.Parent()
			if p == nil {
				return true
			}
			switch p.Kind() {
			case "function_declaration", "parameter", "variable_declaration":
				return true
			case "call_expression":
				if kids := syntax.NamedChildren(p); len(kids) > 0 && kids[0].Id() == n.Id() {
					return true
				}
			case "navigation_expression":
				if kids := syntax.NamedChildren(p); len(kids) > 1 && kids[1].Id() == n.Id() {
					return true
				}
			}
			name := syntax.Text(n, s)
			if hides(name, n.StartByte()) {
				return true
			}
			for _, v := range vars {
				if v.name == name && (v.owner == "" || v.owner == object) {
					hit = lang.ReadsAppState("`" + v.name + "`")
					return false
				}
			}
		}
		return true
	})
	return hit
}
