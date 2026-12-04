// Ports eslint/lib/rules/no-useless-backreference.js (ESLint 10.15.0).

package regexrules

import (
	"strconv"

	"eslintgo/ast"
	"eslintgo/eslintutils"
	"eslintgo/regexpp"
	"eslintgo/rule"
	"eslintgo/rules"
)

// getPathToRoot finds the path from the given regexpp node to the root node.
func getPathToRoot(node *regexpp.Node) []*regexpp.Node {
	var path []*regexpp.Node
	for current := node; current != nil; current = current.Parent {
		path = append(path, current)
	}
	return path
}

func isLookaround(node *regexpp.Node) bool {
	return node.Type == "Assertion" && (node.Kind == "lookahead" || node.Kind == "lookbehind")
}

func isNegativeLookaround(node *regexpp.Node) bool { return isLookaround(node) && node.Negate }

func init() {
	rules.Register("no-useless-backreference", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow useless backreferences in regular expressions",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-useless-backreference",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"nested":                 "Backreference '{{ bref }}' will be ignored. It references group '{{ group }}'{{ otherGroups }} from within that group.",
				"forward":                "Backreference '{{ bref }}' will be ignored. It references group '{{ group }}'{{ otherGroups }} which appears later in the pattern.",
				"backward":               "Backreference '{{ bref }}' will be ignored. It references group '{{ group }}'{{ otherGroups }} which appears before in the same lookbehind.",
				"disjunctive":            "Backreference '{{ bref }}' will be ignored. It references group '{{ group }}'{{ otherGroups }} which is in another alternative.",
				"intoNegativeLookaround": "Backreference '{{ bref }}' will be ignored. It references group '{{ group }}'{{ otherGroups }} which is in a negative lookaround.",
			},
		},
		Create: noUselessBackreferenceCreate,
	})
}

type brefProblem struct {
	messageID string
	group     *regexpp.Node
}

func noUselessBackreferenceCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	parser := regexpp.NewParser(regexpp.Options{})

	at := func(path []*regexpp.Node, i int) *regexpp.Node {
		if i < 0 || i >= len(path) {
			return nil
		}
		return path[i]
	}

	checkRegex := func(node *ast.Node, pattern, flags string) {
		regExpAST, err := parser.ParsePattern(pattern, 0, -1, regexpp.PatternFlags{
			Unicode:     containsFlag(flags, 'u'),
			UnicodeSets: containsFlag(flags, 'v'),
		})
		if err != nil {
			// Ignore regular expressions with syntax errors
			return
		}
		regexpp.Visit(regExpAST, &regexpp.VisitHandlers{
			OnBackreferenceEnter: func(bref *regexpp.Node) {
				groups := bref.Resolved
				brefPath := getPathToRoot(bref)
				problems := make([]*brefProblem, len(groups))
				for gi, group := range groups {
					groupPath := getPathToRoot(group)
					nested := false
					for _, n := range brefPath {
						if n == group {
							nested = true
							break
						}
					}
					if nested {
						// group is bref's ancestor => bref is nested ('nested reference')
						problems[gi] = &brefProblem{"nested", group}
						continue
					}
					// Start from the root to find the lowest common ancestor.
					i, j := len(brefPath)-1, len(groupPath)-1
					for {
						i--
						j--
						if at(brefPath, i) != at(groupPath, j) {
							break
						}
						if i < 0 && j < 0 {
							rule.Bail("no-useless-backreference: common path walk past the root")
						}
					}
					indexOfLowestCommonAncestor := j + 1
					groupCut := groupPath[:indexOfLowestCommonAncestor]
					commonPath := groupPath[indexOfLowestCommonAncestor:]
					var lowestCommonLookaround *regexpp.Node
					for _, n := range commonPath {
						if isLookaround(n) {
							lowestCommonLookaround = n
							break
						}
					}
					isMatchingBackward := lowestCommonLookaround != nil && lowestCommonLookaround.Kind == "lookbehind"

					if len(groupCut) == 0 {
						rule.Bail("no-useless-backreference: empty groupCut")
					}
					if groupCut[len(groupCut)-1].Type == "Alternative" {
						// sibling alternatives => disjunctive.
						problems[gi] = &brefProblem{"disjunctive", group}
						continue
					}
					if !isMatchingBackward && bref.End <= group.Start {
						problems[gi] = &brefProblem{"forward", group}
						continue
					}
					if isMatchingBackward && group.End <= bref.Start {
						problems[gi] = &brefProblem{"backward", group}
						continue
					}
					negative := false
					for _, n := range groupCut {
						if isNegativeLookaround(n) {
							negative = true
							break
						}
					}
					if negative {
						problems[gi] = &brefProblem{"intoNegativeLookaround", group}
						continue
					}
					problems[gi] = nil
				}

				if len(problems) == 0 {
					return
				}
				for _, p := range problems {
					if p == nil {
						// no problems with some group: do not report it.
						return
					}
				}

				// Gets problems that appear in the same disjunction.
				var problemsInSameDisjunction []*brefProblem
				for _, p := range problems {
					if p.messageID != "disjunctive" {
						problemsInSameDisjunction = append(problemsInSameDisjunction, p)
					}
				}
				problemsToReport := problems
				if len(problemsInSameDisjunction) > 0 {
					problemsToReport = problemsInSameDisjunction
				}
				first, other := problemsToReport[0], problemsToReport[1:]
				otherGroups := ""
				if len(other) == 1 {
					otherGroups = " and another group"
				} else if len(other) > 1 {
					otherGroups = " and other " + strconv.Itoa(len(other)) + " groups"
				}
				ctx.Report(rule.Descriptor{
					Node:      node,
					MessageID: first.messageID,
					Data:      rule.D("bref", bref.Raw, "group", first.group.Raw, "otherGroups", otherGroups),
				})
			},
		})
	}

	return rule.Listeners{
		"Literal[regex]": func(node *ast.Node) {
			checkRegex(node, node.Regex.Pattern, node.Regex.Flags)
		},
		"Program": func(node *ast.Node) {
			scope := sourceCode.GetScope(node)
			tracker := eslintutils.NewReferenceTracker(scope, eslintutils.ReferenceTrackerOptions{})
			traceMap := &eslintutils.TraceMap{Props: map[string]*eslintutils.TraceMap{
				"RegExp": {Call: true, Construct: true},
			}}
			for _, ref := range tracker.IterateGlobalReferences(traceMap) {
				refNode := ref.Node
				var patternNode, flagsNode *ast.Node
				if len(refNode.Arguments) > 0 {
					patternNode = refNode.Arguments[0]
				}
				if len(refNode.Arguments) > 1 {
					flagsNode = refNode.Arguments[1]
				}
				pattern, ok, err := eslintutils.GetStringIfConstant(patternNode, scope)
				if err != nil {
					rule.Bail("no-useless-backreference: %v", err)
				}
				flags, fok, err := eslintutils.GetStringIfConstant(flagsNode, scope)
				if err != nil {
					rule.Bail("no-useless-backreference: %v", err)
				}
				if !fok {
					flags = ""
				}
				if ok {
					checkRegex(refNode, pattern, flags)
				}
			}
		},
	}
}
