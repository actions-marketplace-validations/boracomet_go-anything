package python

// The environment variables: `os.environ` (and `os.environb`, `posix.environ`), `os.getenv` (and
// `os.getenvb`) and the `BaseSettings` classes. The port of rust-anything's `python/env.rs`; the
// worked example of the seam read only the first part (`os.environ`, `os.getenv`).

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

const (
	wholeMapping = "the whole environment is read, not named variables"
	notLiteral   = "environment variable name is not a string literal"

	settingsCLI     = "settings parse the command line (cli_parse_args); their flags and subcommands are not enumerated"
	settingsSources = "settings sources are chosen by code; the variables and flags they read are not enumerated"
)

// settingsInert are the configuration keys of pydantic (v1 and v2) and of pydantic-settings that
// change neither the name of the variables read nor the sources: any other key gives a site.
var settingsInert = setOf(
	"env_file", "env_file_encoding", "env_ignore_empty", "env_parse_none_str", "env_parse_enums",
	"secrets_dir", "extra", "frozen", "strict", "validate_default", "validate_assignment",
	"validate_return", "revalidate_instances", "arbitrary_types_allowed", "str_strip_whitespace",
	"str_to_lower", "str_to_upper", "str_min_length", "str_max_length", "use_enum_values",
	"use_attribute_docstrings", "protected_namespaces", "title", "json_schema_extra",
	"json_encoders", "ser_json_timedelta", "ser_json_bytes", "ser_json_inf_nan",
	"coerce_numbers_to_str", "hide_input_in_errors", "defer_build", "regex_engine",
	"nested_model_default_partial_update", "yaml_file", "yaml_file_encoding", "toml_file",
	"json_file", "json_file_encoding", "pyproject_toml_depth", "pyproject_toml_table_header",
	// pydantic v1
	"allow_mutation", "validate_all", "orm_mode", "anystr_strip_whitespace", "anystr_lower",
	"underscore_attrs_are_private", "keep_untouched", "smart_union", "copy_on_model_validation",
)

// settingsNesting is how many levels of nested models are named under a settings field.
const settingsNesting = 6

// scalars are the types whose value is read from a single variable, even with
// `env_nested_delimiter`.
var scalars = setOf(
	"str", "int", "float", "bool", "bytes", "complex", "Decimal", "Path", "PosixPath", "PurePath",
	"FilePath", "DirectoryPath", "datetime", "date", "time", "timedelta", "UUID", "SecretStr",
	"SecretBytes", "EmailStr", "NameEmail", "IPvAnyAddress", "IPv4Address", "IPv6Address",
	"ByteSize", "None",
)

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

// isEnvironment: the qualified names that denote the environment dictionary.
func isEnvironment(q string) bool {
	switch q {
	case "os.environ", "os.environb", "posix.environ", "posix.environb", "nt.environ":
		return true
	}
	return false
}

// isGetenv: the qualified names of the functions that read a named variable.
func isGetenv(q string) bool { return q == "os.getenv" || q == "os.getenvb" }

func isField(parent *sitter.Node, field string, n *sitter.Node) bool {
	f := parent.ChildByFieldName(field)
	return f != nil && f.Id() == n.Id()
}

// envCall reads `os.getenv("NAME"[, default])` and `os.getenvb(b"NAME")`.
func (c *ctx) envCall(call *sitter.Node) {
	f := call.ChildByFieldName("function")
	if f == nil {
		return
	}
	if q := c.qualify(f); q == "" || !isGetenv(q) {
		return
	}
	a := readArgs(call, c.src)
	c.envRead(a.get(0, "key"), a.get(1, "default"), syntax.Line(call))
}

// envRead is a read of the variable named by key.
func (c *ctx) envRead(key, def *sitter.Node, at int) {
	c.recognise(obligations.Env, "os")
	name, ok := "", false
	if key != nil {
		name, ok = literalName(key, c.src)
	}
	if !ok {
		c.unresolved(obligations.Env, at, notLiteral)
		return
	}
	detail := ""
	if def != nil {
		detail = "default " + clip(c.text(def))
	}
	c.found(obligations.Env, name, at, "", detail)
}

