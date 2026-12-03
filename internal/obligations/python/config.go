package python

// Framework configurations that read the environment: `app.config.from_envvar(...)` and
// `from_prefixed_env(...)` of Flask, `starlette.config.Config`. The port of rust-anything's
// `python/config.rs`.
//
// `config = Config(".env", env_prefix="APP_")` then `config("DEBUG", cast=bool)` reads
// `APP_DEBUG` from the environment (and from the file, under the same name). The tracked object
// is spotted before the walk, without depending on the order of statements; an object that goes
// elsewhere (argument, return value) leaves a site.

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

const notLiteralEnv = "environment variable name is not a string literal"

// configPrefix is the prefix of a Starlette `Config`: a literal, or the text of a computed
// expression.
type configPrefix struct {
	literal bool
	text    string
}

type configState struct {
	// starlette are the variables that hold a `starlette.config.Config`, by scope key.
	starlette map[string]configPrefix
	// escaped are the variables whose leak is already reported.
	escaped map[string]bool
}

// starletteConfig is Starlette's `Config(...)`: the prefix that the object adds to the names.
func (c *ctx) starletteConfig(call *sitter.Node) (configPrefix, bool) {
	if call.Kind() != "call" {
		return configPrefix{}, false
	}
	f := call.ChildByFieldName("function")
	if f == nil {
		return configPrefix{}, false
	}
	q := c.qualify(f)
	if q == "" || head(q) != "starlette" || last(q) != "Config" {
		return configPrefix{}, false
	}
	// `Config(env_file=None, environ=os.environ, env_prefix="", encoding="utf-8")`.
	a := readArgs(call, c.src)
	if environ := a.get(1, "environ"); environ != nil {
		// A dictionary given in place of the environment: the environment is no longer what is
		// read.
		return configPrefix{false, "environ=" + clip(c.text(environ))}, true
	}
	if a.splat && a.get(2, "env_prefix") == nil {
		return configPrefix{false, "*args or **kwargs"}, true
	}
	node := a.get(2, "env_prefix")
	if node == nil {
		return configPrefix{true, ""}, true
	}
	if p, ok := literalString(node, c.src); ok {
		return configPrefix{true, p}, true
	}
	return configPrefix{false, "env_prefix=" + clip(c.text(node))}, true
}

// readConfigs spots, before the walk, the variables that receive a Starlette `Config`.
func (c *ctx) readConfigs() {
	if !c.imp.has("starlette") {
		return
	}
	var found []*sitter.Node
	syntax.Walk(c.root, func(n *sitter.Node) bool {
		if n.Kind() == "assignment" {
			found = append(found, n)
		}
		return true
	})
	for _, a := range found {
		left, right := a.ChildByFieldName("left"), a.ChildByFieldName("right")
		if left == nil || right == nil {
			continue
		}
		if prefix, ok := c.starletteConfig(right); ok {
			if k := c.varKey(left); k != "" {
				if c.config.starlette == nil {
					c.config.starlette = map[string]configPrefix{}
				}
				c.config.starlette[k] = prefix
			}
		}
	}
}

// configCall reads the configuration reads of a call.
func (c *ctx) configCall(call *sitter.Node) {
	c.flaskConfigCall(call)
	c.starletteConfigCall(call)
}

// flaskConfigCall reads `app.config.from_envvar("NAME")` and
// `app.config.from_prefixed_env(prefix="FLASK")`.
func (c *ctx) flaskConfigCall(call *sitter.Node) {
	receiver, method, ok := methodCall(call, c.src)
	if !ok || (method != "from_envvar" && method != "from_prefixed_env") {
		return
	}
	// The receiver is a `.config`, or the file imports Flask or Quart (`cfg.from_envvar`).
	config := false
	if receiver.Kind() == "attribute" {
		if a := receiver.ChildByFieldName("attribute"); a != nil && c.text(a) == "config" {
			config = true
		}
	}
	if !(config || c.imp.has("flask") || c.imp.has("quart")) {
		return
	}
	c.recognise(obligations.Env, "flask")
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	if method == "from_envvar" {
		// `from_envvar(variable_name, silent=False)`: the variable names a configuration file.
		name, ok := "", false
		if n := a.get(0, "variable_name"); n != nil {
			name, ok = literalString(n, c.src)
		}
		if ok {
			c.found(obligations.Env, name, at, "", "path of a Flask config file (from_envvar)")
		} else {
			c.unresolved(obligations.Env, at, notLiteralEnv)
		}
		return
	}
	// `from_prefixed_env(prefix="FLASK")` reads every variable that starts with `<prefix>_`.
	var reason string
	if node := a.get(0, "prefix"); node == nil {
		reason = "FLASK_"
	} else if p, ok := literalString(node, c.src); ok {
		reason = p + "_"
	} else {
		reason = fmt.Sprintf("a prefix that is not a literal (%s)", clip(c.text(node)))
	}
	if strings.HasSuffix(reason, "_") {
		reason = fmt.Sprintf("Flask reads every environment variable that starts with %s (from_prefixed_env); they are not enumerated", reason)
	} else {
		reason = fmt.Sprintf("Flask reads every environment variable under %s (from_prefixed_env); they are not enumerated", reason)
	}
	c.unresolved(obligations.Env, at, reason)
}

