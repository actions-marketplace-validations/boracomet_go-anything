package python

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// safeDecorators keep a function's behavior as seen by callers.
var safeDecorators = setOf("cache", "lru_cache", "functools.cache", "functools.lru_cache", "staticmethod")

const entryPointReason = "a command-line entry point: it stays in Python, and `app front-door` " +
	"takes the command line over when the whole app moves"

// src bundles a parsed file's text so helpers need not pass both around.
type src struct {
	b []byte
}

func (s src) text(n *sitter.Node) string { return syntax.Text(n, s.b) }

// fileExports reads the public module-level functions and classes of one file, honoring
// `__all__`. A file that cannot be parsed yields nothing.
func fileExports(path string, source []byte) ([]lang.Fn, []lang.Class) {
	tree, err := syntax.Parse(syntax.Python, source)
	if err != nil {
		return nil, nil
	}
	defer tree.Close()
	s := src{source}
	root := tree.Root()
	all, hasAll := dunderAll(root, s)
	public := func(name string) bool {
		if !hasAll {
			return !strings.HasPrefix(name, "_")
		}
		for _, n := range all {
			if n == name {
				return true
			}
		}
		return false
	}
	entry := entryCalls(root, s, strings.HasSuffix(path, "__main__.py"))
	modB := moduleBindings(root, s)
	containers := moduleContainerNames(root, s)
	aliases := collectTypeAliases(root, s)
	taken, returned, dicts := instanceClasses(root, s)
	inReturn := returnAliases(root, s, aliases, dicts)
	var fns []lang.Fn
	var classes []lang.Class
	for _, item := range syntax.NamedChildren(root) {
		decorators, def := unwrapDecorated(item, s)
		switch def.Kind() {
		case "function_definition":
			f, ok := function(path, def, s, decorators, false, modB, containers, aliases)
			if !ok {
				continue
			}
			if f.Blocker == "" {
				if c := parameterClass(def, s, taken, aliases); c != "" {
					f.Blocker = fmt.Sprintf("takes an instance of `%s`, which would cross as plain data, not as the class", c)
				} else if c := returnedClass(def, s, returned, inReturn); c != "" {
					f.Blocker = fmt.Sprintf("returns an instance of `%s`, which would cross as plain data, not as the class", c)
				}
			}
			parser := false
			if rt := syntax.Field(def, "return_type"); rt != nil && strings.HasSuffix(s.text(rt), "ArgumentParser") {
				parser = true
			}
			if parser || contains(entry, f.Name) {
				f.Blocker = entryPointReason
			}
			if public(f.Name) {
				fns = append(fns, f)
			}
		case "class_definition":
			c, ok := class(path, def, s, decorators, modB, containers, aliases, returned, inReturn)
			if !ok {
				continue
			}
			if public(c.Name) {
				classes = append(classes, c)
			}
		}
	}
	return fns, classes
}

// entryCalls are the functions the file runs as a program: the calls inside
// `if __name__ == "__main__":`, or every top-level call in a package's `__main__.py`.
func entryCalls(root *sitter.Node, s src, mainModule bool) []string {
	var out []string
	collect := func(node *sitter.Node) {
		syntax.Walk(node, func(n *sitter.Node) bool {
			if n.Kind() == "call" {
				if f := syntax.Field(n, "function"); f != nil && f.Kind() == "identifier" {
					out = append(out, s.text(f))
				}
			}
			return true
		})
	}
	for _, st := range syntax.NamedChildren(root) {
		guard := false
		if st.Kind() == "if_statement" {
			if c := syntax.Field(st, "condition"); c != nil {
				t := strings.ReplaceAll(strings.ReplaceAll(s.text(c), " ", ""), "'", "\"")
				guard = t == `__name__=="__main__"` || t == `"__main__"==__name__`
			}
		}
		if guard {
			if body := syntax.Field(st, "consequence"); body != nil {
				collect(body)
			}
		} else if mainModule && st.Kind() == "expression_statement" {
			collect(st)
		}
	}
	return out
}

