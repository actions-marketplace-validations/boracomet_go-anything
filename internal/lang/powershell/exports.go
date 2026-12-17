package powershell

import (
	"fmt"
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// ToTS is a PowerShell type as written inside `[...]` (`string`, `int[]`, `System.Int64`) in the
// dialect; ok is false for a .NET object that does not cross as JSON.
func ToTS(t string) (string, bool) {
	t = strings.TrimSpace(t)
	if inner, ok := strings.CutSuffix(t, "[]"); ok {
		in, ok := ToTS(inner)
		if !ok {
			return "", false
		}
		if strings.Contains(in, " ") {
			return "(" + in + ")[]", true
		}
		return in + "[]", true
	}
	lower := strings.ToLower(t)
	lower = strings.TrimPrefix(lower, "system.")
	switch lower {
	case "char", "decimal", "uint64", "ulong":
		// A `[char]` does not bind from a JSON string (#1342); a `[decimal]` or `[uint64]` does not
		// fit the dialect's f64 and i64 (#1341).
		return "", false
	case "string":
		return "string", true
	case "int", "int32", "long", "int64", "int16", "short", "byte", "sbyte", "uint16", "ushort",
		"uint32", "uint":
		return "int", true
	case "double", "single", "float":
		return "number", true
	case "bool", "boolean", "switch", "management.automation.switchparameter":
		return "boolean", true
	case "array", "object[]", "collections.arraylist":
		return "unknown[]", true
	case "hashtable", "collections.hashtable", "collections.idictionary", "ordered",
		"collections.specialized.ordereddictionary", "pscustomobject", "management.automation.pscustomobject":
		return "Record<string, unknown>", true
	case "object", "psobject", "management.automation.psobject":
		return "unknown", true
	}
	return "", false
}

func childOfKind(n *sitter.Node, kind string) *sitter.Node {
	if n == nil {
		return nil
	}
	for _, c := range syntax.NamedChildren(n) {
		if c.Kind() == kind {
			return c
		}
	}
	return nil
}

// typeOf is the type a `[...]` constraint names, without brackets (`[string[]]` gives `string[]`).
func typeOf(attribute *sitter.Node, s []byte) (string, bool) {
	literal := childOfKind(attribute, "type_literal")
	if literal == nil {
		return "", false
	}
	return strings.TrimSpace(unbracket(strings.TrimSpace(syntax.Text(literal, s)))), true
}

func unbracket(t string) string {
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
		return t[1 : len(t)-1]
	}
	return t
}

// attributeName is the name of a `[Name(...)]` attribute, lower-cased.
func attributeName(attribute *sitter.Node, s []byte) string {
	name := childOfKind(attribute, "attribute_name")
	if name == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(syntax.Text(name, s)))
}

func attributes(list *sitter.Node) []*sitter.Node {
	if list == nil {
		return nil
	}
	var out []*sitter.Node
	for _, a := range syntax.NamedChildren(list) {
		if a.Kind() == "attribute" {
			out = append(out, a)
		}
	}
	return out
}

// paramBlock is the param block of a function: `param(...)` in its body, or `function f(...)`.
func paramBlock(function *sitter.Node) *sitter.Node {
	children := syntax.NamedChildren(function)
	for _, c := range children {
		if c.Kind() == "function_parameter_declaration" {
			return c
		}
	}
	for _, c := range children {
		if c.Kind() == "script_block" || c.Kind() == "ERROR" {
			if b := childOfKind(c, "param_block"); b != nil {
				return b
			}
		}
	}
	return nil
}

// topStatements are the statements at the top level of a file.
func topStatements(root *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, n := range syntax.NamedChildren(root) {
		if n.Kind() == "statement_list" {
			out = append(out, syntax.NamedChildren(n)...)
		}
	}
	return out
}

// exportedNames are the names `Export-ModuleMember -Function` lists at the top level of a
// module; ok is false when it has none (every function is exported).
func exportedNames(root *sitter.Node, s []byte) (names []string, ok bool) {
	for _, statement := range topStatements(root) {
		if statement.Kind() == "function_statement" {
			continue
		}
		var commands []*sitter.Node
		syntax.Walk(statement, func(n *sitter.Node) bool {
			if n.Kind() == "command" {
				commands = append(commands, n)
			}
			return true
		})
		for _, command := range commands {
			if commandName(command, s) != "export-modulemember" {
				continue
			}
			ok = true
			if e := syntax.Field(command, "command_elements"); e != nil {
				names = append(names, functionList(syntax.Text(e, s))...)
			}
		}
	}
	return names, ok
}

// dedent is text with up to column leading spaces taken off every line after the first, which
// starts at that column in the source.
func dedent(text string, column int) string {
	lines := strings.Split(text, "\n")
	// Rust's lines() drops one final empty line.
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var b strings.Builder
	for i, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if i == 0 {
			b.WriteString(line)
			continue
		}
		spaces := len(line) - len(strings.TrimLeft(line, " \t"))
		b.WriteByte('\n')
		b.WriteString(line[min(spaces, column):])
	}
	return b.String()
}

