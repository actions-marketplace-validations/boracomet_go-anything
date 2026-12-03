package python

// `typer`: applications, commands, callbacks and sub-applications, resolved at the end of the
// file. The port of `python/typer.rs`.

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// typerCommand is a Typer command: its name and its options.
type typerCommand struct {
	name  string
	line  int
	flags []flagDecl
}

type typerApp struct {
	// name is the name given to `typer.Typer(name=...)`.
	name *string
	// external: the application comes from another file: not all of its commands are visible.
	external bool
	commands []typerCommand
	// callbacks are the options of the callbacks (`@app.callback()`).
	callbacks   []flagDecl
	hasCallback bool
	// line is where the application is created, or its first command when it comes from
	// elsewhere.
	line int
}

// typerLink is `parent.add_typer(sub, name=...)`.
type typerLink struct {
	parent string
	sub    *string
	name   *string
	line   int
}

type typerState struct {
	apps  map[string]*typerApp
	links []typerLink
	// run are the applications run when the module loads (`app()`).
	run map[string]bool
}

func (s *typerState) keys() []string {
	keys := make([]string, 0, len(s.apps))
	for k := range s.apps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// specKind is what a function parameter is for Typer.
type specKind int

const (
	specOption specKind = iota
	specArgument
)

type typerSpec struct {
	kind specKind
	call *sitter.Node
}

// typerApp: `key = typer.Typer(...)`.
func (c *ctx) typerApp(key string, call *sitter.Node) {
	a := readArgs(call, c.src)
	var name *string
	if n := a.keyword("name"); n != nil {
		if s, ok := literalString(n, c.src); ok {
			name = &s
		}
	}
	c.recognise(obligations.Command, "typer")
	c.recognise(obligations.Flag, "typer")
	if len(c.clickSettings(a, syntax.Line(call))) > 0 {
		c.unresolved(obligations.Flag, syntax.Line(call),
			"help_option_names of a Typer app name the help options of every command; they are not listed there")
	}
	app := c.typerEntry(key)
	app.name = name
	app.line = syntax.Line(call)
}

func (c *ctx) typerEntry(key string) *typerApp {
	if c.typer.apps == nil {
		c.typer.apps = map[string]*typerApp{}
	}
	app, ok := c.typer.apps[key]
	if !ok {
		app = &typerApp{}
		c.typer.apps[key] = app
	}
	return app
}

// typerDecorated: a function decorated by `@app.command(...)` or `@app.callback(...)`.
func (c *ctx) typerDecorated(definition *sitter.Node, decorators []*sitter.Node) {
	if definition.Kind() != "function_definition" {
		return
	}
	for _, decorator := range decorators {
		for _, n := range syntax.NamedChildren(decorator) {
			if n.Kind() == "call" {
				c.typerRegister(n, definition)
				break
			}
		}
	}
}

// typerRegister registers `function` as a command or callback if `call` is `app.command(...)`
// or `app.callback(...)` on a Typer application.
func (c *ctx) typerRegister(call, function *sitter.Node) {
	receiver, method, ok := methodCall(call, c.src)
	if !ok {
		return
	}
	appKey, ok := c.typerReceiver(receiver)
	if !ok {
		return
	}
	at := syntax.Line(call)
	var name *string
	switch method {
	case "callback":
	case "command":
		n, ok := c.commandName(call, function)
		if !ok {
			return
		}
		name = &n
	default:
		return
	}
	help := c.clickSettings(readArgs(call, c.src), at)
	flags := c.typerFlags(function)
	flags = append(flags, help...)
	if c.typer.apps == nil {
		c.typer.apps = map[string]*typerApp{}
	}
	app, exists := c.typer.apps[appKey]
	if !exists {
		app = &typerApp{external: true, line: at}
		c.typer.apps[appKey] = app
	}
	if name == nil {
		app.hasCallback = true
		app.callbacks = append(app.callbacks, flags...)
		return
	}
	app.commands = append(app.commands, typerCommand{name: *name, line: syntax.Line(call), flags: flags})
}

// commandName is the name of a command: the literal argument, otherwise the function's; not ok
// (and an unenumerated site) when the argument is not a literal.
func (c *ctx) commandName(call, function *sitter.Node) (string, bool) {
	a := readArgs(call, c.src)
	if node := a.get(0, "name"); node != nil {
		name, ok := literalString(node, c.src)
		if !ok {
			c.unresolved(obligations.Command, syntax.Line(call), "command name is not a string literal")
		}
		return name, ok
	}
	if n := function.ChildByFieldName("name"); n != nil {
		return derivedTyper(c.text(n)), true
	}
	return "", false
}

// typerReceiver is the key of the application that `receiver` names, if it is a Typer
// application.
func (c *ctx) typerReceiver(receiver *sitter.Node) (string, bool) {
	v := c.valueOf(receiver)
	switch {
	case v.kind == valueKnown && v.v.kind == varTyper && v.v.key != "":
		return v.v.key, true
	case v.kind == valueKnown && v.v.kind == varTyper:
		k := c.varKey(receiver)
		return k, k != ""
	case (v.kind == valueUnknown || v.kind == valueParam) && c.imp.has("typer") && !c.clickImported():
		k := c.varKey(receiver)
		return k, k != ""
	}
	return "", false
}

func (c *ctx) typerCall(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil {
		return
	}
	if v := c.valueOf(function); v.kind == valueKnown && v.v.kind == varTyper && c.runsAtLoad(call) {
		app := v.v.key
		if app == "" {
			app = c.varKey(function)
		}
		if c.typer.run == nil {
			c.typer.run = map[string]bool{}
		}
		c.typer.run[app] = true
	}
	switch {
	case c.qualify(function) == "typer.run":
		c.typerRun(call)
	case function.Kind() == "call":
		c.typerApplied(call, function)
	default:
		if receiver, method, ok := methodCall(call, c.src); ok && method == "add_typer" {
			if parent, ok := c.typerReceiver(receiver); ok {
				c.typerLink(call, parent)
			}
		}
	}
}

// typerRun: `typer.run(main)`: the program is the function.
func (c *ctx) typerRun(call *sitter.Node) {
	a := readArgs(call, c.src)
	var function *sitter.Node
	if n := a.get(0, "function"); n != nil {
		function = c.functions[c.text(n)]
	}
	c.recognise(obligations.Flag, "typer")
	if function == nil {
		c.unresolved(obligations.Command, syntax.Line(call), "typer.run is given a function that is not defined in this file")
		return
	}
	for _, flag := range c.typerFlags(function) {
		c.foundIn(obligations.Flag, flag.name, flag.line, nil, flag.detail)
	}
}

// typerApplied: `app.command("name")(function)`: the decorator applied by hand.
func (c *ctx) typerApplied(call, decorator *sitter.Node) {
	if _, m, ok := methodCall(decorator, c.src); !ok || (m != "command" && m != "callback") {
		return
	}
	a := readArgs(call, c.src)
	var function *sitter.Node
	if len(a.positional) > 0 {
		function = c.functions[c.text(a.positional[0])]
	}
	switch {
	case function != nil:
		c.typerRegister(decorator, function)
	case c.typerReceiverOf(decorator):
		c.unresolved(obligations.Command, syntax.Line(call), "command is registered with a function that is not defined in this file")
	}
}

func (c *ctx) typerReceiverOf(call *sitter.Node) bool {
	r, _, ok := methodCall(call, c.src)
	if !ok {
		return false
	}
	_, ok = c.typerReceiver(r)
	return ok
}

func (c *ctx) typerLink(call *sitter.Node, parent string) {
	a := readArgs(call, c.src)
	l := typerLink{parent: parent, line: syntax.Line(call)}
	if sub := a.get(0, "typer_instance"); sub != nil {
		if k := c.varKey(sub); k != "" {
			l.sub = &k
		}
	}
	if n := a.keyword("name"); n != nil {
		if s, ok := literalString(n, c.src); ok {
			l.name = &s
		}
	}
	c.typer.links = append(c.typer.links, l)
}

// typerFlags are the options of a Typer function, in order; the `envvar`s are noted on the way.
func (c *ctx) typerFlags(function *sitter.Node) []flagDecl {
	parameters := function.ChildByFieldName("parameters")
	if parameters == nil {
		return nil
	}
	var flags []flagDecl
	for _, parameter := range syntax.NamedChildren(parameters) {
		var name, annotation, def *sitter.Node
		switch parameter.Kind() {
		case "typed_parameter":
			for _, ch := range syntax.NamedChildren(parameter) {
				if ch.Kind() == "identifier" {
					name = ch
					break
				}
			}
			annotation = parameter.ChildByFieldName("type")
		case "default_parameter":
			name = parameter.ChildByFieldName("name")
			def = parameter.ChildByFieldName("value")
		case "typed_default_parameter":
			name = parameter.ChildByFieldName("name")
			annotation = parameter.ChildByFieldName("type")
			def = parameter.ChildByFieldName("value")
		case "identifier":
			name = parameter
		default:
			continue
		}
		if name == nil {
			continue
		}
		pname := c.text(name)
		if pname == "self" || pname == "cls" {
			continue
		}
		sp_ := c.parameterSpec(annotation, def)
		line := syntax.Line(parameter)
		switch {
		case sp_.kind == specOption:
			if f, ok := c.parameterFlag(pname, annotation, def, sp_.call, line); ok {
				flags = append(flags, f)
			}
		case !c.isContext(annotation):
			if sp_.call != nil {
				a := readArgs(sp_.call, c.src)
				c.clickEnvvars(a, line)
			}
			optional := c.argumentIsOptional(def, sp_.call)
			variadic := annotation != nil && c.isCollection(annotation)
			flags = append(flags, flagDecl{name: positionalName(pname, optional, variadic), detail: sp("positional"), line: line})
		}
	}
	return flags
}

// argumentIsOptional: the parameter has a default value: the parameter's own, or the one
// `typer.Argument(...)` gives (`...` means required).
func (c *ctx) argumentIsOptional(def, call *sitter.Node) bool {
	hasDefault := func(n *sitter.Node) bool {
		a := readArgs(n, c.src)
		given := a.get(0, "default")
		return (given != nil && given.Kind() != "ellipsis") || a.keyword("default_factory") != nil
	}
	switch {
	case def != nil && call != nil && def.Id() == call.Id():
		return hasDefault(call)
	case def != nil:
		return def.Kind() != "ellipsis"
	case call != nil:
		return hasDefault(call)
	}
	return false
}

// isCollection: the annotation is a list, a set or a tuple: the argument takes several values.
func (c *ctx) isCollection(annotation *sitter.Node) bool {
	found := false
	syntax.Walk(annotation, func(n *sitter.Node) bool {
		if n.Kind() == "identifier" {
			switch c.text(n) {
			case "List", "list", "Sequence", "Set", "set", "Tuple", "tuple", "Iterable":
				found = true
			}
		}
		return true
	})
	return found
}

// isContext: the annotation is the context Typer injects (`typer.Context`), not an argument.
func (c *ctx) isContext(annotation *sitter.Node) bool {
	found := false
	if annotation != nil {
		syntax.Walk(annotation, func(n *sitter.Node) bool {
			if n.Kind() == "identifier" || n.Kind() == "attribute" {
				if q := c.qualify(n); q != "" && (head(q) == "typer" || head(q) == "click") && last(q) == "Context" {
					found = true
				}
			}
			return true
		})
	}
	return found
}

// parameterSpec: `typer.Option(...)` or `typer.Argument(...)` in the default value or in
// `Annotated[...]`. Without them, a default value makes an option and its absence an argument.
func (c *ctx) parameterSpec(annotation, def *sitter.Node) typerSpec {
	var candidates []*sitter.Node
	if def != nil {
		candidates = append(candidates, def)
	}
	if annotation != nil {
		syntax.Walk(annotation, func(n *sitter.Node) bool {
			if n.Kind() == "call" {
				candidates = append(candidates, n)
			}
			return true
		})
	}
	for _, node := range candidates {
		f := node.ChildByFieldName("function")
		if f == nil {
			continue
		}
		q := c.qualify(f)
		if q == "" {
			continue
		}
		switch [2]string{head(q), last(q)} {
		case [2]string{"typer", "Option"}:
			return typerSpec{specOption, node}
		case [2]string{"typer", "Argument"}:
			return typerSpec{specArgument, node}
		}
	}
	if def != nil {
		return typerSpec{kind: specOption}
	}
	return typerSpec{kind: specArgument}
}

func (c *ctx) parameterFlag(name string, annotation, def, call *sitter.Node, at int) (flagDecl, bool) {
	var a args
	if call != nil {
		a = readArgs(call, c.src)
	}
	c.clickEnvvars(a, at)
	var spellings []string
	for _, n := range a.positional {
		if s, ok := literalString(n, c.src); ok {
			for _, p := range strings.Split(s, "/") {
				p = strings.TrimSpace(p)
				if strings.HasPrefix(p, "-") {
					spellings = append(spellings, p)
				}
			}
		}
	}
	if n, detail, ok := flagNames(spellings); ok {
		return flagDecl{name: n, detail: detail, line: at}, true
	}
	long := "--" + strings.ReplaceAll(name, "_", "-")
	var detail *string
	if c.isBoolean(annotation, def, a) {
		detail = sp("--no-" + strings.ReplaceAll(name, "_", "-"))
	}
	return flagDecl{name: long, detail: detail, line: at}, true
}

// isBoolean: the parameter is a boolean: annotation `bool`, `True`/`False` as default.
func (c *ctx) isBoolean(annotation, def *sitter.Node, a args) bool {
	literal := func(n *sitter.Node) bool { return n.Kind() == "true" || n.Kind() == "false" }
	return (def != nil && literal(def)) ||
		(len(a.positional) > 0 && literal(a.positional[0])) ||
		(annotation != nil && c.mentionsBool(annotation, 0))
}

// mentionsBool: `bool` appears in the type, outside calls (`Annotated[str,
// typer.Option(help="bool")]`).
func (c *ctx) mentionsBool(node *sitter.Node, depth int) bool {
	switch node.Kind() {
	case "identifier":
		return c.text(node) == "bool"
	case "call", "string":
		return false
	}
	if depth >= maxChain {
		return false
	}
	for _, ch := range syntax.NamedChildren(node) {
		if c.mentionsBool(ch, depth+1) {
			return true
		}
	}
	return false
}

// typerFinish files the commands and the options. A root application (that nothing in this file
// mounts) is the program only if the module runs it; otherwise it is mounted or started
// elsewhere, its names are relative and a site says so. An application with a single command and
// no callback runs that command as the program: no Command, options without a scope; when not
// run here, its options carry the command's name.
func (c *ctx) typerFinish() {
	state := c.typer
	c.typer = typerState{}
	for _, link := range state.links {
		c.typerLinkFound(&state, link)
	}
	for _, key := range state.keys() {
		app := state.apps[key]
		path := typerPathOf(&state, key)
		mounted := false
		for _, l := range state.links {
			if l.sub != nil && *l.sub == key {
				mounted = true
			}
		}
		run := state.run[key]
		if !mounted && !run {
			var reason string
			if app.external {
				reason = fmt.Sprintf("typer app %s is not created in this file; the place of its commands is not known here", shown(key))
			} else {
				reason = fmt.Sprintf("typer app %s is declared here but run or mounted elsewhere", shown(key))
			}
			c.unresolved(obligations.Command, app.line, reason)
			c.unresolved(obligations.Flag, app.line, reason)
		}
		linked := false
		for _, l := range state.links {
			if l.parent == key {
				linked = true
			}
		}
		single := len(path) == 0 && !app.external && !linked && len(app.commands) == 1 && !app.hasCallback
		var scope *string
		if len(path) > 0 {
			scope = sp(strings.Join(path, " "))
		}
		for _, flag := range app.callbacks {
			c.foundIn(obligations.Flag, flag.name, flag.line, scope, flag.detail)
		}
		for _, command := range app.commands {
			full := strings.Join(append(append([]string(nil), path...), command.name), " ")
			var sc *string
			switch {
			case single && run:
			case single:
				sc = sp(full)
			default:
				c.foundIn(obligations.Command, full, command.line, nil, nil)
				sc = sp(full)
			}
			for _, flag := range command.flags {
				c.foundIn(obligations.Flag, flag.name, flag.line, sc, flag.detail)
			}
		}
	}
}

// typerLinkFound: the name of a sub-application, its command and the note when its content is
// elsewhere.
func (c *ctx) typerLinkFound(state *typerState, link typerLink) {
	var sub *typerApp
	if link.sub != nil {
		sub = state.apps[*link.sub]
	}
	var name string
	switch {
	case link.name != nil:
		name = *link.name
	case sub != nil && sub.name != nil:
		name = *sub.name
	default:
		c.unresolved(obligations.Command, link.line, "sub-application is added without a name that is a string literal")
		return
	}
	full := append(typerPathOf(state, link.parent), name)
	c.foundIn(obligations.Command, strings.Join(full, " "), link.line, nil, nil)
	if sub == nil || sub.external {
		c.unresolved(obligations.Command, link.line,
			fmt.Sprintf("sub-application \"%s\" commands are nested; listed commands under it are relative", name))
	}
}

// typerPathOf is the names of the commands that lead to the application `key`, from the root
// down to it.
func typerPathOf(state *typerState, key string) []string {
	var names []string
	current := key
	for {
		var link *typerLink
		for i := range state.links {
			if state.links[i].sub != nil && *state.links[i].sub == current {
				link = &state.links[i]
				break
			}
		}
		if link == nil || len(names) >= 32 {
			break
		}
		var name string
		switch {
		case link.name != nil:
			name = *link.name
		case state.apps[current] != nil && state.apps[current].name != nil:
			name = *state.apps[current].name
		default:
			name = current
		}
		names = append(names, name)
		current = link.parent
	}
	for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
		names[i], names[j] = names[j], names[i]
	}
	return names
}

// derivedTyper is the name Typer derives from a function name: lowercase, `_` becomes `-`.
func derivedTyper(function string) string {
	return strings.ReplaceAll(strings.ToLower(function), "_", "-")
}
