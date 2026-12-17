package csharp

import (
	"fmt"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Param is a parameter as C# declares it.
type Param struct {
	Name, Type string
	Default    string // as written, "" when it has none
}

// Decl is where a `public static` method is declared and its C# signature: what the wrapper and
// the driver need to write it again and to call it (core.Export has no place for it; the
// reference keeps it as the export's `prototype` and `native_type`s).
type Decl struct {
	Namespace string // `Acme.Text`, "" for the global namespace
	Class     string
	Name      string
	Line      int
	Params    []Param
	Return    string // the C# return type, `void` included
}

// Qualified is the declaring class's full name: `Acme.Text.Slug`.
func (d Decl) Qualified() string {
	if d.Namespace == "" {
		return d.Class
	}
	return d.Namespace + "." + d.Class
}

// Prototype is the reference's `prototype`: `Acme.Text.Slug.Slugify(string text)`.
func (d Decl) Prototype() string {
	sig := make([]string, len(d.Params))
	for i, p := range d.Params {
		sig[i] = p.Type + " " + p.Name
	}
	return d.Qualified() + "." + d.Name + "(" + strings.Join(sig, ", ") + ")"
}

func methodFn(method *sitter.Node, namespace, class, path string, s []byte, shapes Shapes, aliases map[string]string, staticFields []string) (lang.Fn, Decl, bool) {
	mods := modifiers(method, s)
	if !has(mods, "public") || !has(mods, "static") {
		return lang.Fn{}, Decl{}, false
	}
	nameNode := syntax.Field(method, "name")
	if nameNode == nil {
		return lang.Fn{}, Decl{}, false
	}
	d := Decl{Namespace: namespace, Class: class, Name: syntax.Text(nameNode, s), Line: syntax.Line(method)}
	blocker := ""
	set := func(why string) {
		if blocker == "" {
			blocker = why
		}
	}
	if syntax.Field(method, "type_parameters") != nil {
		blocker = "generic"
	}
	var params []core.Param
	if list := syntax.Field(method, "parameters"); list != nil {
		for _, p := range syntax.NamedChildren(list) {
			if p.Kind() == "comment" {
				continue
			}
			if p.Kind() != "parameter" {
				set("is variadic (`params`)")
				continue
			}
			words := strings.Fields(syntax.Text(p, s))
			if len(words) > 0 {
				switch words[0] {
				case "ref", "out", "in":
					set("takes a parameter by reference")
				case "params":
					set("is variadic (`params`)")
				}
			}
			ty, pname := "", ""
			if t := syntax.Field(p, "type"); t != nil {
				ty = syntax.Text(t, s)
			}
			after := ^uint(0)
			if n := syntax.Field(p, "name"); n != nil {
				pname = syntax.Text(n, s)
				after = n.EndByte()
			}
			def := ""
			var defNode *sitter.Node
			for _, c := range syntax.NamedChildren(p) {
				if c.Kind() == "comment" {
					continue
				}
				if c.StartByte() >= after {
					def = syntax.Text(c, s)
					defNode = c
					break
				}
			}
			if defNode != nil {
				if why := nonLiteralDefaultReason(defNode, s); why != "" {
					set(why)
				}
			}
			resolvedTy, aliasErr := resolveUsingAliases(ty, aliases)
			if aliasErr != "" {
				set(aliasErr)
			}
			ts, err := shapes.ToTS(resolvedTy)
			if err != nil {
				set(err.Error())
				ts = "unknown"
			}
			d.Params = append(d.Params, Param{Name: pname, Type: resolvedTy, Default: def})
			params = append(params, core.Param{Name: pname, TSType: ts, Optional: def != "", Default: def})
		}
	}
	d.Return = "void"
	if r := syntax.Field(method, "returns"); r != nil {
		d.Return = syntax.Text(r, s)
	}
	resolvedRet, aliasErr := resolveUsingAliases(d.Return, aliases)
	if aliasErr != "" {
		set(aliasErr)
	}
	d.Return = resolvedRet
	returns, err := shapes.ToTS(d.Return)
	if err != nil {
		set(err.Error())
		returns = "unknown"
	}
	code := syntax.Text(method, s)
	if blocker == "" {
		if why := readsStaticField(method, s, class, staticFields); why != "" {
			blocker = why
		}
	}
	if blocker == "" {
		names := make([]string, len(d.Params))
		for i, p := range d.Params {
			names[i] = p.Name
		}
		blocker = Reason(names, code)
	}
	mutates, printsOut := Observed(d.Params, code)
	fn := lang.Fn{
		Export: core.Export{
			Name: d.Name, File: path, Line: d.Line, Params: params, Returns: returns,
			Mutates: mutates, Prints: printsOut,
		},
		Blocker: blocker,
	}
	return fn, d, true
}

var builtinDefaultOwners = map[string]bool{
	"byte": true, "sbyte": true, "short": true, "ushort": true,
	"int": true, "uint": true, "long": true, "ulong": true,
	"float": true, "double": true, "decimal": true, "char": true, "string": true,
}

// nonLiteralDefaultReason reports why a parameter default cannot be copied into the wrapper class
// (which cannot see constants of the original class), or "" for literals and built-in constants
// (`int.MaxValue`, `long.MinValue`, `default`, `null`, numbers, strings, chars, bools).
func nonLiteralDefaultReason(n *sitter.Node, s []byte) string {
	switch n.Kind() {
	case "integer_literal", "real_literal", "string_literal", "verbatim_string_literal",
		"raw_string_literal", "character_literal", "boolean_literal", "null_literal",
		"default_expression":
		return ""
	case "prefix_unary_expression":
		t := strings.TrimSpace(syntax.Text(n, s))
		if strings.HasPrefix(t, "-") || strings.HasPrefix(t, "+") {
			for _, c := range syntax.NamedChildren(n) {
				if c.Kind() == "integer_literal" || c.Kind() == "real_literal" {
					return ""
				}
			}
		}
	case "member_access_expression":
		txt := strings.TrimSpace(syntax.Text(n, s))
		owner, member, ok := strings.Cut(txt, ".")
		if ok && builtinDefaultOwners[owner] && !strings.Contains(member, ".") && member != "" {
			return ""
		}
		return fmt.Sprintf("has a default that names `%s`, which the wrapper cannot see", txt)
	case "identifier":
		return fmt.Sprintf("has a default that names `%s`, which the wrapper cannot see", strings.TrimSpace(syntax.Text(n, s)))
	}
	return fmt.Sprintf("has a default (`%s`) that is not a literal, which the wrapper cannot copy", strings.TrimSpace(syntax.Text(n, s)))
}

// usingAliases collects compilation-unit `using Alias = Target;` directives (#2241/6.0.0).
func usingAliases(root *sitter.Node, s []byte) map[string]string {
	out := map[string]string{}
	for _, child := range syntax.NamedChildren(root) {
		if child.Kind() != "using_directive" {
			continue
		}
		txt := strings.TrimSpace(syntax.Text(child, s))
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(txt, "using"), ";"))
		if strings.HasPrefix(body, "global ") || strings.HasPrefix(body, "static ") {
			continue
		}
		lhs, rhs, ok := strings.Cut(body, "=")
		if !ok {
			continue
		}
		name := strings.TrimSpace(lhs)
		target := strings.TrimSpace(rhs)
		if name != "" && target != "" {
			out[name] = target
		}
	}
	return out
}

