// Ports eslint/lib/rules/no-dupe-keys.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-dupe-keys", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow duplicate keys in object literals",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-dupe-keys",
			},
			Schema:   `[]`,
			Messages: map[string]string{"unexpected": "Duplicate key '{{name}}'."},
		},
		Create: noDupeKeysCreate,
	})
}

type dupeKeysPropertyInfo struct{ get, set bool }

// dupeKeysObjectInfo is ObjectInfo.
type dupeKeysObjectInfo struct {
	upper      *dupeKeysObjectInfo
	node       *ast.Node
	properties map[string]*dupeKeysPropertyInfo
}

// getPropertyInfo is ObjectInfo#getPropertyInfo (name is the static property name).
func (o *dupeKeysObjectInfo) getPropertyInfo(name string) *dupeKeysPropertyInfo {
	e := o.properties[name]
	if e == nil {
		e = &dupeKeysPropertyInfo{}
		o.properties[name] = e
	}
	return e
}

func dupeKeysGetKind(kind string) bool { return kind == "init" || kind == "get" }
func dupeKeysSetKind(kind string) bool { return kind == "init" || kind == "set" }

func (o *dupeKeysObjectInfo) isPropertyDefined(node *ast.Node, name string) bool {
	entry := o.getPropertyInfo(name)
	return (dupeKeysGetKind(node.Kind) && entry.get) || (dupeKeysSetKind(node.Kind) && entry.set)
}

func (o *dupeKeysObjectInfo) defineProperty(node *ast.Node, name string) {
	entry := o.getPropertyInfo(name)
	if dupeKeysGetKind(node.Kind) {
		entry.get = true
	}
	if dupeKeysSetKind(node.Kind) {
		entry.set = true
	}
}

func noDupeKeysCreate(ctx *rule.Context) rule.Listeners {
	var info *dupeKeysObjectInfo
	return rule.Listeners{
		"ObjectExpression": func(node *ast.Node) {
			info = &dupeKeysObjectInfo{upper: info, node: node, properties: map[string]*dupeKeysPropertyInfo{}}
		},
		"ObjectExpression:exit": func(*ast.Node) { info = info.upper },
		"Property": func(node *ast.Node) {
			name, ok := getStaticPropertyName(node)
			if node.Parent.Type != "ObjectExpression" {
				return
			}
			if !ok {
				return
			}
			if name == "__proto__" && node.Kind == "init" && !node.Computed && !node.Shorthand && !node.Method {
				return
			}
			if info.isPropertyDefined(node, name) {
				loc := node.Key.Loc
				ctx.Report(rule.Descriptor{Node: info.node, Loc: &loc, MessageID: "unexpected", Data: rule.D("name", name)})
			}
			info.defineProperty(node, name)
		},
	}
}