// dunderAll are the names a module's `__all__` lists, when its top level sets it from string
// literals only: `__all__ = [...]` (with or without a type; the last one wins) and
// `__all__ += [...]`. ok is false when there is no `__all__`, or when it is built or changed any
// other way (`+ other.__all__`, `sorted(...)`, `__all__.extend(...)`, inside an `if` or `try`
// block), so the caller falls back to the names without a leading underscore instead of
// trusting a partial list.
func dunderAll(root *sitter.Node, s src) ([]string, bool) {
	var names []string
	have := false
	for _, st := range syntax.NamedChildren(root) {
		switch st.Kind() {
		case "expression_statement":
		// Their bodies are not the module's top level.
		case "function_definition", "class_definition", "decorated_definition":
			continue
		default:
			// A change inside a block (`if sys.platform == ...: __all__ += [...]`) cannot be
			// followed.
			if mentionsAll(st, s) {
				return nil, false
			}
			continue
		}
		for _, node := range syntax.NamedChildren(st) {
			left := ""
			if l := syntax.Field(node, "left"); l != nil {
				left = s.text(l)
			}
			if (node.Kind() == "assignment" || node.Kind() == "augmented_assignment") && left == "__all__" {
				// `__all__: list[str]` alone declares it without a value.
				right := syntax.Field(node, "right")
				if right == nil {
					continue
				}
				listed, ok := stringLiterals(right, s)
				if !ok {
					return nil, false
				}
				op := syntax.Field(node, "operator")
				switch {
				case op == nil:
					names, have = listed, true
				case s.text(op) == "+=":
					names, have = append(names, listed...), true
				default:
					return nil, false
				}
				continue
			}
			if mentionsAll(node, s) {
				return nil, false
			}
		}
	}
	return names, have
}

func plainStringLiteral(item *sitter.Node, s src) (string, bool) {
	// Adjacent literals (`'keep' '_me'`) are one string.
	if item.Kind() == "concatenated_string" {
		var all strings.Builder
		for _, part := range syntax.NamedChildren(item) {
			if part.Kind() == "comment" {
				continue
			}
			v, ok := plainStringLiteral(part, s)
			if !ok {
				return "", false
			}
			all.WriteString(v)
		}
		return all.String(), true
	}
	if item.Kind() != "string" {
		return "", false
	}
	var content strings.Builder
	for _, part := range syntax.NamedChildren(item) {
		switch part.Kind() {
		case "string_start":
			// Bytes are not names.
			if strings.ContainsAny(s.text(part), "bB") {
				return "", false
			}
		case "string_end":
		case "string_content":
			// Escape sequences and f-string interpolations would need evaluation.
			if part.NamedChildCount() > 0 {
				return "", false
			}
			content.WriteString(s.text(part))
		default:
			return "", false
		}
	}
	return content.String(), true
}

// stringLiterals are the values of a list or tuple made only of plain string literals
// (comments allowed).
func stringLiterals(node *sitter.Node, s src) ([]string, bool) {
	switch node.Kind() {
	case "list", "tuple", "expression_list":
	default:
		return nil, false
	}
	out := []string{}
	for _, item := range syntax.NamedChildren(node) {
		switch item.Kind() {
		case "comment":
		case "string", "concatenated_string":
			v, ok := plainStringLiteral(item, s)
			if !ok {
				return nil, false
			}
			out = append(out, v)
		default:
			return nil, false
		}
	}
	return out, true
}

// mentionsAll reports whether the module's own `__all__` appears inside node; `other.__all__`
// and a keyword argument named `__all__` do not count. Below 256 levels the answer is "yes": a
// tree that deep cannot be read to the end, and the caller then falls back to the names without
// an underscore.
func mentionsAll(node *sitter.Node, s src) bool {
	v, deep := mentionsAllAt(node, s, 0)
	return deep || v
}

// mentionsAllAt returns whether `__all__` appears and whether the tree was too deep to be read
// to the end.
func mentionsAllAt(node *sitter.Node, s src, depth int) (found, tooDeep bool) {
	if depth >= 256 {
		return false, true
	}
	switch node.Kind() {
	case "identifier":
		return s.text(node) == "__all__", false
	case "attribute":
		if o := syntax.Field(node, "object"); o != nil {
			return mentionsAllAt(o, s, depth+1)
		}
		return false, false
	case "keyword_argument":
		if v := syntax.Field(node, "value"); v != nil {
			return mentionsAllAt(v, s, depth+1)
		}
		return false, false
	}
	deep := false
	for _, c := range syntax.NamedChildren(node) {
		f, d := mentionsAllAt(c, s, depth+1)
		if f {
			return true, false
		}
		deep = deep || d
	}
	return false, deep
}

