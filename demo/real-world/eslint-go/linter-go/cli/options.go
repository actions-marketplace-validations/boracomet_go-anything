// Ports optionator 0.9.4's parse (lib/index.js) for the option table of
// eslint/lib/options.js (ESLint 10.15.0), with levn for the values.

package cli

import (
	"regexp"
	"strings"

	"eslintgo/jsval"
)

// optionDef is one option of lib/options.js.
type optionDef struct {
	name     string
	typ      string // Boolean, String, Object, [String], Array, Int, path::String, Int|String
	alias    string
	def      string // levn default ("" none)
	hasDef   bool
	enum     []string
	concat   bool // concatRepeatedArrays (all options: the defaults set it true)
	oneValue bool // concatRepeatedArrays [true, {oneValuePerFlag: true}]
}

var optionDefs = []optionDef{
	{name: "config-lookup", typ: "Boolean", def: "true", hasDef: true},
	{name: "config", alias: "c", typ: "path::String"},
	{name: "inspect-config", typ: "Boolean"},
	{name: "ext", typ: "[String]"},
	{name: "global", typ: "[String]"},
	{name: "parser", typ: "String"},
	{name: "parser-options", typ: "Object"},
	{name: "plugin", typ: "[String]"},
	{name: "rule", typ: "Object"},
	{name: "fix", typ: "Boolean", def: "false"},
	{name: "fix-dry-run", typ: "Boolean", def: "false"},
	{name: "fix-type", typ: "Array"},
	{name: "ignore", typ: "Boolean", def: "true", hasDef: true},
	{name: "ignore-pattern", typ: "[String]", oneValue: true},
	{name: "stdin", typ: "Boolean", def: "false", hasDef: true},
	{name: "stdin-filename", typ: "String"},
	{name: "quiet", typ: "Boolean", def: "false", hasDef: true},
	{name: "max-warnings", typ: "Int", def: "-1", hasDef: true},
	{name: "output-file", alias: "o", typ: "path::String"},
	{name: "format", alias: "f", typ: "String", def: "stylish", hasDef: true},
	{name: "color", alias: "no-color", typ: "Boolean"},
	{name: "inline-config", typ: "Boolean", def: "true", hasDef: true},
	{name: "report-unused-disable-directives", typ: "Boolean"},
	{name: "report-unused-disable-directives-severity", typ: "String", enum: []string{"off", "warn", "error", "0", "1", "2"}},
	{name: "report-unused-inline-configs", typ: "String", enum: []string{"off", "warn", "error", "0", "1", "2"}},
	{name: "cache", typ: "Boolean", def: "false", hasDef: true},
	{name: "cache-file", typ: "path::String", def: ".eslintcache", hasDef: true},
	{name: "cache-location", typ: "path::String"},
	{name: "cache-strategy", typ: "String", def: "metadata", hasDef: true, enum: []string{"metadata", "content"}},
	{name: "suppress-all", typ: "Boolean", def: "false", hasDef: true},
	{name: "suppress-rule", typ: "[String]"},
	{name: "suppressions-location", typ: "path::String"},
	{name: "prune-suppressions", typ: "Boolean", def: "false", hasDef: true},
	{name: "pass-on-unpruned-suppressions", typ: "Boolean", def: "false", hasDef: true},
	{name: "init", typ: "Boolean", def: "false", hasDef: true},
	{name: "env-info", typ: "Boolean", def: "false", hasDef: true},
	{name: "error-on-unmatched-pattern", typ: "Boolean", def: "true", hasDef: true},
	{name: "exit-on-fatal-error", typ: "Boolean", def: "false", hasDef: true},
	{name: "warn-ignored", typ: "Boolean", def: "true", hasDef: true},
	{name: "pass-on-no-patterns", typ: "Boolean", def: "false"},
	{name: "debug", typ: "Boolean", def: "false"},
	{name: "help", alias: "h", typ: "Boolean"},
	{name: "version", alias: "v", typ: "Boolean"},
	{name: "print-config", typ: "path::String"},
	{name: "stats", typ: "Boolean", def: "false", hasDef: true},
	{name: "flag", typ: "[String]"},
	{name: "mcp", typ: "Boolean"},
	{name: "concurrency", typ: "Int|String", def: "off", hasDef: true},
}

// parsedOptions are the parsed options by option name (dashed), and the positional ones.
type parsedOptions struct {
	vals       map[string]any
	set        map[string]bool // given on the command line
	positional []string
}

func (p *parsedOptions) get(name string) any {
	if v, ok := p.vals[name]; ok {
		return v
	}
	return jsval.Undefined
}

var optByName = func() map[string]*optionDef {
	m := map[string]*optionDef{}
	for i := range optionDefs {
		o := &optionDefs[i]
		m[o.name] = o
		if o.alias != "" {
			m[o.alias] = o
		}
	}
	return m
}()

// errOptions is an error ESLint prints itself (exit 2): not ported.
type errOptions struct{ msg string }

func (e *errOptions) Error() string { return e.msg }

func levnFor(o *optionDef, value string) (any, error) {
	switch o.typ {
	case "Boolean":
		return jsval.LevnParse("Boolean", value)
	case "String", "path::String":
		return value, nil
	case "Object", "[String]", "Array", "Int":
		return jsval.LevnParse(o.typ, value)
	}
	return nil, &errOptions{"type " + o.typ}
}

