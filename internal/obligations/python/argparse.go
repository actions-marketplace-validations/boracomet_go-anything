package python

// `argparse`: the parsers followed from variable to variable, their subcommands and options.
//
// The flags of a parser created in the file are kept in a table and emitted at the end:
// `parents=[...]` copies the flags of one parser into another, and a parser that only serves as
// a parent gives nothing to the root. The port of `python/argparse.rs`.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

const (
	byParameter           = "flag is added to a parser passed as a parameter; its command is not known"
	byOther               = "flag is added to a parser that is not created in this file; its command is not known"
	optionNamesNotLiteral = "option names are not string literals"
)

// inertMethods are the methods of a parser or group with no effect on the accepted options:
// `set_defaults` and `get_default` (values, not names), `print_help`, `print_usage`,
// `format_help`, `format_usage` (the help), `error` and `exit` (the exit), `register` (an action
// or a type named for `add_argument`, which is read), `convert_arg_line_to_args` (splits a line
// of an arguments file) and `parse_*` (read elsewhere).
var inertMethods = map[string]bool{
	"set_defaults": true, "get_default": true, "print_help": true, "print_usage": true,
	"format_help": true, "format_usage": true, "error": true, "exit": true, "register": true,
	"convert_arg_line_to_args": true,
}

// flagAt is a flag with the place where it is added.
type flagAt struct {
	decl  flagDecl
	added pos
}

// parentAt is a parent parser with the place where the child is created.
type parentAt struct {
	id      int
	created pos
}

// parser is a parser created in the file.
type parser struct {
	cmd cmd
	// flags are declared on this parser (and its groups), which its children inherit, with the
	// place where each is added.
	flags []flagAt
	// own is what only this parser accepts (`@file`): `parents=` does not copy it.
	own []flagDecl
	// parents are the parsers whose flags this one copies, with the place where it is created.
	parents      []parentAt
	usedAsParent bool
	parsed       bool
	// prefixes are the characters that open an option (`prefix_chars`).
	prefixes string
	// uncertainReported: the "command not known" site has already been reported.
	uncertainReported bool
}

func newParser(c cmd) *parser { return &parser{cmd: c, prefixes: "-"} }

// argparseTable holds the parsers created in the file, by identity of the call that builds them.
type argparseTable struct {
	parsers map[int]*parser
}

