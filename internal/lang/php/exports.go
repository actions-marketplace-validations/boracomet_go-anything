package php

import (
	"regexp"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// ToTS is a PHP type, native or phpdoc (`?int`, `string|null`, `int[]`, `array<string, int>`,
// `list<string>`), in the type dialect (docs/wire.md, "Types").
func ToTS(t string) string {
	t = strings.TrimPrefix(strings.TrimSpace(t), "\\")
	if inner, ok := strings.CutPrefix(t, "?"); ok {
		return ToTS(inner) + " | undefined"
	}
	if parts := splitTop(t, '|'); len(parts) > 1 {
		mapped := make([]string, len(parts))
		for i, p := range parts {
			mapped[i] = ToTS(p)
		}
		return strings.Join(mapped, " | ")
	}
	if inner, ok := strings.CutSuffix(t, "[]"); ok {
		inner = ToTS(inner)
		if strings.Contains(inner, " ") {
			return "(" + inner + ")[]"
		}
		return inner + "[]"
	}
	for _, g := range []string{"list<", "array<", "iterable<", "non-empty-list<", "non-empty-array<"} {
		if rest, ok := strings.CutPrefix(t, g); ok && strings.HasSuffix(rest, ">") {
			args := splitTop(strings.TrimSuffix(rest, ">"), ',')
			switch {
			case len(args) == 1:
				return ToTS(args[0]) + "[]"
			case len(args) == 2 && ToTS(args[0]) == "string":
				return "Record<string, " + ToTS(args[1]) + ">"
			case len(args) == 2 && ToTS(args[0]) == "int":
				return ToTS(args[1]) + "[]"
			}
			return "unknown"
		}
	}
	switch strings.ToLower(t) {
	case "string", "non-empty-string", "class-string", "numeric-string":
		return "string"
	case "int", "integer", "positive-int", "negative-int", "non-negative-int":
		return "int"
	case "float", "double":
		return "number"
	case "bool", "boolean", "true", "false":
		return "boolean"
	case "null", "void":
		return "undefined"
	case "array", "iterable":
		return "unknown[] | Record<string, unknown>"
	}
	return "unknown"
}

// typeAndRest cuts a tag body into its type and the rest: a type may hold a space
// (`array<string, int>`), so the cut is at the first space outside `<>`, `()`, `[]` and `{}`.
func typeAndRest(rest string) (typ, tail string, ok bool) {
	rest = strings.TrimLeft(rest, " \t")
	if rest == "" {
		return "", "", false
	}
	depth := 0
	for i, c := range rest {
		switch {
		case strings.ContainsRune("<([{", c):
			depth++
		case strings.ContainsRune(">)]}", c):
			depth--
		case (c == ' ' || c == '\t' || c == '\n') && depth == 0:
			return rest[:i], strings.TrimLeft(rest[i:], " \t\n"), true
		}
	}
	return strings.TrimRight(rest, " \t\n"), "", true
}

func plainType(t string) bool {
	t = strings.TrimPrefix(strings.TrimSpace(t), "?")
	for _, p := range strings.FieldsFunc(t, func(r rune) bool { return r == '|' || r == '&' }) {
		switch strings.ToLower(strings.Trim(strings.TrimSpace(p), "()")) {
		case "int", "float", "string", "bool", "array", "mixed", "null", "true", "false", "void", "never":
		default:
			return false
		}
	}
	return true
}

func bareArray(t string) bool {
	t = strings.TrimPrefix(strings.TrimSpace(t), "?")
	for _, p := range strings.Split(t, "|") {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "array", "iterable", "null":
		default:
			return false
		}
	}
	return true
}

