package ruby

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
)

func text(n *sitter.Node, src []byte) string { return n.Utf8Text(src) }

// scanFile reads the facts `analyze` scores: lines of code, requires, and the risks Ruby shares
// with the other languages (rust-anything's `scan` for Ruby).
func scanFile(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, []string{"#", "=begin"})}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.Ruby, b)
	if err != nil {
		return facts
	}
	defer tree.Close()
	if tree.HasError() {
		facts.ParseErrors = 1
	}
	// The environment and the clock, by the names Ruby reads them with (rust-anything's
	// `effects::scan_risks`), outside comments.
	inBlock := false
	for i, l := range strings.Split(source, "\n") {
		switch {
		case strings.HasPrefix(l, "=begin"):
			inBlock = true
			continue
		case inBlock && strings.HasPrefix(l, "=end"):
			inBlock = false
			continue
		case inBlock:
			continue
		}
		code := lang.JoinCallParens(codeBeforeComment(l))
		if bareRand(code) {
			facts.AddRisk(risks.ClockAndRandom, i+1)
		}
		for _, list := range []struct {
			needles []string
			risk    risks.Risk
		}{{envReads, risks.SharedState}, {clock, risks.ClockAndRandom}} {
			for _, n := range list.needles {
				if found(code, n) {
					facts.AddRisk(list.risk, i+1)
					break
				}
			}
		}
	}
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		line := syntax.Line(n)
		switch n.Kind() {
		case "call":
			method := syntax.Field(n, "method")
			if method == nil {
				return true
			}
			name := text(method, b)
			switch name {
			case "require", "require_relative":
				if args := syntax.Field(n, "arguments"); args != nil {
					for _, a := range syntax.NamedChildren(args) {
						if a.Kind() == "string" {
							spec := strings.Trim(text(a, b), `"'`)
							if name == "require_relative" && !strings.HasPrefix(spec, ".") {
								spec = "./" + spec
							}
							facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
						}
					}
				}
			case "eval", "instance_eval", "instance_exec", "class_eval":
				facts.AddRisk(risks.DynamicCode, line)
			case "new":
				// A pattern built at runtime (rust-anything's `Regexp.new` rule).
				if r := syntax.Field(n, "receiver"); r != nil && text(r, b) == "Regexp" {
					facts.AddRisk(risks.DynamicRegex, line)
				}
			case "send", "public_send", "is_a?", "respond_to?":
				facts.AddRisk(risks.Reflection, line)
			case "define_method", "method_missing", "alias_method":
				facts.AddRisk(risks.Monkeypatching, line)
			}
		case "binary", "operator_assignment":
			if op := syntax.Field(n, "operator"); op != nil {
				switch text(op, b) {
				case "/", "%", "/=", "%=":
					facts.AddRisk(risks.DivisionSemantics, line)
				case "**", "<<", "**=", "<<=":
					facts.AddRisk(risks.IntegerSemantics, line)
				}
			}
		case "regex":
			facts.AddRisk(risks.RegexSyntax, line)
		case "yield":
			facts.AddRisk(risks.Generators, line)
		case "superclass":
			facts.AddRisk(risks.ClassInheritance, line)
		case "rescue", "raise":
			facts.AddRisk(risks.Exceptions, line)
		case "while", "until", "for":
			facts.Loops++
		}
		return true
	})
	return facts
}

