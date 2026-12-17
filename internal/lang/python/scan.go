package python

import (
	"sort"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
)

// importAliases maps the local names of imported modules and functions to the dotted name they
// have in their module: `import re as regex` gives `regex` -> `re`; `from re import sub as s`
// gives `s` -> `re.sub`.
func importAliases(root *sitter.Node, s src) map[string]string {
	out := map[string]string{}
	syntax.Walk(root, func(node *sitter.Node) bool {
		switch node.Kind() {
		case "import_statement":
			for _, child := range syntax.NamedChildren(node) {
				if child.Kind() == "aliased_import" {
					name, alias := syntax.Field(child, "name"), syntax.Field(child, "alias")
					if name != nil && alias != nil {
						out[s.text(alias)] = s.text(name)
					}
				}
			}
		case "import_from_statement":
			module := syntax.Field(node, "module_name")
			if module == nil {
				return true
			}
			m := s.text(module)
			if strings.HasPrefix(m, ".") {
				return true
			}
			for _, name := range syntax.FieldChildren(node, "name") {
				orig, local := name, name
				if name.Kind() == "aliased_import" {
					orig, local = syntax.Field(name, "name"), syntax.Field(name, "alias")
				}
				if orig != nil && local != nil {
					out[s.text(local)] = m + "." + s.text(orig)
				}
			}
		}
		return true
	})
	return out
}

// resolveAlias is `callee` with its first segment replaced by what that name was imported as.
func resolveAlias(callee string, aliases map[string]string) string {
	first, rest, _ := strings.Cut(callee, ".")
	full, ok := aliases[first]
	switch {
	case !ok:
		return callee
	case rest == "":
		return full
	}
	return full + "." + rest
}

// isStringLiteral reports whether node is a string literal, implicitly joined literals or
// either in parentheses: the left side of `%` formatting.
func isStringLiteral(node *sitter.Node) bool {
	switch node.Kind() {
	case "string", "concatenated_string":
		return true
	case "parenthesized_expression":
		// Comments and `\` line continuations are extras in tree-sitter's Python grammar:
		// `("%s"  # note\n) % x`.
		var inner []*sitter.Node
		for _, c := range syntax.NamedChildren(node) {
			if !c.IsExtra() {
				inner = append(inner, c)
			}
		}
		return len(inner) == 1 && isStringLiteral(inner[0])
	}
	return false
}

func hasKind(nodes []*sitter.Node, kind string) bool {
	for _, n := range nodes {
		if n.Kind() == kind {
			return true
		}
	}
	return false
}

