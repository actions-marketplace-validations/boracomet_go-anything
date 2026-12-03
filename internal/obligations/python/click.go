package python

// `click`: groups, commands and options, resolved at the end of the file because a group can
// receive its commands through `add_command` after the fact. The port of `python/click.rs`.

import (
	"fmt"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// clickObject is a click command or group defined by a decorated function.
type clickObject struct {
	key    string
	group  bool
	name   string
	detail *string
	line   int
	// parent is the key of the group that contains it, when known.
	parent *string
	flags  []flagDecl
}

// clickAdded is a command added to a group by `add_command` with a literal name.
type clickAdded struct {
	parent string
	name   string
	line   int
}

type clickState struct {
	objects        []clickObject
	added          []clickAdded
	addCommandSeen bool
	// called are the commands called in the file, outside any function: `hello()`,
	// `hello.main()`.
	called map[int]bool
}

// clickPackages are the packages that offer click's interface under another name.
var clickPackages = []string{"click", "rich_click", "asyncclick"}

func isClickPackage(name string) bool {
	for _, p := range clickPackages {
		if p == name {
			return true
		}
	}
	return false
}

// groupHelp: `help_option_names` of a group also applies to its subcommands, where it is not
// listed.
const groupHelp = "help_option_names of a group also name the help options of its subcommands; they are not listed there"

// autoEnvvar is the site of `auto_envvar_prefix`.
const autoEnvvar = "options are read from environment variables under auto_envvar_prefix; their names are not enumerated"

// contextInert are the keys of `context_settings` (`click.Context`) with no effect on the
// accepted options or on their names: `obj` (an object of the program), `default_map` (default
// values), `terminal_width`, `max_content_width`, `color` and `show_default` (the layout of the
// help), `resilient_parsing` (silence errors during completion) and `allow_interspersed_args`
// (the order of the arguments, not their names).
var contextInert = map[string]bool{
	"obj": true, "default_map": true, "terminal_width": true, "max_content_width": true,
	"color": true, "show_default": true, "resilient_parsing": true, "allow_interspersed_args": true,
}

// trimmedSuffixes are the suffixes that click 8.2 removes from a command name derived from a
// function name.
var trimmedSuffixes = []string{"_command", "_cmd", "_group", "_grp"}

type roleKind int

const (
	roleDeclares roleKind = iota
	roleOption
	// roleArgument: `@click.argument("name")`, a positional parameter.
	roleArgument
	roleNeutral
	// roleCustom: a decorator that is not click's and may add options.
	roleCustom
	// roleForeign: `@object.command()` on an imported object, with neither click nor typer in
	// the file.
	roleForeign
	roleOther
)

type role struct {
	kind   roleKind
	group  bool
	parent *string
	name   string // roleOption: the decorator; roleForeign: the receiver
}

// clickDecorated: the function `definition` may be a click command.
func (c *ctx) clickDecorated(definition *sitter.Node, decorators []*sitter.Node) {
	if definition.Kind() != "function_definition" {
		return
	}
	type declaration struct {
		group  bool
		parent *string
		call   *sitter.Node
	}
	var decl *declaration
	var flags []flagDecl
	type named struct {
		name string
		line int
	}
	var custom []named
	var foreign *named
	for _, decorator := range decorators {
		var expression *sitter.Node
		for _, n := range syntax.NamedChildren(decorator) {
			if n.Kind() != "comment" {
				expression = n
				break
			}
		}
		if expression == nil {
			continue
		}
		var call *sitter.Node
		target := expression
		if expression.Kind() == "call" {
			call = expression
			if f := call.ChildByFieldName("function"); f != nil {
				target = f
			}
		}
		line := syntax.Line(expression)
		r := c.clickRole(target)
		switch r.kind {
		case roleDeclares:
			decl = &declaration{r.group, r.parent, call}
		case roleOption:
			flags = append(flags, c.clickOption(r.name, call, line)...)
		case roleArgument:
			flags = append(flags, c.clickArgument(call, line)...)
		case roleNeutral:
		case roleCustom:
			custom = append(custom, named{c.text(target), line})
		case roleForeign:
			foreign = &named{r.name, line}
		}
	}
	if decl == nil {
		if foreign != nil {
			reason := fmt.Sprintf("a command is declared on %s, which comes from another module; it is not followed", foreign.name)
			c.unresolved(obligations.Command, foreign.line, reason)
			c.unresolved(obligations.Flag, foreign.line, reason)
		}
		return
	}
	c.clickDeclare(definition, decl.group, decl.parent, decl.call, flags)
	for _, n := range custom {
		c.unresolved(obligations.Flag, n.line, fmt.Sprintf("decorator %s may add options that are not enumerated", n.name))
		if decl.group {
			c.unresolved(obligations.Command, n.line, fmt.Sprintf("decorator %s may add commands that are not enumerated", n.name))
		}
	}
}

// clickRole is the role of a decorator for a function that is a click command.
func (c *ctx) clickRole(target *sitter.Node) role {
	q := c.qualify(target)
	if q != "" && isClickPackage(head(q)) {
		switch name := last(q); {
		case name == "command":
			return role{kind: roleDeclares}
		case name == "group":
			return role{kind: roleDeclares, group: true}
		case name == "option" || name == "version_option" || name == "password_option" ||
			name == "confirmation_option" || name == "help_option":
			return role{kind: roleOption, name: name}
		case name == "argument":
			return role{kind: roleArgument}
		// The decorators that pass the context or an object, and rich-click's help formatting:
		// nothing on the command line.
		case strings.HasPrefix(name, "pass_") || name == "make_pass_decorator" || name == "rich_config":
			return role{kind: roleNeutral}
		}
		// Any other click decorator may add options: a site.
		return role{kind: roleCustom}
	}
	if receiver, method, ok := c.methodCallOf(target); ok && (method == "command" || method == "group" || method == "callback") {
		if method != "callback" {
			if r := c.clickMember(receiver, method == "group"); r.kind != roleOther {
				return r
			}
		}
		// Neither click nor typer in the file, on an imported object: a command that cannot be
		// read.
		if !c.clickImported() && !c.imp.has("typer") && c.isReceived(receiver) {
			return role{kind: roleForeign, name: c.text(receiver)}
		}
		if method == "callback" {
			return role{kind: roleOther}
		}
	}
	if strings.HasPrefix(last(c.text(target)), "pass_") {
		return role{kind: roleNeutral}
	}
	switch {
	case q != "":
		switch head(q) {
		case "functools", "flask", "asyncio":
			return role{kind: roleNeutral}
		}
		return role{kind: roleCustom}
	case target.Kind() == "identifier":
		return role{kind: roleCustom}
	}
	return role{kind: roleOther}
}

// clickMember: `@receiver.command()` is a click command when the receiver is a group, or when
// it comes from elsewhere in a file that imports click.
func (c *ctx) clickMember(receiver *sitter.Node, group bool) role {
	v := c.valueOf(receiver)
	switch {
	case v.kind == valueKnown && v.v.kind == varClick:
		p := c.click.objects[v.v.id].key
		return role{kind: roleDeclares, group: group, parent: &p}
	case (v.kind == valueUnknown || v.kind == valueParam) && c.clickImported() && !c.imp.has("typer"):
		p := key(receiver, c.src)
		return role{kind: roleDeclares, group: group, parent: &p}
	}
	return role{kind: roleOther}
}

func (c *ctx) clickDeclare(function *sitter.Node, group bool, parent *string, call *sitter.Node, flags []flagDecl) {
	fn := function.ChildByFieldName("name")
	if fn == nil {
		return
	}
	functionName := c.text(fn)
	var a args
	if call != nil {
		a = readArgs(call, c.src)
	}
	at := syntax.Line(function)
	help := c.clickSettings(a, at)
	if group && len(help) > 0 {
		c.unresolved(obligations.Flag, at, groupHelp)
	}
	flags = append(flags, help...)
	var name string
	var detail *string
	if node := a.get(0, "name"); node != nil {
		if n, ok := literalString(node, c.src); ok {
			name = n
		} else {
			c.unresolved(obligations.Command, at, "command name is not a string literal")
			name, detail = derivedClick(functionName)
		}
	} else {
		name, detail = derivedClick(functionName)
	}
	c.recognise(obligations.Command, "click")
	c.recognise(obligations.Flag, "click")
	index := len(c.click.objects)
	c.click.objects = append(c.click.objects, clickObject{
		key: functionName, group: group, name: name, detail: detail, line: at, parent: parent, flags: flags,
	})
	tracked := c.varKey(fn)
	if tracked == "" {
		tracked = functionName
	}
	c.setVar(tracked, variable{kind: varClick, id: index})
}

// clickSettings: `context_settings` and `cls=`: what they change in the options of the command.
//
//   - `ignore_unknown_options`, `allow_extra_args`: undeclared arguments get through, a site;
//   - `auto_envvar_prefix`: each option reads a variable, a site on `env`;
//   - `help_option_names`: the help options, listed by name when it is a list of literals;
//   - `token_normalize_func`: options are recognised under other spellings, a site;
//   - the keys of contextInert, with no effect on the names;
//   - any other key, or a key or value that is not a literal: a site.
//
// `cls=` of a class that is not click's may add or rename commands and options.
func (c *ctx) clickSettings(a args, at int) []flagDecl {
	var help []flagDecl
	if settings := a.keyword("context_settings"); settings != nil {
		help = c.contextSettings(settings, at)
	}
	if cls := a.keyword("cls"); cls != nil {
		q := c.qualify(cls)
		if !(q != "" && (isClickPackage(head(q)) || head(q) == "typer")) {
			reason := fmt.Sprintf("command class %s may add or rename commands and options", c.text(cls))
			c.unresolved(obligations.Command, at, reason)
			c.unresolved(obligations.Flag, at, reason)
		}
	}
	return help
}

// contextSettings reads the entries of `context_settings`: a dictionary, `dict(...)`, or a name
// assigned once at module level to one of the two.
func (c *ctx) contextSettings(settings *sitter.Node, at int) []flagDecl {
	if settings.Kind() == "identifier" {
		if v := c.moduleAssignment(c.text(settings)); v != nil && (v.Kind() == "dictionary" || v.Kind() == "call") {
			settings = v
		}
	}
	type entry struct {
		key   string
		value *sitter.Node
	}
	var entries []entry
	opaque := false
	switch {
	case settings.Kind() == "dictionary":
		for _, pair := range syntax.NamedChildren(settings) {
			switch pair.Kind() {
			case "pair":
				k, v := pair.ChildByFieldName("key"), pair.ChildByFieldName("value")
				var key string
				var ok bool
				if k != nil {
					key, ok = literalString(k, c.src)
				}
				if ok && v != nil {
					entries = append(entries, entry{key, v})
				} else {
					opaque = true
				}
			case "comment":
			default:
				opaque = true
			}
		}
	case settings.Kind() == "call" && func() bool {
		f := settings.ChildByFieldName("function")
		return f != nil && c.text(f) == "dict"
	}():
		inner := readArgs(settings, c.src)
		opaque = inner.splat || len(inner.positional) > 0
		for _, k := range inner.keywords {
			entries = append(entries, entry{k.name, k.value})
		}
	default:
		opaque = true
	}
	if opaque {
		c.unresolved(obligations.Flag, at, "context_settings may accept arguments the command does not declare")
	}
	var help []flagDecl
	for _, e := range entries {
		off := c.text(e.value) == "False" || c.text(e.value) == "None"
		switch k := e.key; {
		case k == "ignore_unknown_options" || k == "allow_extra_args":
			if c.text(e.value) != "False" {
				c.unresolved(obligations.Flag, at, "context_settings may accept arguments the command does not declare")
			}
		case k == "auto_envvar_prefix":
			if c.text(e.value) != "None" {
				c.unresolved(obligations.Env, at, autoEnvvar)
			}
		case k == "help_option_names":
			if names, ok := literalStrings(e.value, c.src); ok {
				var dashed []string
				for _, n := range names {
					if strings.HasPrefix(n, "-") {
						dashed = append(dashed, n)
					}
				}
				if name, detail, ok := flagNames(dashed); ok {
					if detail == nil {
						detail = sp("help option")
					}
					help = append(help, flagDecl{name: name, detail: detail, line: at})
				}
			} else {
				c.unresolved(obligations.Flag, at, "help_option_names is not a list of string literals")
			}
		case k == "token_normalize_func" && !off:
			c.unresolved(obligations.Flag, at,
				"token_normalize_func changes how options are matched; the spellings accepted are not enumerated")
		case k == "token_normalize_func":
		case contextInert[k]:
		default:
			c.unresolved(obligations.Flag, at,
				fmt.Sprintf("context_settings key %s is not followed; it may change the options the command accepts", k))
		}
	}
	return help
}

// clickOption: the flags of a `@click.option(...)` or of one of click's ready-made option
// decorators: `version_option` (`--version`; its first positional argument is the version),
// `password_option` (`--password`), `confirmation_option` (`--yes`) and `help_option`
// (`--help`), under the names passed as arguments when there are any.
func (c *ctx) clickOption(kind string, call *sitter.Node, at int) []flagDecl {
	var a args
	if call != nil {
		a = readArgs(call, c.src)
	}
	c.clickEnvvars(a, at)
	skip := 0
	if kind == "version_option" {
		skip = 1
	}
	var literals []string
	missing := false
	given := 0
	for i, n := range a.positional {
		if i < skip {
			continue
		}
		given++
		if s, ok := literalString(n, c.src); ok {
			literals = append(literals, s)
		} else {
			missing = true
		}
	}
	if a.splat || missing {
		c.unresolved(obligations.Flag, at, "option names are not string literals")
	}
	var spellings []string
	for _, s := range literals {
		for _, p := range strings.Split(s, "/") {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "-") {
				spellings = append(spellings, p)
			}
		}
	}
	def := ""
	switch kind {
	case "version_option":
		def = "--version"
	case "password_option":
		def = "--password"
	case "confirmation_option":
		def = "--yes"
	case "help_option":
		def = "--help"
	}
	if given == 0 && !a.splat && def != "" {
		spellings = append(spellings, def)
	}
	if name, detail, ok := flagNames(spellings); ok {
		return []flagDecl{{name: name, detail: detail, line: at}}
	}
	return nil
}

