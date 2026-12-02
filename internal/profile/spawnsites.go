package profile

import (
	"os"
	"path/filepath"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// spawnCall is a call that starts a child process and waits for it.
type spawnCall struct {
	// scopes are the first lines of the functions around the call, innermost last; empty at the
	// top level.
	scopes []int
	// owner is the function the profile charges the wait to: in JS the innermost named one (a
	// callback passed as an argument has no name), else the innermost. 0 for none.
	owner int
	line  int
	// program is the program, when the call names it literally.
	program *string
}

func strp(s string) *string { return &s }

// firstWord is the program in a command line: `sleep` in `sleep 0.2`. interpolated says the text
// goes on with a computed part (`ls ${dir}` gives `ls`, `${bin} run` and `git${x}` give nothing).
// Leading `NAME=value` words are the child's environment, not the program, and are never shown.
func firstWord(command string, interpolated bool) (string, bool) {
	rest := strings.TrimLeft(command, " \t\r\n")
	for {
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return "", false
		}
		word := fields[0]
		assignment := false
		if name, _, ok := strings.Cut(word, "="); ok && name != "" {
			assignment = true
			for _, c := range name {
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
					assignment = false
					break
				}
			}
		}
		after := strings.TrimLeft(rest[len(word):], " \t\r\n")
		if assignment {
			if strings.ContainsAny(word, `"'`) {
				return "", false // `TOKEN='a b' deploy`: where the value ends is the shell's business
			}
			rest = after
			continue
		}
		// The word must end before any computed part, and be safe in a markdown table.
		complete := !interpolated || len(rest) > len(word)
		plain := !strings.ContainsAny(word, "|`${") && !hasControl(word)
		if complete && plain {
			return word, true
		}
		return "", false
	}
}

func hasControl(s string) bool {
	for _, c := range s {
		if c < 0x20 || c == 0x7f || (c >= 0x80 && c < 0xa0) {
			return true
		}
	}
	return false
}

// wholeProgram is the executable a call names on its own (`execFileSync(file, args)`, an argv
// list): the whole text, spaces included, when it is safe in a markdown table.
func wholeProgram(path string) (string, bool) {
	if strings.TrimSpace(path) == "" || strings.ContainsAny(path, "|`") || hasControl(path) {
		return "", false
	}
	return path, true
}

// spawnSite is where the function `name` defined at `line` starts its child process: the call's
// line, and the program when the call names it literally. A call in a callback counts for the
// function around it, as the wait does. ok is false when there is no such call, or several that
// start different programs.
func spawnSite(calls []spawnCall, name string, line int) (int, *string, bool) {
	top := isTopLevel(name, line)
	var own []spawnCall
	for _, c := range calls {
		if (len(c.scopes) > 0 && c.scopes[len(c.scopes)-1] == line) || c.owner == line || (top && len(c.scopes) == 0) {
			own = append(own, c)
		}
	}
	sites := own
	if len(own) == 0 {
		for _, c := range calls {
			for _, s := range c.scopes {
				if s == line {
					sites = append(sites, c)
					break
				}
			}
		}
	}
	if len(sites) == 0 {
		return 0, nil, false
	}
	first := sites[0]
	same := true
	for _, s := range sites {
		if s.program == nil || first.program == nil || *s.program != *first.program {
			same = false
			break
		}
	}
	if len(sites) == 1 || same {
		return first.line, first.program, true
	}
	return 0, nil, false
}

// spawnCallsIn finds the calls in a repository file that start a child process and wait for it.
func spawnCallsIn(root string, lang core.Lang, file string) []spawnCall {
	// `/abs/bench.py`, `../bench.py`, `C:\...`: not the repository's.
	if filepath.IsAbs(file) || hasDrive(file) || strings.HasPrefix(file, "/") {
		return nil
	}
	for _, part := range strings.Split(filepath.ToSlash(file), "/") {
		if part == ".." || part == "." || part == "" {
			return nil
		}
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return nil
	}
	switch lang {
	case core.LangTS:
		return jsSpawnCalls(file, string(data))
	case core.LangPython:
		return pythonSpawnCalls(string(data))
	}
	return nil
}

func grammarFor(path string) syntax.Grammar {
	switch {
	case strings.HasSuffix(path, ".tsx"), strings.HasSuffix(path, ".jsx"):
		return syntax.TSX
	case strings.HasSuffix(path, ".js"), strings.HasSuffix(path, ".mjs"), strings.HasSuffix(path, ".cjs"):
		return syntax.JavaScript
	}
	return syntax.TypeScript
}

