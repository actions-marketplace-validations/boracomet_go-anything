// Ports eslint/lib/rules/eqeqeq.js (ESLint 10.15.0).

package rules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/source"
)

func init() {
	Register("eqeqeq", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			HasSuggestions: true,
			Docs: rule.Docs{
				Description: "Require the use of `===` and `!==`",
				URL:         "https://eslint.org/docs/latest/rules/eqeqeq",
			},
			Schema: `{"anyOf": [
				{"type": "array", "items": [
					{"enum": ["always"]},
					{"type": "object", "properties": {"null": {"enum": ["always", "never", "ignore"]}}, "additionalProperties": false}
				], "additionalItems": false},
				{"type": "array", "items": [{"enum": ["smart", "allow-null"]}], "additionalItems": false}
			]}`,
			DefaultOptions: `["always"]`,
			Fixable:        "code",
			Messages: map[string]string{
				"unexpected":      "Expected '{{expectedOperator}}' and instead saw '{{actualOperator}}'.",
				"replaceOperator": "Use '{{expectedOperator}}' instead of '{{actualOperator}}'.",
			},
		},
		Create: eqeqeqCreate,
	})
}

func eqeqeqCreate(ctx *rule.Context) rule.Listeners {
	config := ctx.Option(0)
	options, _ := ctx.Option(1).(*jsval.Object)
	sourceCode := ctx.SourceCode

	nullOption := "ignore"
	if config == "always" {
		nullOption = "always"
		if v := options.Value("null"); jsval.Truthy(v) {
			nullOption = jsval.ToString(v)
		}
	}
	enforceRuleForNull := nullOption == "always"
	enforceInverseRuleForNull := nullOption == "never"

	isTypeOf := func(node *ast.Node) bool {
		return node.Type == "UnaryExpression" && node.Operator == "typeof"
	}
	isTypeOfBinary := func(node *ast.Node) bool { return isTypeOf(node.Left) || isTypeOf(node.Right) }
	getLiteralType := func(node *ast.Node) string {
		if node.Type == "Literal" {
			return literalTypeOf(node)
		}
		if isStaticTemplateLiteral(node) {
			return "string"
		}
		return ""
	}
	areLiteralsAndSameType := func(node *ast.Node) bool {
		leftType := getLiteralType(node.Left)
		return leftType != "" && leftType == getLiteralType(node.Right)
	}
	isNullCheck := func(node *ast.Node) bool { return isNullLiteral(node.Right) || isNullLiteral(node.Left) }

	report := func(node *ast.Node, expectedOperator string) {
		operatorToken := sourceCode.GetFirstTokenBetween(node.Left, node.Right, source.Filter(func(t *ast.Token) bool { return t.Value == node.Operator }))
		loc := operatorToken.Loc
		d := rule.Descriptor{
			Node:      node,
			Loc:       &loc,
			MessageID: "unexpected",
			Data:      rule.D("expectedOperator", expectedOperator, "actualOperator", node.Operator),
		}
		if isTypeOfBinary(node) || areLiteralsAndSameType(node) {
			d.Fix = func(f *rule.Fixer) []rule.Fix {
				return rule.One(f.ReplaceText(operatorToken, expectedOperator))
			}
		} else {
			d.Suggest = []rule.Suggestion{{
				MessageID: "replaceOperator",
				Data:      rule.D("expectedOperator", expectedOperator, "actualOperator", node.Operator),
				Fix: func(f *rule.Fixer) []rule.Fix {
					return rule.One(f.ReplaceText(operatorToken, expectedOperator))
				},
			}}
		}
		ctx.Report(d)
	}

	return rule.Listeners{
		"BinaryExpression": func(node *ast.Node) {
			isNull := isNullCheck(node)
			if node.Operator != "==" && node.Operator != "!=" {
				if enforceInverseRuleForNull && isNull && (node.Operator == "===" || node.Operator == "!==") {
					report(node, node.Operator[:len(node.Operator)-1])
				}
				return
			}
			if config == "smart" && (isTypeOfBinary(node) || areLiteralsAndSameType(node) || isNull) {
				return
			}
			if !enforceRuleForNull && isNull {
				return
			}
			report(node, node.Operator+"=")
		},
	}
}