// clickArgument: `@click.argument("name")`: a positional parameter, named as in the code.
func (c *ctx) clickArgument(call *sitter.Node, at int) []flagDecl {
	var a args
	if call != nil {
		a = readArgs(call, c.src)
	}
	c.clickEnvvars(a, at)
	var name string
	haveName := false
	if n := a.get(0, "name"); n != nil {
		name, haveName = literalString(n, c.src)
	}
	// `required=False` or a default value make the argument optional; `nargs=-1` (or more than
	// one value) makes it a list.
	optional := false
	if n := a.keyword("required"); n != nil && c.text(n) == "False" {
		optional = true
	}
	if a.keyword("default") != nil {
		optional = true
	}
	variadic := false
	if n := a.keyword("nargs"); n != nil {
		if v, err := strconv.ParseInt(strings.TrimSpace(c.text(n)), 10, 64); err == nil {
			variadic = !(v >= 0 && v <= 1)
		}
	}
	if haveName && !a.splat {
		return []flagDecl{{name: positionalName(name, optional, variadic), detail: sp("positional"), line: at}}
	}
	c.unresolved(obligations.Flag, at, "argument name is not a string literal")
	return nil
}

// clickEnvvars: `envvar="NAME"` or `envvar=["A", "B"]`: the option reads these variables.
func (c *ctx) clickEnvvars(a args, at int) {
	node := a.keyword("envvar")
	if node == nil {
		return
	}
	if names, ok := literalStrings(node, c.src); ok {
		for _, name := range names {
			c.foundIn(obligations.Env, name, at, nil, sp("option envvar"))
		}
		return
	}
	c.unresolved(obligations.Env, at, "environment variable name is not a string literal")
}