// jsFunctionKinds are the nodes that start a function whose first line V8 reports.
var jsFunctionKinds = map[string]bool{
	"function_declaration":           true,
	"function_expression":            true,
	"function":                       true,
	"generator_function_declaration": true,
	"generator_function":             true,
	"arrow_function":                 true,
	"method_definition":              true,
}

// jsSpawnCalls finds Node's blocking `child_process` calls in a JS/TS file.
func jsSpawnCalls(path, source string) []spawnCall {
	tree, err := syntax.Parse(grammarFor(path), []byte(source))
	if err != nil {
		return nil
	}
	defer tree.Close()
	type scope struct {
		line  int
		named bool
	}
	var (
		scopes    []scope
		callbacks = map[uint]bool{}
		out       []spawnCall
	)
	text := func(n *sitter.Node) string { return tree.Text(n) }
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		kind := n.Kind()
		pushed := false
		if jsFunctionKinds[kind] {
			named := true
			switch kind {
			case "arrow_function":
				named = !callbacks[n.StartByte()]
			case "function_expression", "function", "generator_function":
				named = n.ChildByFieldName("name") != nil || !callbacks[n.StartByte()]
			}
			scopes = append(scopes, scope{syntax.Line(n), named})
			pushed = true
		}
		if kind == "call_expression" {
			args := n.ChildByFieldName("arguments")
			var argNodes []*sitter.Node
			if args != nil && args.Kind() == "arguments" {
				argNodes = syntax.NamedChildren(args)
			}
			for _, a := range argNodes {
				switch a.Kind() {
				case "arrow_function":
					callbacks[a.StartByte()] = true
				case "function_expression", "function", "generator_function":
					if a.ChildByFieldName("name") == nil {
						callbacks[a.StartByte()] = true
					}
				}
			}
			callee := ""
			if f := n.ChildByFieldName("function"); f != nil {
				switch f.Kind() {
				case "identifier":
					callee = text(f)
				case "member_expression":
					if p := f.ChildByFieldName("property"); p != nil && p.Kind() == "property_identifier" {
						callee = text(p)
					}
				}
			}
			if isNodeSpawn(callee) {
				shell := callee == "execSync"
				var program *string
				if len(argNodes) > 0 {
					program = jsProgram(argNodes[0], text, shell)
				}
				owner := 0
				for i := len(scopes) - 1; i >= 0; i-- {
					if scopes[i].named {
						owner = scopes[i].line
						break
					}
				}
				if owner == 0 && len(scopes) > 0 {
					owner = scopes[len(scopes)-1].line
				}
				lines := make([]int, len(scopes))
				for i, s := range scopes {
					lines[i] = s.line
				}
				out = append(out, spawnCall{scopes: lines, owner: owner, line: syntax.Line(n), program: program})
			}
		}
		for i := uint(0); i < n.ChildCount(); i++ {
			visit(n.Child(i))
		}
		if pushed {
			scopes = scopes[:len(scopes)-1]
		}
	}
	visit(tree.Root())
	return out
}

// jsProgram is the program a spawn call's first argument names: `execSync` takes a shell command
// line; the others an executable and its arguments.
func jsProgram(a *sitter.Node, text func(*sitter.Node) string, shell bool) *string {
	switch a.Kind() {
	case "string":
		value := unquoteJS(text(a))
		var s string
		var ok bool
		if shell {
			s, ok = firstWord(value, false)
		} else {
			s, ok = wholeProgram(value)
		}
		if ok {
			return &s
		}
	case "template_string":
		var first strings.Builder
		interpolated := false
		for _, c := range syntax.Children(a) {
			if c.Kind() == "template_substitution" {
				interpolated = true
				break
			}
			if c.Kind() == "string_fragment" || c.Kind() == "escape_sequence" {
				first.WriteString(text(c))
			}
		}
		quasi := unescapeJS(first.String())
		var s string
		var ok bool
		switch {
		case shell:
			s, ok = firstWord(quasi, interpolated)
		case interpolated:
			return nil
		default:
			s, ok = wholeProgram(quasi)
		}
		if ok {
			return &s
		}
	}
	return nil
}

func unquoteJS(lit string) string {
	if len(lit) >= 2 {
		lit = lit[1 : len(lit)-1]
	}
	return unescapeJS(lit)
}