// environUse: node denotes `os.environ`; what the surrounding code does decides what it is.
func (c *ctx) environUse(n *sitter.Node) {
	p := n.Parent()
	if p == nil {
		return
	}
	at := syntax.Line(n)
	left := p.ChildByFieldName("left")
	switch {
	case p.Kind() == "attribute" && isField(p, "object", n):
		c.environMethod(p, at)
	case p.Kind() == "subscript" && isField(p, "value", n):
		c.environItem(p, at)
	case p.Kind() == "comparison_operator":
		c.environMembership(n, at)
	case (p.Kind() == "assignment" || p.Kind() == "augmented_assignment") && isField(p, "left", n):
	// `env = os.environ`: the alias is followed, its reads are named.
	case p.Kind() == "assignment" && left != nil && left.Kind() == "identifier":
	default:
		c.environWhole(n, at)
	}
}

func (c *ctx) environWhole(n *sitter.Node, at int) {
	c.recognise(obligations.Env, "os")
	if !c.forwarded(n) {
		c.unresolved(obligations.Env, at, wholeMapping)
	}
}

// environMethod: `os.environ.get(...)` and the other methods of the dictionary.
func (c *ctx) environMethod(attribute *sitter.Node, at int) {
	m := attribute.ChildByFieldName("attribute")
	if m == nil {
		return
	}
	var call *sitter.Node
	if p := attribute.Parent(); p != nil && p.Kind() == "call" && isField(p, "function", attribute) {
		call = p
	}
	switch name := c.text(m); {
	case call != nil && (name == "get" || name == "setdefault" || name == "pop"):
		a := readArgs(call, c.src)
		c.envRead(a.get(0, "key"), a.get(1, "default"), at)
	case call != nil && (name == "update" || name == "clear" || name == "popitem" || name == "__setitem__" || name == "__delitem__"):
	case call != nil && name == "copy":
		c.environWhole(call, at)
	default:
		c.environWhole(attribute, at)
	}
}

// environItem: `os.environ["NAME"]`, except when it is written or deleted.
func (c *ctx) environItem(sub *sitter.Node, at int) {
	if isWrite(sub) {
		return
	}
	c.envRead(sub.ChildByFieldName("subscript"), nil, at)
}

// environMembership: `"NAME" in os.environ`.
func (c *ctx) environMembership(n *sitter.Node, at int) {
	op := n.PrevSibling()
	left := n.PrevNamedSibling()
	if op != nil && left != nil && (op.Kind() == "in" || op.Kind() == "not in") {
		c.envRead(left, nil, at)
		return
	}
	c.environWhole(n, at)
}

// ---- settings classes ---------------------------------------------------------------------------

// delimiter is `env_nested_delimiter`: the zero value (known false) says it is not known; a
// known delimiter with an empty value says there is none.
type delimiter struct {
	known bool
	value string
}

// conf is how a settings class names its variables; a nil prefix or case says that the value is
// not a literal.
type conf struct {
	prefix        *string
	caseSensitive *bool
	delimiter     delimiter
	// renamed is what renames the fields other than the prefix (`alias_generator`,
	// `populate_by_name`, `fields`): the reason of the site, inherited by subclasses.
	renamed *string
}

func ptr[T any](v T) *T { return &v }

