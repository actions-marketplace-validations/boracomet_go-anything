// Ports eslint/lib/rules/no-dupe-class-members.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-dupe-class-members", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow duplicate class members",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-dupe-class-members",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Duplicate name '{{name}}'."},
		},
		Create: noDupeClassMembersCreate,
	})
}

type dupeClassMemberState struct{ init, get, set bool }

func noDupeClassMembersCreate(ctx *rule.Context) rule.Listeners {
	type entry struct{ nonStatic, static dupeClassMemberState }
	var stack []map[string]*entry

	getState := func(name string, isStatic bool) *dupeClassMemberState {
		stateMap := stack[len(stack)-1]
		e := stateMap[name]
		if e == nil {
			e = &entry{}
			stateMap[name] = e
		}
		if isStatic {
			return &e.static
		}
		return &e.nonStatic
	}

	return rule.Listeners{
		"Program":        func(*ast.Node) { stack = nil },
		"ClassBody":      func(*ast.Node) { stack = append(stack, map[string]*entry{}) },
		"ClassBody:exit": func(*ast.Node) { stack = stack[:len(stack)-1] },
		"MethodDefinition, PropertyDefinition": func(node *ast.Node) {
			name, ok := getStaticPropertyName(node)
			kind := "field"
			if node.Type == "MethodDefinition" {
				kind = node.Kind
			}
			if !ok || kind == "constructor" {
				return
			}
			state := getState(name, node.Static)
			var isDuplicate bool
			switch kind {
			case "get":
				isDuplicate = state.init || state.get
				state.get = true
			case "set":
				isDuplicate = state.init || state.set
				state.set = true
			default:
				isDuplicate = state.init || state.get || state.set
				state.init = true
			}
			if isDuplicate {
				loc := node.Key.Loc
				ctx.Report(rule.Descriptor{Loc: &loc, MessageID: "unexpected", Data: rule.D("name", name)})
			}
		},
	}
}
