package ts

import (
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// What the file passes as text to an interpreter. The reference is `ts/strings.rs`.
//
//   - A command launched by a shell (`execSync('pg_dump "$DATABASE_URL"')`, `exec`, `spawn` with
//     `shell: true`, execa with `shell`, `$` of zx and Bun) reads the environment variables it
//     expands: a name written in clear is an obligation, a command built at runtime is a site.
//   - Evaluated code (`eval`, `new Function`, `vm.runInThisContext`, `new Worker(code, { eval:
//     true })`) can read and declare anything: a site in every surface family.

const (
	strBuiltCommand = "a shell command is built at runtime, so the environment variables it expands cannot be listed"
	strMaybeShell   = "a command that names environment variables may run through a shell (its options are not literal), so what it reads cannot be listed"
	strIndirect     = "a shell command expands a variable whose name is itself a variable (${!name})"
	strEvaluated    = "code is evaluated from a string, so the environment variables, arguments and routes it reads or declares cannot be listed"
	strShellDetail  = "expanded by a shell command"
	// strHole replaces the computed parts of a command: a control character, which is neither a
	// name nor a quote.
	strHole = "\x01"
)

// strShellSet are the variables the shell sets itself: not a setting that comes from the
// environment.
var strShellSet = []string{
	"BASH", "BASHPID", "BASH_LINENO", "BASH_REMATCH", "BASH_SOURCE", "BASH_VERSINFO", "BASH_VERSION",
	"EPOCHREALTIME", "EPOCHSECONDS", "EUID", "FUNCNAME", "GROUPS", "HOSTNAME", "HOSTTYPE", "IFS",
	"LINENO", "MACHTYPE", "OLDPWD", "OPTARG", "OPTIND", "OSTYPE", "PIPESTATUS", "PPID", "PS1", "PS2",
	"PS3", "PS4", "PWD", "RANDOM", "REPLY", "SECONDS", "SHLVL", "SRANDOM", "UID",
}

// strVMRunners are the functions of `vm` that run code given as text.
var strVMRunners = []string{"runInThisContext", "runInNewContext", "runInContext", "compileFunction"}

// strVMClasses are the classes of `vm` built on code given as text.
var strVMClasses = []string{"Script", "SourceTextModule"}

// strLauncher is how a function launches its command.
type strLauncher int

const (
	// strShellAlways: always through a shell: `exec`, `execSync`, `exec` of shelljs.
	strShellAlways strLauncher = iota + 1
	// strShellOption: through a shell only with the `shell` option: `spawn`, `execFile`, execa,
	// cross-spawn.
	strShellOption
)

// shellVarsResult are the names in a shell text: the variables expanded, and whether it expands
// one by indirection.
type shellVarsResult struct {
	names    []string
	indirect bool
}

// strNameLen: a shell variable name starts at chars[start]: its length.
func strNameLen(chars []rune, start int) int {
	end := start
	for end < len(chars) && (chars[end] == '_' || isASCIIAlnum(chars[end])) && !(end == start && chars[end] >= '0' && chars[end] <= '9') {
		end++
	}
	return end - start
}

func isASCIIAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// `NAME=value` at the head of a word (`X=1; ...`, `export X=1`, `X+=1`).
var (
	strAssigned = regexp.MustCompile("(?:^|[\\s;&|(`{])([A-Za-z_][A-Za-z0-9_]*)\\+?=")
	strForLoop  = regexp.MustCompile(`\bfor\s+([A-Za-z_][A-Za-z0-9_]*)\s+in\b`)
	strRead     = regexp.MustCompile(`\bread\b([^;&|\n]*)`)
)

// strAssignedNames are the names assigned in the command itself (`X=1; echo $X`, `for f in ...`,
// `read a b`): they are not reads of the environment.
func strAssignedNames(command string) []string {
	var names []string
	for _, re := range []*regexp.Regexp{strAssigned, strForLoop} {
		for _, m := range re.FindAllStringSubmatch(command, -1) {
			names = append(names, m[1])
		}
	}
	for _, m := range strRead.FindAllStringSubmatch(command, -1) {
		skipNext := false
		for _, token := range strings.Fields(m[1]) {
			if skipNext {
				skipNext = false
			} else if strings.HasPrefix(token, "-") {
				// The options of `read` that take a value.
				option := token[1:]
				skipNext = option != "" && strings.ContainsRune("pdnNtuai", rune(option[len(option)-1]))
			} else {
				var b strings.Builder
				for _, r := range token {
					if r != '_' && !isASCIIAlnum(r) {
						break
					}
					b.WriteRune(r)
				}
				if b.Len() > 0 {
					names = append(names, b.String())
				}
			}
		}
	}
	return names
}

// shellVars are the variables a POSIX shell text expands: `$NAME`, `${NAME}`, `${NAME:-default}`,
// `${#NAME}`, outside single quotes and outside `\$`. The special parameters (`$1`, `$?`, `$$`,
// `$@`), the `$(...)` substitution itself and the names assigned in the command are not
// environment variables.
func shellVars(command string) shellVarsResult {
	chars := []rune(command)
	assigned := strAssignedNames(command)
	var out shellVarsResult
	push := func(name string) {
		if name != "_" && !containsStr(strShellSet, name) && !containsStr(assigned, name) && !containsStr(out.names, name) {
			out.names = append(out.names, name)
		}
	}
	at := func(i int) (rune, bool) {
		if i < len(chars) {
			return chars[i], true
		}
		return 0, false
	}
	single, double := false, false
	i := 0
	for i < len(chars) {
		c := chars[i]
		if single {
			if c == '\'' {
				single = false
			}
			i++
			continue
		}
		switch {
		case c == '\\':
			i += 2
		case c == '\'' && !double:
			single = true
			i++
		case c == '"':
			double = !double
			i++
		case c == '$':
			next, has := at(i + 1)
			switch {
			case has && next == '{':
				j := i + 2
				indirect := false
				if r, ok := at(j); ok {
					switch r {
					// `${!name}`: the variable read is named by another one.
					case '!':
						indirect = true
						j++
					// `${#name}` is the length of `name`; `${#}` the number of arguments.
					case '#':
						if after, ok := at(j + 1); !(ok && after == '}') {
							j++
						}
					}
				}
				n := strNameLen(chars, j)
				if indirect && n > 0 {
					out.indirect = true
				} else if n > 0 {
					push(string(chars[j : j+n]))
				}
				i = j + n
			// `$'...'`: a C-style string, without expansion.
			case has && next == '\'' && !double:
				single = true
				i += 2
			// `$NAME`; `$1`, `$?`, `$$`, `$(` are not names.
			case has:
				n := strNameLen(chars, i+1)
				if n > 0 {
					push(string(chars[i+1 : i+1+n]))
				}
				i += 1 + n
			default:
				i++
			}
		default:
			i++
		}
	}
	return out
}

// commandText is the text of a command and whether it depends on computed values. The computed
// parts are replaced by a hole.
func (c *collector) strCommandText(n *sitter.Node, depth int) (string, bool) {
	if depth > maxDepth {
		return strHole, true
	}
	if t, ok := c.text(n); ok {
		return t, false
	}
	n = inner(n)
	if n == nil {
		return strHole, true
	}
	switch n.Kind() {
	case "template_string":
		return c.strTemplateText(n), hasChild(n, "template_substitution")
	case "binary_expression":
		if op := field(n, "operator"); op != nil && op.Kind() == "+" {
			left, l := c.strCommandText(field(n, "left"), depth+1)
			right, r := c.strCommandText(field(n, "right"), depth+1)
			return left + right, l || r
		}
	case "identifier":
		name := c.nodeText(n)
		if !c.bindings.isAmbiguous(name) {
			if value, literal, known := c.constants.stringOf(name); known && literal {
				return value, false
			}
			return strHole, true
		}
	}
	return strHole, true
}

// strTemplateText are the written parts of a template, its expressions replaced by a hole.
func (c *collector) strTemplateText(t *sitter.Node) string {
	var b strings.Builder
	for _, ch := range syntax.NamedChildren(t) {
		switch ch.Kind() {
		case "string_fragment", "escape_sequence":
			b.WriteString(c.nodeText(ch))
		case "template_substitution":
			b.WriteString(strHole)
		}
	}
	return b.String()
}

// strBool reads the value of a `shell`-like option: known false when it is not a literal.
func strBool(value *sitter.Node) (shell, known bool) {
	if value == nil {
		return false, false
	}
	switch inner(value).Kind() {
	case "true":
		return true, true
	case "false":
		return false, true
	case "string":
		return true, true
	}
	return false, false
}

func strHasSpread(obj *sitter.Node) bool {
	for _, p := range children(obj) {
		if p.Kind() == "spread_element" {
			return true
		}
	}
	return false
}

// strShellOption is what a launcher's `shell` option says: a shell, none, or unknown (known false:
// options in a variable, spread, computed value).
func (c *collector) strShellOption(arguments []*sitter.Node) (shell, known bool) {
	var rest []*sitter.Node
	if len(arguments) > 1 {
		rest = arguments[1:]
	}
	var options *sitter.Node
	for i := len(rest) - 1; i >= 0; i-- {
		if o := objectOf(rest[i]); o != nil {
			options = o
			break
		}
	}
	if options == nil {
		// No options object written: a computed argument other than a list can be one.
		for _, a := range rest {
			switch inner(a).Kind() {
			case "array", "string", "template_string":
			default:
				return false, false
			}
		}
		return false, true
	}
	if value := c.prop(options, "shell"); value != nil {
		return strBool(value)
	}
	if strHasSpread(options) {
		return false, false
	}
	return false, true
}

// strShellOptionAt is the `shell` option of the object at index.
func (c *collector) strShellOptionAt(arguments []*sitter.Node, index int) (shell, known bool) {
	if index >= len(arguments) {
		return false, false
	}
	options := objectOf(arguments[index])
	if options == nil {
		return false, false
	}
	return strBool(c.prop(options, "shell"))
}

// findStrings reads the shell commands and the evaluated strings of the file.
func (c *collector) findStrings(root *sitter.Node) {
	aliases := map[string]strLauncher{}
	// An alias of an alias can be declared before it: read again until nothing changes.
	for i := 0; i < 4; i++ {
		before := len(aliases)
		c.strReadAliases(root, aliases)
		if len(aliases) == before {
			break
		}
	}
	f := &strFinder{c: c, aliases: aliases}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call_expression":
			if a := field(n, "arguments"); a != nil && a.Kind() == "template_string" {
				f.tagged(n)
			} else {
				f.launch(n)
				f.evaluatedCall(n)
			}
		case "new_expression":
			f.evaluatedNew(n)
		}
		return true
	})
}