// starletteConfigCall reads `config("NAME", cast=..., default=...)` and `config.get("NAME")` of
// a tracked `Config`.
func (c *ctx) starletteConfigCall(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil {
		return
	}
	var prefix configPrefix
	var ok bool
	if receiver, method, isMethod := methodCall(call, c.src); isMethod {
		if method == "get" {
			prefix, ok = c.configOf(receiver)
		}
	} else {
		prefix, ok = c.configOf(function)
	}
	if !ok {
		return
	}
	c.recognise(obligations.Env, "starlette")
	at := syntax.Line(call)
	if !prefix.literal {
		c.unresolved(obligations.Env, at, fmt.Sprintf(
			"starlette Config reads its variables under a prefix that is not known (%s); they are not enumerated", prefix.text))
		return
	}
	// `__call__(key, cast=None, default=undefined)`, `get(key, cast=None, default=undefined)`.
	a := readArgs(call, c.src)
	name, lit := "", false
	if n := a.get(0, "key"); n != nil {
		name, lit = literalString(n, c.src)
	}
	if !lit {
		c.unresolved(obligations.Env, at, notLiteralEnv)
		return
	}
	detail := ""
	if d := a.get(2, "default"); d != nil {
		detail = "default " + clip(c.text(d))
	}
	c.found(obligations.Env, prefix.text+name, at, "", detail)
}

// configOf is the prefix of the `Config` that an expression stands for: a tracked variable or a
// direct call.
func (c *ctx) configOf(n *sitter.Node) (configPrefix, bool) {
	if n.Kind() == "call" {
		return c.starletteConfig(n)
	}
	if len(c.config.starlette) == 0 {
		return configPrefix{}, false
	}
	k := c.varKey(n)
	if k == "" {
		return configPrefix{}, false
	}
	p, ok := c.config.starlette[k]
	return p, ok
}

// configFinish: a tracked `Config` used other than by calling it or through `.get`: what is
// read from it elsewhere cannot be seen. One site per variable.
func (c *ctx) configFinish() {
	if len(c.config.starlette) == 0 {
		return
	}
	var identifiers []*sitter.Node
	syntax.Walk(c.root, func(n *sitter.Node) bool {
		if n.Kind() == "identifier" {
			identifiers = append(identifiers, n)
		}
		return true
	})
	for _, n := range identifiers {
		k := c.varKey(n)
		if k == "" {
			continue
		}
		if _, ok := c.config.starlette[k]; !ok || c.configReadHere(n) {
			continue
		}
		if c.config.escaped == nil {
			c.config.escaped = map[string]bool{}
		}
		if !c.config.escaped[k] {
			c.config.escaped[k] = true
			c.unresolved(obligations.Env, syntax.Line(n), fmt.Sprintf(
				"starlette Config %s is passed on; the variables read through it are not enumerated", shown(k)))
		}
	}
}

// configReadHere: the identifier is called, read through `.get`, or assigned.
func (c *ctx) configReadHere(n *sitter.Node) bool {
	parent := n.Parent()
	if parent == nil {
		return true
	}
	is := func(field string) bool { return isNamed(parent, field, n) }
	switch parent.Kind() {
	case "call":
		return is("function")
	case "attribute":
		if is("object") {
			a := parent.ChildByFieldName("attribute")
			if a == nil || c.text(a) != "get" {
				return false
			}
			g := parent.Parent()
			if g == nil || g.Kind() != "call" {
				return false
			}
			f := g.ChildByFieldName("function")
			return f != nil && f.Id() == parent.Id()
		}
		// The name of an attribute (`x.config`), of a keyword or of a definition.
		return true
	case "keyword_argument", "function_definition", "class_definition":
		return is("name")
	case "assignment":
		return is("left")
	case "import_from_statement", "dotted_name", "aliased_import":
		return true
	}
	return false
}
