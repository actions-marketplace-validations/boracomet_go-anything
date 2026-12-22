package ts

import (
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

var stringOffsetMethods = set("slice", "substring", "substr", "charAt", "charCodeAt", "codePointAt",
	"indexOf", "lastIndexOf", "padStart", "padEnd")

// mathTranscendental are the `Math` functions whose last digit differs between V8 and the
// platform's libm.
var mathTranscendental = set("sin", "cos", "tan", "asin", "acos", "atan", "atan2", "sinh", "cosh",
	"tanh", "asinh", "acosh", "atanh", "exp", "expm1", "log", "log2", "log10", "log1p", "pow",
	"cbrt", "hypot")

// localTimeMethods are the `Date` methods that read or write in the machine's time zone.
var localTimeMethods = set("getHours", "getMinutes", "getSeconds", "getMilliseconds", "getDay",
	"getDate", "getMonth", "getFullYear", "getYear", "getTimezoneOffset", "setHours", "setMinutes",
	"setSeconds", "setMilliseconds", "setDate", "setMonth", "setFullYear", "toDateString",
	"toTimeString")

var browserGlobals = set("window", "document", "navigator", "localStorage", "sessionStorage",
	"location", "HTMLElement")

var nodeGlobals = set("process", "Buffer", "__dirname", "__filename")

var nodeBuiltins = set("assert", "async_hooks", "buffer", "child_process", "cluster", "console",
	"constants", "crypto", "dgram", "diagnostics_channel", "dns", "domain", "events", "fs", "http",
	"http2", "https", "inspector", "module", "net", "os", "path", "perf_hooks", "process",
	"punycode", "querystring", "readline", "repl", "stream", "string_decoder", "sys", "timers",
	"tls", "trace_events", "tty", "url", "util", "v8", "vm", "wasi", "worker_threads", "zlib")

var uiPackages = set("vue", "react", "react-dom", "preact", "solid-js", "svelte", "nuxt", "#app",
	"#imports", "vue-router")

func set(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// PlatformOf is the platform an import specifier pins a file to, if any. A Node subpath is the
// same builtin (`stream/web`, `util/types`, `fs/promises`), so the builtin list is matched on
// the package root; a subpath of anything else stays what its root says it is.
func PlatformOf(specifier string) (lang.Platform, bool) {
	root := strings.SplitN(specifier, "/", 2)[0]
	switch {
	case strings.HasPrefix(specifier, "node:") || nodeBuiltins[root]:
		return lang.Node, true
	case specifier == "vscode":
		return lang.Editor, true
	case uiPackages[specifier]:
		return lang.Ui, true
	}
	return "", false
}

// platformOrder is the order platforms are listed in: the order rust-anything declares them.
var platformOrder = map[lang.Platform]int{lang.Node: 0, lang.Browser: 1, lang.Editor: 2, lang.Ui: 3}

// ScanFile parses one file and collects its facts. It never fails: a syntax error is counted.
// `path` decides the grammar and, for `.vue`, `.svelte` and `.astro`, only the `<script>`
// blocks are read.
func ScanFile(path, source string) *lang.FileFacts {
	code := ScriptOf(path, source)
	facts := &lang.FileFacts{LOC: loc(code)}
	f := parseFile(path, code)
	if f == nil {
		return facts
	}
	defer f.close()
	if f.tree.HasError() {
		facts.ParseErrors = 1
	}
	c := &collector{f: f, facts: facts, moduleState: moduleState(f), platforms: map[lang.Platform]bool{}}
	if strings.Contains(code, "require") {
		c.consts = newRequireConsts(f)
	}
	walkNodes(f.root(), c.visit)
	facts.Decoded = decodedParams(f)
	for _, imp := range facts.Imports {
		if p, ok := PlatformOf(imp.Specifier); ok {
			c.platforms[p] = true
		}
	}
	for p := range c.platforms {
		facts.Platforms = append(facts.Platforms, p)
	}
	sort.Slice(facts.Platforms, func(i, j int) bool { return platformOrder[facts.Platforms[i]] < platformOrder[facts.Platforms[j]] })
	return facts
}

// moduleState is the module-level `let` and `var`: a function that assigns to one has state of
// its own.
func moduleState(f *file) map[string]bool {
	state := map[string]bool{}
	for _, st := range named(f.root()) {
		if st.Kind() == "export_statement" {
			if d := st.ChildByFieldName("declaration"); d != nil {
				st = d
			}
		}
		if st.Kind() != "lexical_declaration" && st.Kind() != "variable_declaration" {
			continue
		}
		kind := ""
		if st.ChildCount() > 0 {
			kind = f.text(st.Child(0))
		}
		if kind != "let" && kind != "var" {
			continue
		}
		for _, d := range named(st) {
			if d.Kind() != "variable_declarator" {
				continue
			}
			if name := d.ChildByFieldName("name"); name != nil && name.Kind() == "identifier" {
				state[f.text(name)] = true
			}
		}
	}
	return state
}

type collector struct {
	f           *file
	facts       *lang.FileFacts
	moduleState map[string]bool
	platforms   map[lang.Platform]bool
	consts      *requireConsts
}

func (c *collector) add(r risks.Risk, n *sitter.Node) { c.facts.AddRisk(r, line(n)) }

func (c *collector) checkRegex(pattern, flags string, n *sitter.Node) {
	if risks.RegexNeedsFancy(pattern, flags) || risks.RegexFoldsDifferently(pattern, flags) ||
		risks.RegexClassesDifferJS(pattern) {
		c.add(risks.RegexSyntax, n)
	}
	if strings.Contains(flags, "d") {
		c.add(risks.StringOffsets, n)
	}
}

func (c *collector) imp(spec string, typeOnly, dynamic bool) {
	c.facts.Imports = append(c.facts.Imports, lang.Import{Specifier: spec, TypeOnly: typeOnly, Dynamic: dynamic})
}

// identName is the text of an identifier node, "" for anything else.
func (c *collector) identName(n *sitter.Node) string {
	if n != nil && n.Kind() == "identifier" {
		return c.f.text(n)
	}
	return ""
}

func (c *collector) operator(n *sitter.Node) string {
	if op := n.ChildByFieldName("operator"); op != nil {
		return op.Kind()
	}
	return ""
}

func (c *collector) args(n *sitter.Node) []*sitter.Node {
	a := n.ChildByFieldName("arguments")
	if a == nil || a.Kind() != "arguments" {
		return nil
	}
	return named(a)
}

func (c *collector) stringArg(args []*sitter.Node, i int) (string, bool) {
	if i >= len(args) {
		return "", false
	}
	return c.f.stringValue(args[i])
}

func (c *collector) isNumberLiteral(args []*sitter.Node, i int) bool {
	if i >= len(args) {
		return false
	}
	a := args[i]
	switch a.Kind() {
	case "number":
		return true
	case "unary_expression":
		return c.operator(a) == "-" && a.ChildByFieldName("argument") != nil &&
			a.ChildByFieldName("argument").Kind() == "number"
	}
	return false
}

func (c *collector) visit(n *sitter.Node) bool {
	switch n.Kind() {
	case "import_statement":
		if src := n.ChildByFieldName("source"); src != nil {
			c.imp(c.f.unquote(src), hasChildKind(n, "type"), false)
		}
	case "export_statement":
		if src := n.ChildByFieldName("source"); src != nil {
			c.imp(c.f.unquote(src), hasChildKind(n, "type"), false)
		}
	case "call_expression":
		c.call(n)
	case "new_expression":
		c.newExpr(n)
	case "member_expression":
		prop := n.ChildByFieldName("property")
		if prop != nil && prop.Kind() == "property_identifier" {
			p := c.f.text(prop)
			if c.identName(n.ChildByFieldName("object")) == "process" {
				switch p {
				case "env", "argv", "argv0", "execPath", "execArgv", "pid", "ppid":
					c.add(risks.SharedState, n)
				}
			}
			if p == "indices" || p == "lastIndex" {
				c.add(risks.StringOffsets, n)
			}
		}
	case "regex":
		flags := ""
		if fl := n.ChildByFieldName("flags"); fl != nil {
			flags = c.f.text(fl)
		}
		c.checkRegex(c.f.text(n.ChildByFieldName("pattern")), flags, n)
	case "throw_statement", "try_statement":
		c.add(risks.Exceptions, n)
	case "await_expression":
		c.add(risks.Async, n)
	case "function_declaration", "function_expression", "generator_function_declaration", "generator_function", "method_definition":
		generator := n.Kind() == "generator_function_declaration" || n.Kind() == "generator_function" ||
			(n.Kind() == "method_definition" && hasChildKind(n, "*"))
		if generator {
			c.add(risks.Generators, n)
		}
		if hasChildKind(n, "async") {
			c.add(risks.Async, n)
		}
	case "arrow_function":
		if hasChildKind(n, "async") {
			c.add(risks.Async, n)
		}
	case "yield_expression":
		c.add(risks.Generators, n)
	case "class_declaration", "class", "abstract_class_declaration":
		for _, ch := range named(n) {
			if ch.Kind() != "class_heritage" {
				continue
			}
			for _, h := range named(ch) {
				if h.Kind() != "implements_clause" {
					c.add(risks.ClassInheritance, n)
					break
				}
			}
		}
	case "for_in_statement":
		c.facts.Loops++
		if c.operator(n) != "of" {
			c.add(risks.OrderedCollections, n)
		}
	case "for_statement", "while_statement", "do_statement":
		c.facts.Loops++
	case "binary_expression":
		switch op := c.operator(n); op {
		case "&", "|", "^", "<<", ">>", ">>>":
			c.add(risks.NumberSemantics, n)
		case "in", "==", "!=":
			// `==` converts its operands: `0 == ''` and `null == undefined` are true.
			c.add(risks.DynamicTyping, n)
		}
	case "unary_expression":
		if c.operator(n) == "~" {
			c.add(risks.NumberSemantics, n)
		}
	case "update_expression":
		if name := c.identName(n.ChildByFieldName("argument")); name != "" && c.moduleState[name] {
			c.add(risks.SharedState, n)
		}
	case "assignment_expression", "augmented_assignment_expression":
		if name := c.identName(n.ChildByFieldName("left")); name != "" && c.moduleState[name] {
			c.add(risks.SharedState, n)
		}
		switch c.operator(n) {
		case "&=", "|=", "^=", "<<=", ">>=", ">>>=":
			c.add(risks.NumberSemantics, n)
		}
	case "predefined_type":
		if c.f.text(n) == "any" {
			c.add(risks.DynamicTyping, n)
		}
	case "function_type", "method_signature":
		c.add(risks.Callbacks, n)
	case "identifier", "shorthand_property_identifier":
		if isReference(n) {
			name := c.f.text(n)
			switch {
			case browserGlobals[name]:
				c.platforms[lang.Browser] = true
			case nodeGlobals[name]:
				c.platforms[lang.Node] = true
			case name == "Symbol":
				c.add(risks.Reflection, n)
			}
		}
	}
	return true
}

// isReference approximates oxc's IdentifierReference: an identifier that reads a binding, not
// one that declares or names something.
func isReference(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return true
	}
	field := fieldOf(p, n)
	switch p.Kind() {
	case "variable_declarator":
		return field != "name"
	case "function_declaration", "function_expression", "generator_function_declaration",
		"generator_function", "function_signature", "class_declaration", "abstract_class_declaration",
		"class", "method_definition", "label", "labeled_statement":
		return field != "name" && field != "label"
	case "required_parameter", "optional_parameter":
		return field != "pattern"
	case "formal_parameters", "rest_pattern", "array_pattern", "object_pattern", "import_specifier",
		"import_clause", "namespace_import", "export_specifier", "catch_clause":
		return false
	case "assignment_pattern":
		return field != "left"
	case "pair_pattern":
		return field != "value" && field != "key"
	case "arrow_function":
		return field != "parameter"
	case "import_attribute", "type_parameter", "enum_declaration", "enum_assignment",
		"namespace_import_export", "internal_module", "module":
		return false
	}
	return true
}

// fieldOf is the field name a child has in its parent.
func fieldOf(parent, child *sitter.Node) string {
	for i := uint(0); i < parent.ChildCount(); i++ {
		if parent.Child(i).Equals(*child) {
			return parent.FieldNameForChild(uint32(i))
		}
	}
	return ""
}

func (c *collector) call(n *sitter.Node) {
	callee := n.ChildByFieldName("function")
	if callee == nil {
		return
	}
	args := c.args(n)
	switch callee.Kind() {
	case "member_expression":
		propNode := callee.ChildByFieldName("property")
		if propNode == nil || propNode.Kind() != "property_identifier" {
			return
		}
		prop := c.f.text(propNode)
		objNode := callee.ChildByFieldName("object")
		obj := c.identName(objNode)
		first, firstIsString := c.stringArg(args, 0)
		switch {
		case obj == "JSON":
			c.add(risks.JSON, n)
		case obj == "Object" && (prop == "keys" || prop == "values" || prop == "entries" || prop == "fromEntries"):
			c.add(risks.OrderedCollections, n)
		case obj == "Object" && (prop == "defineProperty" || prop == "getPrototypeOf" || prop == "setPrototypeOf" || prop == "freeze"),
			obj == "Reflect":
			c.add(risks.Reflection, n)
		case obj == "Promise":
			c.add(risks.Async, n)
		case obj == "Math" && prop == "random",
			(obj == "Date" || obj == "performance") && prop == "now",
			obj == "process" && (prop == "hrtime" || prop == "uptime"),
			prop == "bigint" && objNode != nil && c.f.text(objNode) == "process.hrtime",
			obj == "crypto" && (prop == "randomUUID" || prop == "getRandomValues" || prop == "randomBytes" || prop == "randomInt" || prop == "randomFillSync" || prop == "randomFill"):
			c.add(risks.ClockAndRandom, n)
		case obj == "process" && (prop == "cwd" || prop == "getuid" || prop == "geteuid" || prop == "getgid" || prop == "getegid" || prop == "getgroups"),
			obj == "os" && (prop == "homedir" || prop == "hostname" || prop == "tmpdir" || prop == "userInfo" || prop == "cpus" || prop == "availableParallelism" || prop == "freemem" || prop == "totalmem" || prop == "loadavg" || prop == "uptime" || prop == "networkInterfaces"),
			prop == "resolve" && (obj == "path" || (objNode != nil && (c.f.text(objNode) == "path.posix" || c.f.text(objNode) == "path.win32"))):
			c.add(risks.SharedState, n)
		case obj == "Math" && prop == "round",
			obj == "Number" && (prop == "parseInt" || prop == "parseFloat"),
			prop == "toFixed":
			c.add(risks.NumberSemantics, n)
		case obj == "Intl",
			prop == "localeCompare" || prop == "toLocaleLowerCase" || prop == "toLocaleUpperCase" ||
				prop == "toLocaleString" || prop == "toLocaleDateString" || prop == "toLocaleTimeString":
			c.add(risks.Intl, n)
		// `s.normalize("NFC")` or `s.normalize()`, not `path.normalize(p)`.
		case prop == "normalize" && (len(args) == 0 || (firstIsString && strings.HasPrefix(first, "NF"))):
			c.add(risks.Intl, n)
		case obj == "Date" && prop == "parse":
			c.add(risks.DateParsing, n)
		case obj == "Math" && mathTranscendental[prop]:
			c.add(risks.NumberSemantics, n)
		case prop == "toString" && c.isNumberLiteral(args, 0):
			c.add(risks.NumberSemantics, n)
		case prop == "toPrecision" || prop == "toExponential":
			c.add(risks.NumberSemantics, n)
		// `a.sort()` compares as strings (UTF-16 code units); Go's sort does not.
		case (prop == "sort" || prop == "toSorted") && len(args) == 0:
			c.add(risks.OrderedCollections, n)
		case prop == "split" && firstIsString && first == "":
			c.add(risks.StringOffsets, n)
		case localTimeMethods[prop]:
			c.add(risks.DateParsing, n)
		case prop == "matchAll" || prop == "exec":
			c.add(risks.StringOffsets, n)
		case stringOffsetMethods[prop]:
			c.add(risks.StringOffsets, n)
		}
	case "identifier":
		switch c.f.text(callee) {
		case "eval":
			c.add(risks.DynamicCode, n)
		case "Date":
			c.add(risks.ClockAndRandom, n)
		case "parseInt", "parseFloat":
			c.add(risks.NumberSemantics, n)
		case "atob", "btoa":
			c.add(risks.WebApis, n)
		case "require":
			switch kind, spec := c.consts.argument(args); kind {
			case requireFollowed:
				c.imp(spec, false, true)
			case requireFixed:
				c.facts.UnfollowedRequires = append(c.facts.UnfollowedRequires, line(n))
			default:
				c.add(risks.DynamicCode, n)
			}
		case "RegExp":
			c.regexpConstructor(args, n)
		}
	case "import":
		// `import('x')`: a string is a dynamic import, anything else is code a plan cannot see.
		if spec, ok := c.stringArg(args, 0); ok {
			c.imp(spec, false, true)
		} else {
			c.add(risks.DynamicCode, n)
		}
	}
}

func (c *collector) newExpr(n *sitter.Node) {
	ctor := n.ChildByFieldName("constructor")
	if ctor == nil {
		return
	}
	args := c.args(n)
	name := c.identName(ctor)
	switch {
	case name == "RegExp":
		c.regexpConstructor(args, n)
	case name == "Map" || name == "Set":
		c.add(risks.OrderedCollections, n)
	case name == "Date" && len(args) == 0:
		c.add(risks.ClockAndRandom, n)
	// `new Date(y, m, d)` is in the machine's time zone.
	case name == "Date" && len(args) >= 2:
		c.add(risks.DateParsing, n)
	// One argument that is not a number literal: a string the engine parses.
	case name == "Date" && len(args) == 1 && !c.isNumberLiteral(args, 0):
		c.add(risks.DateParsing, n)
	case name == "URL" || name == "URLSearchParams" || name == "TextEncoder" || name == "TextDecoder":
		c.add(risks.WebApis, n)
	case name == "Function":
		c.add(risks.DynamicCode, n)
	case name == "Proxy" || name == "WeakRef" || name == "FinalizationRegistry":
		c.add(risks.Reflection, n)
	case name == "Promise":
		c.add(risks.Async, n)
	case ctor.Kind() == "member_expression" && c.identName(ctor.ChildByFieldName("object")) == "Intl":
		c.add(risks.Intl, n)
	}
}

func (c *collector) regexpConstructor(args []*sitter.Node, n *sitter.Node) {
	pattern, ok := c.stringArg(args, 0)
	if !ok {
		c.add(risks.DynamicRegex, n)
		return
	}
	flags, _ := c.stringArg(args, 1)
	c.checkRegex(pattern, flags, n)
}