func (c *ctx) clickCall(call *sitter.Node) {
	c.clickCalled(call)
	if f := call.ChildByFieldName("function"); f != nil {
		if q := c.qualify(f); q != "" && isClickPackage(head(q)) {
			switch last(q) {
			case "Command", "Group", "MultiCommand", "CommandCollection":
				c.unresolved(obligations.Command, syntax.Line(call), "click command is built by a constructor, not a decorator")
			case "Option":
				c.unresolved(obligations.Flag, syntax.Line(call), "click option is built by a constructor, not a decorator")
			}
		}
	}
	if receiver, method, ok := methodCall(call, c.src); ok && method == "add_command" {
		v := c.valueOf(receiver)
		if c.clickImported() || (v.kind == valueKnown && v.v.kind == varClick) {
			c.clickAddCommand(call, receiver)
		}
	}
}

// clickCalled: `hello()`, `hello(args=...)` or `hello.main(...)` when the module loads (outside
// any function, or in a function the module calls): the command is the program.
func (c *ctx) clickCalled(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil {
		return
	}
	target := function
	if receiver, method, ok := methodCall(call, c.src); ok && method == "main" {
		target = receiver
	}
	if v := c.valueOf(target); v.kind == valueKnown && v.v.kind == varClick && c.runsAtLoad(call) {
		if c.click.called == nil {
			c.click.called = map[int]bool{}
		}
		c.click.called[v.v.id] = true
	}
}

