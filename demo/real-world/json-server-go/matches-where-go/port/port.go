// Package port is the Go port of `src/matches-where.ts` of json-server (MIT, see
// LICENSE-json-server next to this module): whether an item matches a where object, with
// JavaScript's rules for `Object.entries`, `obj[key]`, `<`, `<=`, `===`, `String()` and
// `toLowerCase()` (js.go).
package port

import (
	"errors"
	"slices"

	"matches_where_go/goany"
)

// operators is `WHERE_OPERATORS` of src/where-operators.ts, in the order they are checked.
var operators = []string{"lt", "lte", "gt", "gte", "eq", "ne", "in", "contains", "startsWith", "endsWith"}

// MatchesWhere is the port of `matchesWhere` (src/matches-where.ts:24). Both arguments are the
// JS values the caller passed, which need not be objects.
func MatchesWhere(obj goany.Value, where goany.Value) (bool, error) {
	return matches(fromValue(obj), fromValue(where))
}

func matches(obj, where jsv) (bool, error) {
	entries, err := where.entries()
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		key, value := e.key, e.value
		if key == "or" {
			if value.kind != arrayKind || len(value.v.Items()) == 0 {
				return false, nil
			}
			matched := false
			for _, item := range value.v.Items() {
				sub := fromValue(item)
				if !sub.isObject() {
					continue
				}
				ok, err := matches(obj, sub)
				if err != nil {
					return false, err
				}
				if ok {
					matched = true
					break
				}
			}
			if !matched {
				return false, nil
			}
			continue
		}
		field, err := obj.get(key)
		if err != nil {
			return false, err
		}
		if !value.isObject() {
			return false, nil
		}
		var known []string
		for _, op := range operators {
			if value.has(op) {
				known = append(known, op)
			}
		}
		if len(known) == 0 {
			if field.isObject() {
				if ok, err := matches(field, value); err != nil || !ok {
					return false, err
				}
			}
			continue
		}
		if field.kind == undefKind || !test(field, value, known) {
			return false, nil
		}
	}
	return true, nil
}

// test runs the operators a where value names on a defined field, in the original's order.
func test(field, value jsv, known []string) bool {
	op := func(name string) jsv {
		v, ok := value.v.Get(name)
		if !ok {
			return jsv{}
		}
		return fromValue(v)
	}
	has := func(name string) bool { return slices.Contains(known, name) }
	if has("lt") && !(lessThan(field, op("lt")) == isTrue) {
		return false
	}
	if has("lte") && !(lessThan(op("lte"), field) == isFalse) {
		return false
	}
	if has("gt") && !(lessThan(op("gt"), field) == isTrue) {
		return false
	}
	if has("gte") && !(lessThan(field, op("gte")) == isFalse) {
		return false
	}
	if has("eq") && !strictEqual(field, op("eq")) {
		return false
	}
	if has("ne") && strictEqual(field, op("ne")) {
		return false
	}
	if has("in") {
		in := op("in")
		values := []jsv{in}
		if in.kind == arrayKind {
			values = values[:0]
			for _, item := range in.v.Items() {
				values = append(values, fromValue(item))
			}
		}
		if !slices.ContainsFunc(values, func(v jsv) bool { return strictEqual(field, v) }) {
			return false
		}
	}
	for _, name := range []string{"contains", "startsWith", "endsWith"} {
		if !has(name) {
			continue
		}
		if field.kind != stringKind {
			return false
		}
		text, needle := toLowerCase(field.s), toLowerCase(op(name).toString())
		var ok bool
		switch name {
		case "contains":
			ok = indexUnits(text, needle) >= 0
		case "startsWith":
			ok = len(needle) <= len(text) && slices.Equal(text[:len(needle)], needle)
		default:
			ok = len(needle) <= len(text) && slices.Equal(text[len(text)-len(needle):], needle)
		}
		if !ok {
			return false
		}
	}
	return true
}

var errNullish = errors.New("TypeError: Cannot convert undefined or null to object")
