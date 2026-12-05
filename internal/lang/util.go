package lang

import (
	"regexp"
	"sort"
)

func sortStrings(s []string) { sort.Strings(s) }

// spaceBeforeParen is a name followed by blanks and an opening parenthesis.
var spaceBeforeParen = regexp.MustCompile(`([\p{L}\p{N}_$])[ \t]+\(`)

// JoinCallParens is code with the blanks between a name and its opening parenthesis removed:
// `time ()` is the call `time()`, so a list that spells calls with `(` finds it. Line breaks stay,
// so a line-by-line scan keeps its line numbers.
func JoinCallParens(code string) string { return spaceBeforeParen.ReplaceAllString(code, "$1(") }
