// Package port is the Go port of `src/where-operators.ts` of json-server (MIT, see
// LICENSE-json-server next to this module).
package port

import "slices"

// WhereOperators is `WHERE_OPERATORS`, in the order `matchesWhere` checks them.
var WhereOperators = []string{"lt", "lte", "gt", "gte", "eq", "ne", "in", "contains", "startsWith", "endsWith"}

// IsWhereOperator is the port of `isWhereOperator` (src/where-operators.ts:16): an exact,
// case-sensitive match, as `Array.prototype.includes` compares strings.
func IsWhereOperator(value string) (bool, error) {
	return slices.Contains(WhereOperators, value), nil
}
