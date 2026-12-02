package core

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// Case is one line of cases.jsonl: a call the original answered, and what it answered.
//
// The line format is rust-anything's, field for field, so a recording reads the same in both:
//
//	{"fn":"slugify","args":["a..b"],"kwargs":{"max_length":42},"ok":"a-b","post":true}
//	{"fn":"chunk","args":[[1,2],-1],"error":"ValueError: size must be positive","post":true}
//
// Values JSON cannot express travel as markers: {"$undefined":true}, {"$num":"NaN"},
// {"$num":"Infinity"}, {"$num":"-Infinity"}, {"$num":"-0"}, {"$utf16":[...]} for a string with a
// lone surrogate. docs/wire.md lists them all.
//
// A class scenario is a line of its own: construct, then call methods in turn, with what each
// step answered (the constructor's step is `{"ok": true}` when it did not throw):
//
//	{"class":"Stack","ctor":[2],"calls":[{"args":["a"],"method":"push"}],"results":[{"ok":true},{"ok":1}]}
//
// Such a line has Class, Ctor, Calls and Results set, and no Fn, OK or Error.
type Case struct {
	Fn     string
	Args   []jsonv.Value
	Kwargs *jsonv.Value // nil when the line has none; Python and Ruby keyword arguments

	// Exactly one of OK and Error is set.
	OK    *jsonv.Value // what the call returned
	Error *string      // "Class: message" of what it threw (TS/JS: the message alone)
	// ErrorType is the class of what a TS/JS call threw (`error_type`); TS/JS recordings keep the
	// message alone in Error, as rust-anything's do.
	ErrorType *string

	// What the call did besides returning. Only meaningful when Post is true.
	ArgsAfter   *jsonv.Value // the arguments after the call, when they changed
	KwargsAfter *jsonv.Value
	Stdout      *string // what it wrote to standard output
	Post        bool    // the line was recorded with post-call state

	// Class names the class of a scenario line; "" for a function's line.
	Class string
	Ctor  []jsonv.Value // the constructor's arguments
	// Calls are the method calls after the constructor, each {"args": [..], "method": name}.
	Calls []jsonv.Value
	// Results are what each step answered, the constructor first: {"ok": ..} or {"error": ..}
	// (TS/JS with "error_type").
	Results []jsonv.Value

	// Extra holds members this version does not know, in order, so rewriting a recording made
	// by a newer version loses nothing.
	Extra []jsonv.Member
}

// ErrorClass is the class of a thrown error: ErrorType when the line has one, else the text
// before the first ": ".
func (c Case) ErrorClass() string {
	if c.Error == nil {
		return ""
	}
	if c.ErrorType != nil {
		return *c.ErrorType
	}
	class, _, _ := strings.Cut(*c.Error, ": ")
	return class
}

// ParseCase reads one line of cases.jsonl.
func ParseCase(line []byte) (Case, error) {
	v, err := jsonv.Parse(line)
	if err != nil {
		return Case{}, err
	}
	if v.Kind() != jsonv.Object {
		return Case{}, fmt.Errorf("a case is a JSON object, got %s", v.Kind())
	}
	if _, ok := v.Get("class"); ok {
		return parseScenario(v)
	}
	var c Case
	var hasFn bool
	for _, m := range v.Members() {
		val := m.Value
		switch m.Key {
		case "fn":
			if val.Kind() != jsonv.String {
				return Case{}, fmt.Errorf(`"fn" is a string, got %s`, val.Kind())
			}
			c.Fn, hasFn = val.Str(), true
		case "args":
			if val.Kind() != jsonv.Array {
				return Case{}, fmt.Errorf(`"args" is an array, got %s`, val.Kind())
			}
			c.Args = val.Items()
		case "kwargs":
			c.Kwargs = &val
		case "ok":
			c.OK = &val
		case "error":
			if val.Kind() != jsonv.String {
				return Case{}, fmt.Errorf(`"error" is a string, got %s`, val.Kind())
			}
			s := val.Str()
			c.Error = &s
		case "error_type":
			if val.Kind() != jsonv.String {
				return Case{}, fmt.Errorf(`"error_type" is a string, got %s`, val.Kind())
			}
			s := val.Str()
			c.ErrorType = &s
		case "args_after":
			c.ArgsAfter = &val
		case "kwargs_after":
			c.KwargsAfter = &val
		case "stdout":
			s := val.Str()
			c.Stdout = &s
		case "post":
			c.Post = val.Bool()
		default:
			c.Extra = append(c.Extra, m)
		}
	}
	if !hasFn {
		return Case{}, fmt.Errorf(`a case needs "fn"`)
	}
	if (c.OK == nil) == (c.Error == nil) {
		return Case{}, fmt.Errorf(`a case holds exactly one of "ok" and "error"`)
	}
	return c, nil
}

