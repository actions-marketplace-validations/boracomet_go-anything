// Ports eslint/lib/rules/no-useless-assignment.js (ESLint 10.15.0).

package cparules

import (
	"sort"

	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/eslintutils"
	"eslintgo/rule"
	"eslintgo/scope"
)

func init() {
	register("no-useless-assignment", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow variable assignments when the value is not used",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-useless-assignment",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"unnecessaryAssignment": "The value assigned to '{{name}}' is not used in subsequent statements.",
			},
		},
		Create: noUselessAssignmentCreate,
	})
}

// extractIdentifiersFromPattern is extractIdentifiersFromPattern.
func extractIdentifiersFromPattern(pattern *ast.Node, yield func(*ast.Node)) {
	switch pattern.Type {
	case "Identifier":
		yield(pattern)
	case "ObjectPattern":
		for _, property := range pattern.Properties {
			if property.Type == "Property" {
				extractIdentifiersFromPattern(property.Value, yield)
			} else {
				extractIdentifiersFromPattern(property, yield)
			}
		}
	case "ArrayPattern":
		for _, element := range pattern.Elements {
			if element == nil {
				continue
			}
			extractIdentifiersFromPattern(element, yield)
		}
	case "RestElement":
		extractIdentifiersFromPattern(pattern.Argument, yield)
	case "AssignmentPattern":
		extractIdentifiersFromPattern(pattern.Left, yield)
	}
}

type nuaAssignment struct {
	variable   *scope.Variable
	identifier *ast.Node
	node       *ast.Node
	expression *ast.Node
	segments   []*codepath.CodePathSegment
}

// isIdentifierEvaluatedAfterAssignment is isIdentifierEvaluatedAfterAssignment.
func isIdentifierEvaluatedAfterAssignment(assignment *nuaAssignment, identifier *ast.Node) bool {
	if identifier.Range[0] < assignment.identifier.Range[1] {
		return false
	}
	if assignment.expression != nil &&
		assignment.expression.Range[0] <= identifier.Range[0] &&
		identifier.Range[1] <= assignment.expression.Range[1] {
		return false
	}
	return true
}

// isIdentifierUsedBetweenAssignedAndEqualSign is isIdentifierUsedBetweenAssignedAndEqualSign.
func isIdentifierUsedBetweenAssignedAndEqualSign(assignment *nuaAssignment, identifier *ast.Node) bool {
	if assignment.expression == nil {
		return false
	}
	return assignment.identifier.Range[1] <= identifier.Range[0] &&
		identifier.Range[1] <= assignment.expression.Range[0]
}

type nuaSegmentInfo struct {
	segment *codepath.CodePathSegment
	first   *ast.Node
	last    *ast.Node
}

type nuaScopeStack struct {
	upper              *nuaScopeStack
	codePath           *codepath.CodePath
	scope              *scope.Scope
	segments           map[*codepath.CodePathSegment]*nuaSegmentInfo
	currentSegments    *segSet
	assignmentVars     []*scope.Variable // Map key order
	assignments        map[*scope.Variable][]*nuaAssignment
	tryStatementBlocks []*ast.Node
}