func pydanticConf() conf {
	return conf{prefix: ptr(""), caseSensitive: ptr(false), delimiter: delimiter{known: true}}
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (cf conf) equal(b conf) bool {
	return eqPtr(cf.prefix, b.prefix) && eqPtr(cf.caseSensitive, b.caseSensitive) &&
		cf.delimiter == b.delimiter && eqPtr(cf.renamed, b.renamed)
}

// cased is the name as pydantic looks it up: as written with `case_sensitive=True`, in uppercase
// otherwise (the usual form; the lookup then ignores case).
func (cf conf) cased(name string) string {
	if cf.caseSensitive != nil && *cf.caseSensitive {
		return name
	}
	return strings.ToUpper(name)
}

// settingsClass is a settings class of the file.
type settingsClass struct {
	conf  conf
	class *sitter.Node
	// parent is the settings class of the file that it inherits from.
	parent string
}

type baseKind int

const (
	basePydantic baseKind = iota
	baseLocal
	// baseForeign is an imported class that looks like a settings class: its name.
	baseForeign
)

type settingsBase struct {
	kind baseKind
	name string
}

func (c *ctx) body(n *sitter.Node) []*sitter.Node {
	if b := n.ChildByFieldName("body"); b != nil {
		return syntax.NamedChildren(b)
	}
	return nil
}

// settingsClass: a class that inherits from `BaseSettings`: each annotated field is an
// environment variable, named by the field, the class prefix or an alias.
func (c *ctx) settingsClass(class *sitter.Node) {
	nameNode, bases := class.ChildByFieldName("name"), class.ChildByFieldName("superclasses")
	if nameNode == nil || bases == nil {
		return
	}
	name := c.text(nameNode)
	var base *settingsBase
	for _, n := range syntax.NamedChildren(bases) {
		if n.Kind() == "keyword_argument" || n.Kind() == "comment" {
			continue
		}
		if found, ok := c.settingsBase(class, n); ok {
			f := found
			base = &f
			if f.kind != baseForeign {
				break
			}
		}
	}
	at := syntax.Line(class)
	var inherited conf
	parent := ""
	switch {
	case base == nil:
		return
	case base.kind == baseForeign:
		c.foreignSettings[name] = true
		if c.declaresSettings(class) {
			c.unresolved(obligations.Env, at, fmt.Sprintf("settings class inherits from imported %s; its fields are not followed", base.name))
		}
		return
	case base.kind == basePydantic:
		inherited = pydanticConf()
	default:
		s, ok := c.settings[base.name]
		if !ok {
			return
		}
		inherited, parent = s.conf, base.name
	}
	cf := c.settingsConf(class, inherited, at)
	c.settings[name] = &settingsClass{conf: cf, class: class, parent: parent}
	if cf.prefix == nil {
		c.unresolved(obligations.Env, at, "settings fields are read under a prefix that is not known")
		return
	}
	if cf.renamed != nil {
		c.unresolved(obligations.Env, at, *cf.renamed)
		return
	}
	if cf.caseSensitive == nil {
		return
	}
	c.recognise(obligations.Env, "pydantic")
	// The fields of the class, and those of the parent classes of the file when it reads them
	// under another configuration (`env_prefix` changed in the subclass).
	before := len(c.out.Found)
	ancestors := false
	current := name
	for i := 0; i < 16 && current != ""; i++ {
		s, ok := c.settings[current]
		if !ok {
			break
		}
		owner, ownConf, next := s.class, s.conf, s.parent
		// A parent class read under the same configuration has already named its fields (and
		// those of its own parents).
		if owner.Id() != class.Id() && ownConf.equal(cf) {
			break
		}
		if owner.Id() != class.Id() {
			ancestors = true
		}
		for _, st := range c.body(owner) {
			c.settingsField(st, cf)
		}
		current = next
	}
	// An alias does not depend on the prefix: the parent class has already named it on the same
	// line.
	if ancestors {
		added := append([]obligations.Found(nil), c.out.Found[before:]...)
		c.out.Found = c.out.Found[:before]
		type key struct {
			name string
			line int
		}
		known := map[key]bool{}
		for _, f := range c.out.Found {
			if f.Family == obligations.Env {
				known[key{f.Name, f.Line}] = true
			}
		}
		for _, item := range added {
			if item.Family != obligations.Env {
				c.out.Found = append(c.out.Found, item)
				continue
			}
			k := key{item.Name, item.Line}
			if !known[k] {
				known[k] = true
				c.out.Found = append(c.out.Found, item)
			}
		}
	}
}

// settingsBase is what a base makes of the class: a settings class of pydantic, of the file, or
// imported. ok is false for any other base.
func (c *ctx) settingsBase(class, base *sitter.Node) (settingsBase, bool) {
	q := c.qualify(base)
	if q != "" && (head(q) == "pydantic" || head(q) == "pydantic_settings") {
		if last(q) == "BaseSettings" {
			return settingsBase{kind: basePydantic}, true
		}
		return settingsBase{}, false
	}
	t := c.text(base)
	if _, ok := c.settings[t]; ok {
		return settingsBase{kind: baseLocal, name: t}, true
	}
	if c.foreignSettings[t] {
		return settingsBase{kind: baseForeign, name: t}, true
	}
	if q == "" {
		return settingsBase{}, false
	}
	switch head(q) {
	case "typing", "typing_extensions", "enum", "abc", "dataclasses", "collections":
		return settingsBase{}, false
	}
	if strings.Contains(last(q), "Settings") || c.configuresEnv(class) || c.imp.has("pydantic_settings") {
		return settingsBase{kind: baseForeign, name: last(q)}, true
	}
	return settingsBase{}, false
}

// declaresSettings: the class declares annotated fields or a configuration: it has something to
// read.
func (c *ctx) declaresSettings(class *sitter.Node) bool {
	entries, opaque := c.configEntries(class)
	if opaque || len(entries) > 0 {
		return true
	}
	for _, s := range c.body(class) {
		if _, _, _, ok := c.annotatedField(s); ok {
			return true
		}
	}
	return false
}

// configuresEnv: the configuration of the class concerns environment variables.
func (c *ctx) configuresEnv(class *sitter.Node) bool {
	entries, _ := c.configEntries(class)
	for _, e := range entries {
		if strings.HasPrefix(e.key, "env_") || e.key == "case_sensitive" {
			return true
		}
	}
	for _, s := range c.body(class) {
		a := assignmentOf(s)
		if a == nil {
			continue
		}
		r := a.ChildByFieldName("right")
		if r != nil && r.Kind() == "call" {
			if f := r.ChildByFieldName("function"); f != nil && last(c.text(f)) == "SettingsConfigDict" {
				return true
			}
		}
	}
	return false
}

type configEntry struct {
	key   string
	value *sitter.Node
}

// configEntries are the settings of the class: the keywords of the declaration (`class
// S(BaseSettings, env_prefix="A_")`), `model_config = SettingsConfigDict(...)` or a dictionary,
// and `class Config:`. The boolean says that part of it is not readable.
func (c *ctx) configEntries(class *sitter.Node) (entries []configEntry, opaque bool) {
	if bases := class.ChildByFieldName("superclasses"); bases != nil {
		for _, n := range syntax.NamedChildren(bases) {
			switch n.Kind() {
			case "keyword_argument":
				if k, v := n.ChildByFieldName("name"), n.ChildByFieldName("value"); k != nil && v != nil {
					entries = append(entries, configEntry{c.text(k), v})
				}
			case "dictionary_splat", "list_splat":
				opaque = true
			}
		}
	}
	if class.ChildByFieldName("body") == nil {
		return
	}
	for _, st := range c.body(class) {
		if st.Kind() == "class_definition" {
			if n := st.ChildByFieldName("name"); n != nil && c.text(n) == "Config" {
				for _, inner := range c.body(st) {
					a := assignmentOf(inner)
					if a == nil {
						continue
					}
					l, r := a.ChildByFieldName("left"), a.ChildByFieldName("right")
					if l != nil && r != nil && l.Kind() == "identifier" {
						entries = append(entries, configEntry{c.text(l), r})
					}
				}
				continue
			}
		}
		a := assignmentOf(st)
		if a == nil {
			continue
		}
		l, r := a.ChildByFieldName("left"), a.ChildByFieldName("right")
		if l == nil || r == nil || l.Kind() != "identifier" || c.text(l) != "model_config" {
			continue
		}
		switch r.Kind() {
		case "call":
			ar := readArgs(r, c.src)
			opaque = opaque || ar.splat || len(ar.positional) > 0
			for _, k := range ar.keywords {
				entries = append(entries, configEntry{k.name, k.value})
			}
		case "dictionary":
			for _, pair := range syntax.NamedChildren(r) {
				switch pair.Kind() {
				case "pair":
					var key string
					okKey := false
					if k := pair.ChildByFieldName("key"); k != nil {
						key, okKey = literalString(k, c.src)
					}
					if v := pair.ChildByFieldName("value"); okKey && v != nil {
						entries = append(entries, configEntry{key, v})
					} else {
						opaque = true
					}
				case "comment":
				default:
					opaque = true
				}
			}
		default:
			opaque = true
		}
	}
	return
}

// settingsConf is the configuration of the class, starting from the one it inherits.
func (c *ctx) settingsConf(class *sitter.Node, inherited conf, at int) conf {
	entries, opaque := c.configEntries(class)
	cf := inherited
	if opaque {
		c.unresolved(obligations.Env, at, "settings config is not a literal; how its fields are named is not known")
		cf = conf{renamed: cf.renamed}
	}
	c.settingsSources(class, at)
	for _, e := range entries {
		key, value := e.key, e.value
		switch {
		case key == "env_prefix":
			if s, ok := literalString(value, c.src); ok {
				cf.prefix = &s
			} else {
				cf.prefix = nil
				c.unresolved(obligations.Env, at, "settings env_prefix is not a string literal")
			}
		case key == "case_sensitive":
			switch c.text(value) {
			case "True":
				cf.caseSensitive = ptr(true)
			case "False":
				cf.caseSensitive = ptr(false)
			default:
				c.unresolved(obligations.Env, at, "settings case_sensitive is not a literal; the case of its names is not known")
				cf.caseSensitive = nil
			}
		case key == "env_nested_delimiter":
			if d, ok := literalString(value, c.src); ok && d != "" {
				cf.delimiter = delimiter{known: true, value: d}
			} else if ok {
				cf.delimiter = delimiter{known: true}
			} else if c.text(value) == "None" {
				cf.delimiter = delimiter{known: true}
			} else {
				c.unresolved(obligations.Env, at, "settings env_nested_delimiter is not a string literal")
				cf.delimiter = delimiter{}
			}
		case key == "cli_parse_args":
			if t := c.text(value); t != "False" && t != "None" {
				c.unresolved(obligations.Flag, at, settingsCLI)
				c.unresolved(obligations.Command, at, settingsCLI)
			}
		case key == "alias_generator" || key == "populate_by_name" || key == "validate_by_name" || key == "fields":
			if t := c.text(value); t != "False" && t != "None" {
				cf.renamed = ptr(fmt.Sprintf("settings config %s renames the fields; the variables they are read from are not enumerated", key))
			}
		case settingsInert[key] || strings.HasPrefix(key, "cli_"):
		default:
			c.unresolved(obligations.Env, at, fmt.Sprintf("settings config %s is not followed; it may change which variables are read", key))
		}
	}
	return cf
}

// settingsSources: `settings_customise_sources` (pydantic v2) or `customise_sources` in `class
// Config` (v1): the sources, and so the variables and flags read, are chosen by code.
func (c *ctx) settingsSources(class *sitter.Node, at int) {
	defined := func(n *sitter.Node, name string) bool {
		if n.Kind() == "decorated_definition" {
			n = n.ChildByFieldName("definition")
			if n == nil {
				return false
			}
		}
		nn := n.ChildByFieldName("name")
		return n.Kind() == "function_definition" && nn != nil && c.text(nn) == name
	}
	custom := false
	for _, st := range c.body(class) {
		custom = custom || defined(st, "settings_customise_sources")
		if st.Kind() == "class_definition" {
			if n := st.ChildByFieldName("name"); n != nil && c.text(n) == "Config" {
				for _, s := range c.body(st) {
					custom = custom || defined(s, "customise_sources")
				}
			}
		}
	}
	if custom {
		c.unresolved(obligations.Env, at, settingsSources)
		c.unresolved(obligations.Flag, at, settingsSources)
	}
}

// settingsCall: a call that configures a settings class at instantiation (`S(_cli_parse_args=True)`,
// `S(_env_prefix="A_")`), or that starts `CliApp`: flags or variables that are not named.
func (c *ctx) settingsCall(call *sitter.Node) {
	if !c.imp.has("pydantic_settings") {
		return
	}
	at := syntax.Line(call)
	if f := call.ChildByFieldName("function"); f != nil {
		if q := c.qualify(f); q != "" && (strings.HasPrefix(q, "pydantic_settings.CliApp") || strings.HasPrefix(q, "pydantic_settings.CliSettingsSource")) {
			reason := fmt.Sprintf("%s parses the command line; its flags are not enumerated", last(q))
			c.unresolved(obligations.Flag, at, reason)
			c.unresolved(obligations.Command, at, reason)
			return
		}
	}
	for _, k := range readArgs(call, c.src).keywords {
		switch k.name {
		case "_cli_parse_args":
			if t := c.text(k.value); t != "False" && t != "None" {
				c.unresolved(obligations.Flag, at, settingsCLI)
				c.unresolved(obligations.Command, at, settingsCLI)
			}
		case "_env_prefix", "_case_sensitive", "_env_nested_delimiter", "_env_prefix_target":
			c.unresolved(obligations.Env, at, fmt.Sprintf("settings are created with %s; the variables they read are not enumerated", k.name))
		}
	}
}

// annotatedField: `name: type [= value]` in the body of a class: the assignment, the name and the
// type.
func (c *ctx) annotatedField(st *sitter.Node) (assignment *sitter.Node, field string, annotation *sitter.Node, ok bool) {
	assignment = assignmentOf(st)
	if assignment == nil {
		return
	}
	left, ann := assignment.ChildByFieldName("left"), assignment.ChildByFieldName("type")
	if left == nil || ann == nil || left.Kind() != "identifier" {
		return nil, "", nil, false
	}
	field = c.text(left)
	if strings.HasPrefix(field, "_") || field == "model_config" || strings.Contains(c.text(ann), "ClassVar") {
		return nil, "", nil, false
	}
	return assignment, field, ann, true
}

type aliasKind int

const (
	aliasNone aliasKind = iota
	aliasGiven
	aliasUnknown
)

type aliases struct {
	kind  aliasKind
	names []string
}

// settingsField is an annotated field of the body of a settings class.
func (c *ctx) settingsField(st *sitter.Node, cf conf) {
	assignment, field, annotation, ok := c.annotatedField(st)
	if !ok || cf.prefix == nil {
		return
	}
	at := syntax.Line(st)
	value := assignment.ChildByFieldName("right")
	var fieldCall *sitter.Node
	if value != nil && value.Kind() == "call" && c.isFieldCall(value) {
		fieldCall = value
	}
	names := aliases{}
	if call := c.fieldCall(fieldCall, annotation); call != nil {
		names = c.fieldAliases(call)
	}
	var list []string
	switch names.kind {
	case aliasGiven:
		for _, n := range names.names {
			list = append(list, cf.cased(n))
		}
	case aliasUnknown:
		c.unresolved(obligations.Env, at, "settings field alias is not made of string literals")
		return
	default:
		list = []string{cf.cased(*cf.prefix + field)}
	}
	var detail string
	if value != nil && fieldCall == nil {
		detail = "default " + clip(c.text(value))
	} else {
		detail = "settings field " + field
	}
	for _, n := range list {
		c.found(obligations.Env, n, at, "", detail)
	}
	if cf.delimiter.known && cf.delimiter.value != "" {
		for _, n := range list {
			c.nestedNames(annotation, n, cf.delimiter.value, cf, field, at, 0)
		}
	}
}

// nestedNames: `field: Model` with `env_nested_delimiter`: `FIELD__SUB_FIELD` for each field of
// the model, if it is defined in the file; a site otherwise.
func (c *ctx) nestedNames(annotation *sitter.Node, base, delim string, cf conf, field string, at, depth int) {
	sh := c.settingsShape(annotation, 0)
	switch {
	case sh.kind == shapeScalar:
	case sh.kind == shapeOpaque:
		c.unresolved(obligations.Env, at, fmt.Sprintf("settings field %s may be read as nested variables under %s; its type is not defined in this file", field, delim))
	case depth >= settingsNesting:
		c.unresolved(obligations.Env, at, fmt.Sprintf("settings field %s nests models too deep to follow", field))
	default:
		for _, st := range c.body(sh.model) {
			assignment, sub, subAnnotation, ok := c.annotatedField(st)
			if !ok {
				continue
			}
			var call *sitter.Node
			if v := assignment.ChildByFieldName("right"); v != nil && v.Kind() == "call" && c.isFieldCall(v) {
				call = v
			}
			subNames := aliases{}
			if fc := c.fieldCall(call, subAnnotation); fc != nil {
				subNames = c.fieldAliases(fc)
			}
			switch {
			case subNames.kind == aliasGiven && len(subNames.names) == 1:
				sub = subNames.names[0]
			case subNames.kind == aliasNone:
			default:
				c.unresolved(obligations.Env, at, fmt.Sprintf("nested settings field %s.%s has an alias that is not followed", field, sub))
				continue
			}
			name := cf.cased(base + delim + sub)
			path := field + "." + sub
			c.found(obligations.Env, name, at, "", "nested settings field "+path)
			c.nestedNames(subAnnotation, name, delim, cf, path, at, depth+1)
		}
	}
}

type shapeKind int

const (
	// shapeScalar is a single variable.
	shapeScalar shapeKind = iota
	// shapeModel is a model defined in the file: one variable per field, under the delimiter.
	shapeModel
	// shapeOpaque is a model or a dictionary that is not visible: variables that cannot be named.
	shapeOpaque
)

type settingsShape struct {
	kind  shapeKind
	model *sitter.Node
}

var (
	scalarShape = settingsShape{kind: shapeScalar}
	opaqueShape = settingsShape{kind: shapeOpaque}
)

// settingsShape is what the type of a field gives with a nesting delimiter.
func (c *ctx) settingsShape(n *sitter.Node, depth int) settingsShape {
	if depth > 8 {
		return opaqueShape
	}
	switch n.Kind() {
	case "type", "parenthesized_expression":
		cs := syntax.NamedChildren(n)
		if len(cs) == 0 {
			return opaqueShape
		}
		return c.settingsShape(cs[0], depth+1)
	case "identifier":
		return c.namedShape(c.text(n))
	case "attribute", "member_type":
		return c.namedShape(last(c.text(n)))
	case "none":
		return scalarShape
	case "string":
		if name, ok := literalString(n, c.src); ok {
			return c.namedShape(name)
		}
		return opaqueShape
	case "binary_operator", "union_type":
		var parts []settingsShape
		for _, x := range syntax.NamedChildren(n) {
			parts = append(parts, c.settingsShape(x, depth+1))
		}
		return combine(parts)
	case "subscript", "generic_type":
		children := syntax.NamedChildren(n)
		v := n.ChildByFieldName("value")
		if v == nil && len(children) > 0 {
			v = children[0]
		}
		if v == nil {
			return opaqueShape
		}
		var arguments []*sitter.Node
		if n.Kind() == "subscript" {
			arguments = syntax.FieldChildren(n, "subscript")
		} else {
			for _, ch := range children {
				if ch.Kind() == "type_parameter" {
					arguments = append(arguments, syntax.NamedChildren(ch)...)
				}
			}
		}
		switch last(c.text(v)) {
		case "Optional", "Annotated", "Required", "NotRequired", "Final":
			if len(arguments) == 0 {
				return opaqueShape
			}
			return c.settingsShape(arguments[0], depth+1)
		case "Union":
			var parts []settingsShape
			for _, a := range arguments {
				parts = append(parts, c.settingsShape(a, depth+1))
			}
			return combine(parts)
		case "list", "List", "set", "Set", "frozenset", "FrozenSet", "tuple", "Tuple", "Sequence", "Iterable", "Literal":
			return scalarShape
		}
		return opaqueShape
	}
	return opaqueShape
}

func (c *ctx) namedShape(name string) settingsShape {
	if scalars[name] || strings.HasSuffix(name, "Url") || strings.HasSuffix(name, "Dsn") || strings.HasSuffix(name, "Str") {
		return scalarShape
	}
	class, ok := c.classes[name]
	if !ok {
		return opaqueShape
	}
	if bases := class.ChildByFieldName("superclasses"); bases != nil {
		for _, b := range syntax.NamedChildren(bases) {
			if q := c.qualify(b); q != "" && head(q) == "enum" {
				return scalarShape
			}
		}
	}
	for _, s := range c.body(class) {
		if _, _, _, ok := c.annotatedField(s); ok {
			return settingsShape{kind: shapeModel, model: class}
		}
	}
	return opaqueShape
}

func (c *ctx) isFieldCall(call *sitter.Node) bool {
	f := call.ChildByFieldName("function")
	return f != nil && last(c.text(f)) == "Field"
}

// fieldCall is the `Field(...)` of a field: its value, or the one in `Annotated[type, Field(...)]`.
func (c *ctx) fieldCall(value, annotation *sitter.Node) *sitter.Node {
	if value != nil {
		return value
	}
	n := annotation
	if n.Kind() == "type" {
		cs := syntax.NamedChildren(n)
		if len(cs) == 0 {
			return nil
		}
		n = cs[0]
	}
	if n.Kind() != "subscript" && n.Kind() != "generic_type" {
		return nil
	}
	stack := syntax.NamedChildren(n)
	seen := 0
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		seen++
		if seen > 64 {
			break
		}
		if x.Kind() == "call" && c.isFieldCall(x) {
			return x
		}
		if x.Kind() == "type" || x.Kind() == "type_parameter" {
			stack = append(stack, syntax.NamedChildren(x)...)
		}
	}
	return nil
}

