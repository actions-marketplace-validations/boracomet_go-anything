package python

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// readByName lists `(module, member)` pairs bound by `from module import *` that read the
// environment, machine, clock or randomness.
var readByName = [][2]string{
	{"os", "environ"},
	{"os", "getenv"},
	{"os", "getcwd"},
	{"os", "getcwdb"},
	{"os", "getpid"},
	{"os", "getppid"},
	{"os", "getlogin"},
	{"os", "getuid"},
	{"os", "geteuid"},
	{"os", "getgid"},
	{"os", "getegid"},
	{"os", "getgroups"},
	{"os", "uname"},
	{"os", "cpu_count"},
	{"os", "get_terminal_size"},
	{"os", "getloadavg"},
	{"os", "times"},
	{"os", "urandom"},
	{"os.path", "expanduser"},
	{"os.path", "expandvars"},
	{"os.path", "abspath"},
	{"os.path", "realpath"},
	{"pathlib", "Path"},
	{"socket", "gethostname"},
	{"getpass", "getuser"},
	{"tempfile", "gettempdir"},
	{"tempfile", "mkstemp"},
	{"tempfile", "mkdtemp"},
	{"multiprocessing", "cpu_count"},
	{"platform", "node"},
	{"platform", "uname"},
	{"platform", "system"},
	{"platform", "machine"},
	{"platform", "processor"},
	{"platform", "release"},
	{"platform", "version"},
	{"platform", "platform"},
	{"platform", "architecture"},
	{"platform", "python_version"},
	{"platform", "python_version_tuple"},
	{"platform", "python_implementation"},
	{"platform", "libc_ver"},
	{"platform", "mac_ver"},
	{"platform", "win32_ver"},
	{"platform", "freedesktop_os_release"},
	{"locale", "getlocale"},
	{"locale", "getpreferredencoding"},
	{"locale", "getencoding"},
	{"locale", "getdefaultlocale"},
	{"locale", "localeconv"},
	{"locale", "nl_langinfo"},
	{"datetime", "datetime"},
	{"datetime", "date"},
	{"time", "time"},
	{"time", "time_ns"},
	{"time", "monotonic"},
	{"time", "monotonic_ns"},
	{"time", "perf_counter"},
	{"time", "perf_counter_ns"},
	{"time", "process_time"},
	{"time", "process_time_ns"},
	{"time", "thread_time"},
	{"time", "thread_time_ns"},
	{"time", "clock_gettime"},
	{"time", "clock_gettime_ns"},
	{"time", "localtime"},
	{"time", "gmtime"},
	{"time", "strftime"},
	{"time", "ctime"},
	{"time", "asctime"},
	{"time", "tzname"},
	{"time", "timezone"},
	{"time", "altzone"},
	{"time", "daylight"},
	{"shutil", "get_terminal_size"},
	{"shutil", "disk_usage"},
	{"shutil", "which"},
	{"sys", "argv"},
	{"sys", "orig_argv"},
	{"sys", "executable"},
}

// readAsValue are module attributes that read process/machine state whenever referenced as values.
var readAsValue = setOf(
	"os.environ",
	"sys.argv",
	"sys.orig_argv",
	"sys.executable",
	"time.tzname",
	"time.timezone",
	"time.altzone",
	"time.daylight",
)

// importedBindings maps a local identifier to the possible qualified module/member targets it
// currently refers to (usually one; multiple when conditionally bound).
type importedBindings map[string][]string