// functionList is the names after `-Function` (or in the first position) of
// `Export-ModuleMember`'s arguments: a word that starts with `-` after a space is the next
// parameter, unless a comma comes before it.
func functionList(arguments string) []string {
	param := "-function"
	var list []string
	continues := false
	depth := 0 // inside `@( ... )`, which may span lines
	for _, word := range strings.Fields(arguments) {
		if strings.HasPrefix(word, "-") && !continues && depth <= 0 {
			param = strings.ToLower(word)
			continue
		}
		continues = strings.HasSuffix(word, ",")
		if strings.HasPrefix(param, "-f") {
			for _, w := range strings.Split(word, ",") {
				if w = strings.Trim(strings.TrimSpace(w), `'"@()`); w != "" {
					list = append(list, w)
				}
			}
		}
		depth += strings.Count(word, "(") - strings.Count(word, ")")
		if !continues && depth <= 0 {
			param = "-cmdlet"
		}
	}
	return list
}

func wildcard(pattern, name string) bool {
	p := regexp.QuoteMeta(strings.ToLower(pattern))
	p = strings.ReplaceAll(strings.ReplaceAll(p, `\*`, ".*"), `\?`, ".")
	re, err := regexp.Compile("^" + p + "$")
	return err == nil && re.MatchString(strings.ToLower(name))
}

// parameterBlocker is what keeps a parameter of type t in PowerShell.
func parameterBlocker(name, t string) string {
	lower := strings.ToLower(t)
	switch {
	case lower == "scriptblock" || strings.HasSuffix(lower, ".scriptblock"):
		return fmt.Sprintf("takes a script block `$%s`", name)
	case lower == "ref":
		return fmt.Sprintf("takes `$%s` by reference (`[ref]`)", name)
	}
	return fmt.Sprintf("takes a .NET object `$%s` (`[%s]`)", name, t)
}

// Decl is where a function is declared and the parameter block the generated wrapper declares,
// as the original wrote it (rust-anything's `prototype`, which core.Export has no field for).
type Decl struct {
	Name   string
	Line   int
	Params string
}

func functionFn(path string, node *sitter.Node, s []byte) (lang.Fn, Decl, bool) {
	nameNode := childOfKind(node, "function_name")
	if nameNode == nil {
		return lang.Fn{}, Decl{}, false
	}
	name := strings.TrimSpace(syntax.Text(nameNode, s))
	text := syntax.Text(node, s)
	keyword := ""
	if f := strings.Fields(text); len(f) > 0 {
		keyword = strings.ToLower(f[0])
	}
	blocker := ""
	set := func(why string) {
		if blocker == "" {
			blocker = why
		}
	}
	switch keyword {
	case "filter":
		set("a filter: it runs once per pipeline item")
	case "workflow":
		set("a workflow")
	}
	block := paramBlock(node)
	declared := block != nil && block.Kind() == "function_parameter_declaration"
	list := childOfKind(block, "parameter_list")
	var blockAttributes *sitter.Node
	if block != nil && block.Kind() == "param_block" {
		blockAttributes = childOfKind(block, "attribute_list")
	}
	returns := "unknown"
	for _, attribute := range attributes(blockAttributes) {
		if attributeName(attribute, s) != "outputtype" {
			continue
		}
		found := ""
		syntax.Walk(attribute, func(n *sitter.Node) bool {
			if found == "" && n.Kind() == "type_literal" {
				found = unbracket(strings.TrimSpace(syntax.Text(n, s)))
			}
			return found == ""
		})
		if found != "" {
			if t, ok := ToTS(found); ok {
				returns = t
			}
		}
	}
	var params []core.Param
	var names []string
	if list != nil {
		for _, p := range syntax.NamedChildren(list) {
			if p.Kind() != "script_parameter" {
				continue
			}
			v := childOfKind(p, "variable")
			if v == nil {
				continue
			}
			pname := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(syntax.Text(v, s), "$"), "{"), "}")
			attrs := attributes(childOfKind(p, "attribute_list"))
			declaredType, hasType := "", false
			for i := len(attrs) - 1; i >= 0; i-- {
				if t, ok := typeOf(attrs[i], s); ok {
					declaredType, hasType = t, true
					break
				}
			}
			mandatory := false
			for _, a := range attrs {
				if attributeName(a, s) != "parameter" {
					continue
				}
				atext := strings.Join(strings.Fields(strings.ToLower(syntax.Text(a, s))), "")
				if strings.Contains(atext, "mandatory") && !strings.Contains(atext, "mandatory=$false") {
					mandatory = true
				}
				if pipelineFlag(atext) {
					set(fmt.Sprintf("takes pipeline input `$%s`", pname))
				}
			}
			def, hasDefault := "", false
			if d := childOfKind(p, "script_parameter_default"); d != nil {
				def = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(syntax.Text(d, s)), "="))
				hasDefault = true
			}
			tsType := "unknown"
			if hasType {
				if t, ok := ToTS(declaredType); ok {
					tsType = t
				} else {
					set(parameterBlocker(pname, declaredType))
				}
			}
			byReference := tsType == "unknown" || tsType == "Record<string, unknown>" || strings.HasSuffix(tsType, "[]")
			nullDefault := !hasDefault || strings.EqualFold(def, "$null")
			params = append(params, core.Param{
				Name: pname, TSType: tsType, Optional: !mandatory && byReference && nullDefault, Default: def,
			})
			names = append(names, pname)
		}
	}
	namedBlocks, pipelineInput, dynamic := false, false, false
	syntax.Walk(node, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "named_block":
			if !strings.HasPrefix(strings.ToLower(strings.TrimLeft(syntax.Text(n, s), " \t\r\n")), "end") {
				namedBlocks = true
			}
		case "variable":
			v := strings.ToLower(syntax.Text(n, s))
			if v == "$input" {
				pipelineInput = true
			}
			if v == "$pscmdlet" || v == "$args" {
				dynamic = true
			}
		}
		return true
	})
	if namedBlocks {
		set("has `begin`/`process` blocks: it streams the pipeline")
	}
	if pipelineInput {
		set("reads pipeline input (`$input`)")
	}
	if dynamic {
		set("reads `$PSCmdlet` or `$args`")
	}
	if blocker == "" {
		blocker = reason(names, text)
	}
	prototype := "param()"
	switch {
	case block != nil && declared:
		inner := ""
		if list != nil {
			inner = syntax.Text(list, s)
		}
		prototype = "param(" + inner + ")"
	case block != nil:
		prototype = dedent(syntax.Text(block, s), int(block.StartPosition().Column))
	}
	line := syntax.Line(node)
	return lang.Fn{
		Export:  core.Export{Name: name, File: path, Line: line, Params: params, Returns: returns},
		Blocker: blocker,
	}, Decl{Name: name, Line: line, Params: prototype}, true
}

