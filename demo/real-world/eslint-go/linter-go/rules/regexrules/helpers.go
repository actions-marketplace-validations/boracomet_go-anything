// Private copies of helpers from eslint/lib/rules/utils/ast-utils.js (isDirective,
// isStaticTemplateLiteral, getVariableByName, LINEBREAKS) and lib/rules/utils/unicode/*.js
// (ESLint 10.15.0), kept here until package astutils has them; plus UTF-16 string helpers.

package regexrules

import (
	"strings"
	"unicode"

	"eslintgo/ast"
	"eslintgo/scope"
)

// isDirective is astUtils.isDirective.
func isDirective(node *ast.Node) bool {
	return node != nil && node.Type == "ExpressionStatement" && node.HasDirective
}

// isStaticTemplateLiteral is astUtils.isStaticTemplateLiteral.
func isStaticTemplateLiteral(node *ast.Node) bool {
	return node.Type == "TemplateLiteral" && len(node.Expressions) == 0
}

// getVariableByName is astUtils.getVariableByName.
func getVariableByName(initScope *scope.Scope, name string) *scope.Variable {
	for s := initScope; s != nil; s = s.Upper {
		if v := s.Set[name]; v != nil {
			return v
		}
	}
	return nil
}

// isStringLiteral is `node.type === "Literal" && typeof node.value === "string"`.
func isStringLiteral(node *ast.Node) bool {
	return node != nil && node.Type == "Literal" && node.LitKind == ast.LitString
}

// isCombiningCharacter is utils/unicode/is-combining-character.js: /^\p{M}$/u on the code
// point. Go's tables (Unicode 17.0.0 in the Go used) match Node.js 26's \p{M} (Unicode 17.0)
// code point for code point.
func isCombiningCharacter(codePoint int) bool {
	if codePoint >= 0xD800 && codePoint <= 0xDFFF {
		return false
	}
	return unicode.Is(unicode.M, rune(codePoint))
}

// isEmojiModifier is utils/unicode/is-emoji-modifier.js.
func isEmojiModifier(code int) bool { return code >= 0x1f3fb && code <= 0x1f3ff }

// isRegionalIndicatorSymbol is utils/unicode/is-regional-indicator-symbol.js.
func isRegionalIndicatorSymbol(code int) bool { return code >= 0x1f1e6 && code <= 0x1f1ff }

// isSurrogatePair is utils/unicode/is-surrogate-pair.js.
func isSurrogatePair(lead, tail int) bool {
	return lead >= 0xd800 && lead < 0xdc00 && tail >= 0xdc00 && tail < 0xe000
}

// fromCodePoint is String.fromCodePoint(cp) as UTF-16 code units.
func fromCodePoint(cp int) []uint16 {
	if cp >= 0x10000 {
		cp -= 0x10000
		return []uint16{uint16(0xD800 + (cp >> 10)), uint16(0xDC00 + (cp & 0x3FF))}
	}
	return []uint16{uint16(cp)}
}

func unitsEqual(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// unitsString turns UTF-16 code units back into a Go (WTF-8) string.
func unitsString(u []uint16) string { return string(ast.WTF8(nil, u)) }

// containsFlag is flags.includes(f) for a one-letter ASCII flag.
func containsFlag(flags string, f byte) bool { return strings.IndexByte(flags, f) >= 0 }
