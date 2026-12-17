package swift

import (
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

func visibility(fn *sitter.Node, s []byte) string {
	for _, m := range syntax.NamedChildren(fn) {
		if m.Kind() != "modifiers" {
			continue
		}
		for _, v := range syntax.NamedChildren(m) {
			if v.Kind() == "visibility_modifier" {
				return syntax.Text(v, s)
			}
		}
	}
	return ""
}

func hasAttribute(fn *sitter.Node, s []byte, name string) bool {
	for _, m := range syntax.NamedChildren(fn) {
		if m.Kind() == "modifiers" && strings.Contains(syntax.Text(m, s), name) {
			return true
		}
	}
	return false
}

// calls are the functions a declaration's body calls, by the name written at the call.
func calls(fn *sitter.Node, s []byte) []string {
	body := syntax.Field(fn, "body")
	if body == nil {
		return nil
	}
	var out []string
	syntax.Walk(body, func(n *sitter.Node) bool {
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
			ok = ok && (c == '_' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c > 127)
		}
		if ok {
			dup := false
			for _, o := range out {
				dup = dup || o == call
			}
			if !dup {
				out = append(out, call)
			}
		}
		return true
	})
	return out
}

func functionExport(path string, fn *sitter.Node, s []byte) (lang.Fn, bool) {
	vis := visibility(fn, s)
	if vis == "private" || vis == "fileprivate" {
		return lang.Fn{}, false
	}
	sig, ok := readSignature(fn, s)
	if !ok {
		return lang.Fn{}, false
	}
	blocker := ""
	set := func(why string) {
		if blocker == "" {
			blocker = why
		}
	}
	if sig.Generic {
		set("generic: the wrapper needs concrete types")
	}
	if sig.Async {
		set("is async")
	}
	if sig.Rethrows {
		set("rethrows: takes a throwing closure")
	}
	if sig.TypedThrows {
		set("typed throws (`" + sig.TypedThrowsText + "`): the wrapper throws its own error type")
	}
	if hasAttribute(fn, s, "@objc") {
		set("is `@objc`: Objective-C callers bind it by selector")
	}
	var params []core.Param
	var names []string
	for _, p := range sig.Params {
		if p.Default != "" && !swiftLiteral(p.Default) {
			set("has a default (`" + p.Default + "`) that is not a literal, which the wrapper cannot copy")
		}
		if p.Variadic {
			set("takes a variadic parameter `" + p.Name + "`")
		}
		ts, why := ToTS(p.Type)
		if why != "" {
			set(why)
			ts = "unknown"
		}
		params = append(params, core.Param{Name: p.Name, TSType: ts})
		names = append(names, p.Name)
	}
	returns, why := ToTS(sig.Ret)
	if why != "" {
		set(why)
		returns = "unknown"
	}
	if blocker == "" {
		blocker = reason(names, syntax.Text(fn, s))
	}
	return lang.Fn{
		Export:  core.Export{Name: sig.Name, File: path, Line: syntax.Line(fn), Params: params, Returns: returns, IsAsync: sig.Async},
		Blocker: blocker,
		Calls:   calls(fn, s),
	}, true
}

// FileExports are the top-level functions of a Swift file that the rest of its module can call
// (not `private` or `fileprivate`), before they are sorted into exports and kept. Methods and
// functions in an `extension` are not units.
func FileExports(path string, source []byte) []lang.Fn {
	if !strings.HasSuffix(path, ".swift") || strings.HasSuffix(path, "Package.swift") {
		return nil
	}
	tree, err := syntax.Parse(syntax.Swift, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	var out []lang.Fn
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() != "function_declaration" {
			continue
		}
		if f, ok := functionExport(path, n, source); ok {
			out = append(out, f)
		}
	}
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

// Prototypes are the declarations of a file's top-level functions as written (`public func
// parse(_ text: String, max limit: Int = 100) throws -> Int`), by function name: what the
// wrapper redeclares so callers keep the original's labels, defaults and `throws`. A `public`
// function keeps its `public`; one that is not visible outside its module is declared
// without it. Overloaded names are left out: they stay in the original.
func Prototypes(source []byte) map[string]string {
	tree, err := syntax.Parse(syntax.Swift, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	out := map[string]string{}
	seen := map[string]int{}
	for _, fn := range syntax.NamedChildren(tree.Root()) {
		if fn.Kind() != "function_declaration" {
			continue
		}
		name := syntax.Text(syntax.Field(fn, "name"), source)
		seen[name]++
		start := fn.StartByte()
		for _, c := range syntax.Children(fn) {
			if c.Kind() == "func" {
				start = c.StartByte()
				break
			}
		}
		end := fn.EndByte()
		if body := syntax.Field(fn, "body"); body != nil {
			end = body.StartByte()
		}
		declared := strings.Join(strings.Fields(withoutComments(fn, source, start, end)), " ")
		if visibility(fn, source) == "public" {
			declared = "public " + declared
		}
		out[name] = declared
	}
	for name, n := range seen {
		if n > 1 {
			delete(out, name)
		}
	}
	return out
}

// withoutComments is source[start:end] with each comment node of fn inside it replaced by a space,
// so a multi-line signature with `//` or `/* ... */` notes between its parameters still reads as
// one declaration (a `//` note would otherwise swallow the parameters joined after it).
func withoutComments(fn *sitter.Node, source []byte, start, end uint) string {
	var out []byte
	at := start
	syntax.Walk(fn, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "comment", "multiline_comment":
			if n.StartByte() >= at && n.EndByte() <= end {
				out = append(out, source[at:n.StartByte()]...)
				out = append(out, ' ')
				at = n.EndByte()
			}
			return false
		}
		return true
	})
	return string(append(out, source[at:end]...))
}

var swiftNumberRe = regexp.MustCompile(`^-?(0x[0-9a-fA-F_]+|0b[01_]+|0o[0-7_]+|[0-9][0-9_]*(\.[0-9_]+)?([eE][+-]?[0-9]+)?)$`)

// swiftLiteral is a default the wrapper can copy: a number, a string without interpolation,
// `true`, `false`, `nil`, `[]` or `[:]`. Anything else may name a constant the wrapper cannot see.
func swiftLiteral(v string) bool {
	v = strings.TrimSpace(v)
	switch {
	case v == "true" || v == "false" || v == "nil" || v == "[]" || v == "[:]":
		return true
	case strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) && len(v) >= 2:
		return !strings.Contains(v, `\(`)
	}
	return swiftNumberRe.MatchString(v)
}