// parseScenario reads a class scenario line.
func parseScenario(v jsonv.Value) (Case, error) {
	var c Case
	seen := map[string]bool{}
	for _, m := range v.Members() {
		val := m.Value
		switch m.Key {
		case "class":
			if val.Kind() != jsonv.String || val.Str() == "" {
				return Case{}, fmt.Errorf(`"class" is the name of a class`)
			}
			c.Class = val.Str()
		case "ctor", "calls", "results":
			if val.Kind() != jsonv.Array {
				return Case{}, fmt.Errorf(`%q is an array, got %s`, m.Key, val.Kind())
			}
			items := val.Items()
			if items == nil {
				items = []jsonv.Value{}
			}
			switch m.Key {
			case "ctor":
				c.Ctor = items
			case "calls":
				c.Calls = items
			default:
				c.Results = items
			}
		default:
			c.Extra = append(c.Extra, m)
			continue
		}
		seen[m.Key] = true
	}
	for _, k := range []string{"ctor", "calls", "results"} {
		if !seen[k] {
			return Case{}, fmt.Errorf(`a class scenario needs %q`, k)
		}
	}
	for i, call := range c.Calls {
		name, _ := call.Get("method")
		args, ok := call.Get("args")
		if call.Kind() != jsonv.Object || name.Kind() != jsonv.String || name.Str() == "" || !ok || args.Kind() != jsonv.Array {
			return Case{}, fmt.Errorf(`"calls"[%d] is {"method": name, "args": [..]}`, i)
		}
	}
	if len(c.Results) == 0 || len(c.Results) > len(c.Calls)+1 {
		return Case{}, fmt.Errorf(`"results" has one step for the constructor and one per call that ran: %d for %d calls`, len(c.Results), len(c.Calls))
	}
	for i, r := range c.Results {
		_, ok := r.Get("ok")
		_, failed := r.Get("error")
		if r.Kind() != jsonv.Object || ok == failed {
			return Case{}, fmt.Errorf(`"results"[%d] holds exactly one of "ok" and "error"`, i)
		}
	}
	return c, nil
}

// IsScenario reports a class scenario line.
func (c Case) IsScenario() bool { return c.Class != "" }

// Name is what the case calls: its function, or its class.
func (c Case) Name() string {
	if c.Class != "" {
		return c.Class
	}
	return c.Fn
}

// Value is the case as a JSON object, members in the order `record` writes them, which is
// rust-anything's: fn, args, kwargs, ok, error, error_type, post, args_after, kwargs_after,
// stdout, then members this version does not know. A class scenario is class, ctor, calls,
// results.
func (c Case) Value() jsonv.Value {
	if c.Class != "" {
		nonNil := func(v []jsonv.Value) []jsonv.Value {
			if v == nil {
				return []jsonv.Value{}
			}
			return v
		}
		members := []jsonv.Member{
			{Key: "class", Value: jsonv.StringValue(c.Class)},
			{Key: "ctor", Value: jsonv.ArrayValue(nonNil(c.Ctor)...)},
			{Key: "calls", Value: jsonv.ArrayValue(nonNil(c.Calls)...)},
			{Key: "results", Value: jsonv.ArrayValue(nonNil(c.Results)...)},
		}
		return jsonv.ObjectValue(append(members, c.Extra...)...)
	}
	args := c.Args
	if args == nil {
		args = []jsonv.Value{}
	}
	members := []jsonv.Member{
		{Key: "fn", Value: jsonv.StringValue(c.Fn)},
		{Key: "args", Value: jsonv.ArrayValue(args...)},
	}
	add := func(key string, v *jsonv.Value) {
		if v != nil {
			members = append(members, jsonv.Member{Key: key, Value: *v})
		}
	}
	add("kwargs", c.Kwargs)
	add("ok", c.OK)
	if c.Error != nil {
		members = append(members, jsonv.Member{Key: "error", Value: jsonv.StringValue(*c.Error)})
	}
	if c.ErrorType != nil {
		members = append(members, jsonv.Member{Key: "error_type", Value: jsonv.StringValue(*c.ErrorType)})
	}
	if c.Post {
		members = append(members, jsonv.Member{Key: "post", Value: jsonv.BoolValue(true)})
	}
	add("args_after", c.ArgsAfter)
	add("kwargs_after", c.KwargsAfter)
	if c.Stdout != nil {
		members = append(members, jsonv.Member{Key: "stdout", Value: jsonv.StringValue(*c.Stdout)})
	}
	members = append(members, c.Extra...)
	return jsonv.ObjectValue(members...)
}

// Line is the case as it is written to cases.jsonl, without the newline.
func (c Case) Line() []byte { return c.Value().Append(nil) }

// ReadCases loads a port module's recording. A missing file is an error: nothing was recorded.
func ReadCases(moduleDir string) ([]Case, error) {
	path := filepath.Join(moduleDir, CasesFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no %s in %s (run `%s record` first): %w", CasesFile, moduleDir, Name, err)
	}
	var cases []Case
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<30)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		c, err := ParseCase(line)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		cases = append(cases, c)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cases, nil
}
