package java

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// PackageName is the `package` of a Java file's syntax tree, "" for the default package.
func PackageName(root *sitter.Node, src []byte) string {
	for _, n := range syntax.NamedChildren(root) {
		if n.Kind() != "package_declaration" {
			continue
		}
		for _, c := range syntax.NamedChildren(n) {
			if c.Kind() != "identifier" && c.Kind() != "scoped_identifier" {
				continue
			}
			// The identifiers only: `package com. /* note */ measured;` is `com.measured`.
			var parts []string
			syntax.Walk(c, func(x *sitter.Node) bool {
				if x.Kind() == "identifier" {
					parts = append(parts, syntax.Text(x, src))
				}
				return true
			})
			return strings.Join(parts, ".")
		}
	}
	return ""
}

func modifiers(n *sitter.Node, src []byte) []string {
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == "modifiers" {
			return strings.Fields(syntax.Text(c, src))
		}
	}
	return nil
}

func has(words []string, w string) bool {
	for _, x := range words {
		if x == w {
			return true
		}
	}
	return false
}

// Decl is a `public static` method as declared: what the wrapper redeclares and the driver
// calls. Types are the Java the original wrote.
type Decl struct {
	Class  string   // the declaring class's fully qualified name: `com.x.Strings`
	Name   string   // the method's name
	Line   int      // 1-based line of the declaration
	Params []string // parameter names
	Types  []string // parameter types, as written (`int[]` for `int xs[]`)
	Return string   // the return type as written, `void` for none
	Throws string   // the `throws` clause as written (`throws ParseException`), or ""
}

func readParams(m *sitter.Node, src []byte) (names, types []string, variadic bool) {
	list := syntax.Field(m, "parameters")
	if list == nil {
		return nil, nil, false
	}
	for _, p := range syntax.NamedChildren(list) {
		switch p.Kind() {
		case "formal_parameter":
			base := syntax.Text(syntax.Field(p, "type"), src)
			// `int values[]` is the same type as `int[] values`: tree-sitter keeps the brackets
			// in a separate `dimensions` child of the parameter.
			dims := ""
			for _, c := range syntax.NamedChildren(p) {
				if c.Kind() == "dimensions" {
					dims = strings.Join(strings.Fields(syntax.Text(c, src)), "")
				}
			}
			names = append(names, syntax.Text(syntax.Field(p, "name"), src))
			types = append(types, strings.Join(strings.Fields(base), " ")+dims)
		case "spread_parameter":
			variadic = true
		}
	}
	return names, types, variadic
}

// publicStatics are the `public static` methods of the file's public top-level classes, each
// with its class node and qualified class name.
func publicStatics(root *sitter.Node, src []byte, visit func(class *sitter.Node, className, qualified string, method *sitter.Node)) {
	pkg := PackageName(root, src)
	for _, class := range syntax.NamedChildren(root) {
		if class.Kind() != "class_declaration" || !has(modifiers(class, src), "public") {
			continue
		}
		name := syntax.Text(syntax.Field(class, "name"), src)
		qualified := name
		if pkg != "" {
			qualified = pkg + "." + name
		}
		body := syntax.Field(class, "body")
		if body == nil {
			continue
		}
		for _, m := range syntax.NamedChildren(body) {
			if m.Kind() != "method_declaration" {
				continue
			}
			mods := modifiers(m, src)
			if has(mods, "public") && has(mods, "static") {
				visit(body, name, qualified, m)
			}
		}
	}
}