func unwrapDecorated(node *sitter.Node, s src) ([]string, *sitter.Node) {
	if node.Kind() != "decorated_definition" {
		return nil, node
	}
	var decorators []string
	for _, n := range syntax.NamedChildren(node) {
		if n.Kind() != "decorator" {
			continue
		}
		t := strings.TrimSpace(strings.TrimPrefix(s.text(n), "@"))
		if i := strings.Index(t, "("); i >= 0 {
			t = t[:i]
		}
		decorators = append(decorators, t)
	}
	def := syntax.Field(node, "definition")
	if def == nil {
		def = node
	}
	return decorators, def
}

func isNumber(n *sitter.Node) bool { return n.Kind() == "integer" || n.Kind() == "float" }

// inferNumbers types unannotated parameters the body uses as numbers (`r - g`, `x * 0.5`,
// `max(r, g)`, `x < 1`) as `number`: generated inputs then fit what the code expects. `int(s)`,
// `float(s)` and `s * n` also take strings, so they say nothing: a parameter typed `number` is
// never recorded with a string.
func inferNumbers(params []core.Param, body *sitter.Node, s src) {
	var unknown []string
	for _, p := range params {
		if p.TSType == "unknown" && p.Default == "" {
			unknown = append(unknown, p.Name)
		}
	}
	if len(unknown) == 0 {
		return
	}
	var numeric []string
	syntax.Walk(body, func(n *sitter.Node) bool {
		var operands []*sitter.Node
		switch n.Kind() {
		case "binary_operator":
			op := ""
			if o := syntax.Field(n, "operator"); o != nil {
				op = s.text(o)
			}
			l, r := syntax.Field(n, "left"), syntax.Field(n, "right")
			if l == nil || r == nil {
				return true
			}
			switch {
			case op == "-" || op == "/" || op == "//" || op == "**":
			// `s * n` repeats a string: only a float literal says the other side is a number.
			case op == "*" && (l.Kind() == "float" || r.Kind() == "float"):
			case op == "+" && (isNumber(l) || isNumber(r)):
			case op == "%" && isNumber(l):
			default:
				return true
			}
			operands = []*sitter.Node{l, r}
		case "comparison_operator":
			parts := syntax.NamedChildren(n)
			any := false
			for _, p := range parts {
				any = any || isNumber(p)
			}
			if !any {
				return true
			}
			operands = parts
		case "call":
			f := s.text(syntax.Field(n, "function"))
			switch f {
			case "min", "max", "abs", "round", "divmod":
			default:
				if !strings.HasPrefix(f, "math.") {
					return true
				}
			}
			if a := syntax.Field(n, "arguments"); a != nil {
				operands = syntax.NamedChildren(a)
			}
		default:
			return true
		}
		for _, o := range operands {
			if o.Kind() == "identifier" {
				name := s.text(o)
				if contains(unknown, name) && !contains(numeric, name) {
					numeric = append(numeric, name)
				}
			}
		}
		return true
	})
	for i := range params {
		if contains(numeric, params[i].Name) {
			params[i].TSType = "number"
		}
	}
}

func function(path string, node *sitter.Node, s src, decorators []string, method bool, modB importedBindings, containers map[string]bool, aliases map[string]pyAlias) (lang.Fn, bool) {
	nameNode := syntax.Field(node, "name")
	paramsNode := syntax.Field(node, "parameters")
	if nameNode == nil || paramsNode == nil {
		return lang.Fn{}, false
	}
	name := s.text(nameNode)
	params, blocker := parameters(paramsNode, s, method, aliases)
	body := syntax.Field(node, "body")
	if body != nil {
		inferNumbers(params, body, s)
	}
	generator := false
	if body != nil {
		syntax.Walk(body, func(n *sitter.Node) bool {
			if n.Kind() == "yield" {
				generator = true
			}
			return true
		})
	}
	// An untyped parameter that the body calls is a callable: it cannot cross a bridge.
	if body != nil {
		names := paramNames(params)
		syntax.Walk(body, func(n *sitter.Node) bool {
			if n.Kind() == "call" && blocker == "" {
				if f := syntax.Field(n, "function"); f != nil && f.Kind() == "identifier" && contains(names, s.text(f)) {
					blocker = fmt.Sprintf("calls its parameter `%s`: a callable", s.text(f))
				}
			}
			return true
		})
	}
	for _, d := range decorators {
		if !safeDecorators[d] {
			if blocker == "" {
				blocker = fmt.Sprintf("decorated with `@%s`", d)
			}
			break
		}
	}
	if blocker == "" && !method && strings.HasPrefix(s.text(node), "async") {
		blocker = asyncReason
	}
	if blocker == "" && body != nil {
		if r := returnsClosure(body, s); r != "" {
			blocker = r
		}
	}
	returns := "unknown"
	if rt := syntax.Field(node, "return_type"); rt != nil {
		var aliasBlocker string
		returns, aliasBlocker = resolveHintWithAliases(s.text(rt), aliases)
		if blocker == "" && aliasBlocker != "" {
			blocker = aliasBlocker
		}
	}
	// The annotation says `None`, or there is none and the body never returns a value.
	if !generator && returns == "unknown" && body != nil && !hasValueReturn(s.text(body)) {
		returns = "undefined"
	}
	fnText := s.text(node)
	if blocker == "" {
		names := paramNames(params)
		// A method's effects stay unseen (the calls after it show the instance, not the
		// arguments); a top-level function's are recorded.
		blocker = reasonWith(names, fnText, !method, true)
	}
	if blocker == "" {
		blocker = importedEffectReason(node, s, modB, params)
	}
	if blocker == "" {
		blocker = moduleContainerWriteReason(node, s, containers)
	}
	var mutates []string
	prints := false
	if !method {
		mutates, prints = observedEffects(params, fnText)
	}
	return lang.Fn{
		Export: core.Export{
			Name: name, File: path, Line: syntax.Line(node), Params: params, Returns: returns,
			IsAsync: strings.HasPrefix(fnText, "async"), IsGenerator: generator,
			TypeParams: []string{}, Mutates: mutates, Prints: prints,
		},
		Blocker: blocker,
	}, true
}

