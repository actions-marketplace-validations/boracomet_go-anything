// Package port is the Go port of `src/parse-where.ts` of json-server (MIT, see
// LICENSE-json-server next to this module): a query string such as
// `views:gt=100&title:contains=json` becomes a where object, `{"views":{"gt":100},...}`.
//
// The original leans on three things JavaScript gives it, each ported in its own file:
// `new URLSearchParams(query)` as Node parses it (query.go), `Number(string)` (number.go) and
// dot-prop 10.1.0's `setProperty` (dotprop.go).
package port

import (
	"math"
	"slices"
	"strings"

	"parse_where_go/goany"
)

// operators is `WHERE_OPERATORS` of src/where-operators.ts.
var operators = []string{"lt", "lte", "gt", "gte", "eq", "ne", "in", "contains", "startsWith", "endsWith"}

// ParseWhere is the port of `parseWhere` (src/parse-where.ts:58).
func ParseWhere(query string) (goany.Value, error) {
	out := newObject()
	for _, kv := range searchParams(query) {
		path, op, ok := splitKey(kv[0])
		if !ok {
			continue
		}
		var value *node
		if op == "in" {
			value = &node{kind: arrayNode}
			for _, part := range strings.Split(kv[1], ",") {
				value.items = append(value.items, coerceValue(jsTrim(part)))
			}
		} else {
			value = coerceValue(kv[1])
		}
		if err := setProperty(out, path+"."+op, value); err != nil {
			return goany.Value{}, err
		}
	}
	return out.value(), nil
}

// splitKey is `splitKey`: the path and the operator; ok is false for an unknown operator after
// a colon, which drops the parameter.
func splitKey(key string) (path, op string, ok bool) {
	if colon := strings.LastIndexByte(key, ':'); colon >= 0 {
		path, op = key[:colon], key[colon+1:]
		if op == "" {
			return key, "eq", true
		}
		return path, op, slices.Contains(operators, op)
	}
	// Compatibility with v0.17's `_lt`: /^(.*)_([a-z]+)$/. Only the last `_` can match, since
	// [a-z] holds no `_`, and `.` does not match a line terminator.
	if u := strings.LastIndexByte(key, '_'); u >= 0 {
		path, op = key[:u], key[u+1:]
		lower := op != "" && strings.Trim(op, "abcdefghijklmnopqrstuvwxyz") == ""
		if lower && path != "" && !strings.ContainsAny(path, "\n\r  ") && slices.Contains(operators, op) {
			return path, op, true
		}
	}
	return key, "eq", true
}

// coerceValue is `coerceValue`: true, false, null, a finite number, or the string itself.
func coerceValue(value string) *node {
	switch value {
	case "true":
		return &node{kind: primNode, prim: goany.Bool(true)}
	case "false":
		return &node{kind: primNode, prim: goany.Bool(false)}
	case "null":
		return &node{kind: primNode, prim: goany.Null()}
	}
	if jsTrim(value) != "" {
		if n := stringToNumber(value); !math.IsNaN(n) && !math.IsInf(n, 0) {
			return &node{kind: primNode, prim: goany.Float(n)}
		}
	}
	return &node{kind: primNode, prim: goany.Str(value)}
}
