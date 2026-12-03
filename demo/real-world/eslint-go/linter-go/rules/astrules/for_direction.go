// Ports eslint/lib/rules/for-direction.js (ESLint 10.15.0).

package astrules

import (
	"math"

	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("for-direction", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Enforce `for` loop update clause moving the counter in the right direction",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/for-direction",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"incorrectDirection": "The update clause in this loop moves the variable in the wrong direction.",
			},
		},
		Create: forDirectionCreate,
	})
}

func forDirectionCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	report := func(node *ast.Node) {
		ctx.Report(rule.Descriptor{
			Loc: &ast.SourceLocation{
				Start: node.Loc.Start,
				End:   sourceCode.GetTokenBefore(node.Body).Loc.End,
			},
			MessageID: "incorrectDirection",
		})
	}

	getRightDirection := func(update *ast.Node, dir int) int {
		staticValue, err := eslintutils.GetStaticValue(update.Right, sourceCode.GetScope(update))
		if err != nil {
			rule.Bail("for-direction: %v", err)
		}
		if staticValue != nil {
			var n float64
			switch v := staticValue.Value.(type) {
			case *eslintutils.BigInt:
				n = float64(v.V.Sign())
			case bool:
				if v {
					n = 1
				}
			case float64:
				n = v
			default:
				return 0
			}
			sign := 0
			if n > 0 {
				sign = 1
			} else if n < 0 {
				sign = -1
			} else if math.IsNaN(n) {
				sign = 0
			}
			return dir * sign
		}
		return 0
	}

	getUpdateDirection := func(update *ast.Node, counter string) int {
		if update.Argument.Type == "Identifier" && update.Argument.Name == counter {
			if update.Operator == "++" {
				return 1
			}
			if update.Operator == "--" {
				return -1
			}
		}
		return 0
	}

	getAssignmentDirection := func(update *ast.Node, counter string) int {
		// update.left.name: undefined for a pattern or member expression.
		if update.Left.Type == "Identifier" && update.Left.Name == counter {
			if update.Operator == "+=" {
				return getRightDirection(update, 1)
			}
			if update.Operator == "-=" {
				return getRightDirection(update, -1)
			}
		}
		return 0
	}

	var getModifyingExpressions func(node *ast.Node, counter string) []*ast.Node
	getModifyingExpressions = func(node *ast.Node, counter string) []*ast.Node {
		if node.Type == "SequenceExpression" {
			var out []*ast.Node
			for _, e := range node.Expressions {
				out = append(out, getModifyingExpressions(e, counter)...)
			}
			return out
		}
		if node.Type == "UpdateExpression" && node.Argument.Type == "Identifier" && node.Argument.Name == counter {
			return []*ast.Node{node}
		}
		if node.Type == "AssignmentExpression" && node.Left.Type == "Identifier" && node.Left.Name == counter {
			return []*ast.Node{node}
		}
		return nil
	}

	getDirectionFromExpression := func(expr *ast.Node, counter string) int {
		if expr.Type == "UpdateExpression" {
			return getUpdateDirection(expr, counter)
		}
		if expr.Type == "AssignmentExpression" {
			return getAssignmentDirection(expr, counter)
		}
		return 0
	}

	return rule.Listeners{
		"ForStatement": func(node *ast.Node) {
			if node.Test != nil && node.Test.Type == "BinaryExpression" && node.Update != nil {
				for _, counterPosition := range []string{"left", "right"} {
					side := node.Test.Left
					if counterPosition == "right" {
						side = node.Test.Right
					}
					if side.Type != "Identifier" {
						continue
					}
					counter := side.Name
					operator := node.Test.Operator
					update := node.Update
					var wrongDirection int
					if operator == "<" || operator == "<=" {
						wrongDirection = 1
						if counterPosition == "left" {
							wrongDirection = -1
						}
					} else if operator == ">" || operator == ">=" {
						wrongDirection = -1
						if counterPosition == "left" {
							wrongDirection = 1
						}
					} else {
						return
					}
					mutatingExpressions := getModifyingExpressions(update, counter)
					if len(mutatingExpressions) == 1 && getDirectionFromExpression(mutatingExpressions[0], counter) == wrongDirection {
						report(node)
					}
				}
			}
		},
	}
}