// asyncReason is why an `async def` stays in Python: calling it returns a coroutine, an object
// of Python's event loop that no port can return.
const asyncReason = "async: calling it returns a coroutine, which no port can return"

// returnsClosure is why a function that returns a `lambda` or one of its own inner functions
// stays in Python: the value is a closure over Python state, and a port that returns anything
// else (a constant, nothing) would still pass a comparison of plain values. "" when it returns
// none. Returns inside the inner functions themselves are theirs, not this function's.
func returnsClosure(body *sitter.Node, s src) string {
	inner := map[string]bool{}
	syntax.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() == "function_definition" {
			if nm := syntax.Field(n, "name"); nm != nil {
				inner[s.text(nm)] = true
			}
			return false
		}
		return true
	})
	why := ""
	syntax.Walk(body, func(n *sitter.Node) bool {
		if why != "" {
			return false
		}
		switch n.Kind() {
		case "function_definition", "lambda", "class_definition":
			return false
		case "return_statement":
			for _, v := range syntax.NamedChildren(n) {
				vals := []*sitter.Node{v}
				if v.Kind() == "expression_list" || v.Kind() == "tuple" || v.Kind() == "parenthesized_expression" {
					vals = syntax.NamedChildren(v)
				}
				for _, x := range vals {
					switch {
					case x.Kind() == "lambda":
						why = "returns a `lambda`: a function, which cannot cross the bridge"
					case x.Kind() == "identifier" && inner[s.text(x)]:
						why = fmt.Sprintf("returns its inner function `%s`: a function, which cannot cross the bridge", s.text(x))
					}
				}
			}
			return false
		}
		return true
	})
	return why
}

func paramNames(params []core.Param) []string {
	out := make([]string, len(params))
	for i, p := range params {
		out[i] = p.Name
	}
	return out
}

// observedEffects are the effects `record` sees in a top-level function: what it changes in
// place and whether it prints. Only parameters that can change in place count (a string or a
// number cannot).
func observedEffects(params []core.Param, code string) ([]string, bool) {
	var names []string
	for _, p := range params {
		switch p.TSType {
		case "string", "number", "boolean", "bigint":
			continue
		}
		names = append(names, p.Name)
	}
	o := observed(names, code)
	return o.Mutates, o.Prints
}

// defaultLiteralType infers the dialect type of an unannotated default value expression,
// including signed numeric literals (`-1`, `-0.5`, `+2`) while keeping imaginary and non-finite
// floats as `unknown`.
func defaultLiteralType(value *sitter.Node, s src) string {
	if value == nil {
		return "unknown"
	}
	literal := value
	if value.Kind() == "unary_operator" {
		op := syntax.Field(value, "operator")
		arg := syntax.Field(value, "argument")
		if op == nil || arg == nil {
			return "unknown"
		}
		if o := s.text(op); (o != "-" && o != "+") || (arg.Kind() != "integer" && arg.Kind() != "float") {
			return "unknown"
		}
		literal = arg
	}
	litText := s.text(literal)
	switch literal.Kind() {
	case "integer":
		if strings.HasSuffix(litText, "j") || strings.HasSuffix(litText, "J") {
			return "unknown"
		}
		return "int"
	case "float":
		if strings.HasSuffix(litText, "j") || strings.HasSuffix(litText, "J") {
			return "unknown"
		}
		f, err := strconv.ParseFloat(strings.ReplaceAll(litText, "_", ""), 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return "unknown"
		}
		return "number"
	case "string":
		return "string"
	case "true", "false":
		return "boolean"
	}
	return "unknown"
}

