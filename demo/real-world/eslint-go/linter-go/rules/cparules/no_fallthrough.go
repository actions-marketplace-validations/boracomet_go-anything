// Ports eslint/lib/rules/no-fallthrough.js (ESLint 10.15.0).

package cparules

import (
	"regexp"

	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/jsval"
	"eslintgo/rule"
)

func init() {
	register("no-fallthrough", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"allowEmptyCase": false, "reportUnusedFallthroughComment": false}]`,
			Docs: rule.Docs{
				Description: "Disallow fallthrough of `case` statements",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-fallthrough",
			},
			Schema: `[{"type": "object", "properties": {"commentPattern": {"type": "string"}, "allowEmptyCase": {"type": "boolean"}, "reportUnusedFallthroughComment": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{
				"unusedFallthroughComment": "Found a comment that would permit fallthrough, but case cannot fall through.",
				"case":                     "Expected a 'break' statement before 'case'.",
				"default":                  "Expected a 'break' statement before 'default'.",
			},
		},
		Create: noFallthroughCreate,
	})
}

// defaultFallthroughComment is DEFAULT_FALLTHROUGH_COMMENT (/falls?\s?through/iu).
var defaultFallthroughComment = regexp.MustCompile(`(?i)falls?[` + jsSpaceClass + `]?through`)

// directivesPattern is shared/directives.js directivesPattern.
var directivesPattern = regexp.MustCompile(`^(eslint(?:-env|-enable|-disable(?:(?:-next)?-line)?)?|exported|globals?)(?:[` + jsSpaceClass + `]|$)`)

func noFallthroughCreate(ctx *rule.Context) rule.Listeners {
	var codePathSegments []*segSet
	currentCodePathSegments := newSegSet()
	sourceCode := ctx.SourceCode
	opts, _ := ctx.Option(0).(*jsval.Object)
	allowEmptyCase := jsval.Truthy(opts.Value("allowEmptyCase"))
	reportUnusedFallthroughComment := jsval.Truthy(opts.Value("reportUnusedFallthroughComment"))
	commentPattern := opts.Value("commentPattern")

	var custom *jsRegExp
	if jsval.Truthy(commentPattern) {
		p, _ := commentPattern.(string)
		re, err := compileJSRegExp(p)
		if err != nil {
			rule.Bail("no-fallthrough: commentPattern %q: %v", p, err)
		}
		custom = re
	}

	// isFallThroughComment is isFallThroughComment.
	isFallThroughComment := func(comment string) bool {
		var matched bool
		if custom != nil {
			m, ok := custom.test(comment)
			if !ok {
				rule.Bail("no-fallthrough: commentPattern on a comment with a lone surrogate")
			}
			matched = m
		} else {
			matched = defaultFallthroughComment.MatchString(comment)
		}
		return matched && !directivesPattern.MatchString(jsval.Trim(comment))
	}

	// getFallthroughComment is getFallthroughComment.
	getFallthroughComment := func(caseWhichFallsThrough, subsequentCase *ast.Node) *ast.Token {
		if len(caseWhichFallsThrough.ConsequentList) == 1 && caseWhichFallsThrough.ConsequentList[0].Type == "BlockStatement" {
			trailingCloseBrace := sourceCode.GetLastToken(caseWhichFallsThrough.ConsequentList[0])
			comments := sourceCode.GetCommentsBefore(trailingCloseBrace)
			if len(comments) > 0 {
				commentInBlock := comments[len(comments)-1]
				if isFallThroughComment(commentInBlock.Value) {
					return commentInBlock
				}
			}
		}
		comments := sourceCode.GetCommentsBefore(subsequentCase)
		if len(comments) > 0 {
			comment := comments[len(comments)-1]
			if isFallThroughComment(comment.Value) {
				return comment
			}
		}
		return nil
	}

	type prevCase struct {
		node                  *ast.Node
		isSwitchExitReachable bool
		isFallthrough         bool
	}
	var previousCase *prevCase

	return rule.Listeners{
		"onCodePathStart": func(codePath *codepath.CodePath, node *ast.Node) {
			codePathSegments = append(codePathSegments, currentCodePathSegments)
			currentCodePathSegments = newSegSet()
		},
		"onCodePathEnd": func(codePath *codepath.CodePath, node *ast.Node) {
			currentCodePathSegments = codePathSegments[len(codePathSegments)-1]
			codePathSegments = codePathSegments[:len(codePathSegments)-1]
		},
		"onUnreachableCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.add(segment)
		},
		"onUnreachableCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.delete(segment)
		},
		"onCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.add(segment)
		},
		"onCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			currentCodePathSegments.delete(segment)
		},
		"SwitchCase": func(node *ast.Node) {
			if previousCase != nil && previousCase.node.Parent == node.Parent {
				previousCaseFallthroughComment := getFallthroughComment(previousCase.node, node)
				if previousCase.isFallthrough && previousCaseFallthroughComment == nil {
					id := "default"
					if node.Test != nil {
						id = "case"
					}
					ctx.Report(rule.Descriptor{MessageID: id, Node: node})
				} else if reportUnusedFallthroughComment && !previousCase.isSwitchExitReachable && previousCaseFallthroughComment != nil {
					ctx.Report(rule.Descriptor{MessageID: "unusedFallthroughComment", Token: previousCaseFallthroughComment})
				}
			}
			previousCase = nil
		},
		"SwitchCase:exit": func(node *ast.Node) {
			nextToken := sourceCode.GetTokenAfter(node)
			isSwitchExitReachable := isAnySegmentReachable(currentCodePathSegments.items())
			cases := node.Parent.Cases
			isFallthrough := isSwitchExitReachable &&
				(len(node.ConsequentList) > 0 || (!allowEmptyCase && nextToken.Loc.Start.Line > node.Loc.End.Line+1)) &&
				cases[len(cases)-1] != node
			previousCase = &prevCase{node: node, isSwitchExitReachable: isSwitchExitReachable, isFallthrough: isFallthrough}
		},
	}
}