// fieldAliases: `Field(alias="X")`, `Field(validation_alias=AliasChoices("A", "B"))`,
// `Field(env="X")` or `Field(env=["A", "B"])` (pydantic 1).
func (c *ctx) fieldAliases(call *sitter.Node) aliases {
	a := readArgs(call, c.src)
	for _, kw := range []string{"validation_alias", "alias", "env"} {
		n := a.keyword(kw)
		if n == nil {
			continue
		}
		if kw == "env" {
			if names, ok := literalStrings(n, c.src); ok {
				return aliases{aliasGiven, names}
			}
		}
		if name, ok := literalString(n, c.src); ok {
			return aliases{aliasGiven, []string{name}}
		}
		if n.Kind() == "call" {
			if f := n.ChildByFieldName("function"); f != nil && last(c.text(f)) == "AliasChoices" {
				ch := readArgs(n, c.src)
				if !ch.splat {
					var names []string
					all := true
					for _, p := range ch.positional {
						s, ok := literalString(p, c.src)
						if !ok {
							all = false
							break
						}
						names = append(names, s)
					}
					if all {
						return aliases{aliasGiven, names}
					}
				}
			}
		}
		return aliases{kind: aliasUnknown}
	}
	if a.splat {
		return aliases{kind: aliasUnknown}
	}
	return aliases{}
}