// parameters are a function's parameters in the type dialect, and a reason when the signature
// cannot cross a bridge.
func parameters(node *sitter.Node, s src, method bool, aliases map[string]pyAlias) ([]core.Param, string) {
	params := []core.Param{}
	blocker := ""
	keywordOnly := false
	for i, p := range syntax.NamedChildren(node) {
		var param core.Param
		switch p.Kind() {
		case "identifier":
			param = core.Param{Name: s.text(p), TSType: "unknown"}
		case "typed_parameter":
			var inner *sitter.Node
			if cs := syntax.NamedChildren(p); len(cs) > 0 {
				inner = cs[0]
			}
			ty := "unknown"
			if t := syntax.Field(p, "type"); t != nil {
				var aliasBlocker string
				ty, aliasBlocker = resolveHintWithAliases(s.text(t), aliases)
				if blocker == "" && aliasBlocker != "" {
					blocker = aliasBlocker
				}
			}
			if inner != nil && inner.Kind() == "list_splat_pattern" {
				blocker = "takes `*args`"
				continue
			}
			if inner != nil && inner.Kind() == "dictionary_splat_pattern" {
				blocker = "takes `**kwargs`"
				continue
			}
			param = core.Param{Name: s.text(inner), TSType: ty}
		case "default_parameter", "typed_default_parameter":
			value := syntax.Field(p, "value")
			def := ""
			if value != nil {
				def = s.text(value)
			}
			var ty string
			if t := syntax.Field(p, "type"); t != nil {
				var aliasBlocker string
				ty, aliasBlocker = resolveHintWithAliases(s.text(t), aliases)
				if blocker == "" && aliasBlocker != "" {
					blocker = aliasBlocker
				}
			} else {
				ty = defaultLiteralType(value, s)
			}
			param = core.Param{Name: s.text(syntax.Field(p, "name")), TSType: ty, Optional: true, Default: def}
		case "list_splat_pattern":
			blocker = "takes `*args`"
			continue
		case "dictionary_splat_pattern":
			blocker = "takes `**kwargs`"
			continue
		case "keyword_separator":
			keywordOnly = true
			continue
		case "positional_separator":
			for k := range params {
				params[k].PositionalOnly = true
			}
			continue
		default:
			continue
		}
		if method && i == 0 && (param.Name == "self" || param.Name == "cls") {
			continue
		}
		param.KeywordOnly = keywordOnly
		params = append(params, param)
	}
	return params, blocker
}