func unescapeJS(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '0':
			b.WriteByte(0)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// pythonSpawnCalls finds Python's `subprocess` and `os.system` calls in a file: through the
// module under any name (`import subprocess as sp`), or a function imported from it.
func pythonSpawnCalls(source string) []spawnCall {
	spawns := func(module, name string) bool {
		if module == "subprocess" {
			switch name {
			case "run", "call", "check_call", "check_output", "getoutput", "getstatusoutput", "Popen":
				return true
			}
		}
		return module == "os" && name == "system"
	}
	tree, err := syntax.Parse(syntax.Python, []byte(source))
	if err != nil {
		return nil
	}
	defer tree.Close()
	root := tree.Root()
	text := func(n *sitter.Node) string {
		if n == nil {
			return ""
		}
		return tree.Text(n)
	}
	field := func(n *sitter.Node, f string) string { return text(n.ChildByFieldName(f)) }
	nameAndAlias := func(c *sitter.Node) (string, string) {
		if c.Kind() == "aliased_import" {
			return field(c, "name"), field(c, "alias")
		}
		return text(c), text(c)
	}
	modules := map[string]string{}
	imported := map[string]bool{}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "import_statement":
			for _, c := range syntax.NamedChildren(n) {
				module, alias := nameAndAlias(c)
				if module == "subprocess" || module == "os" {
					modules[alias] = module
				}
			}
		case "import_from_statement":
			module := field(n, "module_name")
			for _, c := range syntax.FieldChildren(n, "name") {
				name, alias := nameAndAlias(c)
				if spawns(module, name) {
					imported[alias] = true
				}
			}
		}
		return true
	})
	var out []spawnCall
	syntax.Walk(root, func(n *sitter.Node) bool {
		if n.Kind() != "call" {
			return true
		}
		callee := n.ChildByFieldName("function")
		if callee == nil {
			return true
		}
		starts := false
		switch callee.Kind() {
		case "identifier":
			starts = imported[text(callee)]
		case "attribute":
			if m, ok := modules[field(callee, "object")]; ok {
				starts = spawns(m, field(callee, "attribute"))
			}
		}
		if !starts {
			return true
		}
		// The functions around the call, by the line cProfile gives them: a decorated function
		// starts at its first decorator.
		var scopes []int
		for p := n.Parent(); p != nil; p = p.Parent() {
			switch p.Kind() {
			case "function_definition", "class_definition", "lambda":
				start := p
				if d := p.Parent(); d != nil && d.Kind() == "decorated_definition" {
					start = d
				}
				scopes = append(scopes, syntax.Line(start))
			}
		}
		for i, j := 0, len(scopes)-1; i < j; i, j = i+1, j-1 {
			scopes[i], scopes[j] = scopes[j], scopes[i]
		}
		owner := 0
		if len(scopes) > 0 {
			owner = scopes[len(scopes)-1]
		}
		var program *string
		if args := n.ChildByFieldName("arguments"); args != nil {
			all := syntax.NamedChildren(args)
			var arg *sitter.Node
			for _, a := range all {
				if a.Kind() == "keyword_argument" && field(a, "name") == "args" {
					arg = a.ChildByFieldName("value")
					break
				}
			}
			if arg == nil && len(all) > 0 && all[0].Kind() != "keyword_argument" {
				arg = all[0]
			}
			if arg != nil {
				program = pythonProgram(arg, text)
			}
		}
		out = append(out, spawnCall{scopes: scopes, owner: owner, line: syntax.Line(n), program: program})
		return true
	})
	return out
}

// pythonProgram is the program a Python argument names: `"sleep 0.2"`, `["git", "log"]`,
// `("make",)`.
func pythonProgram(arg *sitter.Node, text func(*sitter.Node) string) *string {
	str := func(s *sitter.Node) (string, bool) {
		var content strings.Builder
		interpolated := false
		for _, p := range syntax.NamedChildren(s) {
			if p.Kind() == "interpolation" {
				interpolated = true
			}
		}
		for _, p := range syntax.NamedChildren(s) {
			if p.Kind() == "interpolation" {
				break
			}
			if p.Kind() == "string_content" {
				content.WriteString(text(p))
			}
		}
		return content.String(), interpolated
	}
	switch arg.Kind() {
	// An argv list: its first item is the executable, spaces and all.
	case "list", "tuple":
		items := syntax.NamedChildren(arg)
		if len(items) == 0 || items[0].Kind() != "string" {
			return nil
		}
		content, interpolated := str(items[0])
		if interpolated {
			return nil
		}
		if s, ok := wholeProgram(content); ok {
			return &s
		}
	case "string":
		content, interpolated := str(arg)
		if s, ok := firstWord(content, interpolated); ok {
			return &s
		}
	}
	return nil
}