func resolveUsingAliases(ty string, aliases map[string]string) (string, string) {
	if len(aliases) == 0 {
		return ty, ""
	}
	var resolve func(t string, seen map[string]bool) (string, string)
	resolve = func(t string, seen map[string]bool) (string, string) {
		t = strings.TrimSpace(t)
		if inner, ok := strings.CutSuffix(t, "?"); ok {
			r, err := resolve(inner, seen)
			if err != "" {
				return "", err
			}
			return r + "?", ""
		}
		if inner, ok := strings.CutSuffix(t, "[]"); ok {
			r, err := resolve(inner, seen)
			if err != "" {
				return "", err
			}
			return r + "[]", ""
		}
		head, argText := t, ""
		if i := strings.Index(t, "<"); i >= 0 && strings.HasSuffix(t, ">") {
			head, argText = strings.TrimSpace(t[:i]), t[i+1:len(t)-1]
		}
		if target, ok := aliases[head]; ok {
			if argText != "" {
				return "", fmt.Sprintf("uses generic alias `%s`", head)
			}
			if seen[head] {
				return "", fmt.Sprintf("uses cyclic alias `%s`", head)
			}
			next := map[string]bool{head: true}
			for k, v := range seen {
				next[k] = v
			}
			return resolve(target, next)
		}
		if argText != "" {
			parts := splitTop(argText)
			resolved := make([]string, len(parts))
			for i, p := range parts {
				r, err := resolve(p, seen)
				if err != "" {
					return "", err
				}
				resolved[i] = r
			}
			return head + "<" + strings.Join(resolved, ", ") + ">", ""
		}
		return t, ""
	}
	return resolve(ty, map[string]bool{})
}

