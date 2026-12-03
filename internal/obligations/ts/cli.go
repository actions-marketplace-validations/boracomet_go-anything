package ts

import (
	"fmt"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Commands and flags: commander, yargs, util.parseArgs and `process.argv`; arguments read by hand
// and parsers without a detector. The reference is `ts/cli.rs`.
//
// The state is in cliState; the methods keep the names of the reference's `impl Collector` (in
// camel case), the free helpers carry a `cli` prefix.

const (
	cliNotLiteralFlag       = "option flags are not a string literal"
	cliNotLiteralName       = "option name is not a string literal"
	cliNotLiteralPositional = "positional argument is not a string literal"
	cliNotLiteralCommand    = "command name is not a string literal"
	cliReceived             = "the parser object comes from a parameter or another module, so the command its declarations belong to is decided elsewhere"
	cliUndeclared           = "the parser accepts arguments it does not declare, so they are read by hand"
)

// cliScopeKind: which command what a call chain declares belongs to.
type cliScopeKind int

const (
	// cliGlobal: the program itself.
	cliGlobal cliScopeKind = iota
	cliCommand
	// cliUnknown: a command whose name is not a literal.
	cliUnknown
)

type cliScope struct {
	kind cliScopeKind
	name string
}

// cliRoot: where the object at the foot of a parser call chain comes from.
type cliRoot int

const (
	// cliRootKnown: a parser created here (`new Command()`, `yargs()`, a variable that holds one,
	// the parameter of a yargs options builder read here).
	cliRootKnown cliRoot = iota
	// cliRootReceived: a parameter, an import from a module of the project, `this`, a variable of
	// unknown origin: the parser comes from elsewhere.
	cliRootReceived
	// cliRootOther: something else (an unbound global name, an object of another library).
	cliRootOther
)

// cliSite is a direct read of the arguments.
type cliSite struct {
	line   int
	reason string
}

type cliPendingAlias struct {
	name    string
	aliases []string
	line    int
}

// cliSpan is a node's byte range.
type cliSpan struct{ start, end uint }

// cliAdded: what the file does with its `new Command(...)`: the subcommands passed to
// `.addCommand(...)`, and the commands that are a root program (parsed here, or parent of
// subcommands declared here). A `new Command("x")` that is neither is declared here and attached
// elsewhere (or nowhere).
type cliAdded struct {
	idents map[string]bool
	spans  []cliSpan
	// rootNames: the variables at the foot of a `.parse()`, `.command(...)` or `.addCommand(...)`
	// chain.
	rootNames map[string]bool
	// rootSpans: the starts of the `new Command(...)` at the foot of such a chain.
	rootSpans map[uint]bool
	// declared: the variable each `new Command(...)` initialises (start of the expression → name).
	declared map[uint]string
}

type cliState struct {
	// commands: variables that hold a command (`const show = program.command("show")`).
	commands map[string]cliScope
	// options: variables that hold a built option (`const o = new Option("-p, --port")`).
	options map[string]string
	// builderScopes: flag scopes of the yargs commands whose options builder is read, the
	// innermost last ("": the default command at the first level).
	builderScopes []string
	// argvSites: direct reads of the arguments.
	argvSites []cliSite
	// argvNames: the names imported from `process` under the name `argv`.
	argvNames map[string]bool
	// allowedArgv: starts of the argument reads passed as they are to a parser: not a site.
	allowedArgv map[uint]bool
	// parserVars: variables at the root of which commander or yargs is found (the parser or its
	// result).
	parserVars map[string]bool
	// parserValues: variables that hold the parser object itself (not its result).
	parserValues map[string]bool
	// receivedLines: the lines already reported as declaring on a parser that comes from elsewhere.
	receivedLines map[int]bool
	// added: the subcommands passed to `addCommand` (which tells them apart from the root program).
	added cliAdded
	// pendingAliases: the command aliases read (`.alias("x")`), attached at the end.
	pendingAliases []cliPendingAlias
}

// cliReason is the reason why reading this property of a global object is a raw read.
func cliReason(object, property string) (string, bool) {
	switch {
	case object == "process" && property == "argv":
		return "process.argv is read directly", true
	case object == "Bun" && property == "argv":
		return "Bun.argv is read directly", true
	case object == "Deno" && property == "args":
		return "Deno.args is read directly", true
	}
	return "", false
}

// cliSplitSpec: the first word of a spec (`serve <dir>` → `serve`) and the rest.
func cliSplitSpec(spec string) (name, rest string, ok bool) {
	words := strings.Fields(spec)
	if len(words) == 0 {
		return "", "", false
	}
	return words[0], strings.Join(words[1:], " "), true
}

// cliIsDefaultSpec: `$0` or `*` as the first word: yargs's default command.
func cliIsDefaultSpec(spec string) bool {
	name, _, ok := cliSplitSpec(spec)
	return ok && (name == "$0" || name == "*")
}

// cliPositionalTokens: the positional arguments of a signature (`<file> [dir] <items...>`),
// brackets included.
func cliPositionalTokens(signature string) []string {
	var out []string
	for _, t := range strings.Fields(signature) {
		if strings.HasPrefix(t, "<") || strings.HasPrefix(t, "[") {
			out = append(out, t)
		}
	}
	return out
}

// cliBareName: the name of a positional without its brackets or trailing dots: `<items...>` →
// `items`.
func cliBareName(token string) string {
	return strings.TrimRight(strings.Trim(token, "<>[]"), ".")
}

func cliJoinDetail(parts []string) string {
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, "; ")
}

// cliParseFlagSpec: a commander flag: `-p, --port <n>` → (`--port`, `-p <n>`); `-v` alone stays
// `-v`.
func cliParseFlagSpec(spec string) (name, detail string, ok bool) {
	cut := strings.IndexAny(spec, "<[")
	if cut < 0 {
		cut = len(spec)
	}
	flags, value := spec[:cut], spec[cut:]
	var tokens []string
	for _, t := range strings.FieldsFunc(flags, func(r rune) bool {
		return r == ',' || r == '|' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v'
	}) {
		if strings.HasPrefix(t, "-") && len(t) > 1 {
			tokens = append(tokens, t)
		}
	}
	if len(tokens) == 0 {
		return "", "", false
	}
	name = tokens[0]
	for _, t := range tokens {
		if strings.HasPrefix(t, "--") {
			name = t
			break
		}
	}
	var rest []string
	for _, t := range tokens {
		if t != name {
			rest = append(rest, t)
		}
	}
	if v := strings.TrimSpace(value); v != "" {
		rest = append(rest, v)
	}
	return name, strings.Join(rest, " "), true
}

// cliDashed: `p` → `-p`, `port` → `--port`.
func cliDashed(name string) string {
	switch {
	case strings.HasPrefix(name, "-"):
		return name
	case len([]rune(name)) == 1:
		return "-" + name
	}
	return "--" + name
}

// cliKeyMethods are the yargs methods that make a key an option (yargs 17 API documentation:
// `.alias`, `.array`, `.boolean`, `.choices`, `.coerce`, `.config`, `.conflicts`, `.count`,
// `.default`, `.demandOption`, `.describe`, `.deprecateOption`, `.group`, `.hide`, `.global`,
// `.implies`, `.nargs`, `.normalize`, `.number`, `.requiresArg`, `.skipValidation`, `.string`; and
// `.defaults`, `.demand`, `.require`, `.required`). `.env` is not in this list: it is a prefix,
// not a key.
var cliKeyMethods = []string{
	"alias", "array", "boolean", "choices", "coerce", "config", "conflicts", "count", "default",
	"defaults", "demand", "demandOption", "describe", "global", "deprecateOption", "group", "hide",
	"implies", "nargs", "normalize", "number", "require", "required", "requiresArg",
	"skipValidation", "string",
}

// cliFlagNames: the names of a flag: its own and the aliases in its detail.
func cliFlagNames(f obligations.Found) []string {
	out := []string{f.Name}
	for _, t := range strings.Split(f.Detail, " ") {
		if strings.HasPrefix(t, "-") {
			out = append(out, t)
		}
	}
	return out
}

// cliJoinFlagDetail: the detail of a flag: its aliases, then its type.
func cliJoinFlagDetail(aliases []string, kind string) string {
	var parts []string
	for _, a := range aliases {
		if a != "" {
			parts = append(parts, a)
		}
	}
	if kind != "" {
		parts = append(parts, kind)
	}
	return strings.Join(parts, " ")
}

// cliRootMethods are the methods that make a command a root program or a parent.
var cliRootMethods = []string{"parse", "parseAsync", "command", "addCommand"}

func (a *cliAdded) containsSpan(n *sitter.Node) bool {
	for _, s := range a.spans {
		if s.start <= n.StartByte() && n.EndByte() <= s.end {
			return true
		}
	}
	return false
}

// isDetached: a `new Command(...)` that is neither added nor a root in this file.
func (a *cliAdded) isDetached(n *sitter.Node) bool {
	if a.containsSpan(n) || a.rootSpans[n.StartByte()] {
		return false
	}
	if v, ok := a.declared[n.StartByte()]; ok {
		return !a.idents[v] && !a.rootNames[v]
	}
	return true
}