func (b importedBindings) clone() importedBindings {
	out := make(importedBindings, len(b))
	for k, v := range b {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func (b importedBindings) set(name, target string, conditional bool) {
	if !conditional {
		b[name] = []string{target}
		return
	}
	for _, x := range b[name] {
		if x == target {
			return
		}
	}
	b[name] = append(b[name], target)
	sort.Strings(b[name])
}

func (b importedBindings) setAll(name string, targets []string, conditional bool) {
	if len(targets) == 0 {
		if !conditional {
			delete(b, name)
		}
		return
	}
	if !conditional {
		cp := append([]string(nil), targets...)
		sort.Strings(cp)
		b[name] = dedup(cp)
		return
	}
	merged := append(append([]string(nil), b[name]...), targets...)
	sort.Strings(merged)
	b[name] = dedup(merged)
}

func (b importedBindings) resolve(name string) []string {
	first, rest, hasDot := strings.Cut(name, ".")
	targets, ok := b[first]
	if !ok {
		if requiresImport(name) {
			return nil
		}
		return []string{name}
	}
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		if hasDot {
			out = append(out, t+"."+rest)
		} else {
			out = append(out, t)
		}
	}
	return out
}

func unwrapParens(n *sitter.Node) *sitter.Node {
	for n != nil && n.Kind() == "parenthesized_expression" {
		var inner *sitter.Node
		count := 0
		for _, c := range syntax.NamedChildren(n) {
			if !c.IsExtra() {
				inner = c
				count++
			}
		}
		if count != 1 {
			break
		}
		n = inner
	}
	return n
}

// dottedReference extracts a dotted name from an identifier or attribute chain, stripping
// parentheses and whitespace (`(os.getenv)` and `os . getenv` both become `os.getenv`).
func dottedReference(n *sitter.Node, s src) (string, bool) {
	n = unwrapParens(n)
	if n == nil {
		return "", false
	}
	var parts []string
	for {
		switch n.Kind() {
		case "identifier":
			parts = append(parts, s.text(n))
			for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
				parts[i], parts[j] = parts[j], parts[i]
			}
			return strings.Join(parts, "."), true
		case "attribute":
			attr := syntax.Field(n, "attribute")
			obj := syntax.Field(n, "object")
			if attr == nil || obj == nil {
				return "", false
			}
			parts = append(parts, s.text(attr))
			n = unwrapParens(obj)
		default:
			return "", false
		}
	}
}

func applyImportStmt(node *sitter.Node, s src, b importedBindings, conditional bool) {
	switch node.Kind() {
	case "import_statement":
		for _, child := range syntax.NamedChildren(node) {
			switch child.Kind() {
			case "aliased_import":
				name, alias := syntax.Field(child, "name"), syntax.Field(child, "alias")
				if name != nil && alias != nil {
					b.set(s.text(alias), s.text(name), conditional)
				}
			case "dotted_name", "identifier":
				name := strings.TrimSpace(s.text(child))
				first, _, _ := strings.Cut(name, ".")
				first = strings.TrimSpace(first)
				if first != "" {
					b.set(first, first, conditional)
				}
			}
		}
	case "import_from_statement":
		mod := syntax.Field(node, "module_name")
		if mod == nil {
			return
		}
		m := s.text(mod)
		if strings.HasPrefix(m, ".") {
			return
		}
		if hasKind(syntax.NamedChildren(node), "wildcard_import") {
			for _, pair := range readByName {
				if pair[0] == m {
					b.set(pair[1], m+"."+pair[1], conditional)
				}
			}
		}
		for _, name := range syntax.FieldChildren(node, "name") {
			orig, local := name, name
			if name.Kind() == "aliased_import" {
				orig, local = syntax.Field(name, "name"), syntax.Field(name, "alias")
			}
			if orig != nil && local != nil {
				b.set(s.text(local), m+"."+s.text(orig), conditional)
			}
		}
	}
}

func applyAssignmentBinding(node *sitter.Node, s src, b importedBindings, conditional bool) {
	left, right := syntax.Field(node, "left"), syntax.Field(node, "right")
	if left == nil || right == nil {
		return
	}
	left = unwrapParens(left)
	if left.Kind() != "identifier" {
		return
	}
	lhs := s.text(left)
	if ref, ok := dottedReference(right, s); ok {
		first, _, _ := strings.Cut(ref, ".")
		if _, bound := b[first]; bound {
			b.setAll(lhs, b.resolve(ref), conditional)
			return
		}
	}
	if !conditional {
		delete(b, lhs)
	}
}

// moduleBindings replays top-level imports and name-copy assignments in source order so that a
// later `import datetime` replaces an earlier `import time as datetime` and `p = os` copies `os`.
func moduleBindings(root *sitter.Node, s src) importedBindings {
	b := importedBindings{}
	walkBindingStmts(root, s, b, false, nil)
	return b
}

func walkBindingStmts(node *sitter.Node, s src, b importedBindings, conditional bool, visit func(n *sitter.Node, resolved []string)) {
	for _, child := range syntax.NamedChildren(node) {
		walkBindingNode(child, s, b, conditional, visit)
	}
}

func isValueUsePosition(node *sitter.Node) bool {
	p := node.Parent()
	if p == nil {
		return true
	}
	switch p.Kind() {
	case "dotted_name", "aliased_import", "keyword_pattern":
		return false
	case "attribute":
		if syntax.Field(p, "attribute") == node {
			return false
		}
	case "keyword_argument":
		if syntax.Field(p, "name") == node {
			return false
		}
	}
	return true
}