// combine: a union: a single model with `None` gives the model; only scalars, a scalar.
func combine(parts []settingsShape) settingsShape {
	var model *sitter.Node
	for _, p := range parts {
		switch p.kind {
		case shapeScalar:
		case shapeOpaque:
			return opaqueShape
		default:
			if model != nil {
				return opaqueShape
			}
			model = p.model
		}
	}
	if model == nil {
		return scalarShape
	}
	return settingsShape{kind: shapeModel, model: model}
}

// assignmentOf is the assignment of an expression statement: `x: int = 1`.
func assignmentOf(st *sitter.Node) *sitter.Node {
	if st.Kind() != "expression_statement" {
		return nil
	}
	for _, n := range syntax.NamedChildren(st) {
		if n.Kind() == "assignment" {
			return n
		}
	}
	return nil
}

// isWrite: `os.environ["X"] = ...`, `os.environ["X"] += ...` or `del os.environ["X"]`.
func isWrite(sub *sitter.Node) bool {
	p := sub.Parent()
	if p == nil {
		return false
	}
	switch p.Kind() {
	case "assignment", "augmented_assignment":
		return isField(p, "left", sub)
	case "delete_statement":
		return true
	case "expression_list":
		pp := p.Parent()
		return pp != nil && pp.Kind() == "delete_statement"
	}
	return false
}

