package ast

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// DecodeESTree reads espree's output as JSON (`JSON.stringify(ast)` of a Program with `range`,
// `loc`, `tokens` and `comments`; a Literal's `value` must be written by the dumper as
// {"$num": "<Number#toString>"} for numbers, so NaN and Infinity survive, and BigInt and RegExp
// values as anything: they are read from `bigint` and `regex`) into a tree with Parent set.
// It lets the packages after the parser be checked on espree's own trees.
func DecodeESTree(data []byte) (*Node, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	n, err := decodeNode(raw)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"tokens", "comments"} {
		list, _ := raw[key].([]any)
		for _, t := range list {
			m, _ := t.(map[string]any)
			tok := &Token{Type: str(m["type"]), Value: str(m["value"]), Range: rng(m["range"]), Loc: loc(m["loc"])}
			if r, ok := m["regex"].(map[string]any); ok {
				tok.Regex = &Regex{Pattern: str(r["pattern"]), Flags: str(r["flags"])}
			}
			if key == "tokens" {
				n.Tokens = append(n.Tokens, tok)
			} else {
				n.Comments = append(n.Comments, tok)
			}
		}
	}
	SetParents(n)
	return n, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func rng(v any) [2]int {
	a, _ := v.([]any)
	if len(a) != 2 {
		return [2]int{}
	}
	x, _ := a[0].(float64)
	y, _ := a[1].(float64)
	return [2]int{int(x), int(y)}
}

func pos(v any) Position {
	m, _ := v.(map[string]any)
	l, _ := m["line"].(float64)
	c, _ := m["column"].(float64)
	return Position{Line: int(l), Column: int(c)}
}

func loc(v any) SourceLocation {
	m, _ := v.(map[string]any)
	return SourceLocation{Start: pos(m["start"]), End: pos(m["end"])}
}

func decodeNode(v any) (*Node, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("ast: not a node: %v", v)
	}
	n := &Node{Type: str(m["type"]), Range: rng(m["range"]), Loc: loc(m["loc"])}
	one := func(key string) (*Node, error) { return decodeNode(m[key]) }
	many := func(key string) ([]*Node, error) {
		a, _ := m[key].([]any)
		out := make([]*Node, len(a))
		for i, x := range a {
			c, err := decodeNode(x)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	}
	var err error
	set := func(dst **Node, key string) {
		if err == nil {
			*dst, err = one(key)
		}
	}
	setList := func(dst *[]*Node, key string) {
		if err == nil {
			*dst, err = many(key)
		}
	}
	b := func(key string) bool { x, _ := m[key].(bool); return x }

	switch n.Type {
	case "Identifier", "PrivateIdentifier", "JSXIdentifier":
		n.Name = str(m["name"])
	case "Literal":
		n.Raw = str(m["raw"])
		if r, ok := m["regex"].(map[string]any); ok {
			n.LitKind = LitRegExp
			n.Regex = &Regex{Pattern: str(r["pattern"]), Flags: str(r["flags"])}
			n.RegexValueNull = m["value"] == nil
		} else if bi, ok := m["bigint"].(string); ok {
			n.LitKind = LitBigInt
			n.Bigint = bi
		} else {
			switch x := m["value"].(type) {
			case nil:
				n.LitKind = LitNull
			case string:
				n.LitKind = LitString
				n.Str = x
			case bool:
				n.LitKind = LitBool
				n.Bool = x
			case float64:
				n.LitKind = LitNumber
				n.Num = x
			case map[string]any:
				n.LitKind = LitNumber
				n.Num = parseJSNumber(str(x["$num"]))
			}
		}
	case "JSXText":
		n.Str = str(m["value"])
		n.Raw = str(m["raw"])
	case "TemplateElement":
		val, _ := m["value"].(map[string]any)
		n.Raw = str(val["raw"])
		if c, ok := val["cooked"].(string); ok {
			n.Cooked = c
		} else {
			n.CookedNull = true
		}
		n.Tail = b("tail")
	}
	if op, ok := m["operator"].(string); ok {
		n.Operator = op
	}
	n.Prefix = b("prefix")
	n.Optional = b("optional")
	n.Computed = b("computed")
	n.Async = b("async")
	n.Generator = b("generator")
	n.Method = b("method")
	n.Shorthand = b("shorthand")
	n.Static = b("static")
	n.Delegate = b("delegate")
	n.Await = b("await")
	n.SelfClosing = b("selfClosing")
	n.Kind = str(m["kind"])
	n.SourceType = str(m["sourceType"])
	if d, ok := m["directive"].(string); ok {
		n.Directive, n.HasDirective = d, true
	}
	for _, k := range VisitorKeys[n.Type] {
		switch k {
		case "body":
			if _, isList := m["body"].([]any); isList {
				setList(&n.BodyList, "body")
			} else {
				set(&n.Body, "body")
			}
		case "consequent":
			if n.Type == "SwitchCase" {
				setList(&n.ConsequentList, "consequent")
			} else {
				set(&n.Consequent, "consequent")
			}
		case "expression":
			if n.Type == "ArrowFunctionExpression" {
				continue
			}
			set(&n.Expression, "expression")
		case "name":
			set(&n.NameNode, "name")
		case "value":
			set(&n.Value, "value")
		default:
			c, list, isList := n.Field(k)
			_ = c
			_ = list
			if isList {
				setList(listField(n, k), k)
			} else {
				set(oneField(n, k), k)
			}
		}
	}
	if n.Type == "ArrowFunctionExpression" {
		n.ExpressionBody = b("expression")
	}
	// acorn uses one object for `local` and `exported` in `export {x}` and for `imported` and
	// `local` in `import {x}`; equal ranges mean it was one object.
	if err == nil && n.Local != nil {
		if n.Exported != nil && n.Exported.Range == n.Local.Range {
			n.Exported = n.Local
		}
		if n.Imported != nil && n.Imported.Range == n.Local.Range {
			n.Imported = n.Local
		}
	}
	return n, err
}