func walkBindingNode(node *sitter.Node, s src, b importedBindings, conditional bool, visit func(n *sitter.Node, resolved []string)) {
	if node == nil {
		return
	}
	switch node.Kind() {
	case "import_statement", "import_from_statement":
		applyImportStmt(node, s, b, conditional)
		return
	case "assignment":
		if right := syntax.Field(node, "right"); right != nil {
			walkBindingNode(right, s, b, conditional, visit)
		}
		applyAssignmentBinding(node, s, b, conditional)
		return
	case "function_definition":
		// Evaluate defaults under the enclosing bindings, then bind the function name (shadowing
		// any same-named import). Bodies are walked separately with final bindings when scanning.
		if params := syntax.Field(node, "parameters"); params != nil {
			for _, p := range syntax.NamedChildren(params) {
				if val := syntax.Field(p, "value"); val != nil {
					walkBindingNode(val, s, b, conditional, visit)
				}
			}
		}
		if nm := syntax.Field(node, "name"); nm != nil && !conditional {
			delete(b, s.text(nm))
		}
		return
	case "class_definition":
		if bases := syntax.Field(node, "superclasses"); bases != nil {
			walkBindingNode(bases, s, b, conditional, visit)
		}
		if nm := syntax.Field(node, "name"); nm != nil && !conditional {
			delete(b, s.text(nm))
		}
		return
	case "decorated_definition":
		for _, c := range syntax.NamedChildren(node) {
			if c.Kind() == "decorator" {
				walkBindingNode(c, s, b, conditional, visit)
			}
		}
		if def := syntax.Field(node, "definition"); def != nil {
			walkBindingNode(def, s, b, conditional, visit)
		}
		return
	case "if_statement", "try_statement", "for_statement", "while_statement", "with_statement", "match_statement":
		walkBindingStmts(node, s, b, true, visit)
		return
	case "call":
		if visit != nil {
			if fn := syntax.Field(node, "function"); fn != nil {
				if ref, ok := dottedReference(fn, s); ok {
					if res := b.resolve(ref); len(res) > 0 {
						visit(node, res)
					}
				}
			}
		}
		if args := syntax.Field(node, "arguments"); args != nil {
			walkBindingStmts(args, s, b, conditional, visit)
		}
		if fn := syntax.Field(node, "function"); fn != nil {
			if _, ok := dottedReference(fn, s); !ok {
				walkBindingNode(fn, s, b, conditional, visit)
			}
		}
		return
	case "attribute", "identifier":
		if visit != nil && isValueUsePosition(node) {
			if ref, ok := dottedReference(node, s); ok {
				var vals []string
				for _, r := range b.resolve(ref) {
					if readAsValue[r] {
						vals = append(vals, r)
					}
				}
				if len(vals) > 0 {
					visit(node, vals)
				}
			}
		}
		if node.Kind() == "attribute" {
			if obj := syntax.Field(node, "object"); obj != nil {
				walkBindingNode(obj, s, b, conditional, visit)
			}
		}
		return
	}
	walkBindingStmts(node, s, b, conditional, visit)
}

// walkFunctionUses walks a function body (including nested functions/lambdas) under a copy of
// moduleBindings with the function's own parameters removed, calling visit for every resolved
// call and READ_AS_VALUE reference.
func walkFunctionUses(fnNode *sitter.Node, s src, modBindings importedBindings, visit func(n *sitter.Node, resolved []string)) {
	b := modBindings.clone()
	if params := syntax.Field(fnNode, "parameters"); params != nil {
		for _, p := range syntax.NamedChildren(params) {
			nameNode := syntax.Field(p, "name")
			if nameNode == nil {
				if cs := syntax.NamedChildren(p); len(cs) > 0 {
					nameNode = cs[0]
				} else {
					nameNode = p
				}
			}
			if nameNode != nil {
				delete(b, s.text(nameNode))
			}
		}
	}
	body := syntax.Field(fnNode, "body")
	if body == nil {
		return
	}
	var walkBody func(n *sitter.Node, cur importedBindings, cond bool)
	walkBody = func(n *sitter.Node, cur importedBindings, cond bool) {
		for _, child := range syntax.NamedChildren(n) {
			switch child.Kind() {
			case "function_definition":
				if params := syntax.Field(child, "parameters"); params != nil {
					for _, p := range syntax.NamedChildren(params) {
						if val := syntax.Field(p, "value"); val != nil {
							walkBindingNode(val, s, cur, cond, visit)
						}
					}
				}
				walkFunctionUses(child, s, cur, visit)
				if nm := syntax.Field(child, "name"); nm != nil && !cond {
					delete(cur, s.text(nm))
				}
			case "lambda":
				sub := cur.clone()
				if params := syntax.Field(child, "parameters"); params != nil {
					for _, p := range syntax.NamedChildren(params) {
						if nm := syntax.Field(p, "name"); nm != nil {
							delete(sub, s.text(nm))
						} else if p.Kind() == "identifier" {
							delete(sub, s.text(p))
						}
					}
				}
				if lb := syntax.Field(child, "body"); lb != nil {
					walkBindingNode(lb, s, sub, cond, visit)
				}
			default:
				walkBindingNode(child, s, cur, cond, visit)
			}
		}
	}
	walkBody(body, b, false)
}

