package ast

// VisitorKeys is eslint-visitor-keys 5.0.1's KEYS: the child properties of each node type, in
// the order ESLint's traverser visits them.
var VisitorKeys = map[string][]string{
	"ArrayExpression":            {"elements"},
	"ArrayPattern":               {"elements"},
	"ArrowFunctionExpression":    {"params", "body"},
	"AssignmentExpression":       {"left", "right"},
	"AssignmentPattern":          {"left", "right"},
	"AwaitExpression":            {"argument"},
	"BinaryExpression":           {"left", "right"},
	"BlockStatement":             {"body"},
	"BreakStatement":             {"label"},
	"CallExpression":             {"callee", "arguments"},
	"CatchClause":                {"param", "body"},
	"ChainExpression":            {"expression"},
	"ClassBody":                  {"body"},
	"ClassDeclaration":           {"id", "superClass", "body"},
	"ClassExpression":            {"id", "superClass", "body"},
	"ConditionalExpression":      {"test", "consequent", "alternate"},
	"ContinueStatement":          {"label"},
	"DebuggerStatement":          {},
	"DoWhileStatement":           {"body", "test"},
	"EmptyStatement":             {},
	"ExperimentalRestProperty":   {"argument"},
	"ExperimentalSpreadProperty": {"argument"},
	"ExportAllDeclaration":       {"exported", "source", "attributes"},
	"ExportDefaultDeclaration":   {"declaration"},
	"ExportNamedDeclaration":     {"declaration", "specifiers", "source", "attributes"},
	"ExportSpecifier":            {"local", "exported"},
	"ExpressionStatement":        {"expression"},
	"ForInStatement":             {"left", "right", "body"},
	"ForOfStatement":             {"left", "right", "body"},
	"ForStatement":               {"init", "test", "update", "body"},
	"FunctionDeclaration":        {"id", "params", "body"},
	"FunctionExpression":         {"id", "params", "body"},
	"Identifier":                 {},
	"IfStatement":                {"test", "consequent", "alternate"},
	"ImportAttribute":            {"key", "value"},
	"ImportDeclaration":          {"specifiers", "source", "attributes"},
	"ImportDefaultSpecifier":     {"local"},
	"ImportExpression":           {"source", "options"},
	"ImportNamespaceSpecifier":   {"local"},
	"ImportSpecifier":            {"imported", "local"},
	"JSXAttribute":               {"name", "value"},
	"JSXClosingElement":          {"name"},
	"JSXClosingFragment":         {},
	"JSXElement":                 {"openingElement", "children", "closingElement"},
	"JSXEmptyExpression":         {},
	"JSXExpressionContainer":     {"expression"},
	"JSXFragment":                {"openingFragment", "children", "closingFragment"},
	"JSXIdentifier":              {},
	"JSXMemberExpression":        {"object", "property"},
	"JSXNamespacedName":          {"namespace", "name"},
	"JSXOpeningElement":          {"name", "attributes"},
	"JSXOpeningFragment":         {},
	"JSXSpreadAttribute":         {"argument"},
	"JSXSpreadChild":             {"expression"},
	"JSXText":                    {},
	"LabeledStatement":           {"label", "body"},
	"Literal":                    {},
	"LogicalExpression":          {"left", "right"},
	"MemberExpression":           {"object", "property"},
	"MetaProperty":               {"meta", "property"},
	"MethodDefinition":           {"key", "value"},
	"NewExpression":              {"callee", "arguments"},
	"ObjectExpression":           {"properties"},
	"ObjectPattern":              {"properties"},
	"PrivateIdentifier":          {},
	"Program":                    {"body"},
	"Property":                   {"key", "value"},
	"PropertyDefinition":         {"key", "value"},
	"RestElement":                {"argument"},
	"ReturnStatement":            {"argument"},
	"SequenceExpression":         {"expressions"},
	"SpreadElement":              {"argument"},
	"StaticBlock":                {"body"},
	"Super":                      {},
	"SwitchCase":                 {"test", "consequent"},
	"SwitchStatement":            {"discriminant", "cases"},
	"TaggedTemplateExpression":   {"tag", "quasi"},
	"TemplateElement":            {},
	"TemplateLiteral":            {"quasis", "expressions"},
	"ThisExpression":             {},
	"ThrowStatement":             {"argument"},
	"TryStatement":               {"block", "handler", "finalizer"},
	"UnaryExpression":            {"argument"},
	"UpdateExpression":           {"argument"},
	"VariableDeclaration":        {"declarations"},
	"VariableDeclarator":         {"id", "init"},
	"WhileStatement":             {"test", "body"},
	"WithStatement":              {"object", "body"},
	"YieldExpression":            {"argument"},
}

