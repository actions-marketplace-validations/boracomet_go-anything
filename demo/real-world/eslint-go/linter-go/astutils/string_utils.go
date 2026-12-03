// Ports eslint/lib/rules/utils/string-utils.js (ESLint 10.15.0).

package astutils

import "unicode"

// ContainsLetter is containsLetter: the string has a character of the Unicode category L
// (/\p{L}/u). Go's Unicode tables (unicode.Version) may be older or newer than V8's ICU for
// letters added in recent Unicode versions.
func ContainsLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