// scanFile reads one file: imports, risks with their lines, loops, lines of code.
func scanFile(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, []string{"#"})}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.Python, b)
	if err != nil {
		return facts
	}
	defer tree.Close()
	s := src{b}
	root := tree.Root()
	if root.HasError() {
		facts.ParseErrors = 1
	}
	add := func(r risks.Risk, n *sitter.Node) { facts.AddRisk(r, syntax.Line(n)) }
	modB := moduleBindings(root, s)
	uses := map[uintptr][]string{}
	recordUse := func(n *sitter.Node, resolved []string) {
		id := n.Id()
		merged := append(uses[id], resolved...)
		sort.Strings(merged)
		uses[id] = dedup(merged)
	}
	walkBindingStmts(root, s, importedBindings{}, false, recordUse)
	// Walk function bodies under final module bindings so imported aliases/values inside
	// functions resolve in lexical order and respect parameter shadowing.
	syntax.Walk(root, func(n *sitter.Node) bool {
		if n.Kind() == "function_definition" && atModuleLevel(n, root) {
			walkFunctionUses(n, s, modB, recordUse)
			return false
		}
		if n.Kind() == "class_definition" && atModuleLevel(n, root) {
			if body := syntax.Field(n, "body"); body != nil {
				for _, item := range syntax.NamedChildren(body) {
					_, def := unwrapDecorated(item, s)
					if def.Kind() == "function_definition" {
						walkFunctionUses(def, s, modB, recordUse)
					}
				}
			}
			return false
		}
		return true
	})
	containers := moduleContainerNames(root, s)
	localCache := map[uintptr]map[string]bool{}
	writesShared := func(n *sitter.Node) bool {
		if len(containers) == 0 {
			return false
		}
		var fn *sitter.Node
		for p := n.Parent(); p != nil; p = p.Parent() {
			if p.Kind() == "function_definition" {
				fn = p
				break
			}
		}
		if fn == nil {
			return false
		}
		locals, ok := localCache[fn.Id()]
		if !ok {
			locals = localBindingsInScope(fn, s)
			localCache[fn.Id()] = locals
		}
		return containerWriteName(n, s, containers, locals) != ""
	}
	syntax.Walk(root, func(node *sitter.Node) bool {
		switch kind := node.Kind(); kind {
		case "import_statement":
			for _, child := range syntax.NamedChildren(node) {
				name := syntax.Field(child, "name")
				if name == nil {
					name = child
				}
				facts.Imports = append(facts.Imports, lang.Import{Specifier: s.text(name)})
			}
		case "import_from_statement":
			mod := syntax.Field(node, "module_name")
			if mod == nil {
				return true
			}
			module := s.text(mod)
			facts.Imports = append(facts.Imports, lang.Import{Specifier: module})
			// `from pkg import sub` may name a submodule.
			for _, name := range syntax.FieldChildren(node, "name") {
				if inner := syntax.Field(name, "name"); inner != nil {
					name = inner
				}
				sep := "."
				if strings.HasSuffix(module, ".") {
					sep = ""
				}
				facts.Imports = append(facts.Imports, lang.Import{Specifier: module + sep + s.text(name), TypeOnly: true})
			}
		case "call":
			if writesShared(node) {
				add(risks.SharedState, node)
			}
			function := syntax.Field(node, "function")
			if function == nil {
				return true
			}
			reported := map[risks.Risk]bool{}
			addOnce := func(r risks.Risk) {
				if !reported[r] {
					reported[r] = true
					add(r, node)
				}
			}
			recordCallee := func(callee string) {
				switch {
				case callee == "eval" || callee == "exec" || callee == "compile" || callee == "__import__" || callee == "importlib.import_module":
					addOnce(risks.DynamicCode)
				case callee == "getattr" || callee == "setattr" || callee == "hasattr" || callee == "delattr" || callee == "isinstance" || callee == "type":
					addOnce(risks.DynamicTyping)
				case callee == "globals" || callee == "locals" || callee == "vars":
					addOnce(risks.Reflection)
				case pythonClockRead(callee):
					addOnce(risks.ClockAndRandom)
				case callee == "set" || callee == "frozenset":
					if !onlyTested(node) {
						addOnce(risks.UnorderedIteration)
					}
				case callee == "threading.Thread" || callee == "Thread" || callee == "ThreadPoolExecutor" || callee == "ProcessPoolExecutor" || callee == "asyncio.gather":
					addOnce(risks.Concurrency)
				case callee == "re.compile" || callee == "re.match" || callee == "re.search" || callee == "re.fullmatch" ||
					callee == "re.sub" || callee == "re.subn" || callee == "re.split" || callee == "re.findall" || callee == "re.finditer":
					var pattern *sitter.Node
					if args := syntax.Field(node, "arguments"); args != nil {
						if cs := syntax.NamedChildren(args); len(cs) > 0 {
							pattern = cs[0]
						}
					}
					// An f-string builds its pattern at runtime.
					if pattern != nil && !(pattern.Kind() == "string" && !hasKind(syntax.NamedChildren(pattern), "interpolation")) {
						pattern = nil
					}
					if pattern == nil {
						addOnce(risks.DynamicRegex)
					} else if t := s.text(pattern); risks.RegexNeedsFancy(t, "") || risks.RegexClassesDifferUnicode(t) {
						addOnce(risks.RegexSyntax)
					}
				case pythonEnvCall(callee) || callee == "os.environ.get" || callee == "environ.get":
					addOnce(risks.SharedState)
				case strings.HasSuffix(callee, ".find") || strings.HasSuffix(callee, ".index") || strings.HasSuffix(callee, ".rfind"):
					addOnce(risks.StringOffsets)
				}
			}
			if callees, ok := uses[node.Id()]; ok {
				for _, c := range callees {
					recordCallee(c)
				}
			} else {
				raw := s.text(function)
				if !requiresImport(raw) {
					recordCallee(raw)
				}
			}
		case "subscript":
			if hasKind(syntax.NamedChildren(node), "slice") {
				add(risks.StringOffsets, node)
			}
		case "binary_operator", "augmented_assignment":
			if kind == "augmented_assignment" && writesShared(node) {
				add(risks.SharedState, node)
			}
			op := ""
			if o := syntax.Field(node, "operator"); o != nil {
				op = s.text(o)
			}
			switch op {
			case "%":
				// `"..." % args` formats a string; only a number's `%` is modulo.
				if l := syntax.Field(node, "left"); l != nil && isStringLiteral(l) {
					break
				}
				add(risks.DivisionSemantics, node)
			case "//", "//=", "%=":
				add(risks.DivisionSemantics, node)
			case "**", "**=", "<<", "<<=":
				add(risks.IntegerSemantics, node)
			case "&", "|", "^", ">>", "&=", "|=", "^=", ">>=":
				add(risks.NumberSemantics, node)
			}
		case "set", "set_comprehension":
			if !onlyTested(node) {
				add(risks.UnorderedIteration, node)
			}
		case "decorator":
			if risks.CompiledBy(s.text(node)) != "" {
				add(risks.AlreadyCompiled, node)
			}
		case "typed_parameter", "typed_default_parameter":
			if t := syntax.Field(node, "type"); t != nil {
				if text := s.text(t); strings.Contains(text, "ndarray") || strings.Contains(text, "NDArray") {
					add(risks.ArrayParameters, node)
				}
			}
		case "global_statement":
			add(risks.SharedState, node)
		case "attribute", "identifier":
			if _, ok := uses[node.Id()]; ok {
				add(risks.SharedState, node)
			}
		case "raise_statement", "try_statement":
			add(risks.Exceptions, node)
		case "yield":
			add(risks.Generators, node)
		case "await":
			add(risks.Async, node)
		case "for_statement", "while_statement", "list_comprehension", "dictionary_comprehension", "generator_expression":
			facts.Loops++
			if kind == "for_statement" && writesShared(node) {
				add(risks.SharedState, node)
			}
		case "for_in_clause", "as_pattern", "with_item":
			if writesShared(node) {
				add(risks.SharedState, node)
			}
		case "class_definition":
			if syntax.Field(node, "superclasses") != nil {
				add(risks.ClassInheritance, node)
			}
		case "function_definition":
			if strings.HasPrefix(s.text(node), "async") {
				add(risks.Async, node)
			}
			if p := syntax.Field(node, "parameters"); p != nil {
				for _, c := range syntax.NamedChildren(p) {
					if c.Kind() == "identifier" && s.text(c) != "self" && s.text(c) != "cls" {
						add(risks.DynamicTyping, node)
						break
					}
				}
			}
		case "assignment", "delete_statement":
			if writesShared(node) {
				add(risks.SharedState, node)
			}
			if kind == "assignment" {
				// `Class.method = ...`, `module.attr = ...`: rewriting code at runtime.
				left := ""
				if l := syntax.Field(node, "left"); l != nil {
					left = s.text(l)
				}
				if strings.Contains(left, ".") && !strings.HasPrefix(left, "self.") && left != "" {
					if unicode.IsUpper([]rune(left)[0]) {
						add(risks.Monkeypatching, node)
					}
				}
			}
		}
		return true
	})
	facts.Notes = append(facts.Notes, intFloatNotes(root, s)...)
	return facts
}
