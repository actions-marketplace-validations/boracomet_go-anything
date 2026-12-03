// Ports eslint/lib/rules/utils/regular-expressions.js (ESLint 10.15.0).

package regexrules

import "eslintgo/regexpp"

// regexppLatestEcmaVersion is REGEXPP_LATEST_ECMA_VERSION.
const regexppLatestEcmaVersion = 2025

// isValidWithUnicodeFlag checks if the given regular expression pattern would be valid with
// the `u` flag (flag "u") or the `v` flag (flag "v").
func isValidWithUnicodeFlag(ecmaVersion int, pattern string, flag string) bool {
	if flag == "u" && ecmaVersion <= 5 {
		return false
	}
	if flag == "v" && ecmaVersion <= 2023 {
		return false
	}
	validator := regexpp.NewValidator(regexpp.Options{
		EcmaVersion: min(ecmaVersion, regexppLatestEcmaVersion),
	}, nil)
	flags := regexpp.PatternFlags{UnicodeSets: true}
	if flag == "u" {
		flags = regexpp.PatternFlags{Unicode: true}
	}
	return validator.ValidatePattern(pattern, 0, -1, flags) == nil
}
