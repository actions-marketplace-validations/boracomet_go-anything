// Ports eslint/lib/rules/no-param-reassign.js (ESLint 10.15.0).

package globalrules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

// noParamReassignStopNode is stopNodePattern
// (/(?:Statement|Declaration|Function(?:Expression)?|Program)$/u).
func noParamReassignStopNode(t string) bool {
	return strings.HasSuffix(t, "Statement") || strings.HasSuffix(t, "Declaration") ||
		strings.HasSuffix(t, "Function") || strings.HasSuffix(t, "FunctionExpression") ||
		strings.HasSuffix(t, "Program")
}

func init() {
	rules.Register("no-param-reassign", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow reassigning function parameters",
				URL:         "https://eslint.org/docs/latest/rules/no-param-reassign",
			},
			Schema: `[{
				"oneOf": [
					{
						"type": "object",
						"properties": {"props": {"enum": [false]}},
						"additionalProperties": false
					},
					{
						"type": "object",
						"properties": {
							"props": {"enum": [true]},
							"ignorePropertyModificationsFor": {"type": "array", "items": {"type": "string"}, "uniqueItems": true},
							"ignorePropertyModificationsForRegex": {"type": "array", "items": {"type": "string"}, "uniqueItems": true}
						},
						"additionalProperties": false
					}
				]
			}]`,
			Messages: map[string]string{
				"assignmentToFunctionParam":     "Assignment to function parameter '{{name}}'.",
				"assignmentToFunctionParamProp": "Assignment to property of function parameter '{{name}}'.",
			},
		},
		Create: noParamReassignCreate,
	})
}

// stringList reads an option that the schema makes an array of strings (`value || []`).
func stringList(v any) []string {
	if !jsval.Truthy(v) {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		rule.Bail("option is not an array of strings")
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			rule.Bail("option is not an array of strings")
		}
		out = append(out, s)
	}
	return out
}

func noParamReassignCreate(ctx *rule.Context) rule.Listeners {
	opt, _ := ctx.Option(0).(*jsval.Object)
	props := opt != nil && jsval.Truthy(opt.Value("props"))
	ignoredPropertyAssignmentsFor := stringList(opt.Value("ignorePropertyModificationsFor"))
	ignoredPropertyAssignmentsForRegex := stringList(opt.Value("ignorePropertyModificationsForRegex"))
	sourceCode := ctx.SourceCode

	isModifyingProp := func(reference *scope.Reference) bool {
		node := reference.Identifier
		parent := node.Parent
		for parent != nil && (!noParamReassignStopNode(parent.Type) ||
			parent.Type == "ForInStatement" || parent.Type == "ForOfStatement") {
			switch parent.Type {
			case "AssignmentExpression":
				return parent.Left == node
			case "UpdateExpression":
				return true
			case "UnaryExpression":
				if parent.Operator == "delete" {
					return true
				}
			case "ForInStatement", "ForOfStatement":
				return parent.Left == node
			case "CallExpression":
				if parent.Callee != node {
					return false
				}
			case "MemberExpression":
				if parent.Property == node {
					return false
				}
			case "Property":
				if parent.Key == node {
					return false
				}
			case "ConditionalExpression":
				if parent.Test == node {
					return false
				}
			}
			node = parent
			parent = node.Parent
		}
		return false
	}

	isIgnoredPropertyAssignment := func(identifierName string) bool {
		for _, s := range ignoredPropertyAssignmentsFor {
			if s == identifierName {
				return true
			}
		}
		for _, ignored := range ignoredPropertyAssignmentsForRegex {
			if compileRegExpU(ignored).test(identifierName) {
				return true
			}
		}
		return false
	}

	checkReference := func(reference *scope.Reference, index int, references []*scope.Reference) {
		identifier := reference.Identifier
		if identifier != nil && !reference.Init && (index == 0 || references[index-1].Identifier != identifier) {
			if reference.IsWrite() {
				ctx.Report(rule.Descriptor{
					Node:      identifier,
					MessageID: "assignmentToFunctionParam",
					Data:      rule.D("name", identifier.Name),
				})
			} else if props && isModifyingProp(reference) && !isIgnoredPropertyAssignment(identifier.Name) {
				ctx.Report(rule.Descriptor{
					Node:      identifier,
					MessageID: "assignmentToFunctionParamProp",
					Data:      rule.D("name", identifier.Name),
				})
			}
		}
	}

	checkVariable := func(variable *scope.Variable) {
		if variable.Defs[0].Type == "Parameter" {
			for i, r := range variable.References {
				checkReference(r, i, variable.References)
			}
		}
	}

	checkForFunction := func(node *ast.Node) {
		for _, v := range sourceCode.GetDeclaredVariables(node) {
			checkVariable(v)
		}
	}

	return rule.Listeners{
		"FunctionDeclaration:exit":     checkForFunction,
		"FunctionExpression:exit":      checkForFunction,
		"ArrowFunctionExpression:exit": checkForFunction,
	}
}
