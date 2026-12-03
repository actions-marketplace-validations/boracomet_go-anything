// Ports eslint/lib/rules/yoda.js (ESLint 10.15.0).

package stylerules

import (
	"math"
	"math/big"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/source"
)

func init() {
	rules.Register("yoda", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `["never", {"exceptRange": false, "onlyEquality": false}]`,
			Docs: rule.Docs{
				Description: `Require or disallow "Yoda" conditions`,
				URL:         "https://eslint.org/docs/latest/rules/yoda",
			},
			Schema: `[
				{"enum": ["always", "never"]},
				{"type": "object", "properties": {
					"exceptRange": {"type": "boolean"},
					"onlyEquality": {"type": "boolean"}
				}, "additionalProperties": false}
			]`,
			Fixable: "code",
			Messages: map[string]string{
				"expected": "Expected literal to be on the {{expectedSide}} side of {{operator}}.",
			},
		},
		Create: yodaCreate,
	})
}

func yodaIsComparisonOperator(op string) bool {
	switch op {
	case "==", "===", "!=", "!==", "<", ">", "<=", ">=":
		return true
	}
	return false
}

func yodaIsEqualityOperator(op string) bool { return op == "==" || op == "===" }

func yodaIsRangeTestOperator(op string) bool { return op == "<" || op == "<=" }

func yodaIsNegativeNumericLiteral(node *ast.Node) bool {
	return node.Type == "UnaryExpression" && node.Operator == "-" && node.Prefix && isNumericLiteral(node.Argument)
}

func yodaLooksLikeLiteral(node *ast.Node) bool {
	return yodaIsNegativeNumericLiteral(node) || isStaticTemplateLiteral(node)
}

// yodaValue is a normalized literal's value: kind is "string", "number", "boolean", "null",
// "bigint", or "other" (a RegExp: not compared here).
type yodaValue struct {
	kind string
	str  string
	num  float64
	big  *big.Int
}

func yodaBigint(node *ast.Node) *big.Int {
	n, ok := new(big.Int).SetString(node.Bigint, 0)
	if !ok {
		rule.Bail("BigInt literal %q", node.Bigint)
	}
	return n
}

// getNormalizedLiteral returns the literal's value; ok is false for null (not a literal).
func yodaGetNormalizedLiteral(node *ast.Node) (yodaValue, bool) {
	if node.Type == "Literal" {
		switch node.LitKind {
		case ast.LitString:
			return yodaValue{kind: "string", str: node.Str}, true
		case ast.LitNumber:
			return yodaValue{kind: "number", num: node.Num}, true
		case ast.LitBool:
			n := 0.0
			if node.Bool {
				n = 1
			}
			return yodaValue{kind: "boolean", num: n}, true
		case ast.LitNull:
			return yodaValue{kind: "null"}, true
		case ast.LitRegExp:
			if node.RegexValueNull {
				return yodaValue{kind: "null"}, true
			}
		case ast.LitBigInt:
			return yodaValue{kind: "bigint", big: yodaBigint(node)}, true
		}
		return yodaValue{kind: "other"}, true
	}
	if yodaIsNegativeNumericLiteral(node) {
		if node.Argument.LitKind == ast.LitBigInt {
			return yodaValue{kind: "bigint", big: new(big.Int).Neg(yodaBigint(node.Argument))}, true
		}
		return yodaValue{kind: "number", num: -node.Argument.Num}, true
	}
	if isStaticTemplateLiteral(node) {
		q := node.Quasis[0]
		if q.CookedNull {
			return yodaValue{kind: "null"}, true
		}
		return yodaValue{kind: "string", str: q.Cooked}, true
	}
	return yodaValue{}, false
}

// yodaLessEq is `a <= b` (IsLessThan(b, a) is not true).
func yodaLessEq(a, b yodaValue) bool {
	if a.kind == "other" || b.kind == "other" {
		rule.Bail("yoda: comparing RegExp literals")
	}
	if a.kind == "string" && b.kind == "string" {
		ua, ub := ast.UTF16(a.str), ast.UTF16(b.str)
		for i := 0; i < len(ua) && i < len(ub); i++ {
			if ua[i] != ub[i] {
				return ua[i] < ub[i]
			}
		}
		return len(ua) <= len(ub)
	}
	if a.kind == "bigint" || b.kind == "bigint" {
		c, ok := yodaCompareBigint(a, b)
		return ok && c <= 0
	}
	toNum := func(v yodaValue) float64 {
		switch v.kind {
		case "string":
			return jsval.StringToNumber(v.str)
		case "null":
			return 0
		}
		return v.num
	}
	x, y := toNum(a), toNum(b)
	if math.IsNaN(x) || math.IsNaN(y) {
		return false
	}
	return x <= y
}