func splitTop(text string, sep rune) []string {
	var out []string
	depth := 0
	var cur strings.Builder
	for _, c := range text {
		switch {
		case strings.ContainsRune("<{([", c):
			depth++
		case strings.ContainsRune(">})]", c):
			depth--
		case c == sep && depth == 0:
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteRune(c)
	}
	if strings.TrimSpace(cur.String()) != "" {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

// phpdoc is the doc block right above node, one tag per entry (`@param string $s`).
func phpdoc(node *sitter.Node, s []byte) []string {
	prev := node.PrevNamedSibling()
	if prev == nil || prev.Kind() != "comment" {
		return nil
	}
	doc := syntax.Text(prev, s)
	if !strings.HasPrefix(doc, "/**") {
		return nil
	}
	doc = strings.TrimSuffix(strings.TrimPrefix(doc, "/**"), "*/")
	var out []string
	for _, tag := range strings.Split(doc, "@")[1:] {
		var lines []string
		for _, l := range strings.Split(tag, "\n") {
			lines = append(lines, strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "*")))
		}
		out = append(out, "@"+strings.TrimSpace(strings.Join(lines, " ")))
	}
	return out
}

func literalType(v string) string {
	v = strings.TrimSpace(v)
	clean := strings.ReplaceAll(v, "_", "")
	switch {
	case strings.HasPrefix(v, `"`) || strings.HasPrefix(v, "'"):
		return "string"
	case strings.EqualFold(v, "true") || strings.EqualFold(v, "false"):
		return "boolean"
	case regexp.MustCompile(`^[+-]?(0[xX][0-9a-fA-F]+|0[bB][01]+|0[oO][0-7]+|\d+)$`).MatchString(clean):
		return "int"
	case regexp.MustCompile(`^[+-]?(\d+\.\d*|\.\d+|\d+)([eE][+-]?\d+)?$`).MatchString(clean):
		return "number"
	case strings.HasPrefix(v, "["):
		return "unknown[]"
	}
	return ""
}

// Decl is where a function or static method is declared: what the wrapper needs to write it
// again (core.Export has no place for it).
type Decl struct {
	Name      string // the function or method name
	Namespace string // `App\Text`, "" for the global namespace
	Class     string // the class of a static method, "" for a function
	Line      int
	// Params is the parameter list as the original wrote it, without the parentheses.
	Params string
}

// Target is the callable the driver and the wrapper name: `App\Text\slugify` or
// `App\Text\Words::count`.
func (d Decl) Target() string {
	if d.Class != "" {
		return join2(d.Namespace, d.Class) + "::" + d.Name
	}
	return join2(d.Namespace, d.Name)
}

// modifiers are a member's modifiers, lower case: PHP keywords are case-insensitive.
func modifiers(node *sitter.Node, s []byte) []string {
	var out []string
	for _, c := range syntax.NamedChildren(node) {
		if strings.HasSuffix(c.Kind(), "_modifier") {
			out = append(out, strings.ToLower(syntax.Text(c, s)))
		}
	}
	return out
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isPublicStatic(node *sitter.Node, s []byte) bool {
	m := modifiers(node, s)
	return !has(m, "private") && !has(m, "protected") && has(m, "static")
}

var errorLogRe = regexp.MustCompile(`(^|[^\w$>:])error_log\s*\(`)

var rawStreamPrintRe = regexp.MustCompile(`(^|[^\w$>:])(fwrite|fputs|fprintf)\s*\(\s*\\?(STDOUT|STDERR)\b`)

var printsRe = regexp.MustCompile(`(?m)(^|[^\w$>:])(echo|print|printf|vprintf|print_r|var_dump)\b`)

func hasKind(nodes []*sitter.Node, kind string) bool {
	for _, n := range nodes {
		if n.Kind() == kind {
			return true
		}
	}
	return false
}

func functionFn(path, ns, class string, node *sitter.Node, s []byte) (lang.Fn, Decl, bool) {
	nameNode := syntax.Field(node, "name")
	if nameNode == nil {
		return lang.Fn{}, Decl{}, false
	}
	name := syntax.Text(nameNode, s)
	doc := phpdoc(node, s)
	docParam := func(p string) string {
		for _, tag := range doc {
			rest, ok := strings.CutPrefix(tag, "@param ")
			if !ok {
				continue
			}
			t, tail, ok := typeAndRest(rest)
			if !ok {
				continue
			}
			if fields := strings.Fields(tail); len(fields) > 0 && fields[0] == "$"+p {
				return ToTS(t)
			}
		}
		return ""
	}
	docReturn := ""
	for _, tag := range doc {
		if rest, ok := strings.CutPrefix(tag, "@return "); ok {
			if t, _, ok := typeAndRest(rest); ok {
				docReturn = ToTS(t)
				break
			}
		}
	}
	returns := ""
	if rt := syntax.Field(node, "return_type"); rt != nil {
		t := syntax.Text(rt, s)
		if !(bareArray(t) && docReturn != "") {
			if m := ToTS(t); m != "unknown" {
				returns = m
			}
		}
	}
	if returns == "" {
		returns = docReturn
	}
	if returns == "" {
		returns = "unknown"
	}
	blocker := ""
	set := func(why string) {
		if blocker == "" {
			blocker = why
		}
	}
	if strings.HasPrefix(name, "__") {
		blocker = "`" + name + "` is a magic method"
	}
	if hasKind(syntax.NamedChildren(node), "reference_modifier") {
		set("returns by reference (`&`), so the wrapper cannot preserve the reference")
	}
	var params []core.Param
	var byRef []string
	decl := Decl{Name: name, Namespace: ns, Class: class, Line: syntax.Line(node)}
	if list := syntax.Field(node, "parameters"); list != nil {
		text := syntax.Text(list, s)
		decl.Params = strings.TrimSpace(lang.WithoutSlashComments(strings.TrimSuffix(strings.TrimPrefix(text, "("), ")")))
		for _, p := range syntax.NamedChildren(list) {
			if p.Kind() == "comment" {
				continue
			}
			pname := ""
			if n := syntax.Field(p, "name"); n != nil {
				pname = strings.TrimPrefix(syntax.Text(n, s), "$")
			}
			switch p.Kind() {
			case "simple_parameter":
			case "variadic_parameter":
				set("takes `...$args`")
				continue
			default:
				set("parameter `" + syntax.Text(p, s) + "`")
				continue
			}
			if hasKind(syntax.NamedChildren(p), "reference_modifier") || strings.Contains(syntax.Text(p, s), "&$") {
				byRef = append(byRef, pname)
			}
			declared := ""
			if t := syntax.Field(p, "type"); t != nil {
				declared = syntax.Text(t, s)
			}
			if strings.Contains(declared, "callable") || strings.Contains(declared, "Closure") {
				set("takes a callable `$" + pname + "`")
			}
			if declared != "" && !plainType(declared) {
				set("takes an object `$" + pname + "` (`" + declared + "`)")
			}
			value, hasValue := "", false
			if v := syntax.Field(p, "default_value"); v != nil {
				value, hasValue = syntax.Text(v, s), true
			}
			tsType := ""
			if declared != "" && !(bareArray(declared) && docParam(pname) != "") {
				if m := ToTS(declared); m != "unknown" {
					tsType = m
				}
			}
			if tsType == "" {
				tsType = docParam(pname)
			}
			if tsType == "" && hasValue {
				tsType = literalType(value)
			}
			if tsType == "" {
				tsType = "unknown"
			}
			if hasValue && strings.EqualFold(strings.TrimSpace(value), "null") && !strings.Contains(tsType, "undefined") {
				tsType += " | undefined"
			}
			params = append(params, core.Param{Name: pname, TSType: tsType, Optional: hasValue, Default: value})
		}
	}
	if rt := syntax.Field(node, "return_type"); rt != nil && !plainType(syntax.Text(rt, s)) {
		set("returns an object (`" + syntax.Text(rt, s) + "`)")
	}
	body := syntax.Field(node, "body")
	bodyText := ""
	if body != nil {
		bodyText = syntax.Text(body, s)
		syntax.Walk(body, func(n *sitter.Node) bool {
			if n.Kind() == "yield_expression" {
				set("is a generator (`yield`)")
			}
			return true
		})
	}
	// The environment (rust-anything's `effects::environment`): `$_SERVER` and `$_ENV` are seen
	// inside a string's interpolation too.
	code := lang.JoinCallParens(stripStrings(bodyText))
	for _, n := range environmentReads {
		hay := code
		if strings.HasPrefix(n, "$") {
			hay = bodyText
		}
		if callsName(hay, n) {
			set("reads the environment (`" + strings.TrimSuffix(n, "(") + "`): the recording would hold this machine's value")
			break
		}
	}
	// `password_hash` returns a fresh random salt on every call even with arguments (#2206).
	if callsName(code, "password_hash(") {
		set("reads randomness (`password_hash`): each call returns a new salted hash")
	}
	// With nothing passed, a clock or random read gives a different answer each call.
	if len(params) == 0 {
		for _, n := range clockAndRandom {
			if callsName(code, n) {
				set("takes nothing and reads the clock or randomness (`" + strings.TrimSuffix(n, "(") + "`): one recorded case is one moment")
				break
			}
		}
	}
	// `error_log` and direct writes to `STDOUT`/`STDERR` bypass output buffering (`ob_start`).
	if errorLogRe.MatchString(code) {
		set("prints (`error_log`): the recording only compares return values, not output")
	}
	if m := rawStreamPrintRe.FindStringSubmatch(code); m != nil {
		set("prints (`" + m[2] + "(" + m[3] + ", ...)`): the recording does not capture raw streams")
	}
	// A parameter passed by value whose property the body sets (`$o->x = 1`): the caller's object
	// changes, which the recording does not see.
	for _, p := range params {
		if has(byRef, p.Name) {
			continue
		}
		re := regexp.MustCompile(`\$` + regexp.QuoteMeta(p.Name) + `->(\w+)\s*(\[[^\]]*\]\s*)*([.+\-*/]?=)([^=>]|$)`)
		if m := re.FindStringSubmatch(stripStrings(bodyText)); m != nil {
			set("mutates its argument `" + p.Name + "` in place (`->" + m[1] + " " + m[3] + "`)")
		}
	}
	fn := lang.Fn{
		Export: core.Export{
			Name: name, File: path, Line: syntax.Line(node), Params: params, Returns: returns,
			Mutates: byRef, Prints: printsRe.MatchString(stripStrings(bodyText)),
		},
		Blocker: blocker,
	}
	return fn, decl, true
}

// stripStrings blanks quoted strings and comments so a word inside one is not read as code.
func stripStrings(code string) string {
	var b strings.Builder
	var quote rune
	for i, c := range code {
		switch {
		case quote != 0:
			if c == quote && (i == 0 || code[i-1] != '\\') {
				quote = 0
			}
			b.WriteByte(' ')
		case c == '\'' || c == '"':
			quote = c
			b.WriteByte(' ')
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// classReason says why a class cannot be replaced by a wrapper that only holds its public
// static methods. Private and protected members are left out, except the constructor: the
// wrapper has none, so a class the original made impossible to construct would become
// instantiable. A non-final class is left out too: the wrapper is final, and the protected
// members a subclass could use do not come along.
func classReason(item *sitter.Node, class string, s []byte) string {
	body := syntax.Field(item, "body")
	if body == nil {
		return ""
	}
	var instance, publicProp, staticProp, publicConst, traitUse bool
	for _, member := range syntax.NamedChildren(body) {
		mods := modifiers(member, s)
		public := !has(mods, "private") && !has(mods, "protected")
		constructor := false
		if n := syntax.Field(member, "name"); n != nil {
			constructor = strings.EqualFold(syntax.Text(n, s), "__construct")
		}
		switch member.Kind() {
		case "method_declaration":
			if !has(mods, "static") && (public || constructor) {
				instance = true
			}
		case "property_declaration":
			if has(mods, "static") {
				staticProp = true
			}
			if public {
				publicProp = true
			}
		case "const_declaration":
			if public {
				publicConst = true
			}
		case "use_declaration":
			traitUse = true
		}
	}
	inherits := false
	for _, c := range syntax.NamedChildren(item) {
		if c.Kind() == "base_clause" || c.Kind() == "class_interface_clause" {
			inherits = true
		}
	}
	q := "`" + class + "` "
	switch {
	case instance:
		return q + "also has instance methods, so its static methods stay in PHP"
	case staticProp:
		return q + "has static properties, so its static methods stay in PHP"
	case inherits:
		return q + "extends or implements another type, so its static methods stay in PHP"
	case traitUse:
		return q + "uses a trait, so its static methods stay in PHP"
	case publicProp:
		return q + "has public properties, so its static methods stay in PHP"
	case publicConst:
		return q + "has public constants, so its static methods stay in PHP"
	case !has(modifiers(item, s), "final"):
		return q + "is not final, so its static methods stay in PHP (the wrapper is `final`)"
	}
	return ""
}

// fileClassReason says why a file cannot be replaced by a wrapper that holds only the class:
// top-level code (a `define`, a `require`, a side effect) or another declaration would be
// dropped.
func fileClassReason(root *sitter.Node) string {
	declarations, code := 0, false
	var scan func(items []*sitter.Node)
	scan = func(items []*sitter.Node) {
		for _, item := range items {
			switch item.Kind() {
			case "namespace_definition":
				if body := syntax.Field(item, "body"); body != nil {
					scan(syntax.NamedChildren(body))
				}
			case "declare_statement":
				// `declare(strict_types=1);` is only the directive; a block or a following
				// statement is an executable form.
				for _, c := range syntax.NamedChildren(item) {
					if c.Kind() != "declare_directive" {
						code = true
					}
				}
			case "namespace_use_declaration", "comment", "php_tag", "text", "text_interpolation":
			case "function_definition", "class_declaration", "interface_declaration", "trait_declaration", "enum_declaration":
				declarations++
			default:
				code = true
			}
		}
	}
	scan(syntax.NamedChildren(root))
	switch {
	case code:
		return "is in a file with top-level code (a constant, a require or a side effect), so the wrapper cannot replace the file"
	case declarations > 1:
		return "shares its file with another declaration, so the wrapper cannot replace the file"
	}
	return ""
}

// Read is the functions and public static methods of one PHP file: `Ns\name(...)` and
// `Ns\Class::name(...)`, each with the reason it must stay in PHP when it has one, and where it
// is declared.
func Read(path string, source []byte) ([]lang.Fn, []Decl) {
	if !strings.HasSuffix(path, ".php") {
		return nil, nil
	}
	tree, err := syntax.Parse(syntax.PHP, source)
	if err != nil {
		return nil, nil
	}
	defer tree.Close()
	root := tree.Root()
	fileReason := fileClassReason(root)
	importedConsts := importedConstants(root, source)
	fileConsts := append(append([]string(nil), importedConsts...), declaredFileConstants(root, source)...)
	var fns []lang.Fn
	var decls []Decl
	namespace := ""
	visit := func(items []*sitter.Node) {
		for _, item := range items {
			switch item.Kind() {
			case "namespace_definition":
				namespace = ""
				if n := syntax.Field(item, "name"); n != nil {
					namespace = syntax.Text(n, source)
				}
			case "function_definition":
				if fn, d, ok := functionFn(path, namespace, "", item, source); ok {
					if fn.Blocker == "" {
						for _, p := range fn.Params {
							if p.Default == "" {
								continue
							}
							dc := stripStrings(p.Default)
							for _, cname := range fileConsts {
								if mentionsIdentifier(dc, cname) {
									fn.Blocker = "has a default that names `" + cname + "`, which the wrapper cannot see"
									break
								}
							}
							if fn.Blocker != "" {
								break
							}
						}
					}
					fns, decls = append(fns, fn), append(decls, d)
				}
			case "class_declaration":
				if has(modifiers(item, source), "abstract") {
					continue
				}
				cn := syntax.Field(item, "name")
				body := syntax.Field(item, "body")
				if cn == nil {
					continue
				}
				class := syntax.Text(cn, source)
				var methods []lang.Fn
				var mdecls []Decl
				if body != nil {
					for _, m := range syntax.NamedChildren(body) {
						if m.Kind() != "method_declaration" || !isPublicStatic(m, source) {
							continue
						}
						if fn, d, ok := functionFn(path, namespace, class, m, source); ok {
							methods, mdecls = append(methods, fn), append(mdecls, d)
						}
					}
				}
				reason := ""
				if fileReason != "" {
					reason = "`" + class + "` " + fileReason
				} else {
					reason = classReason(item, class, source)
				}
				if reason == "" {
					reason = defaultReason(item, class, methods, importedConsts, source)
				}
				if reason == "" {
					// One method that cannot cross keeps the whole class: PHP has no partial classes.
					for _, f := range methods {
						// What keeps a method: its own blocker, or what bridge keeps any export for
						// (returning nothing).
						why := f.Blocker
						if why == "" {
							why = lang.KeptReason(&f, nil)
						}
						if why != "" {
							reason = "`" + class + "` has a method that stays in PHP (`" + f.Name + "`: " + why + "), so its static methods stay"
							break
						}
					}
				}
				if reason != "" {
					for i := range methods {
						// A method that returns nothing keeps that reason of its own.
						if methods[i].Blocker == "" && lang.KeptReason(&methods[i], nil) == "" {
							methods[i].Blocker = reason
						}
					}
				}
				fns, decls = append(fns, methods...), append(decls, mdecls...)
			}
		}
	}
	for _, item := range syntax.NamedChildren(root) {
		if body := syntax.Field(item, "body"); item.Kind() == "namespace_definition" && body != nil {
			namespace = ""
			if n := syntax.Field(item, "name"); n != nil {
				namespace = syntax.Text(n, source)
			}
			visit(syntax.NamedChildren(body))
		} else {
			visit([]*sitter.Node{item})
		}
	}
	order := make([]int, len(fns))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return fns[order[a]].Line < fns[order[b]].Line })
	sortedFns, sortedDecls := make([]lang.Fn, len(fns)), make([]Decl, len(fns))
	for i, o := range order {
		sortedFns[i], sortedDecls[i] = fns[o], decls[o]
	}
	return sortedFns, sortedDecls
}

// defaultReason says why a default of a public static method keeps its class in PHP: it names a
// class constant or an imported constant, depends on the file or line, or creates an object. The
// wrapper copies neither the constant nor the import, is a different file at a different line,
// and does not carry the class import a `new` needs (rust-anything's checks in `exports`).
func defaultReason(item *sitter.Node, class string, methods []lang.Fn, imported []string, s []byte) string {
	q := "`" + class + "` has a default that "
	for _, f := range methods {
		for _, p := range f.Params {
			if p.Default != "" && strings.Contains(stripStrings(p.Default), "::") {
				return q + "names a class constant (`" + strings.TrimSpace(p.Default) + "`), so its static methods stay in PHP"
			}
		}
	}
	for _, f := range methods {
		for _, p := range f.Params {
			if p.Default == "" {
				continue
			}
			code := stripStrings(p.Default)
			for _, name := range imported {
				if mentionsIdentifier(code, name) {
					return q + "names an imported constant (`" + name + "`), so its static methods stay in PHP"
				}
			}
		}
	}
	defaults := publicStaticDefaults(item, s)
	for _, d := range defaults {
		found := ""
		syntax.Walk(d, func(n *sitter.Node) bool {
			if found == "" && n.Kind() == "name" {
				for _, name := range []string{"__LINE__", "__FILE__", "__DIR__"} {
					if strings.EqualFold(syntax.Text(n, s), name) {
						found = name
					}
				}
			}
			return true
		})
		if found != "" {
			return q + "depends on the file or line (`" + found + "`), so its static methods stay in PHP"
		}
	}
	for _, d := range defaults {
		creates := false
		syntax.Walk(d, func(n *sitter.Node) bool {
			creates = creates || n.Kind() == "object_creation_expression"
			return true
		})
		if creates {
			return q + "creates an object (`" + strings.TrimSpace(syntax.Text(d, s)) + "`), so its static methods stay in PHP"
		}
	}
	return ""
}

// publicStaticDefaults are the default expressions of the class's public static methods.
func publicStaticDefaults(item *sitter.Node, s []byte) []*sitter.Node {
	body := syntax.Field(item, "body")
	if body == nil {
		return nil
	}
	var out []*sitter.Node
	for _, m := range syntax.NamedChildren(body) {
		if m.Kind() != "method_declaration" || !isPublicStatic(m, s) {
			continue
		}
		list := syntax.Field(m, "parameters")
		if list == nil {
			continue
		}
		for _, p := range syntax.NamedChildren(list) {
			if d := syntax.Field(p, "default_value"); d != nil {
				out = append(out, d)
			}
		}
	}
	return out
}

// mentionsIdentifier is whether code names name as a whole identifier.
func mentionsIdentifier(code, name string) bool {
	for _, w := range strings.FieldsFunc(code, func(r rune) bool {
		return !(r == '_' || r == '\\' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127)
	}) {
		if strings.TrimLeft(w, "\\") == name {
			return true
		}
	}
	return false
}

// declaredFileConstants are top-level `const NAME = ...;` and `define('NAME', ...)` constants
// declared in the file (#1657).
func declaredFileConstants(root *sitter.Node, s []byte) []string {
	var out []string
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "class_declaration", "function_definition":
			return false
		case "const_declaration":
			for _, c := range syntax.NamedChildren(n) {
				if c.Kind() == "const_element" {
					if kids := syntax.NamedChildren(c); len(kids) > 0 && kids[0].Kind() == "name" {
						out = append(out, syntax.Text(kids[0], s))
					}
				}
			}
		case "function_call_expression":
			if f := syntax.Field(n, "function"); f != nil && strings.EqualFold(strings.TrimPrefix(syntax.Text(f, s), "\\"), "define") {
				if args := syntax.Field(n, "arguments"); args != nil {
					if kids := syntax.NamedChildren(args); len(kids) > 0 {
						if v := kids[0].NamedChild(0); v != nil && v.Kind() == "string" {
							nm := strings.Trim(syntax.Text(v, s), `'"`)
							if nm != "" {
								out = append(out, nm)
							}
						}
					}
				}
			}
		}
		return true
	})
	return out
}