// strReadAliases: `const run = promisify(exec)`, `const sh = execSync`: other names for a launcher.
func (c *collector) strReadAliases(root *sitter.Node, aliases map[string]strLauncher) {
	syntax.Walk(root, func(n *sitter.Node) bool {
		if n.Kind() != "variable_declarator" {
			return true
		}
		id, init := field(n, "name"), field(n, "value")
		if id == nil || id.Kind() != "identifier" || init == nil {
			return true
		}
		name := c.nodeText(id)
		var target *sitter.Node
		if call := asCall(init); call != nil {
			if c.strIsPromisify(call) {
				if a := args(call); len(a) > 0 {
					target = a[0]
				}
			}
		} else {
			target = init
		}
		if !c.bindings.isAmbiguous(name) && target != nil {
			if l, ok := c.strLauncherOf(aliases, target); ok {
				aliases[name] = l
			}
		}
		return true
	})
}

// strIsModule: n is the whole `pkg` module: a default or namespace import, or `require(pkg)`
// written in place (the reference's `is_module`, which env.rs owns).
func (c *collector) strIsModule(n *sitter.Node, pkg string) bool {
	n = inner(n)
	if n == nil {
		return false
	}
	if name, ok := c.ident(n); ok {
		p, imported, found := c.imports.localOf(name)
		return !c.bindings.isAmbiguous(name) && found && p == pkg && imported == ""
	}
	if spec, ok := c.requireCall(n); ok {
		return packageOf(spec) == pkg
	}
	return false
}

