package ts

import "strings"

// PackageName is the package part of a bare import specifier: `@scope/name/sub` becomes
// `@scope/name`.
func PackageName(specifier string) string {
	parts := strings.SplitN(specifier, "/", 3)
	first := parts[0]
	if strings.HasPrefix(first, "@") {
		if len(parts) > 1 {
			return specifier[:len(first)+1+len(parts[1])]
		}
		return specifier
	}
	return first
}
