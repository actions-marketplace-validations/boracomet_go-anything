// Ports eslint/lib/rules/no-unused-private-class-members.js (ESLint 10.15.0).

package cparules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/source"
)

func init() {
	register("no-unused-private-class-members", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			HasSuggestions: true,
			Docs: rule.Docs{
				Description: "Disallow unused private class members",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unused-private-class-members",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unusedPrivateClassMember":       "'{{classMemberName}}' is defined but never used.",
				"removeUnusedPrivateClassMember": "Remove unused private class member '{{classMemberName}}'.",
			},
		},
		Create: noUnusedPrivateClassMembersCreate,
	})
}

type nupcmMember struct {
	declaredNode *ast.Node
	hasReference bool
	isAccessor   bool
	isUsed       bool
}

// nupcmClass is the Map of one class body's private members (in insertion order).
type nupcmClass struct {
	names   []string
	members map[string]*nupcmMember
}

func noUnusedPrivateClassMembersCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	var trackedClasses []*nupcmClass

	locOf := func(n source.Ranged) ast.SourceLocation {
		switch x := n.(type) {
		case *ast.Node:
			return x.Loc
		case *ast.Token:
			return x.Loc
		}
		panic("locOf")
	}
	getLineStartIndex := func(n source.Ranged) int { return n.Start() - locOf(n).Start.Column }
	startsOnOwnLine := func(n source.Ranged) bool {
		before := mustToken(sourceCode.GetTokenBefore(n, source.IncludeComments))
		return before.Loc.End.Line != locOf(n).Start.Line
	}
	getLeadingComments := func(member *ast.Node) []*ast.Token {
		commentsBefore := sourceCode.GetCommentsBefore(member)
		last := -1
		for index := len(commentsBefore) - 1; index >= 0; index-- {
			comment := commentsBefore[index]
			var nextLoc ast.SourceLocation
			if index < len(commentsBefore)-1 {
				nextLoc = commentsBefore[index+1].Loc
			} else {
				nextLoc = member.Loc
			}
			if !startsOnOwnLine(comment) || nextLoc.Start.Line-comment.Loc.End.Line > 1 {
				last = index
				break
			}
		}
		return commentsBefore[last+1:]
	}
	sharesLineWithAnotherToken := func(member *ast.Node) bool {
		previousToken := mustToken(sourceCode.GetTokenBefore(member))
		nextToken := mustToken(sourceCode.GetTokenAfter(member))
		return previousToken.Loc.End.Line == member.Loc.Start.Line || nextToken.Loc.Start.Line == member.Loc.End.Line
	}
	getTrailingComments := func(member *ast.Node) []*ast.Token {
		if sharesLineWithAnotherToken(member) {
			return nil
		}
		var out []*ast.Token
		for _, c := range sourceCode.GetCommentsAfter(member) {
			if c.Loc.Start.Line == member.Loc.End.Line {
				out = append(out, c)
			}
		}
		return out
	}
	getSemicolonInsertionToken := func(member *ast.Node) *ast.Token {
		nextToken := mustToken(sourceCode.GetTokenAfter(member))
		if canContinueExpressionInClassBody(nextToken) && needsPrecedingSemicolon(sourceCode, member) {
			return sourceCode.GetTokenBefore(member)
		}
		return nil
	}
	getMemberRemovalRange := func(member *ast.Node) [2]int {
		leadingComments := getLeadingComments(member)
		trailingComments := getTrailingComments(member)
		shouldRemoveLeadingComments := len(leadingComments) > 0 && !sharesLineWithAnotherToken(member)
		var lastItemToRemove source.Ranged = member
		if len(trailingComments) > 0 {
			lastItemToRemove = trailingComments[len(trailingComments)-1]
		}
		previousToken := mustToken(sourceCode.GetTokenBefore(member))
		nextToken := mustToken(sourceCode.GetTokenAfter(lastItemToRemove, source.IncludeComments))
		lastLoc := locOf(lastItemToRemove)
		nextTokenStartsOnNewLine := nextToken.Loc.Start.Line > lastLoc.End.Line
		shouldRemoveOwnLine := !shouldRemoveLeadingComments && startsOnOwnLine(member) && nextTokenStartsOnNewLine
		start := member.Range[0]
		end := lastItemToRemove.End()
		if shouldRemoveLeadingComments {
			if nextTokenStartsOnNewLine {
				start = getLineStartIndex(leadingComments[0])
				end = getLineStartIndex(nextToken)
			} else {
				start = leadingComments[0].Range[0]
				end = nextToken.Range[0]
			}
		} else if shouldRemoveOwnLine {
			start = getLineStartIndex(member)
			end = getLineStartIndex(nextToken)
		} else if previousToken.Loc.End.Line == member.Loc.Start.Line {
			start = previousToken.Range[1]
		} else if nextToken.Loc.Start.Line == lastLoc.End.Line {
			end = nextToken.Range[0]
		}
		return [2]int{start, end}
	}
	isWriteOnlyAssignment := func(privateIdentifierNode *ast.Node) bool {
		parentStatement := privateIdentifierNode.Parent.Parent
		isAssignmentExpression := parentStatement.Type == "AssignmentExpression"
		if !isAssignmentExpression && parentStatement.Type != "ForInStatement" &&
			parentStatement.Type != "ForOfStatement" && parentStatement.Type != "AssignmentPattern" {
			return false
		}
		if parentStatement.Left != privateIdentifierNode.Parent {
			return false
		}
		if isAssignmentExpression && parentStatement.Operator != "=" {
			return parentStatement.Parent.Type == "ExpressionStatement"
		}
		return true
	}

	return rule.Listeners{
		"ClassBody": func(classBodyNode *ast.Node) {
			privateMembers := &nupcmClass{members: map[string]*nupcmMember{}}
			trackedClasses = append([]*nupcmClass{privateMembers}, trackedClasses...)
			for _, bodyMember := range classBodyNode.BodyList {
				if bodyMember.Type == "PropertyDefinition" || bodyMember.Type == "MethodDefinition" {
					if bodyMember.Key.Type == "PrivateIdentifier" {
						name := bodyMember.Key.Name
						if _, ok := privateMembers.members[name]; !ok {
							privateMembers.names = append(privateMembers.names, name)
						}
						privateMembers.members[name] = &nupcmMember{
							declaredNode: bodyMember,
							isAccessor:   bodyMember.Type == "MethodDefinition" && (bodyMember.Kind == "set" || bodyMember.Kind == "get"),
						}
					}
				}
			}
		},
		"PrivateIdentifier": func(privateIdentifierNode *ast.Node) {
			var classBody *nupcmClass
			for _, c := range trackedClasses {
				if _, ok := c.members[privateIdentifierNode.Name]; ok {
					classBody = c
					break
				}
			}
			if classBody == nil {
				return
			}
			memberDefinition := classBody.members[privateIdentifierNode.Name]
			if memberDefinition.isUsed {
				return
			}
			if privateIdentifierNode.Parent.Type == "PropertyDefinition" || privateIdentifierNode.Parent.Type == "MethodDefinition" {
				return
			}
			memberDefinition.hasReference = true
			if memberDefinition.isAccessor {
				memberDefinition.isUsed = true
				return
			}
			if isWriteOnlyAssignment(privateIdentifierNode) {
				return
			}
			wrappingExpressionType := privateIdentifierNode.Parent.Parent.Type
			parentOfWrappingExpressionType := privateIdentifierNode.Parent.Parent.Parent.Type
			if wrappingExpressionType == "UpdateExpression" && parentOfWrappingExpressionType == "ExpressionStatement" {
				return
			}
			if wrappingExpressionType == "Property" && parentOfWrappingExpressionType == "ObjectPattern" &&
				privateIdentifierNode.Parent.Parent.Value == privateIdentifierNode.Parent {
				return
			}
			if wrappingExpressionType == "RestElement" {
				return
			}
			if wrappingExpressionType == "ArrayPattern" {
				return
			}
			memberDefinition.isUsed = true
		},
		"ClassBody:exit": func(node *ast.Node) {
			unusedPrivateMembers := trackedClasses[0]
			trackedClasses = trackedClasses[1:]
			for _, classMemberName := range unusedPrivateMembers.names {
				m := unusedPrivateMembers.members[classMemberName]
				if m.isUsed {
					continue
				}
				declaredNode, hasReference := m.declaredNode, m.hasReference
				loc := declaredNode.Key.Loc
				name := "#" + classMemberName
				ctx.Report(rule.Descriptor{
					Node:      declaredNode,
					Loc:       &loc,
					MessageID: "unusedPrivateClassMember",
					Data:      rule.D("classMemberName", name),
					Suggest: []rule.Suggestion{{
						MessageID: "removeUnusedPrivateClassMember",
						Data:      rule.D("classMemberName", name),
						Fix: func(f *rule.Fixer) []rule.Fix {
							if hasReference {
								return nil
							}
							removalRange := getMemberRemovalRange(declaredNode)
							semicolonInsertionToken := getSemicolonInsertionToken(declaredNode)
							fixes := []rule.Fix{f.ReplaceTextRange(removalRange, "")}
							if semicolonInsertionToken != nil {
								fixes = append(fixes, f.InsertTextAfter(semicolonInsertionToken, ";"))
							}
							return fixes
						},
					}},
				})
			}
		},
	}
}