// importedEffectReason checks a function body using execution-order bindings for environment/machine
// reads (including locale, platform, shutil, pathlib, time.tzname, sys.argv, etc.) and, when
// the function takes no parameters, clock/random reads (including resolved aliases).
func importedEffectReason(fnNode *sitter.Node, s src, modBindings importedBindings, params []core.Param) string {
	reason := ""
	walkFunctionUses(fnNode, s, modBindings, func(n *sitter.Node, resolved []string) {
		if reason != "" {
			return
		}
		for _, r := range resolved {
			if n.Kind() != "call" {
				if readAsValue[r] {
					reason = fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", r)
					return
				}
				continue
			}
			if pythonEnvCall(r) {
				reason = fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", r)
				return
			}
			if len(params) == 0 && pythonClockRead(r) {
				reason = fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", r)
				return
			}
		}
	})
	return reason
}

// ---- Direct writes to module mutable containers (#2375) -------------------------------------

var containerMutators = setOf(
	"append", "extend", "insert", "clear", "remove", "pop", "popitem",
	"reverse", "sort", "update", "setdefault", "add", "discard",
	"difference_update", "intersection_update", "symmetric_difference_update",
	"__setitem__", "__delitem__",
)

func atModuleLevel(node, root *sitter.Node) bool {
	for p := node.Parent(); p != nil && p != root; p = p.Parent() {
		switch p.Kind() {
		case "function_definition", "class_definition", "lambda":
			return false
		}
	}
	return true
}