// strIsPromisify: `promisify(f)` or `util.promisify(f)`.
func (c *collector) strIsPromisify(call *sitter.Node) bool {
	if m, ok := c.method(call); ok {
		if m != "promisify" {
			return false
		}
		member := callee(call)
		return member != nil && (member.Kind() == "member_expression" || member.Kind() == "subscript_expression") && c.strIsModule(object(member), "util")
	}
	name, ok := c.ident(callee(call))
	if !ok {
		return false
	}
	p, imported, found := c.imports.localOf(name)
	return found && p == "util" && imported == "promisify"
}

// strLauncherOf is how the called function launches its command, if it is a known launcher.
func (c *collector) strLauncherOf(aliases map[string]strLauncher, fn *sitter.Node) (strLauncher, bool) {
	fn = inner(fn)
	if fn == nil {
		return 0, false
	}
	if name, ok := c.ident(fn); ok {
		if c.bindings.isAmbiguous(name) {
			return 0, false
		}
		if l, ok := aliases[name]; ok {
			return l, true
		}
		pkg, imported, found := c.imports.localOf(name)
		if !found {
			return 0, false
		}
		return strByName(pkg, imported, imported != "")
	}
	member := asMember(fn)
	if member == nil {
		return 0, false
	}
	name, ok := c.memberName(member)
	if !ok {
		return 0, false
	}
	obj := object(member)
	for _, pkg := range []string{"child_process", "execa", "cross-spawn", "shelljs"} {
		if c.strIsModule(obj, pkg) {
			if l, ok := strByName(pkg, name, true); ok {
				return l, true
			}
			break
		}
	}
	// `execa.sync(...)` of an `execa` imported as default (execa 5).
	root, ok := c.ident(obj)
	if !ok {
		return 0, false
	}
	pkg, imported, found := c.imports.localOf(root)
	if !found {
		return 0, false
	}
	if pkg == "execa" && (imported == "" || imported == "execa") {
		return strShellOption, true
	}
	if pkg == "cross-spawn" && name == "sync" {
		return strShellOption, true
	}
	return 0, false
}