func listField(n *Node, k string) *[]*Node {
	switch k {
	case "elements":
		return &n.Elements
	case "params":
		return &n.Params
	case "arguments":
		return &n.Arguments
	case "attributes":
		return &n.Attributes
	case "specifiers":
		return &n.Specifiers
	case "children":
		return &n.Children
	case "properties":
		return &n.Properties
	case "expressions":
		return &n.Expressions
	case "cases":
		return &n.Cases
	case "quasis":
		return &n.Quasis
	case "declarations":
		return &n.Declarations
	}
	panic("ast: list key " + k)
}

func oneField(n *Node, k string) **Node {
	switch k {
	case "left":
		return &n.Left
	case "right":
		return &n.Right
	case "argument":
		return &n.Argument
	case "label":
		return &n.Label
	case "callee":
		return &n.Callee
	case "param":
		return &n.Param
	case "id":
		return &n.ID
	case "superClass":
		return &n.SuperClass
	case "test":
		return &n.Test
	case "alternate":
		return &n.Alternate
	case "exported":
		return &n.Exported
	case "source":
		return &n.Source
	case "declaration":
		return &n.Declaration
	case "local":
		return &n.Local
	case "init":
		return &n.Init
	case "update":
		return &n.Update
	case "key":
		return &n.Key
	case "options":
		return &n.Options
	case "imported":
		return &n.Imported
	case "openingElement":
		return &n.OpeningElement
	case "closingElement":
		return &n.ClosingElement
	case "openingFragment":
		return &n.OpeningFragment
	case "closingFragment":
		return &n.ClosingFragment
	case "object":
		return &n.Object
	case "property":
		return &n.Property
	case "namespace":
		return &n.Namespace
	case "meta":
		return &n.Meta
	case "discriminant":
		return &n.Discriminant
	case "tag":
		return &n.Tag
	case "quasi":
		return &n.Quasi
	case "block":
		return &n.Block
	case "handler":
		return &n.Handler
	case "finalizer":
		return &n.Finalizer
	}
	panic("ast: key " + k)
}

func parseJSNumber(s string) float64 {
	switch s {
	case "NaN":
		return math.NaN()
	case "Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}