// forwarded: the mapping is passed whole to a subprocess: `env=os.environ`,
// `env=os.environ.copy()`, `env={**os.environ, "X": "1"}` or `env=dict(os.environ, X="1")` in a
// call that starts a process. This is not a read; `env=` of another function (a template, a
// library) may be one.
func (c *ctx) forwarded(n *sitter.Node) bool {
	cur := n
	for i := 0; i < 4; i++ {
		p := cur.Parent()
		if p == nil {
			return false
		}
		switch p.Kind() {
		case "keyword_argument":
			if !isField(p, "value", cur) {
				return false
			}
			name := p.ChildByFieldName("name")
			if name == nil || c.text(name) != "env" {
				return false
			}
			list := p.Parent()
			if list == nil {
				return false
			}
			call := list.Parent()
			return call != nil && c.spawns(call)
		case "dictionary_splat", "dictionary":
			cur = p
		case "argument_list":
			call := p.Parent()
			if call == nil || !c.isDictCall(call) {
				return false
			}
			cur = call
		default:
			return false
		}
	}
	return false
}

// spawns: the call starts a process: `subprocess.*`, `asyncio.create_subprocess_*`, `os.exec*` or
// `os.spawn*`, or an asyncio loop (`loop.subprocess_exec`).
func (c *ctx) spawns(call *sitter.Node) bool {
	if call.Kind() != "call" {
		return false
	}
	if _, m, ok := methodCall(call, c.src); ok {
		switch m {
		case "subprocess_exec", "subprocess_shell", "create_subprocess_exec", "create_subprocess_shell":
			return true
		}
	}
	f := call.ChildByFieldName("function")
	if f == nil {
		return false
	}
	q := c.qualify(f)
	if q == "" {
		return false
	}
	switch head(q) {
	case "subprocess":
		return true
	case "asyncio":
		return strings.HasPrefix(last(q), "create_subprocess")
	case "os":
		n := last(q)
		return strings.HasPrefix(n, "exec") || strings.HasPrefix(n, "spawn") || strings.HasPrefix(n, "posix_spawn")
	}
	return false
}

func (c *ctx) isDictCall(call *sitter.Node) bool {
	if call.Kind() != "call" {
		return false
	}
	if _, _, ok := methodCall(call, c.src); ok {
		return false
	}
	f := call.ChildByFieldName("function")
	return f != nil && c.text(f) == "dict"
}

// getenvValue: `os.getenv` passed as a value (`map(os.getenv, names)`): the names read are not
// visible.
func (c *ctx) getenvValue(n *sitter.Node) {
	p := n.Parent()
	called := p != nil && p.Kind() == "call" && isField(p, "function", n)
	if !called {
		c.unresolved(obligations.Env, syntax.Line(n), "os.getenv is passed as a value; the names it reads are not enumerated")
	}
}