func containsSeg(list []*codepath.CodePathSegment, s *codepath.CodePathSegment) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func noUselessAssignmentCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	var scopeStack *nuaScopeStack
	codePathStartScopes := map[*scope.Scope]bool{}

	getCodePathStartScope := func(s *scope.Scope) *scope.Scope {
		for target := s; target != nil; target = target.Upper {
			if codePathStartScopes[target] {
				return target
			}
		}
		return nil
	}

	verify := func(target *nuaScopeStack) {
		isIdentifierUsedInSegment := func(segment *codepath.CodePathSegment, identifier *ast.Node) bool {
			segmentInfo := target.segments[segment]
			if segmentInfo == nil {
				rule.Bail("no-useless-assignment: segment without info (TypeError in the JavaScript)")
			}
			return segmentInfo.first != nil && segmentInfo.last != nil &&
				segmentInfo.first.Range[0] <= identifier.Range[0] &&
				identifier.Range[1] <= segmentInfo.last.Range[1]
		}

		verifyAssignmentIsUsed := func(targetAssignment *nuaAssignment, allAssignments []*nuaAssignment) {
			for _, tryBlock := range target.tryStatementBlocks {
				if tryBlock.Range[0] <= targetAssignment.identifier.Range[0] &&
					targetAssignment.identifier.Range[1] <= tryBlock.Range[1] {
					return
				}
			}

			type subsequentSegmentData struct {
				segment    *codepath.CodePathSegment
				assignment *nuaAssignment
			}
			var results []*subsequentSegmentData
			subsequentSegments := map[*codepath.CodePathSegment]bool{}
			var queueSegments []*codepath.CodePathSegment
			for _, s := range targetAssignment.segments {
				queueSegments = append(queueSegments, s.NextSegments...)
			}

			// getSubsequentSegments: calls f for each result (the cached ones first) until f
			// returns false.
			getSubsequentSegments := func(f func(*subsequentSegmentData) bool) bool {
				for i := 0; i < len(results); i++ {
					if !f(results[i]) {
						return false
					}
				}
				for len(queueSegments) > 0 {
					nextSegment := queueSegments[0]
					queueSegments = queueSegments[1:]
					if subsequentSegments[nextSegment] {
						continue
					}
					subsequentSegments[nextSegment] = true
					var assignmentInSegment *nuaAssignment
					for _, other := range allAssignments {
						if containsSeg(other.segments, nextSegment) &&
							!isIdentifierUsedBetweenAssignedAndEqualSign(other, targetAssignment.identifier) {
							assignmentInSegment = other
							break
						}
					}
					if assignmentInSegment == nil {
						queueSegments = append(queueSegments, nextSegment.NextSegments...)
					}
					result := &subsequentSegmentData{segment: nextSegment, assignment: assignmentInSegment}
					results = append(results, result)
					if !f(result) {
						return false
					}
				}
				return true
			}

			for _, ref := range targetAssignment.variable.References {
				t := ref.Identifier.Type
				if t != "Identifier" && t != "JSXIdentifier" {
					return
				}
			}

			var readReferences []*scope.Reference
			for _, ref := range targetAssignment.variable.References {
				if ref.IsRead() {
					readReferences = append(readReferences, ref)
				}
			}
			if len(readReferences) == 0 {
				return
			}

			var otherAssignmentAfterTargetAssignment *nuaAssignment
			for _, assignment := range allAssignments {
				if assignment == targetAssignment {
					continue
				}
				if len(assignment.segments) > 0 {
					allOutside := true
					for _, s := range assignment.segments {
						if containsSeg(targetAssignment.segments, s) {
							allOutside = false
							break
						}
					}
					if allOutside {
						continue
					}
				}
				if isIdentifierEvaluatedAfterAssignment(targetAssignment, assignment.identifier) {
					otherAssignmentAfterTargetAssignment = assignment
					break
				}
				if assignment.expression != nil &&
					assignment.expression.Range[0] <= targetAssignment.identifier.Range[0] &&
					targetAssignment.identifier.Range[1] <= assignment.expression.Range[1] {
					otherAssignmentAfterTargetAssignment = assignment
					break
				}
			}

			for _, reference := range readReferences {
				if target.scope != getCodePathStartScope(reference.From) {
					return
				}

				usedInSameSegment := false
				if isIdentifierEvaluatedAfterAssignment(targetAssignment, reference.Identifier) {
					if isIdentifierUsedBetweenAssignedAndEqualSign(targetAssignment, reference.Identifier) {
						usedInSameSegment = true
					} else {
						for _, s := range targetAssignment.segments {
							if isIdentifierUsedInSegment(s, reference.Identifier) {
								usedInSameSegment = true
								break
							}
						}
					}
				}
				if usedInSameSegment {
					if otherAssignmentAfterTargetAssignment != nil &&
						isIdentifierEvaluatedAfterAssignment(otherAssignmentAfterTargetAssignment, reference.Identifier) {
						continue
					}
					return
				}

				if otherAssignmentAfterTargetAssignment != nil {
					continue
				}

				used := false
				getSubsequentSegments(func(subsequentSegment *subsequentSegmentData) bool {
					if isIdentifierUsedInSegment(subsequentSegment.segment, reference.Identifier) {
						if subsequentSegment.assignment != nil &&
							isIdentifierEvaluatedAfterAssignment(subsequentSegment.assignment, reference.Identifier) {
							return true
						}
						used = true
						return false
					}
					return true
				})
				if used {
					return
				}
			}
			ctx.Report(rule.Descriptor{
				Node:      targetAssignment.identifier,
				MessageID: "unnecessaryAssignment",
				Data:      rule.D("name", targetAssignment.identifier.Name),
			})
		}

		for _, v := range target.assignmentVars {
			assignments := target.assignments[v]
			sort.SliceStable(assignments, func(a, b int) bool {
				return assignments[a].identifier.Range[0] < assignments[b].identifier.Range[0]
			})
			for _, assignment := range assignments {
				verifyAssignmentIsUsed(assignment, assignments)
			}
		}
	}

	onAssignmentExit := func(node *ast.Node) {
		if scopeStack.currentSegments.size() == 0 {
			return
		}
		var pattern, expression *ast.Node
		switch node.Type {
		case "VariableDeclarator":
			pattern = node.ID
			expression = node.Init
		case "AssignmentExpression":
			pattern = node.Left
			expression = node.Right
		default:
			pattern = node.Argument
		}
		extractIdentifiersFromPattern(pattern, func(identifier *ast.Node) {
			s := sourceCode.GetScope(identifier)
			variable := eslintutils.FindVariable(s, identifier)
			if variable == nil {
				return
			}
			if variable.Scope.Type == "global" && len(variable.Defs) == 0 {
				return
			}
			if scopeStack.scope != getCodePathStartScope(variable.Scope) {
				return
			}
			if variable.EslintUsed {
				return
			}
			if variable.Scope.Type == "module" {
				for _, def := range variable.Defs {
					if (def.Type == "Variable" && def.Parent.Parent.Type == "ExportNamedDeclaration") ||
						(def.Type == "FunctionName" && (def.Node.Parent.Type == "ExportNamedDeclaration" || def.Node.Parent.Type == "ExportDefaultDeclaration")) ||
						(def.Type == "ClassName" && (def.Node.Parent.Type == "ExportNamedDeclaration" || def.Node.Parent.Type == "ExportDefaultDeclaration")) {
						return
					}
				}
				for _, ref := range variable.References {
					if ref.Identifier.Parent.Type == "ExportSpecifier" {
						return
					}
				}
			}
			list, ok := scopeStack.assignments[variable]
			if !ok {
				scopeStack.assignmentVars = append(scopeStack.assignmentVars, variable)
			}
			scopeStack.assignments[variable] = append(list, &nuaAssignment{
				variable:   variable,
				identifier: identifier,
				node:       node,
				expression: expression,
				segments:   scopeStack.currentSegments.items(),
			})
		})
	}

	return rule.Listeners{
		"onCodePathStart": func(codePath *codepath.CodePath, node *ast.Node) {
			s := sourceCode.GetScope(node)
			scopeStack = &nuaScopeStack{
				upper:           scopeStack,
				codePath:        codePath,
				scope:           s,
				segments:        map[*codepath.CodePathSegment]*nuaSegmentInfo{},
				currentSegments: newSegSet(),
				assignments:     map[*scope.Variable][]*nuaAssignment{},
			}
			codePathStartScopes[scopeStack.scope] = true
		},
		"onCodePathEnd": func(codePath *codepath.CodePath, node *ast.Node) {
			verify(scopeStack)
			scopeStack = scopeStack.upper
		},
		"onCodePathSegmentStart": func(segment *codepath.CodePathSegment, node *ast.Node) {
			scopeStack.segments[segment] = &nuaSegmentInfo{segment: segment}
			scopeStack.currentSegments.add(segment)
		},
		"onCodePathSegmentEnd": func(segment *codepath.CodePathSegment, node *ast.Node) {
			scopeStack.currentSegments.delete(segment)
		},
		"TryStatement": func(node *ast.Node) {
			scopeStack.tryStatementBlocks = append(scopeStack.tryStatementBlocks, node.Block)
		},
		"Identifier, JSXIdentifier": func(node *ast.Node) {
			for _, segment := range scopeStack.currentSegments.items() {
				segmentInfo := scopeStack.segments[segment]
				if segmentInfo.first == nil {
					segmentInfo.first = node
				}
				segmentInfo.last = node
			}
		},
		"VariableDeclarator[init!=null], AssignmentExpression, UpdateExpression:exit": onAssignmentExit,
	}
}