func mutableInitializer(val *sitter.Node, s src) bool {
	if val == nil {
		return false
	}
	orig := unwrapParens(val)
	stack := []*sitter.Node{orig}
	for len(stack) > 0 {
		n := unwrapParens(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		if n == nil {
			continue
		}
		switch n.Kind() {
		case "list", "list_comprehension":
			return true
		case "dictionary", "set", "dictionary_comprehension", "set_comprehension":
			if n == orig {
				return true
			}
		case "call":
			if f := syntax.Field(n, "function"); f != nil {
				name := s.text(f)
				if name == "list" || (n == orig && (name == "dict" || name == "set")) {
					return true
				}
			}
		case "binary_operator":
			if op := syntax.Field(n, "operator"); op != nil && s.text(op) == "*" {
				if l := syntax.Field(n, "left"); l != nil {
					stack = append(stack, l)
				}
				if r := syntax.Field(n, "right"); r != nil {
					stack = append(stack, r)
				}
			}
		}
	}
	return false
}

// moduleContainerNames collects top-level module bindings initialized with a mutable dict, list,
// or set.
func moduleContainerNames(root *sitter.Node, s src) map[string]bool {
	out := map[string]bool{}
	syntax.Walk(root, func(node *sitter.Node) bool {
		if node.Kind() != "assignment" || !atModuleLevel(node, root) {
			return true
		}
		left, right := syntax.Field(node, "left"), syntax.Field(node, "right")
		if left == nil || right == nil {
			return true
		}
		right = unwrapParens(right)
		for right != nil && right.Kind() == "assignment" {
			right = unwrapParens(syntax.Field(right, "right"))
		}
		type pair struct{ t, v *sitter.Node }
		pairs := []pair{{left, right}}
		for len(pairs) > 0 {
			cur := pairs[len(pairs)-1]
			pairs = pairs[:len(pairs)-1]
			t, v := unwrapParens(cur.t), unwrapParens(cur.v)
			if t == nil || v == nil {
				continue
			}
			switch t.Kind() {
			case "identifier":
				if mutableInitializer(v, s) {
					out[s.text(t)] = true
				}
			case "tuple_pattern", "list_pattern", "pattern_list":
				if v.Kind() == "tuple" || v.Kind() == "list" || v.Kind() == "expression_list" {
					ls := nonExtraChildren(t)
					rs := nonExtraChildren(v)
					if len(ls) == len(rs) {
						hasSplat := false
						for _, x := range ls {
							if strings.Contains(x.Kind(), "splat") {
								hasSplat = true
							}
						}
						for _, x := range rs {
							if strings.Contains(x.Kind(), "splat") {
								hasSplat = true
							}
						}
						if !hasSplat {
							for i := range ls {
								pairs = append(pairs, pair{ls[i], rs[i]})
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

func nonExtraChildren(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for _, c := range syntax.NamedChildren(n) {
		if !c.IsExtra() {
			out = append(out, c)
		}
	}
	return out
}

// localBindingsInScope returns identifier names bound as parameters or local variables in fnNode
// (excluding names declared `global`).
func localBindingsInScope(fnNode *sitter.Node, s src) map[string]bool {
	locals := map[string]bool{}
	globals := map[string]bool{}
	if params := syntax.Field(fnNode, "parameters"); params != nil {
		for _, p := range syntax.NamedChildren(params) {
			nameNode := syntax.Field(p, "name")
			if nameNode == nil {
				if cs := syntax.NamedChildren(p); len(cs) > 0 {
					nameNode = cs[0]
				} else {
					nameNode = p
				}
			}
			if nameNode != nil && nameNode.Kind() == "identifier" {
				locals[s.text(nameNode)] = true
			}
		}
	}
	body := syntax.Field(fnNode, "body")
	if body == nil {
		return locals
	}
	var collectTarget func(t *sitter.Node)
	collectTarget = func(t *sitter.Node) {
		t = unwrapParens(t)
		if t == nil {
			return
		}
		switch t.Kind() {
		case "identifier":
			locals[s.text(t)] = true
		case "tuple_pattern", "list_pattern", "pattern_list", "list_splat_pattern", "as_pattern_target":
			for _, c := range syntax.NamedChildren(t) {
				collectTarget(c)
			}
		}
	}
	syntax.Walk(body, func(n *sitter.Node) bool {
		if n != body && (n.Kind() == "function_definition" || n.Kind() == "class_definition" || n.Kind() == "lambda") {
			if n.Kind() != "lambda" {
				if nm := syntax.Field(n, "name"); nm != nil {
					locals[s.text(nm)] = true
				}
			}
			return false
		}
		switch n.Kind() {
		case "global_statement":
			for _, c := range syntax.NamedChildren(n) {
				if c.Kind() == "identifier" {
					globals[s.text(c)] = true
				}
			}
		case "assignment":
			if syntax.Field(n, "right") != nil {
				collectTarget(syntax.Field(n, "left"))
			}
		case "for_statement":
			collectTarget(syntax.Field(n, "left"))
		case "with_item":
			collectTarget(syntax.Field(n, "alias"))
		case "as_pattern":
			collectTarget(syntax.Field(n, "alias"))
		case "import_statement", "import_from_statement":
			for _, c := range syntax.NamedChildren(n) {
				if c.Kind() == "aliased_import" {
					if a := syntax.Field(c, "alias"); a != nil {
						locals[s.text(a)] = true
					}
				} else if c.Kind() == "dotted_name" || c.Kind() == "identifier" {
					first, _, _ := strings.Cut(s.text(c), ".")
					locals[first] = true
				}
			}
		}
		return true
	})
	for g := range globals {
		delete(locals, g)
	}
	return locals
}

func isModuleContainerRef(n *sitter.Node, s src, containers, locals map[string]bool) (string, bool) {
	n = unwrapParens(n)
	if n == nil || n.Kind() != "identifier" {
		return "", false
	}
	name := s.text(n)
	if containers[name] && !locals[name] {
		return name, true
	}
	return "", false
}

// containerWriteName returns the module container name mutated by node, or "".
func containerWriteName(node *sitter.Node, s src, containers, locals map[string]bool) string {
	if len(containers) == 0 {
		return ""
	}
	var target *sitter.Node
	switch node.Kind() {
	case "call":
		fn := unwrapParens(syntax.Field(node, "function"))
		if fn == nil || fn.Kind() != "attribute" {
			return ""
		}
		attr := syntax.Field(fn, "attribute")
		obj := syntax.Field(fn, "object")
		if attr == nil || obj == nil || !containerMutators[s.text(attr)] {
			return ""
		}
		if name, ok := isModuleContainerRef(obj, s, containers, locals); ok {
			return name
		}
		return ""
	case "assignment", "augmented_assignment":
		if syntax.Field(node, "right") == nil {
			return ""
		}
		target = syntax.Field(node, "left")
	case "for_statement", "for_in_clause":
		target = syntax.Field(node, "left")
	case "as_pattern", "with_item":
		target = syntax.Field(node, "alias")
	case "delete_statement":
		target = node
	default:
		return ""
	}
	targets := []*sitter.Node{target}
	for len(targets) > 0 {
		t := unwrapParens(targets[len(targets)-1])
		targets = targets[:len(targets)-1]
		if t == nil {
			continue
		}
		if node.Kind() == "augmented_assignment" && t.Kind() == "identifier" {
			if name, ok := isModuleContainerRef(t, s, containers, locals); ok {
				return name
			}
		}
		if t.Kind() == "subscript" {
			if val := syntax.Field(t, "value"); val != nil {
				if val.Kind() == "list_splat" && val.NamedChildCount() > 0 {
					val = val.NamedChild(0)
				}
				if name, ok := isModuleContainerRef(val, s, containers, locals); ok {
					return name
				}
			}
		}
		switch t.Kind() {
		case "delete_statement", "as_pattern_target", "expression_list",
			"list_splat_pattern", "list_splat", "pattern_list",
			"tuple_pattern", "list_pattern", "tuple", "list":
			targets = append(targets, syntax.NamedChildren(t)...)
		}
	}
	return ""
}

// moduleContainerWriteReason returns the blocker reason if fnNode writes directly to a module
// mutable container (dict, list or set), or "".
func moduleContainerWriteReason(fnNode *sitter.Node, s src, containers map[string]bool) string {
	if len(containers) == 0 {
		return ""
	}
	body := syntax.Field(fnNode, "body")
	if body == nil {
		return ""
	}
	locals := localBindingsInScope(fnNode, s)
	found := ""
	syntax.Walk(body, func(n *sitter.Node) bool {
		if found != "" {
			return false
		}
		if n != body && (n.Kind() == "function_definition" || n.Kind() == "class_definition") {
			return false
		}
		if name := containerWriteName(n, s, containers, locals); name != "" {
			found = fmt.Sprintf("uses state outside its arguments (writes module state `%s`): a port would own a second copy", name)
			return false
		}
		return true
	})
	return found
}

// ---- Inline set membership test (#1236) -----------------------------------------------------

// onlyTested reports whether a set literal or `set(...)` call is the rightmost operand of `in`
// or `not in`, where no code can observe its iteration order.
func onlyTested(set *sitter.Node) bool {
	n := set
	for p := n.Parent(); p != nil && p.Kind() == "parenthesized_expression"; p = n.Parent() {
		n = p
	}
	p := n.Parent()
	if p == nil || p.Kind() != "comparison_operator" {
		return false
	}
	// Must be the last non-extra sibling, preceded by `in` or `not in`.
	for next := n.NextSibling(); next != nil; next = next.NextSibling() {
		if !next.IsExtra() {
			return false
		}
	}
	for prev := n.PrevSibling(); prev != nil; prev = prev.PrevSibling() {
		if prev.IsExtra() {
			continue
		}
		k := prev.Kind()
		return k == "in" || k == "not in"
	}
	return false
}

// ---- Same-file Python type aliases (6.0.0) --------------------------------------------------

type pyAlias struct {
	name    string
	target  string
	generic bool
}

// collectTypeAliases reads same-file module-level Python type aliases:
// `Row: TypeAlias = list[int]` (and `typing.TypeAlias`) and Python 3.12 `type Row = list[int]`,
// also inside `if TYPE_CHECKING:`, `try:` and other blocks of the module (rust-anything #2756). A
// name the module binds more than once is no alias: which type it names depends on the branch.
func collectTypeAliases(root *sitter.Node, s src) map[string]pyAlias {
	out := map[string]pyAlias{}
	var statements []*sitter.Node
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "function_definition", "class_definition", "lambda":
			return false
		case "type_alias_statement", "expression_statement":
			statements = append(statements, n)
			return false
		}
		return true
	})
	defer func() {
		if len(out) == 0 {
			return
		}
		bound := moduleBindingCounts(root, s)
		for name := range out {
			if bound[name] != 1 {
				delete(out, name)
			}
		}
	}()
	for _, st := range statements {
		switch st.Kind() {
		case "type_alias_statement":
			left := syntax.Field(st, "left")
			right := syntax.Field(st, "right")
			if left == nil || right == nil {
				continue
			}
			// `type Row[T] = list[T]` has a generic_type on the left.
			if left.Kind() == "generic_type" {
				if cs := syntax.NamedChildren(left); len(cs) > 0 {
					nm := strings.TrimSpace(s.text(cs[0]))
					out[nm] = pyAlias{name: nm, target: strings.TrimSpace(s.text(right)), generic: true}
				}
				continue
			}
			if left.Kind() == "type" {
				if cs := syntax.NamedChildren(left); len(cs) == 1 && cs[0].Kind() == "generic_type" {
					if gcs := syntax.NamedChildren(cs[0]); len(gcs) > 0 {
						nm := strings.TrimSpace(s.text(gcs[0]))
						out[nm] = pyAlias{name: nm, target: strings.TrimSpace(s.text(right)), generic: true}
					}
					continue
				}
			}
			nm := strings.TrimSpace(s.text(left))
			if nm != "" {
				out[nm] = pyAlias{name: nm, target: strings.TrimSpace(s.text(right))}
			}
		case "expression_statement":
			for _, child := range syntax.NamedChildren(st) {
				if child.Kind() != "assignment" {
					continue
				}
				left := syntax.Field(child, "left")
				ty := syntax.Field(child, "type")
				right := syntax.Field(child, "right")
				if left == nil || ty == nil || right == nil || left.Kind() != "identifier" {
					continue
				}
				tyText := strings.TrimSpace(s.text(ty))
				if tyText == "TypeAlias" || tyText == "typing.TypeAlias" || tyText == "typing_extensions.TypeAlias" {
					nm := s.text(left)
					out[nm] = pyAlias{name: nm, target: strings.TrimSpace(s.text(right))}
				}
			}
		}
	}
	return out
}

// resolveHintWithAliases resolves same-file type aliases inside a Python type hint before
// converting to the TS-like dialect. Returns (tsType, blocker) where blocker is non-empty for
// generic aliases or alias cycles.
func resolveHintWithAliases(hint string, aliases map[string]pyAlias) (string, string) {
	if len(aliases) == 0 {
		return ToTSType(hint), ""
	}
	var resolve func(h string, seen map[string]bool) (string, string)
	resolve = func(h string, seen map[string]bool) (string, string) {
		h = strings.Trim(strings.TrimSpace(h), "\"'")
		if top := splitTop(h, '|'); len(top) > 1 {
			parts := make([]string, len(top))
			for i, p := range top {
				r, b := resolve(p, seen)
				if b != "" {
					return "", b
				}
				parts[i] = r
			}
			return strings.Join(parts, " | "), ""
		}
		head := h
		var args []string
		if i := strings.Index(h, "["); i >= 0 && strings.HasSuffix(h, "]") {
			head = strings.TrimSpace(h[:i])
			args = splitTop(h[i+1:len(h)-1], ',')
		}
		if a, ok := aliases[head]; ok {
			if a.generic || len(args) > 0 {
				return "", fmt.Sprintf("uses generic type alias `%s`", a.name)
			}
			if seen[a.name] {
				return "", fmt.Sprintf("uses cyclic type alias `%s`", a.name)
			}
			nextSeen := make(map[string]bool, len(seen)+1)
			for k, v := range seen {
				nextSeen[k] = v
			}
			nextSeen[a.name] = true
			return resolve(a.target, nextSeen)
		}
		if len(args) > 0 && head != "Literal" && head != "typing.Literal" {
			resolvedArgs := make([]string, len(args))
			for i, a := range args {
				r, b := resolve(a, seen)
				if b != "" {
					return "", b
				}
				resolvedArgs[i] = r
			}
			return head + "[" + strings.Join(resolvedArgs, ", ") + "]", ""
		}
		return h, ""
	}
	expanded, blocker := resolve(hint, map[string]bool{})
	if blocker != "" {
		return "unknown", blocker
	}
	return ToTSType(expanded), ""
}