// strByName is a launcher by its package and the imported name (named false: default export).
func strByName(pkg, imported string, named bool) (strLauncher, bool) {
	switch pkg {
	case "child_process":
		switch {
		case named && (imported == "exec" || imported == "execSync"):
			return strShellAlways, true
		case named && containsStr([]string{"spawn", "spawnSync", "execFile", "execFileSync"}, imported):
			return strShellOption, true
		}
	case "shelljs":
		if named && imported == "exec" {
			return strShellAlways, true
		}
	case "cross-spawn":
		return strShellOption, true
	case "execa":
		if !named || containsStr([]string{"execa", "execaSync", "execaCommand", "execaCommandSync", "sync", "command", "commandSync"}, imported) {
			return strShellOption, true
		}
	}
	return 0, false
}

type strFinder struct {
	c       *collector
	aliases map[string]strLauncher
}

// shellCommand: the names of a command launched by a shell; a site if it is built at runtime.
func (f *strFinder) shellCommand(text string, computed bool, n *sitter.Node) {
	vars := shellVars(text)
	for _, name := range vars.names {
		f.c.add(obligations.Env, name, n, "", strShellDetail)
	}
	if vars.indirect {
		f.c.unresolved(obligations.Env, n, strIndirect)
	}
	if computed {
		f.c.unresolved(obligations.Env, n, strBuiltCommand)
	}
}

func (f *strFinder) launch(call *sitter.Node) {
	c := f.c
	kind, ok := c.strLauncherOf(f.aliases, callee(call))
	if !ok {
		return
	}
	arguments := args(call)
	if len(arguments) == 0 {
		return
	}
	shell, known := true, true
	if kind == strShellOption {
		shell, known = c.strShellOption(arguments)
	}
	if known && !shell {
		return
	}
	// The command, then the argument list the shell receives joined to it.
	command, computed := c.strPart(arguments[0])
	if kind == strShellOption && len(arguments) > 1 {
		if list := inner(arguments[1]); list != nil && list.Kind() == "array" {
			for _, element := range children(list) {
				part, comp := c.strPart(element)
				command = command + " " + part
				computed = computed || comp
			}
		}
	}
	if !known {
		// Maybe a shell: a site if the written command names variables.
		vars := shellVars(command)
		if len(vars.names) > 0 || vars.indirect {
			c.unresolved(obligations.Env, call, strMaybeShell)
		}
		return
	}
	f.shellCommand(command, computed, call)
}

// strPart is the text of an argument or an element: a spread is a hole.
func (c *collector) strPart(n *sitter.Node) (string, bool) {
	if n.Kind() == "spread_element" {
		return strHole, true
	}
	return c.strCommandText(n, 0)
}

// tagged: the `$` template of zx or Bun is a shell whose inserted values are escaped, so only the
// written parts expand variables.
func (f *strFinder) tagged(call *sitter.Node) {
	if f.isShellTag(callee(call)) {
		f.shellCommand(f.c.strTemplateText(field(call, "arguments")), false, call)
	}
}

