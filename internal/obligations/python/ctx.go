package python

// The state one Python file is read with. rust-anything's `python.rs`: every detector is a set of
// methods on ctx, in the file named after it (argparse.go, click.go, ...), and the dispatcher
// (visit, call, assignment...) calls them in the order the reference does.

import (
	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
)

// cmd is the command that owns an argument parser, as written in this file.
type cmd struct {
	// path is the command path, subcommands separated by a space; nil for the root.
	path *string
	// certain is false when the attachment is not determined in this file: a parser received from
	// elsewhere or a command name that is not a literal. The path is then relative, and a site
	// says so.
	certain bool
}

// varKind says what a followed variable holds.
type varKind int

const (
	// varParser is an argparse parser, with the identity of the call that built it.
	varParser varKind = iota
	varSubparsers
	// varClick is a click command or group: the index in the click table.
	varClick
	// varTyper is a Typer application, with the key under which it is declared (empty as long as
	// the constructor call is not stored in a variable).
	varTyper
	// varWeb is a web application or router, with its library.
	varWeb
)

// variable is what a variable of the file holds (rust's `Var`).
type variable struct {
	kind varKind
	cmd  cmd    // varParser, varSubparsers
	id   int    // varParser: the call identity; varClick: the table index
	key  string // varTyper
	lib  string // varWeb
}

// valueKind is what is known about an expression that should hold a followed object.
type valueKind int

const (
	valueUnknown valueKind = iota
	valueKnown
	// valueParam is a parameter of the enclosing function: what the caller passes is not known.
	valueParam
)

// value is rust's `Value`.
type value struct {
	kind valueKind
	v    variable
}

// flagDecl is a flag that was found, before knowing which command it belongs to.
type flagDecl struct {
	name   string
	detail *string
	line   int
}

// ctx is the reading of one file (rust's `Ctx`).
type ctx struct {
	root *sitter.Node
	src  []byte
	imp  *imports
	out  obligations.Surface
	// recognised is the set of (family, library) pairs, kept as a set until finish.
	recognised map[obligations.Recognised]bool

	// vars are the followed variables, by scope key (`parser` at module level,
	// `parser@<scope>` inside a function).
	vars map[string]variable
	// varNames are the names (without scope) of all keys of vars, envAliases and nonParsers: a
	// name that is absent needs no resolving.
	varNames map[string]bool
	// envAliases are the variables that stand for the whole environment, by scope key.
	envAliases map[string]bool
	// nonParsers are the variables whose value is proven to be no parser, by scope key.
	nonParsers map[string]bool
	scopes     *scopes
	// all are the names in `__all__`, if the module defines one.
	all    []string
	hasAll bool
	// pkg: the file is the `__init__.py` of a package: its imports are what it re-exports.
	pkg bool
	// loaded are the modules imported by a literal name (`importlib.import_module("x")`).
	loaded []moduleAt
	// functions are the functions defined in the file, by name.
	functions map[string]*sitter.Node
	// parameters are the parameter names of all functions of the file.
	parameters map[string]bool
	// returns are the expressions each function of the file returns, by function name.
	returns map[string][]*sitter.Node
	// reported are the functions for which an unenumerated site is already reported.
	reported map[uintptr]bool
	// settings are the classes that inherit from `BaseSettings`, with their configuration.
	settings map[string]*settingsClass
	// foreignSettings are the classes that inherit from an imported settings class.
	foreignSettings map[string]bool
	// classes are the classes defined in the file, by name.
	classes map[string]*sitter.Node
	// callOwner is, for each call, the function that contains it ("" outside any function); the
	// presence in the map says the call was seen.
	callOwner map[uintptr]string
	// moduleCalls are the functions of the file called outside any function (run at load).
	moduleCalls map[string]bool
	// received are the variables that hold an object from another module.
	received map[string]bool
	parsers  argparseTable
	leaks    leakState
	// others are the variables whose origin is proven foreign to a web framework.
	others map[string]bool
	// drf are the variables built by a `rest_framework` class (routers).
	drf   map[string]bool
	argv  argvState
	hand  handState
	libs  libsState
	depth int
	click clickState
	typer typerState
	// routeAliases are the names that hold a route method (`route = app.route`), by scope key.
	routeAliases map[string]routeAlias
	// djangoMounts: for each Django `path()` included by another `path()` of the file, the ones
	// that include it.
	djangoMounts map[uintptr][]*sitter.Node
	// djangoLists are the pattern lists the file mounts by name.
	djangoLists map[string]bool
	mounts      mountsState
	config      configState
}

func (c *ctx) text(n *sitter.Node) string { return string(c.src[n.StartByte():n.EndByte()]) }
