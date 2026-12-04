package conduit

import (
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/web"
)

// Rule is one line of a form request's rules(): a dotted key, `*` for every element.
type Rule struct {
	Key   string
	Rules []string
}

// Invalid is a failed validation: the messages of each attribute, in the order Laravel found them.
type Invalid struct {
	keys []string
	msgs map[string][]string
}

func (e *Invalid) add(key, msg string) {
	if e.msgs == nil {
		e.msgs = map[string][]string{}
	}
	if _, ok := e.msgs[key]; !ok {
		e.keys = append(e.keys, key)
	}
	e.msgs[key] = append(e.msgs[key], msg)
}

// Response is Laravel's 422 for a ValidationException: the first message with how many more,
// and every message by attribute.
func (e *Invalid) Response() *web.Response {
	total := 0
	for _, k := range e.keys {
		total += len(e.msgs[k])
	}
	first := e.msgs[e.keys[0]][0]
	if more := total - 1; more == 1 {
		first += " (and 1 more error)"
	} else if more > 1 {
		first += fmt.Sprintf(" (and %d more errors)", more)
	}
	var b strings.Builder
	b.WriteString(`{"message":` + string(PHPJSON(first)) + `,"errors":{`)
	for i, k := range e.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(string(PHPJSON(k)) + ":" + string(PHPJSON(e.msgs[k])))
	}
	b.WriteString("}}")
	return answer(http.StatusUnprocessableEntity, "application/json", []byte(b.String()))
}

// Fail is a ValidationException::withMessages for one attribute.
func Fail(key, message string) *web.Response {
	e := &Invalid{}
	e.add(key, message)
	return e.Response()
}

// Validate checks data against rules as Laravel's validator does for the rules the original
// uses (required, sometimes, nullable, string, int, array, email, max, min, between); nil when it
// passes.
func Validate(data map[string]any, rules []Rule) *Invalid {
	e := &Invalid{}
	for _, rule := range rules {
		for _, key := range expand(data, rule.Key) {
			validateAttribute(e, data, key, rule.Rules)
		}
	}
	if len(e.keys) == 0 {
		return nil
	}
	return e
}

// expand turns `a.list.*` into the keys the data has.
func expand(data map[string]any, key string) []string {
	i := strings.Index(key, ".*")
	if i < 0 {
		return []string{key}
	}
	parent, rest := key[:i], key[i+2:]
	v, ok := Get(data, parent)
	if !ok {
		return nil
	}
	var out []string
	switch x := v.(type) {
	case []any:
		for n := range x {
			out = append(out, expand(data, fmt.Sprintf("%s.%d%s", parent, n, rest))...)
		}
	case map[string]any:
		for k := range x {
			out = append(out, expand(data, parent+"."+k+rest)...)
		}
	}
	return out
}

func has(rules []string, name string) bool {
	for _, r := range rules {
		if r == name || strings.HasPrefix(r, name+":") {
			return true
		}
	}
	return false
}

func validateAttribute(e *Invalid, data map[string]any, key string, rules []string) {
	v, present := Get(data, key)
	if has(rules, "sometimes") && !present {
		return
	}
	numeric := has(rules, "int") || has(rules, "integer") || has(rules, "numeric")
	for _, rule := range rules {
		name, param, _ := strings.Cut(rule, ":")
		switch name {
		case "sometimes", "nullable", "bail":
			continue
		}
		implicit := name == "required"
		if !present && !implicit {
			continue
		}
		if v == nil && has(rules, "nullable") && !implicit {
			continue
		}
		attr := display(key)
		kind := "string"
		switch {
		case numeric:
			kind = "numeric"
		case isArray(v):
			kind = "array"
		}
		var msg string
		switch name {
		case "required":
			if filled(v) {
				continue
			}
			msg = "The " + attr + " field is required."
		case "string":
			if _, ok := v.(string); ok {
				continue
			}
			msg = "The " + attr + " field must be a string."
		case "int", "integer":
			if isInt(v) {
				continue
			}
			msg = "The " + attr + " field must be an integer."
		case "array":
			if isArray(v) {
				continue
			}
			msg = "The " + attr + " field must be an array."
		case "email":
			if isEmail(v) {
				continue
			}
			msg = "The " + attr + " field must be a valid email address."
		case "max", "min", "between":
			lo, hi := math.Inf(-1), math.Inf(1)
			bounds := strings.Split(param, ",")
			n0, _ := strconv.ParseFloat(bounds[0], 64)
			switch name {
			case "max":
				hi = n0
			case "min":
				lo = n0
			default:
				lo = n0
				hi, _ = strconv.ParseFloat(bounds[len(bounds)-1], 64)
			}
			size := sizeOf(v, numeric)
			if size >= lo && size <= hi {
				continue
			}
			msg = sizeMessage(name, kind, attr, bounds)
		default:
			panic("conduit: no rule " + name)
		}
		e.add(key, msg)
		if implicit {
			return
		}
	}
}

func sizeMessage(rule, kind, attr string, bounds []string) string {
	unit := map[string]string{"string": " characters", "array": " items", "numeric": ""}[kind]
	switch rule {
	case "max":
		if kind == "array" {
			return "The " + attr + " field must not have more than " + bounds[0] + " items."
		}
		return "The " + attr + " field must not be greater than " + bounds[0] + unit + "."
	case "min":
		if kind == "array" {
			return "The " + attr + " field must have at least " + bounds[0] + " items."
		}
		return "The " + attr + " field must be at least " + bounds[0] + unit + "."
	}
	if kind == "array" {
		return "The " + attr + " field must have between " + bounds[0] + " and " + bounds[1] + " items."
	}
	return "The " + attr + " field must be between " + bounds[0] + " and " + bounds[1] + unit + "."
}

// display is Laravel's displayable attribute: snake case with spaces (tagList: tag list).
func display(key string) string {
	var b strings.Builder
	runes := []rune(key)
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) && !unicode.IsSpace(runes[i-1]) {
			b.WriteRune('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.ReplaceAll(b.String(), "_", " ")
}

func filled(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func isArray(v any) bool {
	switch v.(type) {
	case []any, map[string]any:
		return true
	}
	return false
}

var intText = regexp.MustCompile(`^[+-]?(?:0|[1-9][0-9]*)$`)

// isInt is FILTER_VALIDATE_INT.
func isInt(v any) bool {
	switch x := v.(type) {
	case float64:
		return x == math.Trunc(x) && math.Abs(x) < 1<<63
	case string:
		if !intText.MatchString(x) {
			return false
		}
		_, err := strconv.ParseInt(x, 10, 64)
		return err == nil
	}
	return false
}

// isEmail approximates egulias' RFC check for the addresses the recorded cases send.
func isEmail(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && a.Name == ""
}

// sizeOf is Laravel's getSize: the number for a numeric attribute, the count of an array, else
// the length in characters.
func sizeOf(v any, numeric bool) float64 {
	switch x := v.(type) {
	case float64:
		if numeric {
			return x
		}
	case string:
		if numeric {
			if f, err := strconv.ParseFloat(x, 64); err == nil {
				return f
			}
		}
		return float64(utf8.RuneCountInString(x))
	case []any:
		return float64(len(x))
	case map[string]any:
		return float64(len(x))
	}
	return float64(utf8.RuneCountInString(fmt.Sprint(v)))
}