func staticMutableFields(body *sitter.Node, s []byte) []string {
	var out []string
	for _, m := range syntax.NamedChildren(body) {
		if m.Kind() != "field_declaration" {
			continue
		}
		mods := modifiers(m, s)
		if !has(mods, "static") || has(mods, "readonly") || has(mods, "const") {
			continue
		}
		syntax.Walk(m, func(n *sitter.Node) bool {
			if n.Kind() == "variable_declarator" {
				if nm := syntax.Field(n, "name"); nm != nil {
					out = append(out, syntax.Text(nm, s))
				}
				return false
			}
			return true
		})
	}
	return out
}

func readsStaticField(method *sitter.Node, s []byte, class string, fields []string) string {
	if len(fields) == 0 {
		return ""
	}
	locals := map[string]bool{}
	syntax.Walk(method, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "parameter", "variable_declarator", "foreach_statement":
			if nm := syntax.Field(n, "name"); nm != nil {
				locals[syntax.Text(nm, s)] = true
			}
		}
		return true
	})
	fieldSet := map[string]bool{}
	for _, f := range fields {
		fieldSet[f] = true
	}
	body := syntax.Field(method, "body")
	if body == nil {
		body = method
	}
	found := ""
	syntax.Walk(body, func(n *sitter.Node) bool {
		if found != "" {
			return false
		}
		switch n.Kind() {
		case "member_access_expression":
			txt := strings.TrimSpace(syntax.Text(n, s))
			if owner, member, ok := strings.Cut(txt, "."); ok && owner == class && fieldSet[member] {
				found = lang.ReadsAppState("the static field `" + member + "`")
				return false
			}
		case "identifier":
			p := n.Parent()
			if p != nil {
				switch p.Kind() {
				case "parameter", "variable_declarator", "method_declaration":
					return true
				case "member_access_expression":
					if syntax.Field(p, "name") == n {
						return true
					}
				case "invocation_expression":
					if syntax.Field(p, "function") == n {
						return true
					}
				}
			}
			name := syntax.Text(n, s)
			if fieldSet[name] && !locals[name] {
				found = lang.ReadsAppState("the static field `" + name + "`")
				return false
			}
		}
		return true
	})
	_ = unicode.IsLetter
	return found
}

func collect(node *sitter.Node, namespace, path string, s []byte, shapes Shapes, aliases map[string]string, fns *[]lang.Fn, decls *[]Decl) {
	for _, child := range syntax.NamedChildren(node) {
		switch child.Kind() {
		case "file_scoped_namespace_declaration":
			namespace = ""
			if n := syntax.Field(child, "name"); n != nil {
				namespace = syntax.Text(n, s)
			}
		case "namespace_declaration":
			name := ""
			if n := syntax.Field(child, "name"); n != nil {
				name = syntax.Text(n, s)
			}
			inner := name
			if namespace != "" {
				inner = namespace + "." + name
			}
			if body := syntax.Field(child, "body"); body != nil {
				collect(body, inner, path, s, shapes, aliases, fns, decls)
			}
		case "class_declaration":
			if !has(modifiers(child, s), "public") {
				continue
			}
			n := syntax.Field(child, "name")
			body := syntax.Field(child, "body")
			if n == nil || body == nil {
				continue
			}
			fields := staticMutableFields(body, s)
			for _, member := range syntax.NamedChildren(body) {
				if member.Kind() != "method_declaration" {
					continue
				}
				if fn, d, ok := methodFn(member, namespace, syntax.Text(n, s), path, s, shapes, aliases, fields); ok {
					*fns, *decls = append(*fns, fn), append(*decls, d)
				}
			}
		}
	}
}

// Read is the `public static` methods of the file's public classes, each with the reason it must
// stay in C# when it has one, and where and how it is declared. shapes are the project's records
// and plain classes (ProjectShapes); nil reads none.
func Read(path string, source []byte, shapes Shapes) ([]lang.Fn, []Decl) {
	if !strings.HasSuffix(path, ".cs") {
		return nil, nil
	}
	tree, err := syntax.Parse(syntax.CSharp, source)
	if err != nil {
		return nil, nil
	}
	defer tree.Close()
	aliases := usingAliases(tree.Root(), source)
	var fns []lang.Fn
	var decls []Decl
	collect(tree.Root(), "", path, source, shapes, aliases, &fns, &decls)
	// The Go side names each export by its name alone: an overload would pick one signature.
	// Every overload of a method is blocked, not just the later declaration. Methods are told
	// apart by class, so `Json.Parse` and `Xml.Parse` are not overloads.
	counts := map[string]int{}
	for _, d := range decls {
		counts[d.Qualified()+"."+d.Name]++
	}
	for i, d := range decls {
		if counts[d.Qualified()+"."+d.Name] > 1 {
			fns[i].Blocker = lang.Overloaded
		}
	}
	return fns, decls
}
