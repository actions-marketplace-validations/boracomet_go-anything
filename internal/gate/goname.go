package gate

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// GoName is the name of an export in the port's Go: snake_case, kebab-case and camelCase all
// become exported PascalCase (`to_snake` and `toSnake` are `ToSnake`). It is the rule `bridge`
// writes the stubs of `port/port.go` by and `api` looks for them by.
func GoName(name string) string {
	var b strings.Builder
	upper := true
	for _, r := range name {
		switch {
		case r == '_' || r == '-' || r == ' ' || r == '.' || r == '$':
			upper = true
		case upper:
			b.WriteRune(unicode.ToUpper(r))
			upper = false
		default:
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "X"
	}
	if r, _ := utf8.DecodeRuneInString(out); !unicode.IsLetter(r) {
		return "X" + out
	}
	return out
}