// yardToTS is a YARD type list (`String, nil`, `Array<Integer>`, `Hash{String => Integer}`) in
// the dialect (rust-anything's `yard_to_ts`).
func yardToTS(types string) string {
	if parts := splitTop(types, ','); len(parts) > 1 {
		mapped := make([]string, len(parts))
		for i, p := range parts {
			mapped[i] = yardToTS(p)
		}
		// `[true, false]` and `[TrueClass, FalseClass]` are both `boolean`, once.
		unique := mapped[:0:0]
		for _, m := range mapped {
			if !slices.Contains(unique, m) {
				unique = append(unique, m)
			}
		}
		return strings.Join(unique, " | ")
	}
	t := strings.TrimSpace(types)
	if inner, ok := strings.CutPrefix(t, "Array<"); ok && strings.HasSuffix(inner, ">") {
		in := yardToTS(strings.TrimSuffix(inner, ">"))
		if strings.Contains(in, " ") {
			return "(" + in + ")[]"
		}
		return in + "[]"
	}
	if inner, ok := strings.CutPrefix(t, "Hash{"); ok && strings.HasSuffix(inner, "}") {
		if k, v, ok := strings.Cut(strings.TrimSuffix(inner, "}"), "=>"); ok {
			if yardToTS(k) == "string" {
				return "Record<string, " + yardToTS(v) + ">"
			}
			return "unknown"
		}
	}
	switch t {
	case "String", "Symbol":
		return "string"
	case "Integer", "Fixnum", "Bignum":
		return "int"
	case "Float", "Numeric":
		return "number"
	case "Boolean", "TrueClass", "FalseClass", "true", "false", "Bool":
		return "boolean"
	case "nil", "NilClass", "void":
		return "undefined"
	case "Array":
		return "unknown[]"
	}
	return "unknown"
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
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// docAbove are the comment lines right above row (0-based), top to bottom.
func docAbove(lines []string, row int) []string {
	var out []string
	for i := row - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		c, ok := strings.CutPrefix(l, "#")
		if !ok {
			break
		}
		out = append([]string{strings.TrimSpace(c)}, out...)
	}
	return out
}

// literalType is the dialect type of a literal default.
func literalType(v string) string {
	v = strings.TrimSpace(v)
	switch {
	case strings.HasPrefix(v, `"`) || strings.HasPrefix(v, "'"):
		return "string"
	case v == "true" || v == "false":
		return "boolean"
	}
	v = strings.ReplaceAll(v, "_", "")
	if _, err := strconv.ParseInt(v, 0, 64); err == nil {
		return "int"
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return "number"
	}
	return ""
}

var (
	rubyStringRe   = regexp.MustCompile(`"(\\.|[^"\\])*"|'(\\.|[^'\\])*'`)
	rubyConstantRe = regexp.MustCompile(`(^|[^\w@$:.])(::)?[A-Z]\w*`)
)

var rubyPCallRe = regexp.MustCompile(`(?m)(^|[;{(]|\bdo\b|\bthen\b)\s*p(\(|\s+[^\s=.<>!+*/%&|^-])`)

// constantIn is the first constant a default value names (`SEP`, `Core::SEP`, `DEFAULTS[:sep]`), or "".
func constantIn(value string) string {
	if m := rubyConstantRe.FindString(rubyStringRe.ReplaceAllString(value, `""`)); m != "" {
		return strings.TrimLeft(m, " ,([{")
	}
	return ""
}

// printers and the reasons that keep a function in Ruby (rust-anything's `lang/effects.rs`).
var (
	printers = []string{"puts ", "puts(", "print ", "print(", "pp ", "pp(", "printf ", "printf(", "putc ", "putc(", "$stdout"}
	unseen   = []string{"$stderr", "STDOUT", "STDERR", "warn ", "warn("}
	clock    = []string{"Time.now", "Time.new", "Date.today", "DateTime.now", "Time.current", "Process.clock_gettime",
		"rand(", "Random.", "SecureRandom", ".shuffle", ".sample"}
	envReads = []string{"ENV[", "ENV.", "ARGV", "$PROGRAM_NAME", "$0", "$$", "Dir.pwd", "Dir.getwd", "Dir.home", "Etc.", "Dir.tmpdir",
		"Dir.mktmpdir", "Socket.gethostname", "Process.pid", "Process.ppid", "Process.uid", "Process.euid", "Process.gid",
		"Process.egid", "Process.groups", "Gem.user_home", "File.realpath", "File.expand_path(", "File.absolute_path(",
		"Pathname.pwd", "Pathname.getwd"}
	mutations = []string{" << ", ".push(", ".push ", ".concat(", ".replace(", ".clear", ".insert(", ".unshift(", ".pop", ".shift", ".delete(", ".store(", "[", ".prepend("}
)

