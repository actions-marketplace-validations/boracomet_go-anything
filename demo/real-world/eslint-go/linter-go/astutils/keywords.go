// Ports eslint/lib/rules/utils/keywords.js (ESLint 10.15.0): the shared list of ES3 keywords.

package astutils

// Keywords is keywords.js' list, in its order.
var Keywords = []string{
	"abstract", "boolean", "break", "byte", "case", "catch", "char", "class", "const", "continue",
	"debugger", "default", "delete", "do", "double", "else", "enum", "export", "extends", "false",
	"final", "finally", "float", "for", "function", "goto", "if", "implements", "import", "in",
	"instanceof", "int", "interface", "long", "native", "new", "null", "package", "private",
	"protected", "public", "return", "short", "static", "super", "switch", "synchronized", "this",
	"throw", "throws", "transient", "true", "try", "typeof", "var", "void", "volatile", "while",
	"with",
}

// IsKeyword is keywords.includes(name).
func IsKeyword(name string) bool {
	for _, k := range Keywords {
		if k == name {
			return true
		}
	}
	return false
}