// cliChainFoot: the foot of a chain of method calls: `program` in `program.command("x").option(...)`.
func cliChainFoot(expr *sitter.Node) *sitter.Node {
	current := expr
	for i := 0; i < maxDepth; i++ {
		call := asCall(current)
		if call == nil {
			break
		}
		next := receiver(call)
		if next == nil {
			break
		}
		current = next
	}
	return inner(current)
}

func (c *collector) cliReadAdded(root *sitter.Node) cliAdded {
	a := cliAdded{idents: map[string]bool{}, rootNames: map[string]bool{}, rootSpans: map[uint]bool{}, declared: map[uint]string{}}
	syntax.Walk(root, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "call_expression":
			name, ok := c.method(n)
			if !ok {
				break
			}
			if name == "addCommand" {
				if arg := cliExprArg(n, 0); arg != nil {
					in := inner(arg)
					a.spans = append(a.spans, cliSpan{in.StartByte(), in.EndByte()})
					if id, ok := c.ident(arg); ok {
						a.idents[id] = true
					}
				}
			}
			if containsStr(cliRootMethods, name) {
				if r := receiver(n); r != nil {
					foot := cliChainFoot(r)
					if foot.Kind() == "new_expression" {
						a.rootSpans[foot.StartByte()] = true
					} else if id, ok := c.ident(foot); ok {
						a.rootNames[id] = true
					}
				}
			}
		case "variable_declarator":
			id, init := field(n, "name"), field(n, "value")
			if id != nil && id.Kind() == "identifier" && init != nil {
				if foot := cliChainFoot(init); foot.Kind() == "new_expression" {
					a.declared[foot.StartByte()] = c.nodeText(id)
				}
			}
		}
		return true
	})
	return a
}

// cliBuilders are the commander and yargs methods that return the parser object (itself, or the
// subcommand for `.command`): a chain that ends with one of them is still the parser.
var cliBuilders = []string{
	// commander
	"command", "addCommand", "option", "requiredOption", "addOption", "argument", "arguments",
	"addArgument", "description", "summary", "usage", "name", "alias", "aliases", "version",
	"action", "hook", "helpOption", "helpCommand", "addHelpCommand", "addHelpText",
	"showHelpAfterError", "showSuggestionAfterError", "allowUnknownOption",
	"allowExcessArguments", "passThroughOptions", "enablePositionalOptions",
	"combineFlagAndOptionalValue", "configureOutput", "configureHelp", "exitOverride",
	"storeOptionsAsProperties", "copyInheritedSettings", "executableDir",
	// yargs
	"options", "positional", "boolean", "string", "number", "array", "count", "demandOption",
	"demandCommand", "epilog", "epilogue", "scriptName", "middleware", "check", "commandDir",
	"parserConfiguration", "wrap", "recommendCommands", "completion", "fail", "locale",
	"showHelpOnFail", "default", "describe", "choices", "coerce", "conflicts", "implies", "group",
	"hide", "nargs", "normalize", "requiresArg", "global", "require", "required", "config",
	"pkgConf", "exitProcess", "help", "strict", "strictOptions", "strictCommands", "env",
	"example", "deprecateOption", "skipValidation", "defaults", "demand",
}

// cliDeclaring are the methods that declare something on a parser.
var cliDeclaring = []string{
	"command", "addCommand", "option", "requiredOption", "addOption", "argument", "arguments",
	"addArgument", "positional", "options", "boolean", "string", "number", "array", "count",
	"demandOption", "commandDir",
}

// rootExpr is the foot of a chain of calls and accesses: `this` in `this.program.command("x")`.
func rootExpr(expr *sitter.Node) *sitter.Node {
	current := inner(expr)
	for i := 0; i < maxDepth; i++ {
		var next *sitter.Node
		if call := asCall(current); call != nil {
			next = receiver(call)
		} else if m := asMember(current); m != nil {
			next = object(m)
		}
		if next == nil {
			break
		}
		current = inner(next)
	}
	return current
}

// cliExprArg is the argument at `i` when it is an expression (not a spread); nil otherwise.
func cliExprArg(call *sitter.Node, i int) *sitter.Node {
	a := args(call)
	if i >= len(a) || a[i].Kind() == "spread_element" {
		return nil
	}
	return a[i]
}

// cliArgText is the text literal at argument `i`.
func (c *collector) cliArgText(call *sitter.Node, i int) (string, bool) {
	a := args(call)
	if i >= len(a) {
		return "", false
	}
	return c.text(a[i])
}

// cliProp is the value of the property `name` of an object literal: like prop, and a method
// (`builder(y) {}`) reads as its function.
func (c *collector) cliProp(obj *sitter.Node, name string) *sitter.Node {
	if obj == nil || obj.Kind() != "object" {
		return nil
	}
	for _, e := range c.cliEntries(obj) {
		if e.spread || e.key == nil {
			continue
		}
		if k, ok := c.cliKeyName(e.key); ok && k == name {
			return e.value
		}
	}
	return nil
}

// cliEntry is a property of an object literal as oxc sees it: a key and a value, or a spread.
type cliEntry struct {
	key, value *sitter.Node
	// at is the node the line of the property is read from.
	at     *sitter.Node
	spread bool
}

func (c *collector) cliEntries(obj *sitter.Node) []cliEntry {
	var out []cliEntry
	for _, p := range children(obj) {
		switch p.Kind() {
		case "pair":
			out = append(out, cliEntry{key: field(p, "key"), value: field(p, "value"), at: p})
		case "shorthand_property_identifier":
			out = append(out, cliEntry{key: p, value: p, at: p})
		case "method_definition":
			out = append(out, cliEntry{key: field(p, "name"), value: p, at: p})
		case "spread_element":
			out = append(out, cliEntry{spread: true, at: p})
		}
	}
	return out
}

func cliHasSpread(obj *sitter.Node) bool {
	for _, p := range children(obj) {
		if p.Kind() == "spread_element" {
			return true
		}
	}
	return false
}

// cliKeyName is the static name of a property key (`port`, `"port"`, `["port"]`, `1`).
func (c *collector) cliKeyName(key *sitter.Node) (string, bool) {
	if key == nil {
		return "", false
	}
	if key.Kind() == "computed_property_name" {
		in := firstNamed(key)
		if in == nil {
			return "", false
		}
		in = inner(in)
		switch in.Kind() {
		case "string", "template_string":
			return c.text(in)
		case "number":
			return c.nodeText(in), true
		}
		return "", false
	}
	if key.Kind() == "shorthand_property_identifier" {
		return c.nodeText(key), true
	}
	return c.keyName(key)
}

// cliIsFunc: a function value, an object method included.
func cliIsFunc(n *sitter.Node) bool {
	if n == nil {
		return false
	}
	return isFunction(n) || n.Kind() == "method_definition"
}

func cliIsNullish(n *sitter.Node) bool {
	n = inner(n)
	return n != nil && (n.Kind() == "null" || n.Kind() == "undefined")
}

// cliIsBool: the expression is a boolean literal.
func cliIsBool(n *sitter.Node) bool {
	n = inner(n)
	return n != nil && (n.Kind() == "true" || n.Kind() == "false")
}