// reason is why a function body cannot be checked by its recording, or "".
func reason(params []string, body string) string {
	body = lang.JoinCallParens(stripBlockComments(body))
	for _, p := range envReads {
		if found(body, p) {
			return "reads the environment (`" + strings.TrimRight(p, "[.") + "`): the recording would hold this machine's value"
		}
	}
	// With an argument, the answer varies with the input; with none, one recorded case is one
	// moment.
	if len(params) == 0 {
		for _, p := range clock {
			if found(body, p) {
				return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", strings.TrimRight(p, "( ."))
			}
		}
		if bareRand(body) {
			return "takes nothing and reads the clock or randomness (`rand`): one recorded case is one moment"
		}
	}
	// Standard error and the `STDOUT` constant, which swapping `$stdout` does not reach: output
	// the recording does not see (rust-anything's `prints` reason).
	for _, p := range unseen {
		if found(body, p) {
			return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", strings.TrimRight(p, "( "))
		}
	}
	return ""
}

func isRubyIdent(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' }

// stripBlockComments drops `=begin` ... `=end` blocks, which the effects scan must not read
// (upstream #1970).
func stripBlockComments(code string) string {
	if !strings.Contains(code, "=begin") {
		return code
	}
	var out []string
	in := false
	for _, line := range strings.Split(code, "\n") {
		switch {
		case strings.HasPrefix(line, "=begin"):
			in = true
		case in && strings.HasPrefix(line, "=end"):
			in = false
		case !in:
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// bareRand is a call of Kernel's `rand` written without parentheses (`rand 1..6`, `rand < 0.5`, a
// bare `rand`), and not `brand`, `x.rand`, `rand:`, `:rand` or `def rand` (upstream #1722).
func bareRand(code string) bool {
	for from := 0; ; {
		i := strings.Index(code[from:], "rand")
		if i < 0 {
			return false
		}
		at := from + i
		from = at + 4
		before, _ := utf8.DecodeLastRuneInString(code[:at])
		if at > 0 && (isRubyIdent(before) || strings.ContainsRune(".:@$", before)) {
			continue
		}
		if strings.HasSuffix(strings.TrimRight(code[:at], " \t"), "def") && at > 0 && before == ' ' {
			continue
		}
		rest := code[at+4:]
		next, _ := utf8.DecodeRuneInString(rest)
		if rest != "" && (isRubyIdent(next) || next == ':' || next == '?' || next == '!' || next == '=' && !strings.HasPrefix(rest, "==")) {
			continue
		}
		return true
	}
}

// found reports needle in code where it does not continue a longer name: not after a letter or a
// `.` (`MyTime.now`, `x.rand(`), and, for a method such as `.sample`, not followed by more of a
// name (`.sample_rate`, `.samples`). `Kernel::rand` and `Random::rand` are the global ones.
// `Time.new` reads the clock only when it is given no arguments: `Time.new(2000, 1, 1)` is a
// fixed date (rust-anything #1366).
func found(code, needle string) bool {
	first, _ := utf8.DecodeRuneInString(needle)
	last, _ := utf8.DecodeLastRuneInString(needle)
	method := (first == '.' || isRubyIdent(last)) && isRubyIdent(last)
	now := needle == "Time.new"
	for from := 0; ; {
		i := strings.Index(code[from:], needle)
		if i < 0 {
			return false
		}
		at := from + i
		from = at + len(needle)
		before, _ := utf8.DecodeLastRuneInString(code[:at])
		continues := at > 0 && ((isRubyIdent(first) && isRubyIdent(before)) || (first != '.' && before == '.'))
		if strings.HasSuffix(code[:at], "Kernel.") && isRubyIdent(first) {
			continues = false
		}
		if head, ok := strings.CutSuffix(code[:at], "::"); ok {
			owner := head[strings.LastIndexFunc(head, func(c rune) bool { return !isRubyIdent(c) })+1:]
			continues = owner != "" && owner != "Kernel" && owner != "Random"
		}
		rest := code[at+len(needle):]
		next, _ := utf8.DecodeRuneInString(rest)
		longer := (method || now) && rest != "" && (isRubyIdent(next) || (method && first != '.' && (next == '?' || next == '!')))
		if !continues && !longer && !(now && passesArguments(rest)) {
			return true
		}
	}
}

// passesArguments reports whether rest, the text right after a call, passes it an argument:
// `(2000, 1, 1)`, or `2000, 1, 1` with no parentheses. `()`, `.year`, the end of the line, an
// operator with a space after it (`- 60`), `in:` and a keyword such as `if` pass none.
func passesArguments(rest string) bool {
	spaced := strings.TrimLeft(rest, " \t")
	if inside, ok := strings.CutPrefix(spaced, "("); ok {
		inside = strings.TrimLeft(inside, " \t\n")
		return !strings.HasPrefix(inside, ")") && !strings.HasPrefix(inside, "in:")
	}
	if len(spaced) == len(rest) || strings.HasPrefix(spaced, "in:") {
		return false
	}
	if after, ok := strings.CutPrefix(spaced, "-"); ok {
		c, _ := utf8.DecodeRuneInString(after)
		return after != "" && !unicode.IsSpace(c)
	}
	end := strings.IndexFunc(spaced, func(c rune) bool { return !isRubyIdent(c) })
	if end < 0 {
		end = len(spaced)
	}
	switch spaced[:end] {
	case "if", "unless", "and", "or", "do", "then", "while", "until", "rescue", "end":
		return false
	}
	c, _ := utf8.DecodeRuneInString(spaced)
	return spaced != "" && (isRubyIdent(c) || strings.ContainsRune("\"':-[", c))
}

// mutated are the parameters the body changes in place: a Ruby String, Array or Hash changes
// through `<<`, `push`, a bang method or an index assignment.
func mutated(params []string, body string) []string {
	var out []string
	for _, p := range params {
		hit := false
		for _, m := range mutations {
			if m == "[" {
				// `p[i] = x`
				i := strings.Index(body, p+"[")
				hit = hit || (i >= 0 && strings.Contains(strings.SplitN(body[i:], "\n", 2)[0], "] ="))
				continue
			}
			hit = hit || strings.Contains(body, p+m)
		}
		for _, line := range strings.Split(body, "\n") {
			l := strings.TrimSpace(line)
			if strings.HasPrefix(l, p+".") {
				rest := l[len(p)+1:]
				end := strings.IndexAny(rest, " (\n")
				if end < 0 {
					end = len(rest)
				}
				hit = hit || strings.HasSuffix(rest[:end], "!")
			}
		}
		if hit {
			out = append(out, p)
		}
	}
	return out
}

// methodFn reads one module function (rust-anything's `method_fn`).
func methodFn(path string, node *sitter.Node, src []byte, lines []string) (lang.Fn, bool) {
	nameNode := syntax.Field(node, "name")
	if nameNode == nil {
		return lang.Fn{}, false
	}
	name := text(nameNode, src)
	doc := docAbove(lines, int(node.StartPosition().Row))
	yardParam := func(p string) string {
		for _, l := range doc {
			rest, ok := strings.CutPrefix(l, "@param ")
			if !ok {
				continue
			}
			rest = strings.TrimSpace(rest)
			var pname, types string
			if strings.HasPrefix(rest, "[") {
				end := strings.Index(rest, "]")
				if end < 0 {
					continue
				}
				types = rest[1:end]
				f := strings.Fields(rest[end+1:])
				if len(f) == 0 {
					continue
				}
				pname = f[0]
			} else {
				n, r, ok := strings.Cut(rest, " ")
				if !ok {
					continue
				}
				r = strings.TrimSpace(r)
				if !strings.HasPrefix(r, "[") || !strings.Contains(r, "]") {
					continue
				}
				pname, types = n, r[1:strings.Index(r, "]")]
			}
			if strings.Trim(pname, ":") == p {
				return yardToTS(types)
			}
		}
		return ""
	}
	returns := "unknown"
	for _, l := range doc {
		if rest, ok := strings.CutPrefix(l, "@return "); ok {
			rest = strings.TrimSpace(rest)
			if strings.HasPrefix(rest, "[") && strings.Contains(rest, "]") {
				returns = yardToTS(rest[1:strings.Index(rest, "]")])
			}
			break
		}
	}
	f := lang.Fn{Export: core.Export{Name: name, File: path, Line: syntax.Line(node), Params: []core.Param{}, Returns: returns, TypeParams: []string{}}}
	block := func(r string) {
		if f.Blocker == "" {
			f.Blocker = r
		}
	}
	first := []rune(name)[0]
	if strings.HasSuffix(name, "=") || strings.HasSuffix(name, "!") || !(first == '_' || (first >= 'a' && first <= 'z')) {
		block(fmt.Sprintf("`%s` is not a plain method name", name))
	}
	if list := syntax.Field(node, "parameters"); list != nil {
		for _, p := range syntax.NamedChildren(list) {
			if p.Kind() == "comment" {
				continue
			}
			pname := text(p, src)
			if n := syntax.Field(p, "name"); n != nil {
				pname = text(n, src)
			}
			value := ""
			if v := syntax.Field(p, "value"); v != nil {
				value = text(v, src)
			}
			param := core.Param{Name: pname, Default: value}
			// The wrapper and the shadow define the method outside the original's module, where a
			// constant in a default raised NameError (upstream #1380).
			if c := constantIn(value); c != "" {
				block("has a default that names `" + c + "`, which the wrapper cannot see")
			}
			switch p.Kind() {
			case "identifier":
			case "optional_parameter":
				param.Optional = true
			case "keyword_parameter":
				param.KeywordOnly, param.Optional = true, value != ""
			case "splat_parameter":
				block("takes `*args`")
				continue
			case "hash_splat_parameter":
				block("takes `**options`")
				continue
			case "block_parameter":
				block("takes a block")
				continue
			default:
				block(fmt.Sprintf("parameter `%s`", text(p, src)))
				continue
			}
			t := yardParam(pname)
			if t == "" {
				t = literalType(value)
			}
			if t == "" {
				t = "unknown"
			}
			if value == "nil" && !strings.Contains(t, "undefined") {
				t += " | undefined"
			}
			param.TSType = t
			f.Params = append(f.Params, param)
		}
	}
	body := syntax.Field(node, "body")
	if body != nil {
		inferNumbers(f.Params, body, src)
		yields := false
		syntax.Walk(body, func(n *sitter.Node) bool {
			yields = yields || n.Kind() == "yield"
			return true
		})
		if yields {
			block("yields to a block")
		}
		// `@x` and `@@x`: state the module keeps between calls, which a port would own a second
		// copy of.
		state := false
		syntax.Walk(body, func(n *sitter.Node) bool {
			state = state || n.Kind() == "instance_variable" || n.Kind() == "class_variable"
			return true
		})
		if state {
			block(lang.ReadsAppState("the module's instance variables"))
		}
	}
	for _, l := range doc {
		if (strings.HasPrefix(l, "@param") || strings.HasPrefix(l, "@return")) && strings.Contains(l, "Symbol") {
			block("takes or returns a Symbol: the recording would use Strings")
		}
	}
	code := stripBlockComments(text(node, src))
	names := make([]string, len(f.Params))
	for i, p := range f.Params {
		names[i] = p.Name
	}
	if f.Blocker == "" {
		f.Blocker = reason(names, code)
	}
	for _, p := range printers {
		f.Prints = f.Prints || strings.Contains(code, p)
	}
	// `p x` and `p(x)` print; a local named `p` (`p = 1`, `p.name`, `p == q`) does not (upstream #1568).
	f.Prints = f.Prints || rubyPCallRe.MatchString(code)
	f.Mutates = mutated(names, code)
	return f, true
}

// inferNumbers types an untyped parameter the body uses in arithmetic as a number.
func inferNumbers(params []core.Param, body *sitter.Node, src []byte) {
	numeric := map[string]bool{}
	syntax.Walk(body, func(n *sitter.Node) bool {
		if n.Kind() != "binary" {
			return true
		}
		op, l, r := syntax.Field(n, "operator"), syntax.Field(n, "left"), syntax.Field(n, "right")
		if op == nil || l == nil || r == nil {
			return true
		}
		literal := func(x *sitter.Node) bool { return x.Kind() == "integer" || x.Kind() == "float" }
		o := text(op, src)
		if o == "-" || o == "*" || o == "/" || o == "**" ||
			((o == "+" || o == "<" || o == ">" || o == "<=" || o == ">=") && (literal(l) || literal(r))) || (o == "%" && literal(l)) {
			for _, side := range []*sitter.Node{l, r} {
				if side.Kind() == "identifier" {
					numeric[text(side, src)] = true
				}
			}
		}
		return true
	})
	for i := range params {
		if params[i].TSType == "unknown" && numeric[params[i].Name] {
			params[i].TSType = "number"
		}
	}
}

// FileExports are the module functions of one file: `def self.name` in a module or class, and
// methods after `module_function`, in a module that calls `extend self`, or inside
// `class << self` (rust-anything's `exports`).
func FileExports(path string, source []byte) []lang.Fn {
	if !strings.HasSuffix(path, ".rb") {
		return nil
	}
	tree, err := syntax.Parse(syntax.Ruby, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	lines := strings.Split(string(source), "\n")
	var out []lang.Fn
	for _, child := range syntax.NamedChildren(tree.Root()) {
		if child.Kind() == "module" || child.Kind() == "class" {
			namespace(path, child, source, lines, nil, &out)
		}
	}
	return out
}

// Receivers are the module of each module function of a file, by name: `Textkit::Words`.
func Receivers(path string, source []byte) map[string]string {
	out := map[string]string{}
	tree, err := syntax.Parse(syntax.Ruby, source)
	if err != nil {
		return out
	}
	defer tree.Close()
	lines := strings.Split(string(source), "\n")
	var fns []lang.Fn
	for _, child := range syntax.NamedChildren(tree.Root()) {
		if child.Kind() == "module" || child.Kind() == "class" {
			namespaceInto(path, child, source, lines, nil, &fns, out)
		}
	}
	return out
}

func namespace(path string, node *sitter.Node, src []byte, lines []string, scope []string, out *[]lang.Fn) {
	namespaceInto(path, node, src, lines, scope, out, nil)
}

func namespaceInto(path string, node *sitter.Node, src []byte, lines []string, scope []string, out *[]lang.Fn, recv map[string]string) {
	nameNode := syntax.Field(node, "name")
	if nameNode == nil {
		return
	}
	scope = append(append([]string(nil), scope...), text(nameNode, src))
	receiver := strings.Join(scope, "::")
	isModule := node.Kind() == "module"
	var body []*sitter.Node
	if b := syntax.Field(node, "body"); b != nil {
		body = syntax.NamedChildren(b)
	}
	extendSelf := false
	for _, item := range body {
		if item.Kind() == "call" {
			c := strings.Join(strings.Fields(text(item, src)), " ")
			extendSelf = extendSelf || (isModule && (c == "extend self" || c == "extend(self)"))
		}
	}
	moduleFunction, private := false, false
	// found keeps source order: a nested module's functions come where the module is.
	type entry struct {
		fn     *lang.Fn
		nested []lang.Fn
		recv   map[string]string
	}
	var found []entry
	var instance []*sitter.Node
	hidden := map[string]bool{}
	add := func(n *sitter.Node) {
		if f, ok := methodFn(path, n, src, lines); ok {
			found = append(found, entry{fn: &f})
		}
	}
	for _, item := range body {
		t := text(item, src)
		switch item.Kind() {
		case "identifier":
			switch t {
			case "module_function":
				moduleFunction = isModule
			case "private", "protected":
				private, moduleFunction = true, false
			case "public":
				private, moduleFunction = false, false
			}
		case "call":
			// `private()` with nothing inside changes the default visibility, like bare `private`.
			if name, ok := bareVisibility(t); ok {
				private = name != "public"
				moduleFunction = false
				continue
			}
			head := strings.FieldsFunc(t, func(r rune) bool { return r == ' ' || r == '(' })
			if len(head) == 0 {
				continue
			}
			switch head[0] {
			case "private_class_method", "private", "protected":
				for _, s := range symbols(t) {
					hidden[s] = true
				}
			case "public", "public_class_method":
				for _, s := range symbols(t) {
					delete(hidden, s)
				}
			case "module_function":
				for _, m := range instance {
					if n := syntax.Field(m, "name"); n != nil && strings.Contains(t, ":"+text(n, src)) {
						add(m)
					}
				}
			}
		case "singleton_method":
			if o := syntax.Field(item, "object"); o != nil && text(o, src) == "self" {
				add(item)
			}
		case "method":
			switch {
			case (moduleFunction || extendSelf) && !private:
				add(item)
			case !private:
				instance = append(instance, item)
			}
		case "singleton_class":
			privateHere := false
			if b := syntax.Field(item, "body"); b != nil {
				for _, m := range syntax.NamedChildren(b) {
					if m.Kind() == "identifier" && text(m, src) == "private" {
						privateHere = true
					}
					if m.Kind() == "call" {
						if name, ok := bareVisibility(text(m, src)); ok {
							privateHere = name != "public"
						}
					}
					if m.Kind() == "method" && !privateHere {
						add(m)
					}
				}
			}
		case "module", "class":
			e := entry{recv: map[string]string{}}
			namespaceInto(path, item, src, lines, scope, &e.nested, e.recv)
			found = append(found, e)
		}
	}
	for _, e := range found {
		if e.fn == nil {
			*out = append(*out, e.nested...)
			for k, v := range e.recv {
				if recv != nil {
					recv[k] = v
				}
			}
			continue
		}
		if hidden[e.fn.Name] {
			continue
		}
		*out = append(*out, *e.fn)
		if recv != nil {
			recv[e.fn.Name] = receiver
		}
	}
}

// bareVisibility is the name of a `private()`, `protected()` or `public()` call that names no
// method: it sets the default visibility of what follows.
func bareVisibility(call string) (string, bool) {
	for _, name := range []string{"private", "protected", "public"} {
		if rest, ok := strings.CutPrefix(call, name); ok {
			rest = strings.TrimSpace(rest)
			if rest, ok = strings.CutPrefix(rest, "("); ok && strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), ")")) == "" && strings.HasSuffix(strings.TrimSpace(rest), ")") {
				return name, true
			}
		}
	}
	return "", false
}

// symbols are the `:name` symbols a call names (`private :a, :b`).
func symbols(call string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(call, func(r rune) bool {
		return !(r == '_' || r == ':' || r == '?' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}) {
		if s, ok := strings.CutPrefix(w, ":"); ok {
			out = append(out, s)
		}
	}
	return out
}