// Decls are the `public static` methods of a Java file as declared.
func Decls(source []byte) []Decl {
	tree, err := syntax.Parse(syntax.Java, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	var out []Decl
	publicStatics(tree.Root(), source, func(_ *sitter.Node, _, qualified string, m *sitter.Node) {
		names, types, _ := readParams(m, source)
		ret := "void"
		if t := syntax.Field(m, "type"); t != nil {
			ret = strings.Join(strings.Fields(syntax.Text(t, source)), " ")
		}
		throws := ""
		for _, c := range syntax.NamedChildren(m) {
			if c.Kind() == "throws" {
				throws = strings.Join(strings.Fields(syntax.Text(c, source)), " ")
			}
		}
		out = append(out, Decl{Class: qualified, Name: syntax.Text(syntax.Field(m, "name"), source), Line: syntax.Line(m),
			Params: names, Types: types, Return: ret, Throws: throws})
	})
	return out
}

// FileExports are the `public static` methods of a Java file's public top-level classes, before
// they are sorted into exports and kept (rust-anything's `lang::java::exports`).
func FileExports(path string, source []byte) []lang.Fn {
	if !strings.HasSuffix(path, ".java") {
		return nil
	}
	tree, err := syntax.Parse(syntax.Java, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	var out []lang.Fn
	fieldsOf := map[*sitter.Node][]string{}
	publicStatics(tree.Root(), source, func(body *sitter.Node, className, qualifiedClass string, m *sitter.Node) {
		fields, ok := fieldsOf[body]
		if !ok {
			fields = staticMutableFields(body, source)
			fieldsOf[body] = fields
		}
		blocker := ""
		set := func(why string) {
			if blocker == "" {
				blocker = why
			}
		}
		if syntax.Field(m, "type_parameters") != nil {
			set("generic: erased types cannot be recovered")
		}
		names, types, variadic := readParams(m, source)
		if variadic {
			set("is variadic")
		}
		var params []core.Param
		for i, n := range names {
			ts, why := ToTSParam(types[i])
			if why != "" {
				set(why)
				ts = "unknown"
			}
			params = append(params, core.Param{Name: n, TSType: ts})
		}
		ret := "void"
		if t := syntax.Field(m, "type"); t != nil {
			ret = syntax.Text(t, source)
		}
		returns, why := ToTS(ret)
		if why != "" {
			set(why)
			returns = "unknown"
		}
		name := syntax.Text(syntax.Field(m, "name"), source)
		calls := calls(syntax.Field(m, "body"), source, className)
		// A port would read the machine it runs on, not the one the original ran on, so a
		// method that reads the clock or the default locale stays here.
		if blocker == "" {
			blocker = readsEnvironment(calls, className)
		}
		if blocker == "" {
			blocker = readsStaticField(m, source, className, fields)
		}
		code := syntax.Text(m, source)
		if blocker == "" {
			blocker = reason(names, code)
		}
		mutates, prints := observed(names, types, code)
		out = append(out, lang.Fn{
			Export: core.Export{Name: name, File: path, Line: syntax.Line(m), Params: params, Returns: returns,
				Mutates: mutates, Prints: prints},
			Blocker:   blocker,
			Calls:     calls,
			Qualified: qualifiedClass + "." + name,
		})
	})
	// The driver and the bridge name a method by its name alone: every overload of a name
	// stays, not just the later declaration.
	counts := map[string]int{}
	for _, f := range out {
		counts[f.Name]++
	}
	for i := range out {
		if counts[out[i].Name] > 1 {
			out[i].Blocker = lang.Overloaded
		}
	}
	return out
}

var (
	clockCalls = []string{
		"System.currentTimeMillis", "System.nanoTime",
		"Instant.now", "LocalDate.now", "LocalTime.now", "LocalDateTime.now",
		"ZonedDateTime.now", "OffsetDateTime.now", "OffsetTime.now",
		"Year.now", "YearMonth.now", "MonthDay.now",
		"Clock.systemUTC", "Clock.systemDefaultZone", "Clock.system",
	}
	localeCalls = []string{"Locale.getDefault", "TimeZone.getDefault", "ZoneId.systemDefault", "Charset.defaultCharset"}
)

func endsWithCall(call, name string) bool {
	if call == name {
		return true
	}
	for _, pkg := range []string{"java.lang.", "java.time.", "java.util.", "java.nio.charset."} {
		if call == pkg+name {
			return true
		}
	}
	return false
}

// IsSingletonCall reports whether a call is a singleton's static accessor: `Config.instance`,
// `X.getInstance`, or a bare `getInstance`.
func IsSingletonCall(call string) bool {
	owner, name := "", call
	if i := strings.LastIndex(call, "."); i >= 0 {
		owner, name = call[:i], call[i+1:]
	}
	if name != "instance" && name != "getInstance" {
		return false
	}
	last := owner[strings.LastIndex(owner, ".")+1:]
	upper := last != "" && last[0] >= 'A' && last[0] <= 'Z'
	return upper || (owner == "" && name == "getInstance")
}

// readsEnvironment is why a method that reads the clock, the machine's default locale or a
// singleton stays in the original: a timestamp is not reproducible, and a locale changes case
// folding, number formatting and the first day of the week.
func readsEnvironment(calls []string, class string) string {
	// An unqualified call is to the method's own class: `getInstance()` there is
	// `Class.getInstance`.
	named := make([]string, len(calls))
	for i, c := range calls {
		named[i] = c
		if !strings.Contains(c, ".") {
			named[i] = class + "." + c
		}
	}
	calls = named
	hit := func(set []string) string {
		for _, c := range calls {
			for _, n := range set {
				if endsWithCall(c, n) {
					return c
				}
			}
		}
		return ""
	}
	if c := hit(clockCalls); c != "" {
		return fmt.Sprintf("reads the clock (`%s`)", c)
	}
	if c := hit(localeCalls); c != "" {
		return fmt.Sprintf("reads the default locale (`%s`)", c)
	}
	for _, c := range calls {
		if IsSingletonCall(c) {
			return lang.ReadsAppState("`" + c + "`")
		}
	}
	return ""
}

// isStaticMutable reports whether a field declaration is `static` and not `final`.
func isStaticMutable(field *sitter.Node, src []byte) bool {
	m := modifiers(field, src)
	return has(m, "static") && !has(m, "final")
}

func staticMutableFields(body *sitter.Node, src []byte) []string {
	var out []string
	blankFinal := map[string]bool{}
	for _, f := range syntax.NamedChildren(body) {
		if f.Kind() != "field_declaration" {
			continue
		}
		m := modifiers(f, src)
		if !has(m, "static") {
			continue
		}
		isFinal := has(m, "final")
		for _, d := range syntax.NamedChildren(f) {
			if d.Kind() != "variable_declarator" {
				continue
			}
			n := syntax.Field(d, "name")
			if n == nil {
				continue
			}
			name := syntax.Text(n, src)
			if !isFinal {
				out = append(out, name)
				continue
			}
			val := syntax.Field(d, "value")
			if val == nil {
				blankFinal[name] = true
			} else if exprReadsMachine(syntax.Text(val, src)) {
				out = append(out, name)
			}
		}
	}
	// A blank `static final` field assigned in a `static { ... }` block from a clock, env, or
	// random source holds machine-dependent state.
	if len(blankFinal) > 0 {
		for _, member := range syntax.NamedChildren(body) {
			if member.Kind() != "static_initializer" {
				continue
			}
			blockText := syntax.Text(member, src)
			if !exprReadsMachine(blockText) {
				continue
			}
			syntax.Walk(member, func(n *sitter.Node) bool {
				if n.Kind() != "assignment_expression" {
					return true
				}
				left, right := syntax.Field(n, "left"), syntax.Field(n, "right")
				if left == nil || right == nil {
					return true
				}
				field := strings.TrimSpace(syntax.Text(left, src))
				if i := strings.LastIndex(field, "."); i >= 0 {
					field = field[i+1:]
				}
				if blankFinal[field] && exprReadsMachine(syntax.Text(right, src)) {
					out = append(out, field)
					delete(blankFinal, field)
				}
				return true
			})
		}
	}
	return out
}

func exprReadsMachine(code string) bool {
	c := lang.JoinCallParens(Blank(code))
	return findAny(c, environment) != "" || findAny(c, localeReads) != "" || findAny(c, clockRandom) != ""
}

// readsStaticField is why a method that reads or writes one of its class's static fields that
// are not final stays in the original, or "". A parameter or local of the same name hides it.
func readsStaticField(m *sitter.Node, src []byte, class string, fields []string) string {
	if len(fields) == 0 {
		return ""
	}
	var locals []string
	syntax.Walk(m, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "formal_parameter", "catch_formal_parameter", "variable_declarator", "enhanced_for_statement":
			if name := syntax.Field(n, "name"); name != nil {
				locals = append(locals, syntax.Text(name, src))
			}
		case "lambda_expression":
			if ps := syntax.Field(n, "parameters"); ps != nil {
				syntax.Walk(ps, func(p *sitter.Node) bool {
					if p.Kind() == "identifier" {
						locals = append(locals, syntax.Text(p, src))
					}
					return true
				})
			}
		}
		return true
	})
	body := syntax.Field(m, "body")
	if body == nil {
		return ""
	}
	hit := ""
	syntax.Walk(body, func(n *sitter.Node) bool {
		if hit != "" || n.Kind() != "identifier" {
			return hit == ""
		}
		name := syntax.Text(n, src)
		if !has(fields, name) {
			return true
		}
		is := func(parent *sitter.Node, field string) bool {
			c := syntax.Field(parent, field)
			return c != nil && c.Id() == n.Id()
		}
		field := false
		switch p := n.Parent(); {
		case p != nil && p.Kind() == "method_invocation" && is(p, "name"):
		case p != nil && p.Kind() == "field_access" && is(p, "field"):
			if o := syntax.Field(p, "object"); o != nil {
				t := syntax.Text(o, src)
				field = t == "this" || t == class
			}
		default:
			field = !has(locals, name)
		}
		if field {
			hit = lang.ReadsAppState("the static field `" + name + "`")
		}
		return true
	})
	return hit
}

// calls are the methods a body of `class` calls: `name` for an unqualified call (a method of the
// same class), else `Owner.name` through the class or variable it names (`Config.instance`,
// `mini.Config.instance`). A call on the result of another call names nothing and is left out.
func calls(body *sitter.Node, src []byte, class string) []string {
	if body == nil {
		return nil
	}
	var out []string
	add := func(c string) {
		for _, o := range out {
			if o == c {
				return
			}
		}
		out = append(out, c)
	}
	syntax.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() != "method_invocation" {
			return true
		}
		name := syntax.Field(n, "name")
		if name == nil {
			return true
		}
		obj := syntax.Field(n, "object")
		switch {
		case obj == nil:
			// A call without an owner is to the method's own class; the chain names it
			// `Class.method`, as the reader of the reason finds it.
			add(class + "." + syntax.Text(name, src))
		case obj.Kind() == "identifier" || obj.Kind() == "field_access":
			add(strings.Join(strings.Fields(syntax.Text(obj, src)), "") + "." + syntax.Text(name, src))
		}
		return true
	})
	return out
}