// importedConstants are the local names of the constants a file imports with `use const`
// (`LIMIT` for `use const PHP_INT_MAX as LIMIT`).
func importedConstants(root *sitter.Node, s []byte) []string {
	var out []string
	clauseName := func(clause *sitter.Node) string {
		if a := syntax.Field(clause, "alias"); a != nil {
			return syntax.Text(a, s)
		}
		kids := syntax.NamedChildren(clause)
		if len(kids) == 0 {
			return ""
		}
		name := syntax.Text(kids[0], s)
		return name[strings.LastIndex(name, "\\")+1:]
	}
	isConst := func(n *sitter.Node) bool { return n != nil && strings.EqualFold(syntax.Text(n, s), "const") }
	var collect func(items []*sitter.Node)
	collect = func(items []*sitter.Node) {
		for _, item := range items {
			switch item.Kind() {
			case "namespace_definition":
				if body := syntax.Field(item, "body"); body != nil {
					collect(syntax.NamedChildren(body))
				}
			case "namespace_use_declaration":
				declared := isConst(syntax.Field(item, "type"))
				clauses := syntax.NamedChildren(item)
				if group := syntax.Field(item, "body"); group != nil {
					clauses = syntax.NamedChildren(group)
				}
				for _, c := range clauses {
					if c.Kind() != "namespace_use_clause" {
						continue
					}
					kind := declared
					if t := syntax.Field(c, "type"); t != nil {
						kind = isConst(t)
						if syntax.Field(item, "body") == nil {
							declared = kind
						}
					}
					if kind {
						if n := clauseName(c); n != "" {
							out = append(out, n)
						}
					}
				}
			}
		}
	}
	collect(syntax.NamedChildren(root))
	return out
}