func (c *ctx) clickAddCommand(call, receiver *sitter.Node) {
	c.click.addCommandSeen = true
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	parent := key(receiver, c.src)
	name, haveName := "", false
	if n := a.get(1, "name"); n != nil {
		name, haveName = literalString(n, c.src)
	}
	target, haveTarget := 0, false
	if len(a.positional) > 0 {
		if v := c.valueOf(a.positional[0]); v.kind == valueKnown && v.v.kind == varClick {
			target, haveTarget = v.v.id, true
		}
	}
	switch {
	case haveTarget:
		object := &c.click.objects[target]
		object.parent = &parent
		if haveName {
			object.name = name
			object.detail = nil
		}
	case haveName:
		c.click.added = append(c.click.added, clickAdded{parent, name, at})
	default:
		c.unresolved(obligations.Command, at, "command added with add_command is not defined in this file")
	}
}

// clickFinish files the commands and the options. A root group gives global options. A command
// with no group in the file is never a Command: called in the file, it is the program and its
// options have no scope; otherwise its attachment is elsewhere (`add_command` of another file,
// an entry point) and its options carry its name.
func (c *ctx) clickFinish() {
	state := c.click
	c.click = clickState{}
	byKey := map[string]int{}
	for i, o := range state.objects {
		if _, ok := byKey[o.key]; !ok {
			byKey[o.key] = i
		}
	}
	isRoot := func(i int) bool { return state.objects[i].parent == nil && state.objects[i].group }
	isLoose := func(i int) bool { return state.objects[i].parent == nil && !state.objects[i].group }
	path := func(start int) string {
		var names []string
		current := start
		for !isRoot(current) && len(names) < 32 {
			names = append(names, state.objects[current].name)
			p := state.objects[current].parent
			if p == nil {
				break
			}
			next, ok := byKey[*p]
			if !ok {
				break
			}
			current = next
		}
		for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
			names[i], names[j] = names[j], names[i]
		}
		return strings.Join(names, " ")
	}
	type foreignGroup struct {
		parent string
		line   int
	}
	var foreign []foreignGroup
	for index, object := range state.objects {
		if p := object.parent; p != nil {
			if _, known := byKey[*p]; !known {
				seen := false
				for _, f := range foreign {
					seen = seen || f.parent == *p
				}
				if !seen {
					foreign = append(foreign, foreignGroup{*p, object.line})
				}
			}
		}
		if object.parent == nil && !state.called[index] {
			var reason string
			if object.group {
				reason = fmt.Sprintf("click group %s is declared here but run or mounted elsewhere; its commands are named from it", object.name)
			} else {
				reason = fmt.Sprintf("click command %s is declared here but attached or run elsewhere", object.name)
			}
			c.unresolved(obligations.Command, object.line, reason)
			c.unresolved(obligations.Flag, object.line, reason)
		}
		p := path(index)
		var scope *string
		if !(isLoose(index) && state.called[index]) && p != "" {
			scope = sp(p)
		}
		if !isRoot(index) && !isLoose(index) {
			c.foundIn(obligations.Command, p, object.line, nil, object.detail)
		}
		for _, flag := range object.flags {
			c.foundIn(obligations.Flag, flag.name, flag.line, scope, flag.detail)
		}
	}
	for _, f := range foreign {
		reason := fmt.Sprintf("click group %s is not created in this file; the place of the commands added to it is not known here", f.parent)
		c.unresolved(obligations.Command, f.line, reason)
		c.unresolved(obligations.Flag, f.line, reason)
	}
	for _, added := range state.added {
		parent := ""
		if i, ok := byKey[added.parent]; ok {
			parent = path(i)
		}
		name := added.name
		if parent != "" {
			name = parent + " " + added.name
		}
		c.foundIn(obligations.Command, name, added.line, nil, nil)
	}
}