var yodaOperatorFlipMap = map[string]string{
	"===": "===", "!==": "!==", "==": "==", "!=": "!=",
	"<": ">", ">": "<", "<=": ">=", ">=": "<=",
}

func yodaStartsFunctionOrClass(sc *source.SourceCode, token *ast.Token, node *ast.Node) bool {
	if token.Type == "Keyword" && (token.Value == "function" || token.Value == "class") {
		return true
	}
	nextToken := sc.GetTokenAfter(token)
	return (token.Type == "Identifier" || token.Type == "Keyword") &&
		token.Value == "async" &&
		nextToken != nil &&
		nextToken.Range[1] <= node.Range[1] &&
		nextToken.Type == "Keyword" &&
		nextToken.Value == "function"
}

func yodaCanContinueExpression(token *ast.Token) bool {
	return token.Type == "Template" || token.Type == "RegularExpression" ||
		(token.Type == "Punctuator" && (token.Value == "(" || token.Value == "[" || token.Value == "+" || token.Value == "-"))
}

func yodaContinuesPostfixUpdate(token, tokenBefore *ast.Token) bool {
	return tokenBefore != nil && tokenBefore.Type == "Punctuator" &&
		(tokenBefore.Value == "++" || tokenBefore.Value == "--") &&
		(token.Type == "RegularExpression" || (token.Type == "Punctuator" && (token.Value == "+" || token.Value == "-")))
}

func yodaCreate(ctx *rule.Context) rule.Listeners {
	when := ctx.Option(0)
	opts, _ := ctx.Option(1).(*jsval.Object)
	exceptRange := jsval.Truthy(opts.Value("exceptRange"))
	onlyEquality := jsval.Truthy(opts.Value("onlyEquality"))
	always := when == "always"
	sourceCode := ctx.SourceCode

	isRangeTest := func(node *ast.Node) bool {
		if node.Type != "LogicalExpression" {
			return false
		}
		left, right := node.Left, node.Right
		if left.Type != "BinaryExpression" || right.Type != "BinaryExpression" ||
			!yodaIsRangeTestOperator(left.Operator) || !yodaIsRangeTestOperator(right.Operator) {
			return false
		}
		compare := func(l, r *ast.Node) bool {
			leftLiteral, okL := yodaGetNormalizedLiteral(l)
			rightLiteral, okR := yodaGetNormalizedLiteral(r)
			if !okL && !okR {
				return false
			}
			if !okR || !okL {
				return true
			}
			return yodaLessEq(leftLiteral, rightLiteral)
		}
		isBetweenTest := func() bool {
			if node.Operator == "&&" && isSameReference(left.Right, right.Left) {
				return compare(left.Left, right.Right)
			}
			return false
		}
		isOutsideTest := func() bool {
			if node.Operator == "||" && isSameReference(left.Left, right.Right) {
				return compare(left.Right, right.Left)
			}
			return false
		}
		return (isBetweenTest() || isOutsideTest()) && isParenthesised(sourceCode, node)
	}

	getFlippedString := func(node *ast.Node) string {
		operatorToken := sourceCode.GetFirstTokenBetween(node.Left, node.Right,
			source.Filter(func(t *ast.Token) bool { return t.Value == node.Operator }))
		lastLeftToken := sourceCode.GetTokenBefore(operatorToken)
		firstRightToken := sourceCode.GetTokenAfter(operatorToken)

		leftText := sourceCode.Slice(node.Range[0], lastLeftToken.Range[1])
		textBeforeOperator := sourceCode.Slice(lastLeftToken.Range[1], operatorToken.Range[0])
		textAfterOperator := sourceCode.Slice(operatorToken.Range[1], firstRightToken.Range[0])
		rightText := sourceCode.Slice(firstRightToken.Range[0], node.Range[1])

		tokenBefore := sourceCode.GetTokenBefore(node)
		tokenAfter := sourceCode.GetTokenAfter(node)
		prefix, suffix := "", ""
		if tokenBefore != nil && tokenBefore.Range[1] == node.Range[0] && !canTokensBeAdjacent(tokenBefore, firstRightToken) {
			prefix = " "
		}
		if tokenAfter != nil && node.Range[1] == tokenAfter.Range[0] && !canTokensBeAdjacent(lastLeftToken, tokenAfter) {
			suffix = " "
		}

		flippedText := rightText + textBeforeOperator + yodaOperatorFlipMap[operatorToken.Value] + textAfterOperator + leftText
		isStart := isStartOfExpressionStatement(node)
		needsParens := ((isStart || (tokenBefore != nil && isKeywordToken(tokenBefore) && tokenBefore.Value == "default")) &&
			yodaStartsFunctionOrClass(sourceCode, firstRightToken, node)) ||
			((isStart || (tokenBefore != nil && isArrowToken(tokenBefore))) && isOpeningBraceToken(firstRightToken))
		if needsParens {
			flippedText = "(" + flippedText + ")"
		}
		if prefix == "" && isStart && (needsParens || yodaCanContinueExpression(firstRightToken)) &&
			(needsPrecedingSemicolon(sourceCode, node) || yodaContinuesPostfixUpdate(firstRightToken, tokenBefore)) {
			prefix = ";"
		}
		return prefix + flippedText + suffix
	}

	return rule.Listeners{
		"BinaryExpression": func(node *ast.Node) {
			expectedLiteral, expectedNonLiteral := node.Right, node.Left
			if always {
				expectedLiteral, expectedNonLiteral = node.Left, node.Right
			}
			if (expectedNonLiteral.Type == "Literal" || yodaLooksLikeLiteral(expectedNonLiteral)) &&
				!(expectedLiteral.Type == "Literal" || yodaLooksLikeLiteral(expectedLiteral)) &&
				!(!yodaIsEqualityOperator(node.Operator) && onlyEquality) &&
				yodaIsComparisonOperator(node.Operator) &&
				!(exceptRange && isRangeTest(node.Parent)) {
				side := "right"
				if always {
					side = "left"
				}
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: "expected",
					Data:      rule.D("operator", node.Operator, "expectedSide", side),
					Fix: func(f *rule.Fixer) []rule.Fix {
						return rule.One(f.ReplaceText(node, getFlippedString(node)))
					},
				})
			}
		},
	}
}