// Read is the top-level functions of a file, in source order, with where each is declared. A
// module (`.psm1`) with `Export-ModuleMember` offers only the functions it lists.
func Read(path string, source []byte) ([]lang.Fn, []Decl) {
	lower := strings.ToLower(path)
	if !strings.HasSuffix(lower, ".psm1") && !strings.HasSuffix(lower, ".ps1") {
		return nil, nil
	}
	tree, err := syntax.Parse(syntax.PowerShell, source)
	if err != nil {
		return nil, nil
	}
	defer tree.Close()
	root := tree.Root()
	var listed []string
	limited := false
	if strings.HasSuffix(lower, ".psm1") {
		listed, limited = exportedNames(root, source)
	}
	var fns []lang.Fn
	var decls []Decl
	for _, statement := range topStatements(root) {
		if statement.Kind() != "function_statement" {
			continue
		}
		f, d, ok := functionFn(path, statement, source)
		if !ok {
			continue
		}
		if limited {
			match := false
			for _, n := range listed {
				if wildcard(n, f.Name) {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		fns, decls = append(fns, f), append(decls, d)
	}
	return fns, decls
}

// AfterFunctions is the byte offset just past the line where the last top-level function ends:
// where `enable` puts its block, after every function it redefines and before the script's own
// code runs (an `Export-ModuleMember` among it). ok is false for a file without functions.
func AfterFunctions(source string) (int, bool) {
	tree, err := syntax.Parse(syntax.PowerShell, []byte(source))
	if err != nil {
		return 0, false
	}
	defer tree.Close()
	end, found := 0, false
	for _, n := range topStatements(tree.Root()) {
		if n.Kind() == "function_statement" {
			end, found = max(end, int(n.EndByte())), true
		}
	}
	if !found {
		return 0, false
	}
	if i := strings.IndexByte(source[end:], '\n'); i >= 0 {
		return end + i + 1, true
	}
	return len(source), true
}

// pipelineFlag reports a `[Parameter(...)]` that turns pipeline input on: `ValueFromPipeline` or
// `ValueFromPipelineByPropertyName`, bare or `= $true`, but not `= $false`. text has no blanks.
func pipelineFlag(text string) bool {
	for _, arg := range strings.FieldsFunc(text, func(c rune) bool { return c == '(' || c == ',' || c == ')' }) {
		flag, value, found := strings.Cut(arg, "=")
		if !found {
			value = "$true"
		}
		if (flag == "valuefrompipeline" || flag == "valuefrompipelinebypropertyname") && value != "$false" {
			return true
		}
	}
	return false
}