// class reads one class: its constructor and public methods, and why it stays in Python when it
// does. returned and inReturn are the classes and aliases a method's return hint is read with, as a
// function's is.
func class(path string, node *sitter.Node, s src, decorators []string, modB importedBindings, containers map[string]bool, aliases map[string]pyAlias, returned map[string]bool, inReturn map[string]pyAlias) (lang.Class, bool) {
	nameNode, bodyNode := syntax.Field(node, "name"), syntax.Field(node, "body")
	if nameNode == nil || bodyNode == nil {
		return lang.Class{}, false
	}
	name := s.text(nameNode)
	var blockers []string
	if bases := syntax.Field(node, "superclasses"); bases != nil {
		var list []string
		for _, b := range syntax.NamedChildren(bases) {
			if t := s.text(b); t != "object" {
				list = append(list, t)
			}
		}
		if len(list) > 0 {
			blockers = append(blockers, "inherits from "+strings.Join(list, ", "))
		}
	}
	if len(decorators) > 0 {
		blockers = append(blockers, fmt.Sprintf("decorated with `@%s`", decorators[0]))
	}
	if _, nested, _ := instanceClasses(bodyNode, s); len(nested) > 0 {
		maps.Copy(nested, returned)
		returned = nested
	}
	constructor := []core.Param{}
	var methods []lang.Fn
	// The public attributes the methods set, each with the method the reason names.
	setBy := map[string]string{}
	for _, item := range syntax.NamedChildren(bodyNode) {
		decos, def := unwrapDecorated(item, s)
		switch def.Kind() {
		case "function_definition":
			methodName := s.text(syntax.Field(def, "name"))
			if body := syntax.Field(def, "body"); body != nil {
				for _, w := range publicAttributeWrites(body, s) {
					if w.name == "" {
						blockers = append(blockers, fmt.Sprintf("`%s` writes attributes through `%s`", methodName, w.through))
					} else if _, ok := setBy[w.name]; !ok || methodName == "__init__" {
						setBy[w.name] = methodName
					}
				}
			}
			switch {
			case methodName == "__init__":
				pn := syntax.Field(def, "parameters")
				if pn == nil {
					return lang.Class{}, false
				}
				params, blocker := parameters(pn, s, true, aliases)
				constructor = params
				if blocker != "" {
					blockers = append(blockers, blocker)
				}
				// `record` passes a class's arguments by position, so every scenario would be a TypeError.
				if p := keywordOnlyParam(params); p != "" {
					blockers = append(blockers, fmt.Sprintf("constructor takes a keyword-only parameter `%s`", p))
				}
			case strings.HasPrefix(methodName, "__") && strings.HasSuffix(methodName, "__"):
				blockers = append(blockers, fmt.Sprintf("special method `%s`", methodName))
			case strings.HasPrefix(methodName, "_"):
			case len(decos) > 0:
				blockers = append(blockers, fmt.Sprintf("`@%s` method `%s`", decos[0], methodName))
			default:
				f, ok := function(path, def, s, nil, true, modB, containers, aliases)
				if !ok {
					continue
				}
				if f.IsAsync || f.IsGenerator {
					blockers = append(blockers, fmt.Sprintf("async or generator method `%s`", f.Name))
				}
				if slices.ContainsFunc(lang.Words(f.Returns), func(w string) bool { return w == name || w == "Self" }) {
					blockers = append(blockers, fmt.Sprintf("method `%s` returns an instance", f.Name))
				} else if c := returnedClass(def, s, returned, inReturn); c != "" {
					blockers = append(blockers, fmt.Sprintf("method `%s` returns an instance of `%s`, which would cross as plain data, not as the class", f.Name, c))
				}
				if p := keywordOnlyParam(f.Params); p != "" && f.Blocker == "" {
					f.Blocker = fmt.Sprintf("takes a keyword-only parameter `%s`", p)
				}
				methods = append(methods, f)
			}
		case "expression_statement":
			for _, n := range syntax.NamedChildren(def) {
				if n.Kind() != "assignment" {
					continue
				}
				if l := syntax.Field(n, "left"); l != nil {
					if attr := s.text(l); !strings.HasPrefix(attr, "_") {
						blockers = append(blockers, fmt.Sprintf("public class attribute `%s`", attr))
					}
				}
				break
			}
		}
	}
	for attr, method := range setBy {
		b := fmt.Sprintf("public attribute `%s`", attr)
		if method != "__init__" {
			b += fmt.Sprintf(" set by `%s`", method)
		}
		blockers = append(blockers, b)
	}
	sort.Strings(blockers)
	blockers = dedup(blockers)
	c := lang.Class{Class: core.Class{
		Name: name, File: path, Line: syntax.Line(node), Constructor: constructor,
		Methods: make([]core.Export, 0, len(methods)),
	}}
	for _, m := range methods {
		c.Methods = append(c.Methods, m.Export)
	}
	switch {
	case len(blockers) > 0:
		b := strings.Join(blockers, ", ")
		c.Blocker = &b
	default:
		// core.Class.Methods carries no per-method blocker, so the reason the first method that
		// cannot cross gives is folded into the class's own, as `bridge` words it.
		for _, m := range methods {
			m := m
			if r := lang.SignatureReason(&m, nil); r != "" {
				b := fmt.Sprintf("`%s`: %s", m.Name, r)
				c.Blocker = &b
				break
			}
		}
	}
	return c, true
}

// keywordOnlyParam is the first keyword-only parameter of params, or "".
func keywordOnlyParam(params []core.Param) string {
	for _, p := range params {
		if p.KeywordOnly {
			return p.Name
		}
	}
	return ""
}

func isAlnum(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127
}

func dedup(s []string) []string {
	var out []string
	for i, x := range s {
		if i == 0 || x != s[i-1] {
			out = append(out, x)
		}
	}
	return out
}
