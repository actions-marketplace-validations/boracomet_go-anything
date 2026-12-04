// Ports eslint/lib/rules/no-self-assign.js (ESLint 10.15.0).

package astrules

import (
	"strings"
	"unicode/utf8"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-self-assign", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"props": true}]`,
			Docs: rule.Docs{
				Description: "Disallow assignments where both sides are exactly the same",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-self-assign",
			},
			Schema:   `[{"type": "object", "properties": {"props": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{"selfAssignment": "'{{name}}' is assigned to itself."},
		},
		Create: noSelfAssignCreate,
	})
}

// eachSelfAssignment is eachSelfAssignment(left, right, props, report).
func eachSelfAssignment(left, right *ast.Node, props bool, report func(*ast.Node)) {
	switch {
	case left == nil || right == nil:
	case left.Type == "Identifier" && right.Type == "Identifier" && left.Name == right.Name:
		report(right)
	case left.Type == "ArrayPattern" && right.Type == "ArrayExpression":
		end := min(len(left.Elements), len(right.Elements))
		for i := 0; i < end; i++ {
			leftElement := left.Elements[i]
			rightElement := right.Elements[i]
			if leftElement != nil && leftElement.Type == "RestElement" && i < len(right.Elements)-1 {
				break
			}
			eachSelfAssignment(leftElement, rightElement, props, report)
			if rightElement != nil && rightElement.Type == "SpreadElement" {
				break
			}
		}
	case left.Type == "RestElement" && right.Type == "SpreadElement":
		eachSelfAssignment(left.Argument, right.Argument, props, report)
	case left.Type == "ObjectPattern" && right.Type == "ObjectExpression" && len(right.Properties) >= 1:
		startJ := 0
		for i := len(right.Properties) - 1; i >= 0; i-- {
			propType := right.Properties[i].Type
			if propType == "SpreadElement" || propType == "ExperimentalSpreadProperty" {
				startJ = i + 1
				break
			}
		}
		for i := 0; i < len(left.Properties); i++ {
			for j := startJ; j < len(right.Properties); j++ {
				eachSelfAssignment(left.Properties[i], right.Properties[j], props, report)
			}
		}
	case left.Type == "Property" && right.Type == "Property" && right.Kind == "init" && !right.Method:
		leftName, ok := getStaticPropertyName(left)
		if ok {
			rightName, okR := getStaticPropertyName(right)
			if okR && leftName == rightName {
				eachSelfAssignment(left.Value, right.Value, props, report)
			}
		}
	case props && skipChainExpression(left).Type == "MemberExpression" &&
		skipChainExpression(right).Type == "MemberExpression" && isSameReference(left, right, false):
		report(right)
	}
}

func noSelfAssignCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	props := jsval.Truthy(opts.Value("props"))

	report := func(node *ast.Node) {
		name := removeJSSpaces(sourceCode.GetText(node))
		ctx.Report(rule.Descriptor{Node: node, MessageID: "selfAssignment", Data: rule.D("name", name)})
	}

	return rule.Listeners{
		"AssignmentExpression": func(node *ast.Node) {
			switch node.Operator {
			case "=", "&&=", "||=", "??=":
				eachSelfAssignment(node.Left, node.Right, props, report)
			}
		},
	}
}

// removeJSSpaces is s.replace(/\s+/gu, ""), keeping bytes that are not UTF-8 (WTF-8
// surrogates) as they are.
func removeJSSpaces(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !(r != utf8.RuneError || size > 1) || !jsval.IsJSSpace(r) {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}