// yodaToBigComparable turns a value into an exact rational for comparing with a BigInt (the
// abstract relational comparison): ok is false where the comparison is undefined (NaN, a
// string StringToBigInt rejects). inf is -1 or 1 for an infinite number.
func yodaToBigComparable(v yodaValue) (r *big.Rat, inf int, ok bool) {
	switch v.kind {
	case "bigint":
		return new(big.Rat).SetInt(v.big), 0, true
	case "string":
		n, ok := yodaStringToBigInt(v.str)
		if !ok {
			return nil, 0, false
		}
		return new(big.Rat).SetInt(n), 0, true
	case "null":
		return new(big.Rat), 0, true
	}
	if math.IsNaN(v.num) {
		return nil, 0, false
	}
	if math.IsInf(v.num, 1) {
		return nil, 1, true
	}
	if math.IsInf(v.num, -1) {
		return nil, -1, true
	}
	return new(big.Rat).SetFloat64(v.num), 0, true
}

// yodaCompareBigint compares a and b when one of them is a BigInt.
func yodaCompareBigint(a, b yodaValue) (int, bool) {
	if a.kind == "string" && b.kind == "string" {
		rule.Bail("yoda: unexpected string comparison")
	}
	ra, ia, okA := yodaToBigComparable(a)
	rb, ib, okB := yodaToBigComparable(b)
	if !okA || !okB {
		return 0, false
	}
	if ia != 0 || ib != 0 {
		switch {
		case ia == ib:
			return 0, true
		case ia < ib:
			return -1, true
		}
		return 1, true
	}
	return ra.Cmp(rb), true
}

// yodaStringToBigInt is StringToBigInt.
func yodaStringToBigInt(s string) (*big.Int, bool) {
	s = jsval.Trim(s)
	if s == "" {
		return new(big.Int), true
	}
	base := 10
	digits := s
	if len(s) > 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			base, digits = 16, s[2:]
		case 'o', 'O':
			base, digits = 8, s[2:]
		case 'b', 'B':
			base, digits = 2, s[2:]
		}
	}
	neg := false
	if base == 10 && (strings.HasPrefix(digits, "+") || strings.HasPrefix(digits, "-")) {
		neg = digits[0] == '-'
		digits = digits[1:]
	}
	if digits == "" {
		return nil, false
	}
	for _, c := range digits {
		ok := false
		switch base {
		case 2:
			ok = c == '0' || c == '1'
		case 8:
			ok = c >= '0' && c <= '7'
		case 10:
			ok = c >= '0' && c <= '9'
		case 16:
			ok = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		}
		if !ok {
			return nil, false
		}
	}
	n, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return nil, false
	}
	if neg {
		n.Neg(n)
	}
	return n, true
}