func (f *strFinder) isShellTag(tag *sitter.Node) bool {
	c := f.c
	tag = inner(tag)
	if tag == nil {
		return false
	}
	if name, ok := c.ident(tag); ok {
		if name != "$" || c.bindings.isAmbiguous(name) {
			return false
		}
		if pkg, _, found := c.imports.localOf(name); found {
			return pkg == "zx" || pkg == "bun"
		}
		// The global `$` of `zx/globals` (or of a script launched by zx).
		return !c.bindings.isBound(name) && c.imports.has("zx")
	}
	// `Bun.$`, `$.sync` of zx.
	if member := asMember(tag); member != nil {
		if name, ok := c.ident(object(member)); ok && name == "Bun" {
			if m, ok := c.memberName(member); ok && m == "$" {
				return true
			}
		}
		return f.isShellTag(object(member))
	}
	// `$({ cwd })` of zx; `$({ shell: true })` of execa.
	if call := asCall(tag); call != nil {
		if f.isShellTag(callee(call)) {
			return true
		}
		if name, ok := c.ident(callee(call)); ok {
			if pkg, imported, found := c.imports.localOf(name); found && pkg == "execa" && imported == "$" {
				shell, known := c.strShellOptionAt(args(call), 0)
				return known && shell
			}
		}
	}
	return false
}

// evaluatedCall: `eval(...)`, `Function(...)`, `vm.runInThisContext(...)`.
func (f *strFinder) evaluatedCall(call *sitter.Node) {
	c := f.c
	fn := inner(callee(call))
	if fn == nil {
		return
	}
	// `(0, eval)(code)`: an indirect call, evaluated just the same.
	if fn.Kind() == "sequence_expression" {
		if elems := children(fn); len(elems) > 0 {
			fn = inner(elems[len(elems)-1])
		}
	}
	evaluated := false
	if name, ok := c.ident(fn); ok {
		if name == "eval" || name == "Function" {
			evaluated = !c.bindings.isBound(name)
		} else if !c.bindings.isAmbiguous(name) {
			if p, imported, found := c.imports.localOf(name); found && p == "vm" && imported != "" && containsStr(strVMRunners, imported) {
				evaluated = true
			}
		}
	} else if m := asMember(fn); m != nil {
		name, _ := c.memberName(m)
		switch {
		case name == "eval":
			if o, ok := c.ident(object(m)); ok {
				evaluated = o == "globalThis" || o == "global" || o == "window" || o == "self"
			}
		case containsStr(strVMRunners, name):
			evaluated = c.strIsModule(object(m), "vm")
		}
	}
	if evaluated && len(args(call)) > 0 {
		f.evaluated(call)
	}
}

// evaluatedNew: `new Function(code)`, `new vm.Script(code)`, `new Worker(code, { eval: true })`.
func (f *strFinder) evaluatedNew(n *sitter.Node) {
	c := f.c
	fn := inner(field(n, "constructor"))
	if fn == nil {
		return
	}
	class := false
	if name, ok := c.ident(fn); ok {
		if name == "Function" && !c.bindings.isBound("Function") {
			class = true
		} else if !c.bindings.isAmbiguous(name) {
			if p, imported, found := c.imports.localOf(name); found && p == "vm" && imported != "" && containsStr(strVMClasses, imported) {
				class = true
			}
		}
	} else if m := asMember(fn); m != nil {
		if name, ok := c.memberName(m); ok && containsStr(strVMClasses, name) && c.strIsModule(object(m), "vm") {
			class = true
		}
	}
	arguments := args(n)
	workerEval := false
	if c.strLastNameIs(fn, "Worker") && len(arguments) > 1 {
		if o := objectOf(arguments[1]); o != nil {
			if v := c.prop(o, "eval"); v != nil {
				workerEval = inner(v).Kind() != "false"
			}
		}
	}
	if (class && len(arguments) > 0) || workerEval {
		f.evaluated(n)
	}
}

func (f *strFinder) evaluated(n *sitter.Node) {
	for _, fam := range []obligations.Family{obligations.Env, obligations.Command, obligations.Flag, obligations.Route} {
		f.c.unresolved(fam, n, strEvaluated)
	}
}

func (c *collector) strLastNameIs(n *sitter.Node, name string) bool {
	if id, ok := c.ident(n); ok {
		return id == name
	}
	m, ok := c.memberName(asMember(n))
	return ok && m == name
}