// cliBoolProp is the literal boolean value of property `name`; ok is false if absent or computed.
func (c *collector) cliBoolProp(obj *sitter.Node, name string) (value, ok bool) {
	v := inner(c.cliProp(obj, name))
	if v == nil {
		return false, false
	}
	switch v.Kind() {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

// cliStrictness: `strict` of a `parseArgs` configuration (true by default); ok is false if it is
// not known.
func (c *collector) cliStrictness(config *sitter.Node) (value, ok bool) {
	switch {
	case c.cliProp(config, "strict") != nil:
		return c.cliBoolProp(config, "strict")
	case cliHasSpread(config):
		return false, false
	}
	return true, true
}

// literalFalse: the first argument is the literal `false`.
func literalFalse(call *sitter.Node) bool {
	a := cliExprArg(call, 0)
	if a == nil {
		return false
	}
	return inner(a).Kind() == "false"
}

// cliStrongCall: a call that, without a parser import, unambiguously has the form of a commander
// declaration: `.command("x")` (not `.command("x", callback)`, which is a bot's), `.option("-x")`,
// `.argument("<x>")`, `.addCommand(...)`.
func (c *collector) cliStrongCall(call *sitter.Node) bool {
	first, hasFirst := c.cliArgText(call, 0)
	name, ok := c.method(call)
	if !ok {
		return false
	}
	switch name {
	case "command":
		second := cliExprArg(call, 1)
		return hasFirst && (second == nil || !isFunction(second))
	case "option", "requiredOption":
		return hasFirst && strings.HasPrefix(first, "-")
	case "argument":
		return hasFirst && (strings.HasPrefix(first, "<") || strings.HasPrefix(first, "["))
	case "addCommand":
		return true
	}
	return false
}

// cliStrongChain: does a call of the chain (itself or one of those it starts from) have the form
// of a declaration?
func (c *collector) cliStrongChain(call *sitter.Node) bool {
	current := call
	for i := 0; i < maxDepth; i++ {
		if current == nil {
			return false
		}
		if c.cliStrongCall(current) {
			return true
		}
		r := receiver(current)
		if r == nil {
			return false
		}
		current = asCall(r)
	}
	return false
}

// cliIsExecutable: commander's `.command("x", "description")`: an executable subcommand (another
// program), and the call returns the parent, not the subcommand.
func cliIsExecutable(call *sitter.Node) bool {
	e := cliExprArg(call, 1)
	return e != nil && objectOf(e) == nil && !isFunction(e)
}

// constructs: `new <class>(...)`.
func (c *collector) cliConstructs(n *sitter.Node, class string) bool {
	if n == nil || n.Kind() != "new_expression" {
		return false
	}
	name, ok := c.lastName(field(n, "constructor"))
	return ok && name == class
}

func (c *collector) cliNewArgText(n *sitter.Node) (string, bool) {
	return c.cliArgText(n, 0)
}

// initCli reads what the file says ahead of the visit: the arguments imported from `process`,
// and the `new Command(...)` that are added.
func (c *collector) initCli(root *sitter.Node) {
	c.cliState = cliState{
		commands:      map[string]cliScope{},
		options:       map[string]string{},
		argvNames:     map[string]bool{},
		allowedArgv:   map[uint]bool{},
		parserVars:    map[string]bool{},
		parserValues:  map[string]bool{},
		receivedLines: map[int]bool{},
	}
	for _, l := range c.imports.localsOf("process") {
		if l.imported == "argv" {
			c.argvNames[l.name] = true
		}
	}
	c.added = c.cliReadAdded(root)
}

// unresolvedCli: arguments that cannot be read hide flags as well as subcommands.
func (c *collector) unresolvedCli(ln int, reason string) {
	c.unresolvedAt(obligations.Flag, ln, reason)
	c.unresolvedAt(obligations.Command, ln, reason)
}

// requireUse: `require("yargs")(args)` or `require("commander").program.option(...)`: the parser
// is used without having a local name.
func (c *collector) requireUse(n *sitter.Node) {
	c.requireChainUse(callee(n), n)
}

// requireChainUse: the same for an access without a call: `require("config").port`.
func (c *collector) requireChainUse(start, at *sitter.Node) {
	current := start
	for i := 0; i < maxDepth; i++ {
		in := inner(current)
		if in == nil {
			return
		}
		if call := asCall(in); call != nil {
			if spec, ok := c.requireCall(call); ok {
				c.libraryUsed(packageOf(spec), line(at))
				return
			}
			current = callee(call)
		} else if m := asMember(in); m != nil {
			current = object(m)
		} else {
			return
		}
	}
}

// detachedCommand: a `new Command("sub")` neither added nor a root here: its flags carry the
// scope `sub`, but the command itself (and its parent) is decided elsewhere.
func (c *collector) detachedCommand(n *sitter.Node) {
	if !c.libs.commander || !c.cliConstructs(n, "Command") || !c.added.isDetached(n) {
		return
	}
	spec, ok := c.cliNewArgText(n)
	if !ok {
		return
	}
	name, _, ok := cliSplitSpec(spec)
	if !ok {
		return
	}
	c.unresolvedCli(line(n), fmt.Sprintf("command %s is declared here but attached elsewhere or nowhere, so its parent command is unknown", name))
}

// --- the parser object as a value ---

// parserValue: does the expression return the commander or yargs parser object (not its result)?
func (c *collector) parserValue(expr *sitter.Node, depth int) bool {
	if depth > maxDepth {
		return false
	}
	in := inner(expr)
	if in == nil {
		return false
	}
	if name, ok := c.ident(in); ok {
		return c.parserIdent(name)
	}
	if in.Kind() == "new_expression" {
		return c.parserNew(in)
	}
	if call := asCall(in); call != nil {
		return c.parserCall(call, depth)
	}
	if m := asMember(in); m != nil {
		name, ok := c.memberName(m)
		return ok && name == "program" && c.cliIsCommanderModule(object(m))
	}
	return false
}

// parserIdent: a variable that holds the parser, or the `program` imported from commander.
func (c *collector) parserIdent(name string) bool {
	if c.bindings.isAmbiguous(name) {
		return false
	}
	if c.parserValues[name] {
		return true
	}
	pkg, imported, ok := c.imports.localOf(name)
	return ok && containsStr(commanderPackages, pkg) && imported == "program"
}

// parserNew: `new Command(...)` in a file that imports commander.
func (c *collector) parserNew(n *sitter.Node) bool {
	return c.libs.commander && c.cliConstructs(n, "Command")
}

// parserCall: `createCommand(...)`, `yargs(...)`, or a method that returns the parser, called on it.
func (c *collector) parserCall(call *sitter.Node, depth int) bool {
	if name, ok := c.method(call); ok {
		r := receiver(call)
		return containsStr(cliBuilders, name) && r != nil && c.parserValue(r, depth+1)
	}
	return c.cliParserFactory(call)
}

func (c *collector) cliParserFactory(call *sitter.Node) bool {
	if name, ok := c.ident(callee(call)); ok {
		pkg, imported, ok := c.imports.localOf(name)
		switch {
		case !ok:
			return false
		case containsStr(commanderPackages, pkg):
			return imported == "createCommand"
		case pkg == "yargs":
			return imported == ""
		}
		return false
	}
	if inCall := asCall(callee(call)); inCall != nil {
		if spec, ok := c.requireCall(inCall); ok {
			return packageOf(spec) == "yargs"
		}
	}
	return false
}

// cliIsCommanderModule: the commander module itself (`import * as c`, `require("commander")`).
func (c *collector) cliIsCommanderModule(expr *sitter.Node) bool {
	if name, ok := c.ident(expr); ok {
		pkg, imported, ok := c.imports.localOf(name)
		return ok && imported == "" && containsStr(commanderPackages, pkg)
	}
	if call := asCall(expr); call != nil {
		if spec, ok := c.requireCall(call); ok {
			return containsStr(commanderPackages, packageOf(spec))
		}
	}
	return false
}

// trackParserAssignment: `p = new Command()`: the variable now holds the parser.
func (c *collector) trackParserAssignment(n *sitter.Node) {
	op := field(n, "operator")
	if op == nil || op.Kind() != "=" {
		return
	}
	left := field(n, "left")
	if left == nil || left.Kind() != "identifier" {
		return
	}
	if right := field(n, "right"); right != nil && c.parserValue(right, 0) {
		c.parserValues[c.nodeText(left)] = true
	}
}

// parserArgsRead: commander's `program.args` (and `rawArgs`): the undeclared arguments, read by hand.
func (c *collector) parserArgsRead(obj *sitter.Node, prop string, at *sitter.Node) {
	if !c.libs.commander || (prop != "args" && prop != "rawArgs") {
		return
	}
	parser := c.parserValue(obj, 0)
	if !parser {
		if name, ok := c.ident(obj); ok {
			_, parser = c.commands[name]
		}
	}
	if parser {
		c.unresolvedCli(line(at), fmt.Sprintf("arguments the parser does not declare are read from .%s by hand", prop))
	}
}

func (c *collector) yargsActive() bool { return c.libs.yargs && !c.libs.commander }

// cliParserFree: the file imports no parser: only a chain that comes from elsewhere, with the
// unambiguous form, is read (as commander).
func (c *collector) cliParserFree() bool { return !c.libs.commander && !c.libs.yargs }

// cliCommanderScoping: does `.command("x")` open the scope `x` in a chain? Yes for commander and
// for a chain read without a parser import; yargs declares its scopes through an options builder.
func (c *collector) cliCommanderScoping() bool { return c.libs.commander || !c.libs.yargs }

// chainRoot is the origin of the object at the foot of the chain `expr`.
func (c *collector) chainRoot(expr *sitter.Node) cliRoot {
	if c.parserRoot(expr, 0) {
		return cliRootKnown
	}
	root := rootExpr(expr)
	if root == nil {
		return cliRootOther
	}
	switch root.Kind() {
	case "this":
		return cliRootReceived
	case "identifier":
		name := c.nodeText(root)
		if _, ok := c.commands[name]; ok || c.parserValues[name] {
			return cliRootKnown
		}
		param := c.bindings.isParam(name)
		// The parameter of a yargs options builder read here is the parser from here.
		if param && len(c.builderScopes) > 0 {
			return cliRootKnown
		}
		if param || c.imports.isRelative(name) || c.cliUnknownOrigin(name) {
			return cliRootReceived
		}
	}
	return cliRootOther
}

// cliReceivedHere: without a parser import, is this call read as a commander declaration?
func (c *collector) cliReceivedHere(call *sitter.Node) bool {
	if !c.cliParserFree() {
		return false
	}
	root := cliRootOther
	if r := receiver(call); r != nil {
		root = c.chainRoot(r)
	}
	switch root {
	case cliRootKnown:
		return true
	case cliRootReceived:
		return c.cliStrongChain(call)
	}
	return false
}

// cliReceivedSite: one site per line: what is declared here is declared on a parser that comes
// from elsewhere.
func (c *collector) cliReceivedSite(call *sitter.Node) {
	ln := line(methodNode(call))
	if !c.receivedLines[ln] {
		c.receivedLines[ln] = true
		c.unresolvedCli(ln, cliReceived)
	}
}

func (c *collector) cliCall(n *sitter.Node) {
	name, ok := c.method(n)
	if !ok {
		if c.cliIsParseArgs(n, "", false) {
			c.cliParseArgsCall(n)
		}
		return
	}
	receivedHere := c.cliReceivedHere(n)
	root := cliRootOther
	if r := receiver(n); r != nil {
		root = c.chainRoot(r)
	}
	declaring := containsStr(cliDeclaring, name)
	if root == cliRootReceived && (receivedHere || (!c.cliParserFree() && declaring)) {
		c.cliReceivedSite(n)
	}
	commander, yargs := c.libs.commander || receivedHere, c.yargsActive()
	at := methodNode(n)
	switch {
	case (name == "allowUnknownOption" || name == "allowExcessArguments" || name == "passThroughOptions") && commander && !literalFalse(n):
		c.unresolved(obligations.Flag, at, cliUndeclared)
	case name == "parseOptions" && commander:
		c.unresolvedCli(line(at), "arguments are split by parseOptions and read by hand")
	case (name == "strict" || name == "strictOptions") && yargs && literalFalse(n):
		c.unresolved(obligations.Flag, at, cliUndeclared)
	case name == "strictCommands" && yargs && literalFalse(n):
		c.unresolved(obligations.Command, at, "the parser accepts commands it does not declare, so they are read by hand")
	case name == "parserConfiguration" && yargs:
		c.unresolved(obligations.Flag, at, "the parser configuration changes how arguments are read, so the declared flags may not be all")
	}
	first, _ := c.cliArgText(n, 0)
	switch {
	case name == "command" && commander:
		c.commanderCommand(n)
	case name == "addCommand" && commander:
		c.commanderAddCommand(n)
	case (name == "alias" || name == "aliases") && commander:
		c.commanderAlias(n)
	case (name == "helpCommand" || name == "addHelpCommand") && commander:
		c.commanderHelpCommand(n)
	case name == "helpOption" && commander:
		c.commanderHelpOption(n)
	// `program.on("command:*", f)`: unknown commands are read by the listener.
	case name == "on" && commander && first == "command:*":
		c.unresolved(obligations.Command, at, "commands the parser does not declare are handled by a listener, so they are read by hand")
	case (name == "option" || name == "requiredOption") && commander:
		c.commanderOption(n)
	case name == "addOption" && commander:
		c.commanderAddOption(n)
	case name == "argument" && commander:
		c.commanderArgument(n, false)
	case name == "arguments" && commander:
		c.commanderArgument(n, true)
	case name == "addArgument" && commander:
		c.commanderAddArgument(n)
	case name == "positional" && yargs:
		c.yargsPositional(n)
	case name == "version" && commander:
		c.commanderVersion(n)
	case name == "env" && commander:
		c.commanderEnv(n)
	case name == "env" && yargs:
		c.unresolved(obligations.Env, at, "options are read from environment variables with a prefix, so their names cannot be listed")
	case (name == "option" || name == "options") && yargs:
		c.yargsOption(n)
	case yargs && containsStr(cliKeyMethods, name):
		c.yargsKeys(n, name)
	// The loaded modules declare their commands and flags (`builder`).
	case name == "commandDir" && yargs:
		c.unresolvedCli(line(at), "commands are loaded from a directory, so their names and flags cannot be listed")
	case c.cliIsParseArgs(n, name, true):
		c.cliParseArgsCall(n)
	}
}

// trackDeclarator tracks a variable that holds a command or an option that was built.
func (c *collector) trackDeclarator(n *sitter.Node) {
	id, init := field(n, "name"), field(n, "value")
	if id == nil || id.Kind() != "identifier" || init == nil {
		return
	}
	c.trackOrigin(n)
	name := c.nodeText(id)
	if c.parserRoot(init, 0) {
		c.parserVars[name] = true
	}
	if c.parserValue(init, 0) {
		c.parserValues[name] = true
	}
	received := false
	if call := asCall(init); call != nil {
		received = c.cliReceivedHere(call)
	}
	if !c.libs.commander && !received {
		return
	}
	scope := c.chainScope(init)
	if scope.kind == cliGlobal && c.added.idents[name] {
		if s, ok := c.cliNewCommandScope(init); ok {
			scope = s
		} else {
			scope = cliScope{kind: cliGlobal}
		}
	}
	if scope.kind == cliGlobal {
		delete(c.commands, name)
	} else {
		c.commands[name] = scope
	}
	if spec, ok := c.optionSpec(init); ok {
		c.options[name] = spec
	}
}

// cliNewCommandScope: the command of a `new Command("x")` at the foot of a chain (variable passed
// to `addCommand`).
func (c *collector) cliNewCommandScope(expr *sitter.Node) (cliScope, bool) {
	current := expr
	for i := 0; i < maxDepth; i++ {
		if in := inner(current); in != nil && in.Kind() == "new_expression" {
			if !c.cliConstructs(in, "Command") {
				return cliScope{}, false
			}
			spec, ok := c.cliNewArgText(in)
			if !ok {
				return cliScope{kind: cliUnknown}, true
			}
			if name, _, ok := cliSplitSpec(spec); ok {
				return cliScope{kind: cliCommand, name: name}, true
			}
			return cliScope{kind: cliUnknown}, true
		}
		call := asCall(current)
		if call == nil {
			return cliScope{}, false
		}
		r := receiver(call)
		if r == nil {
			return cliScope{}, false
		}
		current = r
	}
	return cliScope{kind: cliUnknown}, true
}

// chainScope: the scope of what an expression stands for: climbs the call chain up to the command
// that was created (`.command("x")`, `new Command("x")`) or to the variable that holds it.
func (c *collector) chainScope(expr *sitter.Node) cliScope { return c.chainScopeAt(expr, 0) }

func cliNamed(spec string, ok bool) cliScope {
	if ok {
		if name, _, ok := cliSplitSpec(spec); ok {
			return cliScope{kind: cliCommand, name: name}
		}
	}
	return cliScope{kind: cliUnknown}
}

// chainScopeAt is chainScope with the recursion depth: beyond the bound, the scope is unknown (so
// the flag is not enumerated).
func (c *collector) chainScopeAt(expr *sitter.Node, depth int) cliScope {
	if depth > maxDepth {
		return cliScope{kind: cliUnknown}
	}
	current := expr
	for i := 0; i < maxDepth; i++ {
		if current == nil {
			return cliScope{kind: cliGlobal}
		}
		if name, ok := c.ident(current); ok {
			// A name bound several times may stand for another command depending on where.
			if c.cliCommanderScoping() && c.bindings.isAmbiguous(name) {
				return cliScope{kind: cliUnknown}
			}
			if s, ok := c.commands[name]; ok {
				return s
			}
			return cliScope{kind: cliGlobal}
		}
		if in := inner(current); in != nil && in.Kind() == "new_expression" {
			// Added by `addCommand` or detached (neither added nor a root here), the command
			// carries its name; otherwise it is the root program, whose name is not a command.
			if len(args(in)) > 0 && c.cliConstructs(in, "Command") && (c.added.containsSpan(in) || c.added.isDetached(in)) {
				spec, ok := c.cliArgText(in, 0)
				return cliNamed(spec, ok)
			}
			return cliScope{kind: cliGlobal}
		}
		call := asCall(current)
		if call == nil {
			return cliScope{kind: cliGlobal}
		}
		if name, _ := c.method(call); c.cliCommanderScoping() && name == "command" {
			// `.command("x", "description")` returns the parent.
			if cliIsExecutable(call) {
				r := receiver(call)
				if r == nil {
					return cliScope{kind: cliGlobal}
				}
				current = r
				continue
			}
			return c.commandScopeAt(call, depth+1)
		}
		if name, ok := c.ident(callee(call)); ok && name == "createCommand" {
			if len(args(call)) == 0 {
				return cliScope{kind: cliGlobal}
			}
			spec, ok := c.cliArgText(call, 0)
			return cliNamed(spec, ok)
		}
		r := receiver(call)
		if r == nil {
			return cliScope{kind: cliGlobal}
		}
		current = r
	}
	return cliScope{kind: cliUnknown}
}

// commandScope: the command a `.command("x")` call creates: its full path, parents included
// (`remote add` for `program.command("remote").command("add")`).
func (c *collector) commandScope(call *sitter.Node) cliScope { return c.commandScopeAt(call, 0) }

func (c *collector) commandScopeAt(call *sitter.Node, depth int) cliScope {
	spec, ok := c.cliArgText(call, 0)
	if !ok {
		return cliScope{kind: cliUnknown}
	}
	name, _, ok := cliSplitSpec(spec)
	if !ok {
		return cliScope{kind: cliUnknown}
	}
	r := receiver(call)
	if r == nil {
		return cliScope{kind: cliCommand, name: name}
	}
	switch parent := c.chainScopeAt(r, depth+1); parent.kind {
	case cliCommand:
		return cliScope{kind: cliCommand, name: parent.name + " " + name}
	case cliUnknown:
		return cliScope{kind: cliUnknown}
	}
	return cliScope{kind: cliCommand, name: name}
}

// resolveScope: the scope of a flag; ok is false (and an unenumerated site) when it is unknown.
func (c *collector) resolveScope(scope cliScope, at *sitter.Node) (string, bool) {
	switch scope.kind {
	case cliGlobal:
		if n := len(c.builderScopes); n > 0 {
			return c.builderScopes[n-1], true
		}
		return "", true
	case cliCommand:
		return scope.name, true
	}
	c.unresolved(obligations.Flag, at, "flag belongs to a command whose name is not a string literal")
	return "", false
}

func (c *collector) flagScope(call *sitter.Node) (string, bool) {
	scope := cliScope{kind: cliGlobal}
	if r := receiver(call); r != nil {
		scope = c.chainScope(r)
	}
	return c.resolveScope(scope, methodNode(call))
}

func (c *collector) addFlag(name string, at *sitter.Node, scope, detail, library string) {
	c.add(obligations.Flag, name, at, scope, detail)
	c.recognise(obligations.Flag, library)
}

// addPositional: a positional argument is an element of the flag family, named as declared.
func (c *collector) addPositional(name string, at *sitter.Node, scope, library string) {
	known := false
	for _, f := range c.out.Found {
		if f.Family == obligations.Flag && f.Scope == scope && f.Detail == "positional" && cliBareName(f.Name) == cliBareName(name) {
			known = true
			break
		}
	}
	if known {
		return
	}
	// A key named earlier by `.default("x")` in the same scope was this positional, not a flag.
	if library == "yargs" {
		flag := cliDashed(cliBareName(name))
		kept := c.out.Found[:0]
		for _, f := range c.out.Found {
			if !(f.Family == obligations.Flag && f.Scope == scope && f.Detail != "positional" && f.Name == flag) {
				kept = append(kept, f)
			}
		}
		c.out.Found = kept
	}
	c.addFlag(name, at, scope, "positional", library)
}

// commanderArgument: `.argument("<file>")` and `.arguments("<a> [b]")`.
func (c *collector) commanderArgument(n *sitter.Node, plural bool) {
	a := args(n)
	if len(a) == 0 {
		return
	}
	at := methodNode(n)
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	spec, isText := c.text(a[0])
	switch {
	case isText && plural:
		for _, token := range cliPositionalTokens(spec) {
			c.addPositional(token, at, scope, "commander")
		}
	case isText && strings.TrimSpace(spec) != "":
		c.addPositional(strings.TrimSpace(spec), at, scope, "commander")
	default:
		c.unresolved(obligations.Flag, at, cliNotLiteralPositional)
	}
}

// commanderAddArgument: `.addArgument(new Argument("<file>"))`.
func (c *collector) commanderAddArgument(n *sitter.Node) {
	at := methodNode(n)
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	spec := ""
	if e := cliExprArg(n, 0); e != nil {
		if in := inner(e); in.Kind() == "new_expression" && c.cliConstructs(in, "Argument") {
			spec, _ = c.cliNewArgText(in)
		}
	}
	if strings.TrimSpace(spec) == "" {
		c.unresolved(obligations.Flag, at, cliNotLiteralPositional)
		return
	}
	c.addPositional(strings.TrimSpace(spec), at, scope, "commander")
}

// yargsPositional: yargs's `.positional("name", { ... })`: named `<name>` unless the command
// already has it.
func (c *collector) yargsPositional(n *sitter.Node) {
	at := methodNode(n)
	a := args(n)
	if len(a) == 0 {
		return
	}
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	if key, ok := c.text(a[0]); ok {
		c.addPositional("<"+key+">", at, scope, "yargs")
	} else {
		c.unresolved(obligations.Flag, at, cliNotLiteralPositional)
	}
}

func (c *collector) hasCommand(name string) bool {
	for _, f := range c.out.Found {
		if f.Family == obligations.Command && f.Name == name {
			return true
		}
	}
	return false
}

// --- commander ---

func (c *collector) commanderCommand(n *sitter.Node) {
	a := args(n)
	if len(a) == 0 {
		return
	}
	at := methodNode(n)
	spec, ok := c.text(a[0])
	if !ok {
		c.unresolved(obligations.Command, at, cliNotLiteralCommand)
		return
	}
	_, rest, named := cliSplitSpec(spec)
	if !named {
		c.unresolved(obligations.Command, at, "command name is empty")
		return
	}
	scope := c.commandScope(n)
	if scope.kind != cliCommand {
		c.unresolved(obligations.Command, at, "command is nested under a command whose name is not a string literal")
		return
	}
	path := scope.name
	tokens := cliPositionalTokens(rest)
	if cliIsExecutable(n) {
		c.unresolved(obligations.Flag, at, fmt.Sprintf("flags of executable subcommand %s are read by another executable", path))
	}
	c.add(obligations.Command, path, at, "", rest)
	c.recognise(obligations.Command, "commander")
	for _, token := range tokens {
		c.addPositional(token, at, path, "commander")
	}
}

// commanderAddCommand: `parent.addCommand(sub)`: the command is named `parent sub` (`sub` under the
// program), like the scope of the flags set on `sub`. An unknown name or parent is not guessed.
func (c *collector) commanderAddCommand(n *sitter.Node) {
	at := methodNode(n)
	sub := cliExprArg(n, 0)
	subScope := cliScope{kind: cliUnknown}
	hasSub := false
	if sub != nil {
		subScope, hasSub = c.chainScope(sub), true
	}
	parent := cliScope{kind: cliGlobal}
	if r := receiver(n); r != nil {
		parent = c.chainScope(r)
	}
	leaf, path, ok := "", "", false
	if hasSub && subScope.kind == cliCommand {
		switch parent.kind {
		case cliGlobal:
			leaf, path, ok = subScope.name, subScope.name, true
		case cliCommand:
			leaf, path, ok = subScope.name, parent.name+" "+subScope.name, true
		}
	}
	if !ok {
		c.unresolved(obligations.Command, at, "command is added from a value or under a parent whose name is unknown")
		return
	}
	if c.hasCommand(leaf) {
		return
	}
	c.renameScope(leaf, path)
	if v, isIdent := c.ident(sub); isIdent {
		c.commands[v] = cliScope{kind: cliCommand, name: path}
	}
	c.add(obligations.Command, path, at, "", "")
	c.recognise(obligations.Command, "commander")
}

// renameScope gives their full path to the commands and flags already seen under the name `old`.
func (c *collector) renameScope(old, new string) {
	renamed := func(name string) (string, bool) {
		if name == old {
			return new, true
		}
		if rest, ok := strings.CutPrefix(name, old); ok && strings.HasPrefix(rest, " ") {
			return new + rest, true
		}
		return "", false
	}
	for i := range c.out.Found {
		f := &c.out.Found[i]
		if f.Scope != "" {
			if s, ok := renamed(f.Scope); ok {
				f.Scope = s
			}
		}
		if f.Family == obligations.Command {
			if s, ok := renamed(f.Name); ok {
				f.Name = s
			}
		}
	}
}

// commanderAlias: `.alias("x")` and `.aliases(["x", "y"])` are added to the detail of the command
// the chain comes from. A computed alias is a command name that is not seen; without an argument,
// the call reads the aliases.
func (c *collector) commanderAlias(n *sitter.Node) {
	a := args(n)
	if len(a) == 0 {
		return
	}
	at := methodNode(n)
	var aliases []string
	ok := false
	if a[0].Kind() != "spread_element" {
		aliases, ok = c.texts(a[0])
	}
	if !ok {
		c.unresolved(obligations.Command, at, "command alias is not a string literal")
		return
	}
	r := receiver(n)
	if r == nil {
		return
	}
	scope := c.chainScope(r)
	switch scope.kind {
	case cliGlobal:
		// An alias of the program itself is not used on the command line.
		return
	case cliUnknown:
		c.unresolved(obligations.Command, at, "command alias belongs to a command whose name is not a string literal")
		return
	}
	// `new Command("x").alias("y")` is read before the `addCommand` that declares `x`: the aliases
	// are attached at the end of the file (attachAliases).
	c.pendingAliases = append(c.pendingAliases, cliPendingAlias{name: scope.name, aliases: aliases, line: line(at)})
}

// attachAliases adds the aliases that were read to the detail of their command, once all commands
// are seen (and renamed by `addCommand`). An alias of a command declared elsewhere (a `new
// Command("x")` attached in another file) is a name that cannot be attached.
func (c *collector) attachAliases() {
	pending := c.pendingAliases
	c.pendingAliases = nil
	for _, p := range pending {
		suffix := " " + p.name
		var found *obligations.Found
		for i := len(c.out.Found) - 1; i >= 0; i-- {
			f := &c.out.Found[i]
			if f.Family == obligations.Command && (f.Name == p.name || strings.HasSuffix(f.Name, suffix)) {
				found = f
				break
			}
		}
		if found == nil {
			c.unresolvedAt(obligations.Command, p.line, "command alias belongs to a command declared elsewhere")
			continue
		}
		for _, alias := range p.aliases {
			alias = "alias " + alias
			if found.Detail != "" {
				found.Detail += "; " + alias
			} else {
				found.Detail = alias
			}
		}
	}
}

// commanderHelpCommand: `.helpCommand("assist [command]")` (and `addHelpCommand`): the renamed
// help command. `helpCommand(true | false)` keeps or removes the implicit `help` command.
func (c *collector) commanderHelpCommand(n *sitter.Node) {
	first := cliExprArg(n, 0)
	if first == nil || cliIsBool(first) {
		return
	}
	at := methodNode(n)
	// `addHelpCommand(new Command("assist"))` (commander 12).
	var spec string
	var ok bool
	if in := inner(first); in.Kind() == "new_expression" && c.cliConstructs(in, "Command") {
		spec, ok = c.cliNewArgText(in)
	} else {
		spec, ok = c.text(in)
	}
	name := ""
	if ok {
		name, _, ok = cliSplitSpec(spec)
	}
	if !ok {
		c.unresolved(obligations.Command, at, cliNotLiteralCommand)
		return
	}
	scope := cliScope{kind: cliGlobal}
	if r := receiver(n); r != nil {
		scope = c.chainScope(r)
	}
	path := name
	switch scope.kind {
	case cliCommand:
		path = scope.name + " " + name
	case cliUnknown:
		c.unresolved(obligations.Command, at, "command is nested under a command whose name is not a string literal")
		return
	}
	c.add(obligations.Command, path, at, "", "help command")
	c.recognise(obligations.Command, "commander")
}

// commanderHelpOption: `.helpOption("-e, --HELP")`: the renamed help flag; `helpOption(false)`
// removes it.
func (c *collector) commanderHelpOption(n *sitter.Node) {
	a := args(n)
	if len(a) == 0 {
		return
	}
	if e := cliExprArg(n, 0); e != nil && cliIsBool(e) {
		return
	}
	at := methodNode(n)
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	if spec, ok := c.text(a[0]); ok {
		c.commanderFlag(spec, at, scope)
	} else {
		c.unresolved(obligations.Flag, at, cliNotLiteralFlag)
	}
}

func (c *collector) commanderOption(n *sitter.Node) {
	a := args(n)
	if len(a) == 0 {
		return
	}
	at := methodNode(n)
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	if spec, ok := c.text(a[0]); ok {
		c.commanderFlag(spec, at, scope)
	} else {
		c.unresolved(obligations.Flag, at, cliNotLiteralFlag)
	}
}

func (c *collector) commanderFlag(spec string, at *sitter.Node, scope string) {
	if name, detail, ok := cliParseFlagSpec(spec); ok {
		c.addFlag(name, at, scope, detail, "commander")
	} else {
		c.unresolved(obligations.Flag, at, "option flags contain no flag name")
	}
}

// commanderAddOption: `.addOption(new Option("-p, --port <n>").default(1))`, or a variable that
// holds it.
func (c *collector) commanderAddOption(n *sitter.Node) {
	at := methodNode(n)
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	spec, found := "", false
	if e := cliExprArg(n, 0); e != nil {
		spec, found = c.optionSpec(e)
	}
	if found {
		c.commanderFlag(spec, at, scope)
	} else {
		c.unresolved(obligations.Flag, at, `option is not built inline with `+"`new Option(\"...\")`")
	}
}

// optionSpec: the flags text of a `new Option("...")`, through chained calls.
func (c *collector) optionSpec(expr *sitter.Node) (string, bool) {
	current := expr
	for i := 0; i < maxDepth; i++ {
		if name, ok := c.ident(current); ok {
			if c.bindings.isAmbiguous(name) {
				return "", false
			}
			s, ok := c.options[name]
			return s, ok
		}
		if in := inner(current); in != nil && in.Kind() == "new_expression" {
			if c.cliConstructs(in, "Option") {
				return c.cliNewArgText(in)
			}
			return "", false
		}
		call := asCall(current)
		if call == nil {
			return "", false
		}
		r := receiver(call)
		if r == nil {
			return "", false
		}
		current = r
	}
	return "", false
}

// commanderVersion: `.version(v, "-v, --version", "description")` declares a flag; by default `-V,
// --version`. The version itself may be computed (`pkg.version`).
func (c *collector) commanderVersion(n *sitter.Node) {
	a := args(n)
	// `.version()` without an argument reads the version, it declares nothing.
	if len(a) == 0 {
		return
	}
	at := methodNode(n)
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	if len(a) < 2 {
		c.commanderFlag("-V, --version", at, scope)
		return
	}
	if spec, ok := c.text(a[1]); ok {
		c.commanderFlag(spec, at, scope)
	} else {
		c.unresolved(obligations.Flag, at, cliNotLiteralFlag)
	}
}

// commanderEnv: `new Option("-p, --port").env("PORT")` reads the variable `PORT`.
func (c *collector) commanderEnv(n *sitter.Node) {
	at := methodNode(n)
	if name, ok := c.cliArgText(n, 0); ok {
		c.add(obligations.Env, name, at, "", "")
	} else {
		c.unresolved(obligations.Env, at, "environment variable name is not a string literal")
	}
}

// --- yargs ---

// yargsCommand is yargs's `.command(...)`, whose options builder gives the flags of the command:
// the arguments are read here to open the scope while the builder is visited.
func (c *collector) yargsCommand(n *sitter.Node) bool {
	if name, ok := c.method(n); !c.yargsActive() || !ok || name != "command" {
		return false
	}
	c.visit(callee(n), 0)
	// scope: the command is read, and its flags take this scope ("" for the default command at
	// the first level).
	scope, read := c.yargsRegister(n)
	for i, arg := range args(n) {
		scoped := read && c.cliIsBuilder(n, i)
		if scoped {
			c.builderScopes = append(c.builderScopes, scope)
		}
		c.visit(arg, 0)
		if scoped {
			c.builderScopes = c.builderScopes[:len(c.builderScopes)-1]
		}
	}
	return true
}

// yargsRegister registers the command; returns the scope of its flags: its name, or for the default
// command (`$0`, `*`) the scope where it is declared ("" at the first level); ok is false when
// the command is not read.
func (c *collector) yargsRegister(n *sitter.Node) (string, bool) {
	at := methodNode(n)
	first := cliExprArg(n, 0)
	if first == nil {
		return "", false
	}
	obj := objectOf(first)
	spec := first
	if obj != nil {
		spec = c.cliProp(obj, "command")
	}
	var specs []string
	if spec != nil {
		if s, ok := c.texts(spec); ok && len(s) > 0 {
			specs = s
		}
	}
	if specs == nil {
		literalLike := false
		if spec != nil {
			if k := inner(spec).Kind(); k == "template_string" || k == "binary_expression" {
				literalLike = true
			}
		}
		// A command module is the only argument (`.command(require("./serve"))`).
		if obj != nil || literalLike || len(args(n)) > 1 {
			c.unresolved(obligations.Command, at, cliNotLiteralCommand)
		} else {
			// The module also holds the options builder: its flags are hidden.
			c.unresolvedCli(line(at), "command is defined by a module, so its name and flags are not visible here")
		}
		return "", false
	}
	parent := ""
	if k := len(c.builderScopes); k > 0 {
		parent = c.builderScopes[k-1]
	}
	var aliases []string
	if obj != nil {
		if a := c.cliProp(obj, "aliases"); a != nil {
			aliases, _ = c.texts(a)
		}
	}
	// `$0` and `*` stand for the default command (yargs docs, "Default Commands"), also among the
	// aliases (`["serve", "$0"]`): it is not a named command.
	isDefault := false
	for _, s := range specs {
		if cliIsDefaultSpec(s) {
			isDefault = true
		}
	}
	var keptAliases []string
	for _, a := range aliases {
		if cliIsDefaultSpec(a) {
			isDefault = true
		} else {
			keptAliases = append(keptAliases, a)
		}
	}
	aliases = keptAliases
	index := -1
	for i, s := range specs {
		if _, _, ok := cliSplitSpec(s); ok && !cliIsDefaultSpec(s) {
			index = i
			break
		}
	}
	if index < 0 {
		_, positional, ok := cliSplitSpec(specs[0])
		if !ok {
			c.unresolved(obligations.Command, at, "command name is empty")
			return "", false
		}
		// Only the default command: its positionals and options are those of the level where it
		// is declared.
		c.recognise(obligations.Command, "yargs")
		for _, token := range cliPositionalTokens(positional) {
			c.addPositional(token, at, parent, "yargs")
		}
		c.yargsBuilder(n, obj, parent)
		return parent, true
	}
	leaf, positional, ok := cliSplitSpec(specs[index])
	if !ok {
		c.unresolved(obligations.Command, at, "command name is empty")
		return "", false
	}
	name := leaf
	if parent != "" {
		name = parent + " " + leaf
	}
	var others []string
	for i, s := range specs {
		if i == index || cliIsDefaultSpec(s) {
			continue
		}
		if nm, _, ok := cliSplitSpec(s); ok {
			others = append(others, nm)
		}
	}
	aliases = append(others, aliases...)
	alias := ""
	if len(aliases) > 0 {
		alias = "alias " + strings.Join(aliases, ", ")
	}
	tokens := cliPositionalTokens(positional)
	defaultNote := ""
	if isDefault {
		defaultNote = "default command"
	}
	detail := cliJoinDetail([]string{positional, alias, defaultNote})
	c.add(obligations.Command, name, at, "", detail)
	c.recognise(obligations.Command, "yargs")
	for _, token := range tokens {
		c.addPositional(token, at, name, "yargs")
	}
	c.yargsBuilder(n, obj, name)
	return name, true
}

// yargsBuilder: the options builder of a command: a function (read during the visit), an object
// literal (read here) or something else (not enumerable).
func (c *collector) yargsBuilder(n, obj *sitter.Node, name string) {
	var builder *sitter.Node
	if obj != nil {
		builder = c.cliProp(obj, "builder")
	} else {
		builder = cliExprArg(n, 2)
	}
	if builder == nil || cliIsFunc(builder) || cliIsNullish(builder) {
		return
	}
	if options := objectOf(builder); options != nil {
		c.optionsObject(options, name, true)
		return
	}
	c.unresolved(obligations.Flag, methodNode(n), "command builder is not defined inline, so its options cannot be listed")
}

// cliIsBuilder: is the options builder of a yargs command the function at index `index`?
func (c *collector) cliIsBuilder(n *sitter.Node, index int) bool {
	e := cliExprArg(n, index)
	if e == nil {
		return false
	}
	switch {
	case index == 0:
		if obj := objectOf(e); obj != nil {
			return cliIsFunc(c.cliProp(obj, "builder"))
		}
	case index == 2:
		return isFunction(e)
	}
	return false
}

// yargsOption: `.option("port", { alias: "p" })` and `.option({ port: {...} })`.
func (c *collector) yargsOption(n *sitter.Node) {
	at := methodNode(n)
	a := args(n)
	if len(a) == 0 {
		return
	}
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	if options := objectOf(a[0]); options != nil && a[0].Kind() != "spread_element" {
		c.optionsObject(options, scope, true)
		return
	}
	key, ok := c.text(a[0])
	if !ok {
		c.unresolved(obligations.Flag, at, cliNotLiteralName)
		return
	}
	var options *sitter.Node
	if len(a) > 1 {
		options = objectOf(a[1])
	}
	c.optionEntry(key, options, scope, at, true, "yargs")
}

// yargsKeys: the yargs methods that make a key a parsed option without going through `.option()`:
// `.boolean("x")`, `.default({ port: 80 })`, `.alias("p", "port")`, `.group(["a"], "G")`... The key
// may be a string, an array of strings or the keys of an object.
func (c *collector) yargsKeys(n *sitter.Node, methodName string) {
	// On the parser only: `.string("x")` of another object is not an option.
	if r := receiver(n); r == nil || c.chainRoot(r) != cliRootKnown {
		return
	}
	at := methodNode(n)
	scope, ok := c.flagScope(n)
	if !ok {
		return
	}
	pairs := methodName == "implies" || methodName == "conflicts"
	first := cliExprArg(n, 0)
	if first == nil {
		// `.config()` without an argument declares `--config`.
		if methodName == "config" {
			c.yargsFlag("config", nil, "", scope, at)
		}
		return
	}
	// `.demand(2)`: a number of commands, not a key.
	if inner(first).Kind() == "number" {
		return
	}
	if obj := objectOf(first); obj != nil {
		// The object of `.config({...})` holds values, not options.
		if methodName == "config" {
			return
		}
		for _, e := range c.cliEntries(obj) {
			if e.spread {
				c.unresolved(obligations.Flag, obj, cliNotLiteralName)
				continue
			}
			key, ok := c.cliKeyName(e.key)
			if !ok {
				c.unresolved(obligations.Flag, e.at, cliNotLiteralName)
				continue
			}
			var others []string
			if methodName == "alias" || pairs {
				var texted bool
				others, texted = c.texts(e.value)
				if !texted {
					c.unresolved(obligations.Flag, e.at, cliNotLiteralName)
					others = nil
				}
			}
			c.yargsPair(methodName, key, others, scope, e.at)
		}
		return
	}
	keys, ok := c.texts(first)
	if !ok {
		c.unresolved(obligations.Flag, at, cliNotLiteralName)
		return
	}
	var others []string
	if methodName == "alias" || pairs {
		if second := cliExprArg(n, 1); second != nil {
			if t, ok := c.texts(second); ok {
				others = t
			} else if !(pairs && isFunction(second)) {
				c.unresolved(obligations.Flag, at, cliNotLiteralName)
			}
		}
	}
	for _, key := range keys {
		c.yargsPair(methodName, key, others, scope, at)
	}
}

// yargsPair: `.alias(k, others)` joins the names; `.implies(k, others)` and `.conflicts` name two
// distinct options; the other methods name `k` alone.
func (c *collector) yargsPair(methodName, key string, others []string, scope string, at *sitter.Node) {
	if methodName == "alias" {
		c.yargsFlag(key, others, "", scope, at)
		return
	}
	c.yargsFlag(key, nil, "", scope, at)
	for _, other := range others {
		// `implies("a", "no-b")` stands for the option `b`.
		other = strings.TrimPrefix(other, "no-")
		c.yargsFlag(other, nil, "", scope, at)
	}
}

// yargsFlag: a yargs option, merged with the one that already holds one of its names in the same
// scope (`.option("port")` then `.default("port", 80)` or `.alias("p", "port")`).
func (c *collector) yargsFlag(key string, aliases []string, kind, scope string, at *sitter.Node) {
	// `.default("x", 1)` on the positional `x` of the command: it is the positional.
	for _, f := range c.out.Found {
		if f.Family == obligations.Flag && f.Scope == scope && f.Detail == "positional" && cliBareName(f.Name) == key {
			return
		}
	}
	name := cliDashed(key)
	var names []string
	for _, a := range aliases {
		if d := cliDashed(a); d != name {
			names = append(names, d)
		}
	}
	var existing *obligations.Found
	for i := range c.out.Found {
		f := &c.out.Found[i]
		if f.Family != obligations.Flag || f.Scope != scope || f.Detail == "positional" {
			continue
		}
		for _, fn := range cliFlagNames(*f) {
			if fn == name || containsStr(names, fn) {
				existing = f
				break
			}
		}
		if existing != nil {
			break
		}
	}
	if existing == nil {
		c.addFlag(name, at, scope, cliJoinFlagDetail(names, kind), "yargs")
		return
	}
	var merged, kinds []string
	for _, t := range strings.Split(existing.Detail, " ") {
		if strings.HasPrefix(t, "-") {
			merged = append(merged, t)
		}
		if strings.HasPrefix(t, "(") {
			kinds = append(kinds, t)
		}
	}
	for _, nm := range append([]string{name}, names...) {
		if nm != existing.Name && !containsStr(merged, nm) {
			merged = append(merged, nm)
		}
	}
	if len(kinds) == 0 && kind != "" {
		kinds = append(kinds, kind)
	}
	existing.Detail = cliJoinFlagDetail(merged, strings.Join(kinds, " "))
}

// optionEntry: a flag described by a key and, possibly, an options object (`alias`, `type`).
func (c *collector) optionEntry(key string, options *sitter.Node, scope string, at *sitter.Node, shortStyle bool, library string) {
	name := "--" + key
	if shortStyle {
		name = cliDashed(key)
	}
	var aliases []string
	for _, k := range []string{"alias", "short"} {
		if options == nil {
			break
		}
		if v := c.cliProp(options, k); v != nil {
			if ts, ok := c.texts(v); ok {
				for _, a := range ts {
					aliases = append(aliases, cliDashed(a))
				}
			}
		}
	}
	kind := ""
	if options != nil {
		if v := c.cliProp(options, "type"); v != nil {
			if t, ok := c.text(v); ok {
				kind = "(" + t + ")"
			}
		}
	}
	if library == "yargs" {
		// The alias names already have dashes: `cliDashed` leaves them as they are.
		var list []string
		for _, a := range aliases {
			if a != "" {
				list = append(list, a)
			}
		}
		c.yargsFlag(key, list, kind, scope, at)
		return
	}
	var parts []string
	if joined := strings.Join(aliases, " "); joined != "" {
		parts = append(parts, joined)
	}
	if kind != "" {
		parts = append(parts, kind)
	}
	c.addFlag(name, at, scope, strings.Join(parts, " "), library)
}

// optionsObject: the entries of an object `{ name: { alias, type }, ... }`.
func (c *collector) optionsObject(obj *sitter.Node, scope string, yargs bool) {
	library := "parseArgs"
	if yargs {
		library = "yargs"
	}
	for _, e := range c.cliEntries(obj) {
		if e.spread {
			c.unresolved(obligations.Flag, obj, "options object contains a spread, so its flags cannot be listed")
			continue
		}
		key, ok := c.cliKeyName(e.key)
		if !ok {
			c.unresolved(obligations.Flag, e.at, cliNotLiteralName)
			continue
		}
		c.optionEntry(key, objectOf(e.value), scope, e.at, yargs, library)
	}
}

// --- util.parseArgs ---

// cliIsParseArgs: is this `parseArgs` of `node:util` (imported under its name, or a member of the
// module)? hasMember: the call is a method call named `member`.
func (c *collector) cliIsParseArgs(call *sitter.Node, member string, hasMember bool) bool {
	if !c.libs.util {
		return false
	}
	if hasMember {
		return member == "parseArgs"
	}
	name, ok := c.ident(callee(call))
	if !ok {
		return false
	}
	if name == "parseArgs" {
		return true
	}
	for _, l := range c.imports.localsOf("util") {
		if l.name == name && l.imported == "parseArgs" {
			return true
		}
	}
	return false
}

// cliParseArgsPositionals: the positionals of `parseArgs`: without `allowPositionals` there is no
// command; otherwise (or if it is not known) they are read by hand, so they are not enumerable.
func (c *collector) cliParseArgsPositionals(call, config *sitter.Node) {
	// allowed: 0 false, 1 true, 2 unknown.
	allowed := 2
	switch {
	case len(args(call)) == 0:
		allowed = 0
	case config == nil:
	default:
		if v := c.cliProp(config, "allowPositionals"); v != nil {
			if in := inner(v); in.Kind() == "true" {
				allowed = 1
			} else if in.Kind() == "false" {
				allowed = 0
			}
		} else if cliHasSpread(config) {
			// unknown
		} else if strict, ok := c.cliStrictness(config); ok {
			// Without `strict`, positionals are allowed by default.
			if strict {
				allowed = 0
			} else {
				allowed = 1
			}
		}
	}
	if allowed == 0 {
		c.recognise(obligations.Command, "parseArgs")
	} else {
		c.unresolved(obligations.Command, call, "positionals of parseArgs are read by hand")
	}
}

func (c *collector) cliParseArgsCall(n *sitter.Node) {
	c.recognise(obligations.Flag, "parseArgs")
	var config *sitter.Node
	if first := cliExprArg(n, 0); first != nil {
		config = objectOf(first)
	}
	c.cliParseArgsPositionals(n, config)
	if len(args(n)) == 0 {
		return
	}
	if config == nil {
		c.unresolved(obligations.Flag, n, "parseArgs configuration is not an object literal")
		return
	}
	if cliHasSpread(config) {
		c.unresolved(obligations.Flag, n, "parseArgs configuration contains a spread")
	}
	// `strict: false` accepts undeclared options; `tokens` leaves them to be read by hand.
	if strict, ok := c.cliStrictness(config); !ok || !strict {
		c.unresolved(obligations.Flag, n, cliUndeclared)
	}
	if c.cliProp(config, "tokens") != nil {
		if v, ok := c.cliBoolProp(config, "tokens"); !ok || v {
			c.unresolved(obligations.Flag, n, "parseArgs tokens are read by hand")
		}
	}
	if o := c.cliProp(config, "options"); o != nil {
		if options := objectOf(o); options != nil {
			c.optionsObject(options, "", false)
		} else {
			c.unresolved(obligations.Flag, n, "parseArgs options is not an object literal")
		}
	}
}

// --- arguments read by hand, parsers without a detector ---

// cliArgvOwner: `process`, `Bun` or `Deno`: the global object whose arguments are read.
func (c *collector) cliArgvOwner(object *sitter.Node) string {
	if c.isProcess(object) {
		return "process"
	}
	if name, ok := c.ident(object); ok && (name == "Bun" || name == "Deno") {
		return name
	}
	return ""
}

// cliArgvStart: where `expr` starts, if it reads the arguments (`process.argv`, `Bun.argv`,
// `Deno.args`, or a name imported from `process` as `argv`).
func (c *collector) cliArgvStart(expr *sitter.Node) (uint, bool) {
	if name, ok := c.ident(expr); ok {
		if c.argvNames[name] {
			return inner(expr).StartByte(), true
		}
		return 0, false
	}
	m := asMember(expr)
	if m == nil {
		return 0, false
	}
	owner := c.cliArgvOwner(object(m))
	if owner == "" {
		return 0, false
	}
	prop, ok := c.memberName(m)
	if !ok {
		return 0, false
	}
	if _, ok := cliReason(owner, prop); !ok {
		return 0, false
	}
	return m.StartByte(), true
}

// cliArgvPassed: the arguments that `expr` returns as they are: `process.argv`,
// `process.argv.slice(2)`, `hideBin(process.argv)`.
func (c *collector) cliArgvPassed(expr *sitter.Node) (uint, bool) {
	current := expr
	for i := 0; i < maxDepth; i++ {
		if current == nil {
			return 0, false
		}
		if start, ok := c.cliArgvStart(current); ok {
			return start, true
		}
		call := asCall(current)
		if call == nil {
			return 0, false
		}
		if name, ok := c.method(call); ok {
			if name != "slice" {
				return 0, false
			}
			current = receiver(call)
		} else if id, ok := c.ident(callee(call)); ok && id == "hideBin" {
			current = cliExprArg(call, 0)
		} else {
			return 0, false
		}
	}
	return 0, false
}

// markParserArgs: a parser that is called receives the arguments as they are: it is not a read by
// hand.
func (c *collector) markParserArgs(n *sitter.Node) {
	name, hasMethod := c.method(n)
	parse := false
	if hasMethod && (name == "parse" || name == "parseAsync") {
		if r := receiver(n); r != nil {
			parse = c.parserRoot(r, 0)
		}
	}
	direct := !hasMethod && c.parserRoot(callee(n), 0)
	parseArgs := c.cliIsParseArgs(n, name, hasMethod)
	expr := cliExprArg(n, 0)
	var passed *sitter.Node
	switch {
	case expr != nil && parseArgs:
		if o := objectOf(expr); o != nil {
			passed = c.cliProp(o, "args")
		}
	case !parseArgs && (parse || direct):
		passed = expr
	}
	if passed == nil {
		return
	}
	if start, ok := c.cliArgvPassed(passed); ok {
		c.allowedArgv[start] = true
	}
}

// parserRoot: an expression that returns a commander or yargs object (at the foot of its chain).
func (c *collector) parserRoot(expr *sitter.Node, depth int) bool {
	if depth > maxDepth {
		return false
	}
	in := inner(expr)
	if in == nil {
		return false
	}
	if name, ok := c.ident(in); ok {
		return c.cliIsParserName(name)
	}
	if in.Kind() == "new_expression" {
		return c.parserRoot(field(in, "constructor"), depth+1)
	}
	if call := asCall(in); call != nil {
		if spec, ok := c.requireCall(call); ok {
			pkg := packageOf(spec)
			return containsStr(commanderPackages, pkg) || pkg == "yargs"
		}
		return c.parserRoot(callee(call), depth+1)
	}
	if m := asMember(in); m != nil {
		return c.parserRoot(object(m), depth+1)
	}
	return false
}

func (c *collector) cliIsParserName(name string) bool {
	if c.bindings.isAmbiguous(name) {
		return false
	}
	if c.parserVars[name] {
		return true
	}
	pkg, ok := c.imports.packageFor(name)
	return ok && (containsStr(commanderPackages, pkg) || pkg == "yargs")
}

// argvMember: `process.argv`, `Bun.argv`, `Deno.args` read anywhere other than passed to a parser.
func (c *collector) argvMember(obj *sitter.Node, prop string, at *sitter.Node) {
	owner := c.cliArgvOwner(obj)
	if owner == "" {
		return
	}
	if reason, ok := cliReason(owner, prop); ok && !c.allowedArgv[at.StartByte()] {
		c.argvSites = append(c.argvSites, cliSite{line: line(at), reason: reason})
	}
}

// allowArgvIndex: `process.argv[0]` and `[1]` are the executable and the script, not arguments.
func (c *collector) allowArgvIndex(obj, index *sitter.Node) {
	// `Deno.args` holds only the arguments: its index 0 is already one.
	if m := asMember(obj); m != nil {
		if name, ok := c.memberName(m); ok && name == "args" {
			return
		}
	}
	in := inner(index)
	if in == nil || in.Kind() != "number" {
		return
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(c.nodeText(in), "_", ""), 64)
	if err != nil || (v != 0 && v != 1) {
		return
	}
	if start, ok := c.cliArgvStart(obj); ok {
		c.allowedArgv[start] = true
	}
}

// argvNameUse: a name imported from `process` as `argv`, read anywhere other than passed to a
// parser.
func (c *collector) argvNameUse(n *sitter.Node) {
	name := c.nodeText(n)
	if c.argvNames[name] && !c.bindings.isAmbiguous(name) && !c.allowedArgv[n.StartByte()] {
		c.argvSites = append(c.argvSites, cliSite{line: line(n), reason: "process.argv is read directly"})
	}
}

// argvDeclarator: `const { argv } = process`.
func (c *collector) argvDeclarator(n *sitter.Node) {
	init, pattern := field(n, "value"), field(n, "name")
	if init == nil || pattern == nil || pattern.Kind() != "object_pattern" {
		return
	}
	owner := c.cliArgvOwner(init)
	if owner == "" {
		return
	}
	for _, p := range children(pattern) {
		var key string
		var ok bool
		switch p.Kind() {
		case "shorthand_property_identifier_pattern":
			key, ok = c.nodeText(p), true
		case "pair_pattern":
			key, ok = c.cliKeyName(field(p, "key"))
		case "object_assignment_pattern":
			if l := field(p, "left"); l != nil {
				key, ok = c.nodeText(l), true
			}
		}
		if !ok {
			continue
		}
		if reason, ok := cliReason(owner, key); ok {
			c.argvSites = append(c.argvSites, cliSite{line: line(p), reason: reason})
		}
	}
}

// reportUnsupportedParsers: one site per argument-parsing package that no detector reads.
func (c *collector) reportUnsupportedParsers() {
	seen := map[string]bool{}
	type site struct {
		line int
		pkg  string
	}
	var sites []site
	for _, i := range c.imports.list {
		if containsStr(unsupportedParsers, i.pkg) && !seen[i.pkg] {
			seen[i.pkg] = true
			sites = append(sites, site{i.line, i.pkg})
		}
	}
	for _, s := range sites {
		c.unresolvedCli(s.line, fmt.Sprintf("arguments are parsed by %s, which has no detector", s.pkg))
	}
}

// reportRawArguments: the direct reads of the arguments: they count even next to a parser, because
// an `if (process.argv[2] === "doctor")` declares a command that the parser does not see.
func (c *collector) reportRawArguments() {
	sites := c.argvSites
	c.argvSites = nil
	for _, s := range sites {
		c.unresolvedCli(s.line, s.reason)
	}
}
