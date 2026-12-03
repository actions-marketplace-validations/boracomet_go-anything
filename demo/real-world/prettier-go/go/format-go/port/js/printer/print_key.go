// Port of Prettier 3.10.1 src/language-js/print/key.js and
// src/language-js/utilities/is-method-signature-with-new-key.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"format_go/port/js/ast"
)

func isTsEnumMember(n *ast.Node) bool { return n.Type == "TSEnumMember" }

func getKeyProperty(n *ast.Node) string {
	if isTsEnumMember(n) {
		return "id"
	}
	return "key"
}

func getKey(n *ast.Node) *ast.Node { return n.N(getKeyProperty(n)) }

func isComputedKey(n *ast.Node) bool { return !isTsEnumMember(n) && n.B("computed") }

var simpleNumberRe = regexp.MustCompile(`^(?:\d+|\d+\.\d+)$`)

// isSimpleNumber matches “simple” numbers like `123` and `2.5` but not `1_000`, `1e+100` or `0b10`.
func isSimpleNumber(s string) bool { return simpleNumberRe.MatchString(s) }

func (p *printer) isTypeScriptParser() bool {
	switch p.o.Parser {
	case "typescript", "babel-ts", "oxc-ts", "yuku-ts":
		return true
	}
	return false
}

// isMethodSignatureWithNewKey: the Flow half never applies to this AST.
func isMethodSignatureWithNewKey(n *ast.Node) bool {
	return n.Type == "TSMethodSignature" && !n.B("computed") && isStringLiteral(n.N("key")) && n.N("key").S("value") == "new"
}

func (p *printer) isKeySafeToQuote(n *ast.Node) bool {
	key := getKey(n)
	if key.Type == "Identifier" {
		return !isMethodSignatureWithNewKey(n)
	}
	if !isNumericLiteral(key) {
		return false
	}
	// Quoting number keys is safe in JS and Flow, but not in TypeScript.
	if p.isTypeScriptParser() {
		return false
	}
	printed := printNumber(getRaw(key))
	// Avoid converting 999999999999999999999 to 1e+21, 0.99999999999999999 to 1 and 1.0 to 1.
	return jsNumberToString(key.F("value")) == printed && isSimpleNumber(printed)
}

func (p *printer) isKeySafeToUnquote(n *ast.Node) bool {
	parser := p.o.Parser
	if parser == "json" || parser == "jsonc" {
		return false
	}
	key := getKey(n)
	if !isStringLiteral(key) {
		return false
	}
	value := key.S("value")
	if s := printString(getRaw(key), p.o.SingleQuote); s[1:len(s)-1] != value {
		return false
	}
	if isMethodSignatureWithNewKey(n) {
		return false
	}

	// Safe to unquote as identifier. With `--strictPropertyInitialization`, TS treats
	// properties with quoted names differently than unquoted ones. (Babel's ClassProperty
	// covers this AST's PropertyDefinition and TSAbstractPropertyDefinition.)
	babelTsClassProperty := parser == "babel-ts" && (n.Type == "PropertyDefinition" || n.Type == "TSAbstractPropertyDefinition")
	if !(babelTsClassProperty ||
		((parser == "typescript" || parser == "oxc-ts" || parser == "yuku-ts") && n.Type == "PropertyDefinition")) &&
		isEs5IdentifierName(value) {
		return true
	}

	// Safe to unquote as number (JavaScript parsers only).
	switch parser {
	case "babel", "acorn", "oxc", "yuku", "espree", "meriyah", "__babel_estree":
		if n.Type != "ImportAttribute" && isSimpleNumber(value) {
			f, err := strconv.ParseFloat(value, 64)
			if err == nil && jsNumberToString(f) == value {
				return true
			}
		}
	}
	return false
}

func (p *printer) hasSiblingsRequireQuoted() bool {
	for _, s := range p.path.Siblings() {
		if s == nil || isComputedKey(s) {
			continue
		}
		if isStringLiteral(getKey(s)) && !p.isKeySafeToUnquote(s) {
			return true
		}
	}
	return false
}

func (p *printer) shouldQuoteKey() bool {
	return (p.o.Parser == "json" || p.o.Parser == "jsonc" ||
		(p.o.QuoteProps == "consistent" && p.hasSiblingsRequireQuoted())) &&
		p.isKeySafeToQuote(p.path.Node())
}

func (p *printer) shouldUnquoteKey() bool {
	qp := p.o.QuoteProps
	return (qp == "as-needed" || qp == "" ||
		(qp == "consistent" && !p.hasSiblingsRequireQuoted())) &&
		p.isKeySafeToUnquote(p.path.Node())
}

// printKey prints the key of a property, method, class member, TS signature or enum member.
func (p *printer) printKey() D {
	n := p.path.Node()
	property := getKeyProperty(n)

	if isComputedKey(n) {
		return []D{"[", p.print(property), "]"}
	}

	if p.shouldQuoteKey() {
		key := getKey(n)
		// a -> "a", 1 -> "1", 1.5 -> "1.5"
		var s string
		if key.Type == "Identifier" {
			s = key.S("name")
		} else {
			s = jsNumberToString(key.F("value"))
		}
		// JSON.stringify of an identifier name or a number string needs no escapes.
		printed := printString(`"`+s+`"`, p.o.SingleQuote)
		return p.path.Call(func() any { return p.printComments(printed) }, property).(D)
	}

	if p.shouldUnquoteKey() {
		value := getKey(n).S("value")
		// 'a' -> a, '1' -> 1, '1.5' -> 1.5
		printed := value
		if value != "" && value[0] >= '0' && value[0] <= '9' {
			printed = printNumber(value)
		}
		return p.path.Call(func() any { return p.printComments(printed) }, property).(D)
	}

	return p.print(property)
}

// jsNumberToString is ECMAScript Number::toString(x) (String(x)).
func jsNumberToString(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case x == 0:
		return "0"
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	case x < 0:
		return "-" + jsNumberToString(-x)
	}
	e := strconv.FormatFloat(x, 'e', -1, 64) // d.ddde±XX
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	ex, _ := strconv.Atoi(exp)
	k, n := len(digits), ex+1
	switch {
	case k <= n && n <= 21:
		return digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return "0." + strings.Repeat("0", -n) + digits
	}
	sign := "+"
	if n-1 < 0 {
		sign = "-"
	}
	abs := n - 1
	if abs < 0 {
		abs = -abs
	}
	if k == 1 {
		return digits + "e" + sign + strconv.Itoa(abs)
	}
	return digits[:1] + "." + digits[1:] + "e" + sign + strconv.Itoa(abs)
}