// Field returns the child (one) or children (many, with isList) under an ESTree property name
// of the node's type. The key must be one of VisitorKeys[n.Type].
func (n *Node) Field(key string) (one *Node, many []*Node, isList bool) {
	switch key {
	case "elements":
		return nil, n.Elements, true
	case "params":
		return nil, n.Params, true
	case "body":
		switch n.Type {
		case "Program", "BlockStatement", "ClassBody", "StaticBlock":
			return nil, n.BodyList, true
		}
		return n.Body, nil, false
	case "left":
		return n.Left, nil, false
	case "right":
		return n.Right, nil, false
	case "argument":
		return n.Argument, nil, false
	case "label":
		return n.Label, nil, false
	case "callee":
		return n.Callee, nil, false
	case "arguments":
		return nil, n.Arguments, true
	case "param":
		return n.Param, nil, false
	case "expression":
		return n.Expression, nil, false
	case "id":
		return n.ID, nil, false
	case "superClass":
		return n.SuperClass, nil, false
	case "test":
		return n.Test, nil, false
	case "consequent":
		if n.Type == "SwitchCase" {
			return nil, n.ConsequentList, true
		}
		return n.Consequent, nil, false
	case "alternate":
		return n.Alternate, nil, false
	case "exported":
		return n.Exported, nil, false
	case "source":
		return n.Source, nil, false
	case "attributes":
		return nil, n.Attributes, true
	case "declaration":
		return n.Declaration, nil, false
	case "specifiers":
		return nil, n.Specifiers, true
	case "local":
		return n.Local, nil, false
	case "init":
		return n.Init, nil, false
	case "update":
		return n.Update, nil, false
	case "key":
		return n.Key, nil, false
	case "value":
		return n.Value, nil, false
	case "options":
		return n.Options, nil, false
	case "imported":
		return n.Imported, nil, false
	case "name":
		return n.NameNode, nil, false
	case "openingElement":
		return n.OpeningElement, nil, false
	case "children":
		return nil, n.Children, true
	case "closingElement":
		return n.ClosingElement, nil, false
	case "openingFragment":
		return n.OpeningFragment, nil, false
	case "closingFragment":
		return n.ClosingFragment, nil, false
	case "object":
		return n.Object, nil, false
	case "property":
		return n.Property, nil, false
	case "namespace":
		return n.Namespace, nil, false
	case "meta":
		return n.Meta, nil, false
	case "properties":
		return nil, n.Properties, true
	case "expressions":
		return nil, n.Expressions, true
	case "discriminant":
		return n.Discriminant, nil, false
	case "cases":
		return nil, n.Cases, true
	case "tag":
		return n.Tag, nil, false
	case "quasi":
		return n.Quasi, nil, false
	case "quasis":
		return nil, n.Quasis, true
	case "block":
		return n.Block, nil, false
	case "handler":
		return n.Handler, nil, false
	case "finalizer":
		return n.Finalizer, nil, false
	case "declarations":
		return nil, n.Declarations, true
	}
	panic("ast: unknown key " + key)
}

// EachChild calls fn on every non-nil child of n, in visitor-key order (holes in arrays are
// skipped, as ESLint's traverser skips them).
func (n *Node) EachChild(fn func(child *Node)) {
	for _, k := range VisitorKeys[n.Type] {
		one, many, isList := n.Field(k)
		if isList {
			for _, c := range many {
				if c != nil {
					fn(c)
				}
			}
		} else if one != nil {
			fn(one)
		}
	}
}

// Children returns EachChild's nodes as a slice.
func (n *Node) ChildNodes() []*Node {
	var out []*Node
	n.EachChild(func(c *Node) { out = append(out, c) })
	return out
}

// SetParents sets Parent on every node below root (root's own Parent is left alone).
func SetParents(root *Node) {
	root.EachChild(func(c *Node) {
		c.Parent = root
		SetParents(c)
	})
}

// WTF8 appends the UTF-16 code unit sequence's text to dst: pairs as one code point, lone
// surrogates as their three-byte (WTF-8) form.
func WTF8(dst []byte, units []uint16) []byte {
	for i := 0; i < len(units); i++ {
		u := rune(units[i])
		if u >= 0xD800 && u <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
			u = 0x10000 + (u-0xD800)<<10 + (rune(units[i+1]) - 0xDC00)
			i++
		}
		dst = appendRune(dst, u)
	}
	return dst
}

func appendRune(dst []byte, r rune) []byte {
	switch {
	case r < 0x80:
		return append(dst, byte(r))
	case r < 0x800:
		return append(dst, 0xC0|byte(r>>6), 0x80|byte(r)&0x3F)
	case r < 0x10000:
		return append(dst, 0xE0|byte(r>>12), 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F)
	}
	return append(dst, 0xF0|byte(r>>18), 0x80|byte(r>>12)&0x3F, 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F)
}

// UTF16 returns s (UTF-8 or WTF-8) as UTF-16 code units.
func UTF16(s string) []uint16 {
	out := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		c := s[i]
		var r rune
		var n int
		switch {
		case c < 0x80:
			r, n = rune(c), 1
		case c < 0xE0 && i+1 < len(s):
			r, n = rune(c&0x1F)<<6|rune(s[i+1]&0x3F), 2
		case c < 0xF0 && i+2 < len(s):
			r, n = rune(c&0x0F)<<12|rune(s[i+1]&0x3F)<<6|rune(s[i+2]&0x3F), 3
		case i+3 < len(s):
			r, n = rune(c&0x07)<<18|rune(s[i+1]&0x3F)<<12|rune(s[i+2]&0x3F)<<6|rune(s[i+3]&0x3F), 4
		default:
			r, n = 0xFFFD, 1
		}
		i += n
		if r >= 0x10000 {
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		} else {
			out = append(out, uint16(r))
		}
	}
	return out
}