var longOpt = regexp.MustCompile(`^(--?)([a-zA-Z][-a-zA-Z0-9]*)(=)?(.*)?$`)

// parseArgs is optionator's parse(input array) with ESLint's options.
func parseArgs(args []string) (*parsedOptions, error) {
	p := &parsedOptions{vals: map[string]any{}, set: map[string]bool{}}
	restPositional := false
	prop := ""
	setValue := func(o *optionDef, value any) error {
		var val any
		if o.typ == "Boolean" {
			val = value
		} else {
			s, _ := value.(string)
			var err error
			if o.oneValue {
				v, e := jsval.LevnParse("String", s)
				val, err = []any{v}, e
			} else {
				val, err = levnFor(o, s)
			}
			if err != nil {
				return &errOptions{"Invalid value for option '" + o.name + "'"}
			}
			if o.enum != nil {
				ok := false
				for _, e := range o.enum {
					if e == val {
						ok = true
					}
				}
				if !ok {
					return &errOptions{"enum"}
				}
			}
		}
		if cur, ok := p.vals[o.name]; ok && !jsval.IsNullish(cur) {
			if ca, isArr := cur.([]any); isArr {
				if va, ok := val.([]any); ok {
					p.vals[o.name] = append(append([]any(nil), ca...), va...)
				} else {
					p.vals[o.name] = append(append([]any(nil), ca...), val)
				}
			} else if co, isObj := cur.(*jsval.Object); isObj {
				if vo, ok := val.(*jsval.Object); ok {
					for _, k := range vo.Keys() {
						co.Set(k, vo.Value(k))
					}
				} else {
					p.vals[o.name] = val
				}
			} else {
				p.vals[o.name] = val
			}
		} else {
			p.vals[o.name] = val
		}
		p.set[o.name] = true
		return nil
	}
	getOption := func(name string) (*optionDef, error) {
		o, ok := optByName[name]
		if !ok {
			return nil, &errOptions{"Invalid option '" + name + "'"}
		}
		return o, nil
	}
	for _, arg := range args {
		if arg == "--" {
			restPositional = true
			continue
		}
		if restPositional {
			p.positional = append(p.positional, arg)
			continue
		}
		if m := longOpt.FindStringSubmatch(arg); m != nil {
			if prop != "" {
				return nil, &errOptions{"Value for '" + prop + "' required."}
			}
			short := len(m[1]) == 1
			argName := m[2]
			usingAssign := m[3] != ""
			val := m[4]
			if short {
				flags := []rune(argName)
				for i, f := range flags {
					o, err := getOption(string(f))
					if err != nil {
						return nil, err
					}
					if i == len(flags)-1 {
						switch {
						case usingAssign:
							var v any = val
							if o.typ == "Boolean" {
								b, err := jsval.LevnParse("Boolean", val)
								if err != nil {
									return nil, &errOptions{"bool"}
								}
								v = b
							}
							if err := setValue(o, v); err != nil {
								return nil, err
							}
						case o.typ == "Boolean":
							if err := setValue(o, true); err != nil {
								return nil, err
							}
						default:
							prop = o.name
						}
					} else if o.typ == "Boolean" {
						if err := setValue(o, true); err != nil {
							return nil, err
						}
					} else {
						return nil, &errOptions{"Can't set argument"}
					}
				}
				continue
			}
			negated := false
			var o *optionDef
			var err error
			if rest, ok := strings.CutPrefix(argName, "no-"); ok {
				negated = true
				o, err = getOption(rest)
			} else {
				o, err = getOption(argName)
			}
			if err != nil {
				return nil, err
			}
			if o.typ == "Boolean" {
				var v any = true
				if usingAssign {
					b, err := jsval.LevnParse("Boolean", val)
					if err != nil {
						return nil, &errOptions{"bool"}
					}
					v = b
				}
				if negated {
					v = !v.(bool)
				}
				if err := setValue(o, v); err != nil {
					return nil, err
				}
			} else {
				if negated {
					return nil, &errOptions{"Only use 'no-' prefix for Boolean options"}
				}
				if usingAssign {
					if err := setValue(o, val); err != nil {
						return nil, err
					}
				} else {
					prop = o.name
				}
			}
			continue
		}
		if regexp.MustCompile(`^-([0-9]+(?:\.[0-9]+)?)$`).MatchString(arg) {
			return nil, &errOptions{"No -NUM option defined."}
		}
		if prop != "" {
			o := optByName[prop]
			if err := setValue(o, arg); err != nil {
				return nil, err
			}
			prop = ""
		} else {
			p.positional = append(p.positional, arg)
		}
	}
	if prop != "" {
		return nil, &errOptions{"Value for '" + prop + "' required."}
	}
	// setDefaults
	for i := range optionDefs {
		o := &optionDefs[i]
		if !o.hasDef {
			continue
		}
		if cur, ok := p.vals[o.name]; ok && !jsval.IsNullish(cur) {
			continue
		}
		var v any
		var err error
		switch o.typ {
		case "Int|String":
			v = o.def // "off"
		default:
			v, err = levnFor(o, o.def)
		}
		if err != nil {
			return nil, err
		}
		p.vals[o.name] = v
	}
	return p, nil
}
