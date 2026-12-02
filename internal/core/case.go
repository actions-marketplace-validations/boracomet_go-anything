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

// Value is the case as a JSON object, members in the order `record` writes them, which is
// rust-anything's: fn, args, kwargs, ok, error, error_type, post, args_after, kwargs_after,
// stdout, then members this version does not know.
func (c Case) Value() jsonv.Value {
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
