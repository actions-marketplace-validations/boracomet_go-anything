// Ports eslint/lib/rules/no-dupe-else-if.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-dupe-else-if", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow duplicate conditions in if-else-if chains",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-dupe-else-if",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unexpected": "This branch can never execute. Its condition is a duplicate or covered by previous conditions in the if-else-if chain.",
			},
		},
		Create: noDupeElseIfCreate,
	})
}

// splitByLogicalOperator is splitByLogicalOperator(operator, node).
func splitByLogicalOperator(operator string, node *ast.Node) []*ast.Node {
	if node.Type == "LogicalExpression" && node.Operator == operator {
		return append(splitByLogicalOperator(operator, node.Left), splitByLogicalOperator(operator, node.Right)...)
	}
	return []*ast.Node{node}
}

func splitByOr(node *ast.Node) []*ast.Node  { return splitByLogicalOperator("||", node) }
func splitByAnd(node *ast.Node) []*ast.Node { return splitByLogicalOperator("&&", node) }

func noDupeElseIfCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode

	var equal func(a, b *ast.Node) bool
	equal = func(a, b *ast.Node) bool {
		if a.Type != b.Type {
			return false
		}
		if a.Type == "LogicalExpression" && (a.Operator == "||" || a.Operator == "&&") && a.Operator == b.Operator {
			return (equal(a.Left, b.Left) && equal(a.Right, b.Right)) ||
				(equal(a.Left, b.Right) && equal(a.Right, b.Left))
		}
		return equalTokens(a, b, sourceCode)
	}
	// isSubset is isSubsetByComparator(equal, arrA, arrB).
	isSubset := func(arrA, arrB []*ast.Node) bool {
		for _, a := range arrA {
			found := false
			for _, b := range arrB {
				if equal(a, b) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	mapSplitByAnd := func(nodes []*ast.Node) [][]*ast.Node {
		out := make([][]*ast.Node, len(nodes))
		for i, n := range nodes {
			out[i] = splitByAnd(n)
		}
		return out
	}

	return rule.Listeners{
		"IfStatement": func(node *ast.Node) {
			test := node.Test
			conditionsToCheck := []*ast.Node{test}
			if test.Type == "LogicalExpression" && test.Operator == "&&" {
				conditionsToCheck = append([]*ast.Node{test}, splitByAnd(test)...)
			}
			current := node
			listToCheck := make([][][]*ast.Node, len(conditionsToCheck))
			for i, c := range conditionsToCheck {
				listToCheck[i] = mapSplitByAnd(splitByOr(c))
			}
			for current.Parent != nil && current.Parent.Type == "IfStatement" && current.Parent.Alternate == current {
				current = current.Parent
				currentOrOperands := mapSplitByAnd(splitByOr(current.Test))
				for i, orOperands := range listToCheck {
					var kept [][]*ast.Node
					for _, orOperand := range orOperands {
						covered := false
						for _, currentOrOperand := range currentOrOperands {
							if isSubset(currentOrOperand, orOperand) {
								covered = true
								break
							}
						}
						if !covered {
							kept = append(kept, orOperand)
						}
					}
					listToCheck[i] = kept
				}
				empty := false
				for _, orOperands := range listToCheck {
					if len(orOperands) == 0 {
						empty = true
						break
					}
				}
				if empty {
					ctx.Report(rule.Descriptor{Node: test, MessageID: "unexpected"})
					break
				}
			}
		},
	}
}