// methodCallOf is `receiver.method` of a decorator without a call: the receiver and the method.
func (c *ctx) methodCallOf(target *sitter.Node) (*sitter.Node, string, bool) {
	if target.Kind() != "attribute" {
		return nil, "", false
	}
	a, o := target.ChildByFieldName("attribute"), target.ChildByFieldName("object")
	if a == nil || o == nil {
		return nil, "", false
	}
	return o, c.text(a), true
}

// derivedClick is the name click derives from a function name: lowercase, `_` becomes `-`.
func derivedClick(function string) (string, *string) {
	name := strings.ReplaceAll(strings.ToLower(function), "_", "-")
	for _, s := range trimmedSuffixes {
		if strings.HasSuffix(strings.ToLower(function), s) {
			return name, sp("click 8.2 and later drop this name's suffix")
		}
	}
	return name, nil
}

// clickClass: a class that extends a click (or Typer) command or group: `get_command`,
// `list_commands` or `parse_args` supply commands and options there that are not read.
func (c *ctx) clickClass(class *sitter.Node) {
	bases := class.ChildByFieldName("superclasses")
	if bases == nil {
		return
	}
	for _, base := range syntax.NamedChildren(bases) {
		q := c.qualify(base)
		if q == "" {
			continue
		}
		click := isClickPackage(head(q)) && func() bool {
			switch last(q) {
			case "Command", "Group", "MultiCommand", "CommandCollection", "BaseCommand":
				return true
			}
			return false
		}()
		typer := head(q) == "typer" && (last(q) == "TyperGroup" || last(q) == "TyperCommand")
		if click || typer {
			name := ""
			if n := class.ChildByFieldName("name"); n != nil {
				name = c.text(n)
			}
			reason := fmt.Sprintf("class %s extends %s; the commands and options it supplies are not enumerated", name, q)
			c.unresolved(obligations.Command, syntax.Line(class), reason)
			c.unresolved(obligations.Flag, syntax.Line(class), reason)
			return
		}
	}
}

// clickImported: the file imports click or a package that reuses its interface.
func (c *ctx) clickImported() bool {
	for _, m := range clickPackages {
		if c.imp.has(m) {
			return true
		}
	}
	return false
}