// QualifyClashing names static methods `Class::method` when several exports of a unit share the
// bare method name; a unique method keeps its bare name, so existing recordings stay valid.
func QualifyClashing(fns []lang.Fn, decls []Decl) {
	counts := map[string]int{}
	for _, f := range fns {
		counts[f.Name]++
	}
	for i := range fns {
		if counts[fns[i].Name] > 1 && decls[i].Class != "" {
			fns[i].Name = decls[i].Class + "::" + fns[i].Name
		}
	}
}

func join2(ns, name string) string {
	if ns == "" {
		return name
	}
	return ns + "\\" + name
}

// DeclaredTypes are the classes, interfaces, traits and enums a file declares, with their
// namespace (`Acme\Util\Ascii`): what the port-mode driver autoloads from the files the wrapper
// does not replace.
func DeclaredTypes(source []byte) []string {
	tree, err := syntax.Parse(syntax.PHP, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	namespace := ""
	var types []string
	for _, item := range syntax.NamedChildren(tree.Root()) {
		items := []*sitter.Node{item}
		if item.Kind() == "namespace_definition" {
			namespace = ""
			if n := syntax.Field(item, "name"); n != nil {
				namespace = syntax.Text(n, source)
			}
			items = nil
			if body := syntax.Field(item, "body"); body != nil {
				items = syntax.NamedChildren(body)
			}
		}
		for len(items) > 0 {
			node := items[len(items)-1]
			items = items[:len(items)-1]
			switch node.Kind() {
			case "class_declaration", "interface_declaration", "trait_declaration", "enum_declaration":
				if n := syntax.Field(node, "name"); n != nil {
					types = append(types, join2(namespace, syntax.Text(n, source)))
				}
			case "function_definition", "anonymous_function", "arrow_function", "anonymous_class":
			default:
				items = append(items, syntax.NamedChildren(node)...)
			}
		}
	}
	return types
}
