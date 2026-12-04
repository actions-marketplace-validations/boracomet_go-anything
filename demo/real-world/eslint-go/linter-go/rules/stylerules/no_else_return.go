// Ports eslint/lib/rules/no-else-return.js (ESLint 10.15.0), with utils/fix-tracker.js.

package stylerules

import (
	"regexp"
	"slices"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
)

func init() {
	rules.Register("no-else-return", &rule.Rule{
		Meta: rule.Meta{
			Type:           "suggestion",
			DefaultOptions: `[{"allowElseIf": true}]`,
			Docs: rule.Docs{
				Description: "Disallow `else` blocks after `return` statements in `if` statements",
				URL:         "https://eslint.org/docs/latest/rules/no-else-return",
			},
			Schema: `[{"type": "object", "properties": {
				"allowElseIf": {"type": "boolean"}
			}, "additionalProperties": false}]`,
			Fixable: "code",
			Messages: map[string]string{
				"unexpected": "Unnecessary 'else' after 'return'.",
			},
		},
		Create: noElseReturnCreate,
	})
}

// noElseReturnUnsafeStart is /^[([/+`-]/u.
var noElseReturnUnsafeStart = regexp.MustCompile("^[(\\[/+`-]")

func noElseReturnCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	allowElseIf := jsval.Truthy(opts.Value("allowElseIf"))
	sourceCode := ctx.SourceCode

	isSafeToDeclare := func(names []string, sc *scope.Scope) bool {
		if len(names) == 0 {
			return true
		}
		functionScope := sc.VariableScope
		for _, v := range sc.Variables {
			if len(v.Defs) > 0 && slices.Contains(names, v.Name) {
				return false
			}
		}
		if sc != functionScope && sc.Upper.Type == "catch" {
			for _, v := range sc.Upper.Variables {
				if slices.Contains(names, v.Name) {
					return false
				}
			}
		}
		for _, v := range sc.Variables {
			if len(v.Defs) == 0 && len(v.References) > 0 && slices.Contains(names, v.Name) {
				return false
			}
		}
		for _, t := range sc.Through {
			if slices.Contains(names, t.Identifier.Name) {
				return false
			}
		}
		if sc != functionScope {
			scopeNodeRange := sc.Block.Range
			for _, v := range functionScope.Variables {
				if !slices.Contains(names, v.Name) {
					continue
				}
				for _, d := range v.Defs {
					r := d.Node.Range
					if scopeNodeRange[0] <= r[0] && r[1] <= scopeNodeRange[1] {
						return false
					}
				}
			}
		}
		return true
	}

	isSafeFromNameCollisions := func(node *ast.Node, sc *scope.Scope) bool {
		if node.Type == "FunctionDeclaration" {
			return false
		}
		if node.Type != "BlockStatement" {
			return true
		}
		var elseBlockScope *scope.Scope
		for _, c := range sc.ChildScopes {
			if c.Block == node {
				elseBlockScope = c
				break
			}
		}
		if elseBlockScope == nil {
			return true
		}
		names := make([]string, 0, len(elseBlockScope.Variables))
		for _, v := range elseBlockScope.Variables {
			names = append(names, v.Name)
		}
		return isSafeToDeclare(names, sc)
	}

	displayReport := func(elseNode *ast.Node) {
		currentScope := sourceCode.GetScope(elseNode.Parent)
		ctx.Report(rule.Descriptor{
			Node:      elseNode,
			MessageID: "unexpected",
			Fix: func(f *rule.Fixer) []rule.Fix {
				if !isSafeFromNameCollisions(elseNode, currentScope) {
					return nil
				}
				startToken := sourceCode.GetFirstToken(elseNode)
				elseToken := sourceCode.GetTokenBefore(startToken)
				src := sourceCode.GetText(elseNode)
				lastIfToken := sourceCode.GetTokenBefore(elseToken)
				isBrace := startToken.Type == "Punctuator" && startToken.Value == "{"
				firstTokenOfElseBlock := startToken
				if isBrace {
					firstTokenOfElseBlock = sourceCode.GetTokenAfter(startToken)
				}
				ifBlockMaybeUnsafe := elseNode.Parent.Consequent.Type != "BlockStatement" && lastIfToken.Value != ";"
				elseBlockUnsafe := noElseReturnUnsafeStart.MatchString(firstTokenOfElseBlock.Value)
				if ifBlockMaybeUnsafe && elseBlockUnsafe {
					return nil
				}
				endToken := sourceCode.GetLastToken(elseNode)
				lastTokenOfElseBlock := sourceCode.GetTokenBefore(endToken)
				if lastTokenOfElseBlock.Value != ";" {
					nextToken := sourceCode.GetTokenAfter(endToken)
					nextTokenUnsafe := nextToken != nil && noElseReturnUnsafeStart.MatchString(nextToken.Value)
					nextTokenOnSameLine := nextToken != nil && nextToken.Loc.Start.Line == lastTokenOfElseBlock.Loc.Start.Line
					if nextTokenUnsafe || (nextTokenOnSameLine && nextToken.Value != "}") {
						return nil
					}
				}
				fixedSource := src
				if isBrace {
					fixedSource = src[1 : len(src)-1]
				}
				retained := retainEnclosingFunctionRange(sourceCode, elseNode)
				return rule.One(fixTrackerReplaceTextRange(f, sourceCode, retained,
					[2]int{elseToken.Range[0], elseNode.Range[1]}, fixedSource))
			},
		})
	}

	checkForReturn := func(node *ast.Node) bool { return node.Type == "ReturnStatement" }

	naiveHasReturn := func(node *ast.Node) bool {
		if node.Type == "BlockStatement" {
			body := node.BodyList
			return len(body) > 0 && checkForReturn(body[len(body)-1])
		}
		return checkForReturn(node)
	}

	hasElse := func(node *ast.Node) bool { return node.Alternate != nil && node.Consequent != nil }

	checkForIf := func(node *ast.Node) bool {
		return node.Type == "IfStatement" && hasElse(node) && naiveHasReturn(node.Alternate) && naiveHasReturn(node.Consequent)
	}

	checkForReturnOrIf := func(node *ast.Node) bool { return checkForReturn(node) || checkForIf(node) }

	alwaysReturns := func(node *ast.Node) bool {
		if node.Type == "BlockStatement" {
			return slices.ContainsFunc(node.BodyList, checkForReturnOrIf)
		}
		return checkForReturnOrIf(node)
	}

	checkIfWithoutElse := func(node *ast.Node) {
		if !statementListParents[node.Parent.Type] {
			return
		}
		var consequents []*ast.Node
		var alternate *ast.Node
		for currentNode := node; currentNode.Type == "IfStatement"; currentNode = currentNode.Alternate {
			if currentNode.Alternate == nil {
				return
			}
			consequents = append(consequents, currentNode.Consequent)
			alternate = currentNode.Alternate
		}
		for _, c := range consequents {
			if !alwaysReturns(c) {
				return
			}
		}
		displayReport(alternate)
	}

	checkIfWithElse := func(node *ast.Node) {
		if !statementListParents[node.Parent.Type] {
			return
		}
		if node.Alternate != nil && alwaysReturns(node.Consequent) {
			displayReport(node.Alternate)
		}
	}

	listener := checkIfWithElse
	if allowElseIf {
		listener = checkIfWithoutElse
	}
	return rule.Listeners{"IfStatement:exit": listener}
}