func (t *argparseTable) ids() []int {
	ids := make([]int, 0, len(t.parsers))
	for id := range t.parsers {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}

func (c *ctx) argparseCall(call *sitter.Node) {
	if v := c.callValue(call); v.kind == valueKnown && v.v.kind == varParser && v.v.id == int(call.Id()) {
		c.recognise(obligations.Command, "argparse")
		c.recognise(obligations.Flag, "argparse")
		c.parserCreated(call, v.v.cmd, v.v.id)
	}
	receiver, method, ok := methodCall(call, c.src)
	if !ok {
		return
	}
	switch {
	case method == "add_argument":
		c.addArgument(call, receiver)
	case method == "add_parser":
		c.addParser(call, receiver)
	case isParseMethod(method):
		c.parseCall(call, receiver, method)
	default:
		c.otherParserMethod(call, receiver, method)
	}
}

// otherParserMethod: a method the detector does not read, called on a parser, a group or
// subparsers created in the file, may add options (or subcommands) that are not seen. The
// methods of inertMethods change nothing about the accepted names.
func (c *ctx) otherParserMethod(call, receiver *sitter.Node, method string) {
	v := c.valueOf(receiver)
	var subparsers bool
	switch {
	case v.kind == valueKnown && v.v.kind == varParser:
	case v.kind == valueKnown && v.v.kind == varSubparsers:
		subparsers = true
	default:
		return
	}
	if inertMethods[method] ||
		(!subparsers && (method == "add_subparsers" || method == "add_argument_group" || method == "add_mutually_exclusive_group")) {
		return
	}
	at := syntax.Line(call)
	reason := fmt.Sprintf("argparse method %s() is not followed; it may add options that are not enumerated", method)
	c.unresolved(obligations.Flag, at, reason)
	if subparsers || strings.HasPrefix(method, "_add") {
		c.unresolved(obligations.Command, at, reason)
	}
}

func (c *ctx) parserEntry(id int, cm cmd) *parser {
	if c.parsers.parsers == nil {
		c.parsers.parsers = map[int]*parser{}
	}
	p, ok := c.parsers.parsers[id]
	if !ok {
		p = newParser(cm)
		c.parsers.parsers[id] = p
	}
	return p
}

// parserCreated: `ArgumentParser(...)` or `sub.add_parser(...)`: its parents, its prefixes,
// `@file`.
func (c *ctx) parserCreated(call *sitter.Node, cm cmd, id int) {
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	c.parserEntry(id, cm)
	if a.splat {
		c.unresolved(obligations.Flag, at, "parser options are unpacked from a value; its parents and prefixes are not known")
	}
	if node := a.keyword("parents"); node != nil {
		var parents []int
		complete := node.Kind() == "list" || node.Kind() == "tuple"
		if complete {
			for _, el := range syntax.NamedChildren(node) {
				if el.Kind() == "comment" {
					continue
				}
				if v := c.valueOf(el); v.kind == valueKnown && v.v.kind == varParser {
					parents = append(parents, v.v.id)
				} else {
					complete = false
				}
			}
		}
		if !complete {
			c.unresolved(obligations.Flag, at, "parent parsers are not all created in this file; the flags they give are not enumerated")
		}
		for _, parent := range parents {
			if p, ok := c.parsers.parsers[parent]; ok {
				p.usedAsParent = true
			} else {
				p := newParser(cmdRoot())
				p.usedAsParent = true
				c.parsers.parsers[parent] = p
			}
		}
		created := c.scopes.position(call)
		e := c.parserEntry(id, cm)
		for _, p := range parents {
			e.parents = append(e.parents, parentAt{p, created})
		}
	}
	if node := a.keyword("prefix_chars"); node != nil {
		if prefixes, ok := literalString(node, c.src); ok && prefixes != "" {
			// The prefixes are read to enumerate, but the evidence can only read `-`: any other
			// set is a site, so no flag is bound on its own.
			if prefixes != "-" {
				c.unresolved(obligations.Flag, at, "options may be written with other prefix characters than `-`; "+
					"what an argument means on the command line is not known")
			}
			c.parserEntry(id, cm).prefixes = prefixes
		} else {
			c.unresolved(obligations.Flag, at, "prefix_chars is not a string literal; options are not told from positionals")
		}
	}
	if node := a.keyword("fromfile_prefix_chars"); node != nil {
		if chars, ok := literalString(node, c.src); ok {
			rs := []rune(chars)
			if len(rs) > 0 {
				first, others := string(rs[0]), string(rs[1:])
				detail := "arguments read from a file"
				if others != "" {
					detail = "arguments read from a file; also " + others
				}
				e := c.parserEntry(id, cm)
				e.own = append(e.own, flagDecl{name: first + "<file>", detail: sp(detail), line: at})
			}
		} else if c.text(node) != "None" {
			c.unresolved(obligations.Flag, at, "fromfile_prefix_chars is not a string literal")
		}
	}
}

// methodValue is the value of the calls `p.add_subparsers()`, `sub.add_parser(...)` and of
// option groups, which return an object of the same parser.
func (c *ctx) methodValue(call *sitter.Node) (value, bool) {
	receiver, method, ok := methodCall(call, c.src)
	if !ok {
		return value{}, false
	}
	switch method {
	case "add_subparsers":
		return value{kind: valueKnown, v: variable{kind: varSubparsers, cmd: c.owner(receiver)}}, true
	case "add_parser":
		parent := c.owner(receiver)
		a := readArgs(call, c.src)
		cm := parent.unnamed()
		if n := a.get(0, "name"); n != nil {
			if name, ok := literalString(n, c.src); ok {
				cm = parent.named(name)
			}
		}
		return value{kind: valueKnown, v: variable{kind: varParser, cmd: cm, id: int(call.Id())}}, true
	case "add_argument_group", "add_mutually_exclusive_group":
		return c.valueOf(receiver), true
	}
	return value{}, false
}

// owner is the command that the parser or subparsers `receiver` serve; an object that comes
// from elsewhere has no known place here.
func (c *ctx) owner(receiver *sitter.Node) cmd {
	v := c.valueOf(receiver)
	if v.kind == valueKnown && (v.v.kind == varParser || v.v.kind == varSubparsers) {
		return v.v.cmd
	}
	return cmdElsewhere()
}

// argparseRelevant: the receiver is an argparse object: created here, received as a parameter
// or from an import, or unknown in a file that imports argparse.
func (c *ctx) argparseRelevant(receiver *sitter.Node, v value) bool {
	if c.notAParser(receiver, v) {
		return false
	}
	if v.kind == valueParam || (v.kind == valueKnown && (v.v.kind == varParser || v.v.kind == varSubparsers)) {
		return true
	}
	return c.imp.has("argparse") || c.isReceived(receiver)
}

// notAParser: the receiver is bound, in its scope, to a value proven not to be any parser.
func (c *ctx) notAParser(receiver *sitter.Node, v value) bool {
	if v.kind != valueUnknown {
		return false
	}
	k := c.trackedKey(receiver)
	return k != "" && c.nonParsers[k]
}

func (c *ctx) addArgument(call, receiver *sitter.Node) {
	v := c.valueOf(receiver)
	if c.notAParser(receiver, v) {
		return
	}
	relevant := c.argparseRelevant(receiver, v)
	var (
		pc    cmd
		pid   int
		isPar bool
	)
	if v.kind == valueKnown && v.v.kind == varParser {
		pc, pid, isPar = v.v.cmd, v.v.id, true
	}
	prefixes := "-"
	if isPar {
		if p, ok := c.parsers.parsers[pid]; ok {
			prefixes = p.prefixes
		}
	}
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	first, ok := "", false
	if len(a.positional) > 0 {
		first, ok = literalString(a.positional[0], c.src)
	}
	if !ok {
		if relevant {
			c.unresolved(obligations.Flag, at, optionNamesNotLiteral)
		}
		return
	}
	isOption := first != "" && strings.ContainsRune(prefixes, []rune(first)[0])
	// An option written `--x` is declared that way even on an unknown object; a positional,
	// only on an argparse object.
	if !relevant && !isOption {
		return
	}
	if a.splat {
		c.unresolved(obligations.Flag, at, "option arguments are unpacked from a value; their names or actions are not known")
	}
	var name string
	var detail *string
	switch {
	case isOption:
		var spellings []string
		missing := false
		for _, n := range a.positional {
			if s, ok := literalString(n, c.src); ok {
				spellings = append(spellings, s)
			} else {
				missing = true
			}
		}
		if missing {
			c.unresolved(obligations.Flag, at, optionNamesNotLiteral)
		}
		nm, d, ok := flagNames(spellings)
		if !ok {
			return
		}
		name, detail = nm, d
		if c.booleanOptional(a) {
			negated := "--no-" + strings.TrimLeft(name, "-")
			if detail != nil {
				detail = sp(*detail + ", " + negated)
			} else {
				detail = sp(negated)
			}
		}
		// An option that takes the rest of the line (`nargs=argparse.REMAINDER`, `"..."`,
		// `PARSER`, or an unreadable `nargs`) swallows the options that follow it: the detail
		// says so, and `read_case` does not read a case where an option comes after it.
		if _, _, rem := c.positionalArity(a); rem {
			if detail != nil {
				detail = sp(*detail + "; " + obligations.OptionRemainder)
			} else {
				detail = sp(obligations.OptionRemainder)
			}
		}
	case first != "":
		// A positional parameter: it is named as in the code, without a dash.
		optional, variadic, remainder := c.positionalArity(a)
		kind := obligations.Positional
		if remainder {
			kind = obligations.PositionalRemainder
		}
		name, detail = positionalName(first, optional, variadic), sp(kind)
	default:
		return
	}
	c.recognise(obligations.Flag, "argparse")
	decl := flagDecl{name: name, detail: detail, line: at}
	if isPar {
		added := c.scopes.position(call)
		e := c.parserEntry(pid, pc)
		e.flags = append(e.flags, flagAt{decl, added})
		report := !pc.certain && !e.uncertainReported
		e.uncertainReported = true
		if report {
			c.unresolved(obligations.Flag, at, "flag is added to a parser whose command is not known in this file")
		}
		return
	}
	c.foundIn(obligations.Flag, decl.name, at, nil, decl.detail)
	if c.oncePerFunction(call) {
		reason := byOther
		if v.kind == valueParam {
			reason = byParameter
		}
		c.unresolved(obligations.Flag, at, reason)
	}
}

// parseCall: `parse_args()` and its variants: the parser is a program. `parse_known_args` also
// leaves the program the arguments it does not declare: they cannot be enumerated.
func (c *ctx) parseCall(call, receiver *sitter.Node, method string) {
	v := c.valueOf(receiver)
	if v.kind == valueKnown && v.v.kind == varParser {
		c.parserEntry(v.v.id, v.v.cmd).parsed = true
	}
	if strings.HasPrefix(method, "parse_known") && c.argparseRelevant(receiver, v) {
		c.unresolved(obligations.Flag, syntax.Line(call),
			fmt.Sprintf("%s leaves arguments it does not declare to the program", method))
	}
}

// positionalArity is the `nargs` of a positional or an option (only the third field serves for
// options): (optional, takes multiple values, may swallow the options that follow). Optional:
// `?`, `*`; multiple: `*`, `+`, N > 1. `REMAINDER` (`"..."`) and `PARSER` (`"A..."`) swallow
// the rest of the line, options included; a `nargs` that the detector cannot read (a variable,
// an unknown constant) may be one of them: when in doubt it swallows.
func (c *ctx) positionalArity(a args) (optional, variadic, remainder bool) {
	nargs := a.keyword("nargs")
	if nargs == nil {
		return false, false, false
	}
	if q := c.qualify(nargs); q != "" {
		switch last(q) {
		case "REMAINDER":
			return true, true, true
		case "PARSER":
			return false, true, true
		case "OPTIONAL":
			return true, false, false
		case "ZERO_OR_MORE":
			return true, true, false
		case "ONE_OR_MORE":
			return false, true, false
		}
		return false, false, true
	}
	if s, ok := literalString(nargs, c.src); ok {
		switch s {
		case "?":
			return true, false, false
		case "*":
			return true, true, false
		case "+":
			return false, true, false
		case "...":
			return true, true, true
		case "A...":
			return false, true, true
		}
		return false, false, false
	}
	text := strings.TrimSpace(c.text(nargs))
	if text == "None" {
		return false, false, false
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return false, n > 1, false
	}
	return false, false, true
}

// booleanOptional: `action=argparse.BooleanOptionalAction` adds the `--no-...` spelling.
func (c *ctx) booleanOptional(a args) bool {
	n := a.keyword("action")
	return n != nil && c.qualify(n) == "argparse.BooleanOptionalAction"
}

func (c *ctx) addParser(call, receiver *sitter.Node) {
	v := c.valueOf(receiver)
	if !c.argparseRelevant(receiver, v) {
		return
	}
	parent := c.owner(receiver)
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	c.recognise(obligations.Command, "argparse")
	var name string
	ok := false
	if n := a.get(0, "name"); n != nil {
		name, ok = literalString(n, c.src)
	}
	if !ok {
		c.unresolved(obligations.Command, at, "command name is not a string literal")
		return
	}
	detail := c.aliases(a, at)
	c.foundIn(obligations.Command, parent.child(name), at, nil, detail)
	if !parent.certain {
		c.unresolved(obligations.Command, at,
			"command is added to subparsers that are not created in this file; its parent command is not known")
	}
}

// aliases: `aliases=["a", "b"]`, as the detail; an alias that is not a literal is reported.
func (c *ctx) aliases(a args, at int) *string {
	node := a.keyword("aliases")
	if node == nil {
		return nil
	}
	list, ok := literalStrings(node, c.src)
	switch {
	case ok && len(list) > 0:
		return sp("aliases: " + strings.Join(list, ", "))
	case ok:
		return nil
	}
	c.unresolved(obligations.Command, at, "command aliases are not string literals")
	return nil
}

// argparseFinish emits the flags of each parser under its scope, with those of its parents. A
// root parser that serves as a parent without being read (`parse_args`) in the file is not the
// program: its flags go only to those that inherit it.
func (c *ctx) argparseFinish() {
	table := c.parsers
	c.parsers = argparseTable{}
	type emittedKey struct {
		scope   string
		hasName bool
		name    string
	}
	emitted := map[emittedKey]bool{}
	for _, id := range table.ids() {
		p := table.parsers[id]
		scope := p.cmd.scope()
		scopeKey := ""
		if scope != nil {
			scopeKey = *scope
		}
		parentOnly := p.cmd.path == nil && p.usedAsParent && !p.parsed
		var decls []flagDecl
		if !parentOnly {
			for _, f := range p.flags {
				decls = append(decls, f.decl)
			}
			decls = append(decls, p.own...)
		}
		// A parent gives the flags it holds when the child is created. When the order is not
		// proven (other scope, loop, branch), it gives all of them, with a site.
		stack := append([]parentAt(nil), p.parents...)
		visited := map[int]bool{}
		unproven, haveUnproven := 0, false
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if len(visited) >= 64 || visited[top.id] {
				continue
			}
			visited[top.id] = true
			inherited, ok := table.parsers[top.id]
			if !ok {
				continue
			}
			for _, f := range inherited.flags {
				switch c.scopes.order(f.added, top.created) {
				case orderBefore:
					decls = append(decls, f.decl)
				case orderAfter:
				default:
					decls = append(decls, f.decl)
					if !haveUnproven {
						unproven, haveUnproven = top.created.line, true
					}
				}
			}
			stack = append(stack, inherited.parents...)
		}
		if haveUnproven {
			c.unresolved(obligations.Flag, unproven,
				"parent parser flags may be added after this parser is created; which ones it inherits is not proven")
		}
		for _, d := range decls {
			k := emittedKey{scopeKey, scope != nil, d.name}
			if !emitted[k] {
				emitted[k] = true
				c.foundIn(obligations.Flag, d.name, d.line, scope, d.detail)
			}
		}
	}
}

// isParseMethod: the `argparse` methods that read a list of arguments.
func isParseMethod(method string) bool {
	switch method {
	case "parse_args", "parse_known_args", "parse_intermixed_args", "parse_known_intermixed_args":
		return true
	}
	return false
}
