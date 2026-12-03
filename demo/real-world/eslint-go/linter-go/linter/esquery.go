// Ports eslint/lib/linter/esquery.js (ESLint 10.15.0) and the parts of esquery 1.7.0
// (node_modules/esquery/dist/esquery.esm.js: its selector grammar and `matches`) that ESLint
// runs, with languages/js's matchesSelectorClass.

package linter

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
)

// selector is a node of esquery's selector AST.
type selector struct {
	typ       string // wildcard identifier field matches compound not has child descendant sibling adjacent attribute nth-child nth-last-child class exactNode
	value     string // identifier, wildcard
	name      string // field, attribute, class
	selectors []*selector
	left      *selector
	right     *selector
	subject   bool
	// attribute
	operator string // "", "=", "!=", "<", "<=", ">", ">="
	valType  string // "literal", "regexp", "type"
	valStr   string // literal as text ("".concat(value)), type name
	valNum   float64
	valIsNum bool
	re       *regexp.Regexp
	index    int // nth-child
}

// parsedSelector is ESQueryParsedSelector.
type parsedSelector struct {
	source          string
	isExit          bool
	root            *selector
	nodeTypes       []string // nil: any type
	attributeCount  int
	identifierCount int
	alwaysMatches   bool
}

func (a *parsedSelector) compare(b *parsedSelector) int {
	if d := a.attributeCount - b.attributeCount; d != 0 {
		return d
	}
	if d := a.identifierCount - b.identifierCount; d != 0 {
		return d
	}
	if a.source <= b.source {
		return -1
	}
	return 1
}

var selectorCache = map[string]*parsedSelector{}

func unionTypes(lists ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, t := range l {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func intersectionTypes(lists ...[]string) []string {
	if len(lists) == 0 {
		return []string{}
	}
	result := unionTypes(lists[0])
	for _, l := range lists[1:] {
		var next []string
		for _, x := range result {
			for _, y := range l {
				if x == y {
					next = append(next, x)
					break
				}
			}
		}
		result = next
	}
	if result == nil {
		result = []string{}
	}
	return result
}

func analyzeParsedSelector(root *selector) (nodeTypes []string, attributeCount, identifierCount int) {
	var analyze func(s *selector) []string
	analyze = func(s *selector) []string {
		switch s.typ {
		case "identifier":
			identifierCount++
			return []string{s.value}
		case "not":
			for _, x := range s.selectors {
				analyze(x)
			}
			return nil
		case "matches":
			var lists [][]string
			all := true
			for _, x := range s.selectors {
				t := analyze(x)
				if t == nil {
					all = false
				}
				lists = append(lists, t)
			}
			if all {
				return unionTypes(lists...)
			}
			return nil
		case "compound":
			var lists [][]string
			for _, x := range s.selectors {
				if t := analyze(x); t != nil {
					lists = append(lists, t)
				}
			}
			if len(lists) == 0 {
				return nil
			}
			return intersectionTypes(lists...)
		case "attribute", "field", "nth-child", "nth-last-child":
			attributeCount++
			return nil
		case "child", "descendant", "sibling", "adjacent":
			analyze(s.left)
			return analyze(s.right)
		case "class":
			if s.name == "function" {
				return []string{"FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression"}
			}
			return nil
		}
		return nil
	}
	nodeTypes = analyze(root)
	return
}

func isAlwaysMatchingSelector(s *selector) bool {
	switch s.typ {
	case "identifier", "wildcard":
		return true
	case "matches":
		for _, x := range s.selectors {
			if !isAlwaysMatchingSelector(x) {
				return false
			}
		}
		return true
	}
	return false
}

func isSimpleIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

// parseSelector is esquery.js's parse.
func parseSelector(source string) *parsedSelector {
	if p, ok := selectorCache[source]; ok {
		return p
	}
	clean := strings.TrimSuffix(source, ":exit")
	var root *selector
	switch {
	case clean == "*":
		root = &selector{typ: "wildcard", value: "*"}
	case isSimpleIdentifier(clean):
		root = &selector{typ: "identifier", value: clean}
	default:
		p := &selParser{s: clean}
		root = p.parse()
	}
	nodeTypes, ac, ic := analyzeParsedSelector(root)
	result := &parsedSelector{
		source:          source,
		isExit:          strings.HasSuffix(source, ":exit"),
		root:            root,
		nodeTypes:       nodeTypes,
		attributeCount:  ac,
		identifierCount: ic,
		alwaysMatches:   isAlwaysMatchingSelector(root),
	}
	selectorCache[source] = result
	return result
}

// selParser parses esquery's selector grammar. A syntax error bails (ESLint throws).
type selParser struct {
	s string
	i int
}

func (p *selParser) fail() {
	rule.Bail("selector syntax %q", p.s)
}

func (p *selParser) ws() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == '\n' || p.s[p.i] == '\r') {
		p.i++
	}
}

func (p *selParser) parse() *selector {
	p.ws()
	ss := p.selectors()
	p.ws()
	if p.i != len(p.s) {
		p.fail()
	}
	if len(ss) == 1 {
		return ss[0]
	}
	return &selector{typ: "matches", selectors: ss}
}

func (p *selParser) selectors() []*selector {
	ss := []*selector{p.selector()}
	for {
		save := p.i
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			p.ws()
			ss = append(ss, p.selector())
			continue
		}
		p.i = save
		return ss
	}
}

func (p *selParser) selector() *selector {
	result := p.sequence()
	for {
		save := p.i
		op := ""
		p.ws()
		if p.i < len(p.s) {
			switch p.s[p.i] {
			case '>':
				op = "child"
			case '~':
				op = "sibling"
			case '+':
				op = "adjacent"
			}
		}
		if op != "" {
			p.i++
			p.ws()
		} else if save < len(p.s) && p.s[save] == ' ' && p.i > save && p.i < len(p.s) && p.s[p.i] != ',' && p.s[p.i] != ')' {
			op = "descendant"
		} else {
			p.i = save
			return result
		}
		rhs := p.sequence()
		result = &selector{typ: op, left: result, right: rhs}
	}
}

func (p *selParser) sequence() *selector {
	subject := false
	if p.i < len(p.s) && p.s[p.i] == '!' {
		subject = true
		p.i++
	}
	var atoms []*selector
	for {
		a := p.atom()
		if a == nil {
			break
		}
		atoms = append(atoms, a)
	}
	if len(atoms) == 0 {
		p.fail()
	}
	var b *selector
	if len(atoms) == 1 {
		b = atoms[0]
	} else {
		b = &selector{typ: "compound", selectors: atoms}
	}
	if subject {
		b.subject = true
	}
	return b
}

func isIdentChar(c byte) bool {
	return !strings.ContainsRune(" [],():#!=><~+.", rune(c)) && c != '\t' && c != '\n' && c != '\r'
}

func (p *selParser) identifierName() string {
	start := p.i
	for p.i < len(p.s) && isIdentChar(p.s[p.i]) {
		p.i++
	}
	return p.s[start:p.i]
}

func (p *selParser) atom() *selector {
	if p.i >= len(p.s) {
		return nil
	}
	switch c := p.s[p.i]; {
	case c == '*':
		p.i++
		return &selector{typ: "wildcard", value: "*"}
	case c == '#' || isIdentChar(c):
		if c == '#' {
			p.i++
		}
		name := p.identifierName()
		if name == "" {
			p.fail()
		}
		return &selector{typ: "identifier", value: name}
	case c == '[':
		p.i++
		p.ws()
		a := p.attrValue()
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != ']' {
			p.fail()
		}
		p.i++
		return a
	case c == '.':
		p.i++
		name := p.identifierName()
		if name == "" {
			p.fail()
		}
		for p.i < len(p.s) && p.s[p.i] == '.' {
			p.i++
			n := p.identifierName()
			if n == "" {
				p.fail()
			}
			name += "." + n
		}
		return &selector{typ: "field", name: name}
	case c == ':':
		rest := p.s[p.i:]
		for _, f := range []struct{ prefix, typ string }{{":not(", "not"}, {":matches(", "matches"}, {":is(", "matches"}, {":has(", "has"}} {
			if strings.HasPrefix(rest, f.prefix) {
				if f.typ == "has" {
					rule.Bail("selector :has")
				}
				p.i += len(f.prefix)
				p.ws()
				ss := p.selectors()
				p.ws()
				if p.i >= len(p.s) || p.s[p.i] != ')' {
					p.fail()
				}
				p.i++
				return &selector{typ: f.typ, selectors: ss}
			}
		}
		if strings.HasPrefix(rest, ":first-child") {
			p.i += len(":first-child")
			return &selector{typ: "nth-child", index: 1}
		}
		if strings.HasPrefix(rest, ":last-child") {
			p.i += len(":last-child")
			return &selector{typ: "nth-last-child", index: 1}
		}
		for _, f := range []struct{ prefix, typ string }{{":nth-child(", "nth-child"}, {":nth-last-child(", "nth-last-child"}} {
			if strings.HasPrefix(rest, f.prefix) {
				p.i += len(f.prefix)
				p.ws()
				start := p.i
				for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
					p.i++
				}
				if p.i == start {
					p.fail()
				}
				n, _ := strconv.Atoi(p.s[start:p.i])
				p.ws()
				if p.i >= len(p.s) || p.s[p.i] != ')' {
					p.fail()
				}
				p.i++
				return &selector{typ: f.typ, index: n}
			}
		}
		p.i++
		name := p.identifierName()
		if name == "" {
			p.fail()
		}
		return &selector{typ: "class", name: name}
	}
	return nil
}

func (p *selParser) attrName() string {
	name := p.identifierName()
	if name == "" {
		p.fail()
	}
	for p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		n := p.identifierName()
		if n == "" {
			p.fail()
		}
		name += "." + n
	}
	return name
}

func (p *selParser) attrValue() *selector {
	name := p.attrName()
	p.ws()
	a := &selector{typ: "attribute", name: name}
	rest := p.s[p.i:]
	// attrEqOps followed by type(...) or a regex
	eqOp := ""
	switch {
	case strings.HasPrefix(rest, "!="):
		eqOp = "!="
	case strings.HasPrefix(rest, "="):
		eqOp = "="
	}
	if eqOp != "" {
		save := p.i
		p.i += len(eqOp)
		p.ws()
		if strings.HasPrefix(p.s[p.i:], "type(") {
			p.i += len("type(")
			p.ws()
			start := p.i
			for p.i < len(p.s) && p.s[p.i] != ' ' && p.s[p.i] != ')' {
				p.i++
			}
			t := p.s[start:p.i]
			p.ws()
			if t == "" || p.i >= len(p.s) || p.s[p.i] != ')' {
				p.fail()
			}
			p.i++
			a.operator, a.valType, a.valStr = eqOp, "type", t
			return a
		}
		if p.i < len(p.s) && p.s[p.i] == '/' {
			end := strings.IndexByte(p.s[p.i+1:], '/')
			if end > 0 {
				pattern := p.s[p.i+1 : p.i+1+end]
				p.i += end + 2
				flags := ""
				for p.i < len(p.s) && strings.IndexByte("imsu", p.s[p.i]) >= 0 {
					flags += string(p.s[p.i])
					p.i++
				}
				goFlags := ""
				for _, f := range flags {
					switch f {
					case 'i':
						goFlags += "i"
					case 'm':
						goFlags += "m"
					case 's':
						goFlags += "s"
					}
				}
				expr := pattern
				if goFlags != "" {
					expr = "(?" + goFlags + ")" + pattern
				}
				re, err := regexp.Compile(expr)
				if err != nil {
					rule.Bail("selector regex %q", pattern)
				}
				a.operator, a.valType, a.re = eqOp, "regexp", re
				return a
			}
		}
		p.i = save
	}
	// attrOps: [><!]? "=" / [><]
	op := ""
	switch {
	case strings.HasPrefix(rest, "!="), strings.HasPrefix(rest, "<="), strings.HasPrefix(rest, ">="):
		op = rest[:2]
	case strings.HasPrefix(rest, "="), strings.HasPrefix(rest, "<"), strings.HasPrefix(rest, ">"):
		op = rest[:1]
	}
	if op == "" {
		return a
	}
	p.i += len(op)
	p.ws()
	a.operator, a.valType = op, "literal"
	if p.i >= len(p.s) {
		p.fail()
	}
	switch c := p.s[p.i]; {
	case c == '"' || c == '\'':
		p.i++
		var b strings.Builder
		for {
			if p.i >= len(p.s) {
				p.fail()
			}
			ch := p.s[p.i]
			if ch == c {
				p.i++
				break
			}
			if ch == '\\' && p.i+1 < len(p.s) {
				b.WriteByte(p.s[p.i+1])
				p.i += 2
				continue
			}
			b.WriteByte(ch)
			p.i++
		}
		a.valStr = b.String()
	case c >= '0' && c <= '9' || c == '.':
		start := p.i
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
		if p.i < len(p.s) && p.s[p.i] == '.' {
			p.i++
			for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
				p.i++
			}
		}
		f, err := strconv.ParseFloat(p.s[start:p.i], 64)
		if err != nil {
			p.fail()
		}
		a.valNum, a.valIsNum, a.valStr = f, true, jsval.NumberToString(f)
	default:
		name := p.identifierName()
		if name == "" {
			p.fail()
		}
		a.valStr = name
	}
	return a
}

// ---- matching ----

// matches is esquery's matches(node, selector, ancestry, options) with ESLint's options
// (visitor keys, matchClass from languages/js).
func matches(node *ast.Node, s *selector, ancestry []*ast.Node) bool {
	if s == nil {
		return true
	}
	switch s.typ {
	case "wildcard":
		return true
	case "identifier":
		return strings.ToLower(s.value) == strings.ToLower(node.Type)
	case "exactNode":
		return len(ancestry) == 0
	case "field":
		path := strings.Split(s.name, ".")
		if len(path)-1 >= len(ancestry) {
			return false
		}
		return inPath(node, ancestry[len(path)-1], path, 0)
	case "matches":
		for _, x := range s.selectors {
			if matches(node, x, ancestry) {
				return true
			}
		}
		return false
	case "compound":
		for _, x := range s.selectors {
			if !matches(node, x, ancestry) {
				return false
			}
		}
		return true
	case "not":
		for _, x := range s.selectors {
			if matches(node, x, ancestry) {
				return false
			}
		}
		return true
	case "child":
		if len(ancestry) > 0 && matches(node, s.right, ancestry) {
			return matches(ancestry[0], s.left, ancestry[1:])
		}
		return false
	case "descendant":
		if matches(node, s.right, ancestry) {
			for i := range ancestry {
				if matches(ancestry[i], s.left, ancestry[i+1:]) {
					return true
				}
			}
		}
		return false
	case "attribute":
		return matchAttribute(node, s)
	case "sibling":
		return matches(node, s.right, ancestry) && sibling(node, s.left, ancestry, true) ||
			s.left.subject && matches(node, s.left, ancestry) && sibling(node, s.right, ancestry, false)
	case "adjacent":
		return matches(node, s.right, ancestry) && adjacent(node, s.left, ancestry, true) ||
			s.right.subject && matches(node, s.left, ancestry) && adjacent(node, s.right, ancestry, false)
	case "nth-child":
		return nthChild(node, ancestry, s.index)
	case "nth-last-child":
		return nthChild(node, ancestry, -s.index)
	case "class":
		return matchesSelectorClass(s.name, node, ancestry)
	}
	rule.Bail("selector type %s", s.typ)
	return false
}

// matchesSelectorClass is languages/js's matchesSelectorClass.
func matchesSelectorClass(className string, node *ast.Node, ancestry []*ast.Node) bool {
	t := node.Type
	switch strings.ToLower(className) {
	case "statement":
		if strings.HasSuffix(t, "Statement") {
			return true
		}
		return strings.HasSuffix(t, "Declaration")
	case "declaration":
		return strings.HasSuffix(t, "Declaration")
	case "pattern":
		if strings.HasSuffix(t, "Pattern") {
			return true
		}
		fallthrough
	case "expression":
		return strings.HasSuffix(t, "Expression") || strings.HasSuffix(t, "Literal") ||
			(t == "Identifier" && (len(ancestry) == 0 || ancestry[0].Type != "MetaProperty")) || t == "MetaProperty"
	case "function":
		return t == "FunctionDeclaration" || t == "FunctionExpression" || t == "ArrowFunctionExpression"
	}
	rule.Bail("Unknown class name: %s", className)
	return false
}

// inPath is esquery's inPath.
func inPath(node *ast.Node, ancestor any, path []string, from int) bool {
	current := ancestor
	for i := from; i < len(path); i++ {
		if jsval.IsNullish(current) {
			return false
		}
		field := getProp(current, path[i])
		if arr, ok := field.([]any); ok {
			for _, x := range arr {
				if inPath(node, x, path, i+1) {
					return true
				}
			}
			return false
		}
		current = field
	}
	n, ok := current.(*ast.Node)
	return ok && n == node
}

func nodeList(list []*ast.Node) []any {
	out := make([]any, len(list))
	for i, n := range list {
		if n == nil {
			out[i] = nil
		} else {
			out[i] = n
		}
	}
	return out
}

func hasChildKey(t, key string) bool {
	for _, k := range ast.VisitorKeys[t] {
		if k == key {
			return true
		}
	}
	return false
}

// getProp is `obj[key]` for the values a selector path walks: nodes, arrays, objects.
func getProp(obj any, key string) any {
	switch x := obj.(type) {
	case *ast.Node:
		return nodeProp(x, key)
	case []any:
		if key == "length" {
			return float64(len(x))
		}
		if i, ok := jsval.ArrayIndex(key); ok && int(i) < len(x) {
			return x[i]
		}
		return jsval.Undefined
	case *jsval.Object:
		return x.Value(key)
	case string:
		if key == "length" {
			return float64(len(ast.UTF16(x)))
		}
	}
	return jsval.Undefined
}

// nodeProp is `node[key]` on an espree node.
func nodeProp(n *ast.Node, key string) any {
	if hasChildKey(n.Type, key) {
		one, many, isList := childField(n, key)
		if isList {
			return nodeList(many)
		}
		if one == nil {
			return nil
		}
		return one
	}
	switch key {
	case "type":
		return n.Type
	case "range":
		return []any{float64(n.Range[0]), float64(n.Range[1])}
	case "start":
		return float64(n.Range[0])
	case "end":
		return float64(n.Range[1])
	case "parent":
		if n.Parent == nil {
			return jsval.Undefined
		}
		return n.Parent
	}
	switch n.Type {
	case "Identifier", "PrivateIdentifier", "JSXIdentifier":
		if key == "name" {
			return n.Name
		}
	case "Literal":
		switch key {
		case "raw":
			return n.Raw
		case "value":
			switch n.LitKind {
			case ast.LitString:
				return n.Str
			case ast.LitNumber:
				return n.Num
			case ast.LitBool:
				return n.Bool
			case ast.LitNull:
				return nil
			case ast.LitRegExp:
				if n.RegexValueNull {
					return nil
				}
				return regexValue{n.Regex}
			case ast.LitBigInt:
				return bigintValue(n.Bigint)
			}
		case "regex":
			if n.LitKind == ast.LitRegExp {
				return jsval.Obj("pattern", n.Regex.Pattern, "flags", n.Regex.Flags)
			}
		case "bigint":
			if n.LitKind == ast.LitBigInt {
				return n.Bigint
			}
		}
	case "JSXText":
		switch key {
		case "value":
			return n.Str
		case "raw":
			return n.Raw
		}
	case "TemplateElement":
		switch key {
		case "value":
			cooked := any(n.Cooked)
			if n.CookedNull {
				cooked = nil
			}
			return jsval.Obj("raw", n.Raw, "cooked", cooked)
		case "tail":
			return n.Tail
		}
	case "UnaryExpression", "UpdateExpression":
		switch key {
		case "operator":
			return n.Operator
		case "prefix":
			return n.Prefix
		}
	case "BinaryExpression", "LogicalExpression", "AssignmentExpression":
		if key == "operator" {
			return n.Operator
		}
	case "MemberExpression":
		switch key {
		case "computed":
			return n.Computed
		case "optional":
			return n.Optional
		}
	case "CallExpression":
		if key == "optional" {
			return n.Optional
		}
	case "Property":
		switch key {
		case "computed":
			return n.Computed
		case "method":
			return n.Method
		case "shorthand":
			return n.Shorthand
		case "kind":
			return n.Kind
		}
	case "MethodDefinition", "PropertyDefinition":
		switch key {
		case "computed":
			return n.Computed
		case "static":
			return n.Static
		case "kind":
			if n.Type == "MethodDefinition" {
				return n.Kind
			}
		}
	case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression":
		switch key {
		case "async":
			return n.Async
		case "generator":
			return n.Generator
		case "expression":
			return n.Type == "ArrowFunctionExpression" && n.ExpressionBody
		}
	case "VariableDeclaration":
		if key == "kind" {
			return n.Kind
		}
	case "YieldExpression":
		if key == "delegate" {
			return n.Delegate
		}
	case "Program":
		if key == "sourceType" {
			return n.SourceType
		}
	case "ExpressionStatement":
		if key == "directive" && n.HasDirective {
			return n.Directive
		}
	case "JSXOpeningElement":
		if key == "selfClosing" {
			return n.SelfClosing
		}
	case "ImportDeclaration", "ExportNamedDeclaration", "ExportAllDeclaration":
		if key == "importKind" || key == "exportKind" {
			return jsval.Undefined
		}
	}
	return jsval.Undefined
}

// childField returns a child property by its ESTree name.
func childField(n *ast.Node, key string) (*ast.Node, []*ast.Node, bool) {
	switch key {
	case "body":
		switch n.Type {
		case "Program", "BlockStatement", "ClassBody", "StaticBlock":
			return nil, n.BodyList, true
		}
		return n.Body, nil, false
	case "consequent":
		if n.Type == "SwitchCase" {
			return nil, n.ConsequentList, true
		}
		return n.Consequent, nil, false
	case "expression":
		return n.Expression, nil, false
	case "name":
		return n.NameNode, nil, false
	case "value":
		return n.Value, nil, false
	}
	return n.Field(key)
}

type regexValue struct{ r *ast.Regex }

type bigintValue string

func sibling(node *ast.Node, s *selector, ancestry []*ast.Node, left bool) bool {
	if len(ancestry) == 0 {
		return false
	}
	parent := ancestry[0]
	for _, k := range ast.VisitorKeys[parent.Type] {
		_, list, isList := childField(parent, k)
		if !isList {
			continue
		}
		start := -1
		for i, x := range list {
			if x == node {
				start = i
				break
			}
		}
		if start < 0 {
			continue
		}
		lo, hi := start+1, len(list)
		if left {
			lo, hi = 0, start
		}
		for k := lo; k < hi; k++ {
			if list[k] != nil && matches(list[k], s, ancestry) {
				return true
			}
		}
	}
	return false
}

func adjacent(node *ast.Node, s *selector, ancestry []*ast.Node, left bool) bool {
	if len(ancestry) == 0 {
		return false
	}
	parent := ancestry[0]
	for _, k := range ast.VisitorKeys[parent.Type] {
		_, list, isList := childField(parent, k)
		if !isList {
			continue
		}
		idx := -1
		for i, x := range list {
			if x == node {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		if left && idx > 0 && list[idx-1] != nil && matches(list[idx-1], s, ancestry) {
			return true
		}
		if !left && idx < len(list)-1 && list[idx+1] != nil && matches(list[idx+1], s, ancestry) {
			return true
		}
	}
	return false
}

func nthChild(node *ast.Node, ancestry []*ast.Node, nth int) bool {
	if nth == 0 || len(ancestry) == 0 {
		return false
	}
	parent := ancestry[0]
	for _, k := range ast.VisitorKeys[parent.Type] {
		_, list, isList := childField(parent, k)
		if !isList {
			continue
		}
		idx := nth - 1
		if nth < 0 {
			idx = len(list) + nth
		}
		if idx >= 0 && idx < len(list) && list[idx] == node {
			return true
		}
	}
	return false
}

// jsConcat is "".concat(v) for the values getPath returns.
func jsConcat(v any) string {
	switch x := v.(type) {
	case *ast.Node:
		return "[object Object]"
	case regexValue:
		return "/" + x.r.Pattern + "/" + x.r.Flags
	case bigintValue:
		return string(x)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if !jsval.IsNullish(e) {
				parts[i] = jsConcat(e)
			}
		}
		return strings.Join(parts, ",")
	}
	return jsval.ToString(v)
}

func jsTypeof(v any) string {
	switch v.(type) {
	case *ast.Node, regexValue, []any:
		return "object"
	case bigintValue:
		return "bigint"
	}
	return jsval.TypeOf(v)
}

func getPath(node *ast.Node, path []string) any {
	var obj any = node
	for _, k := range path {
		if jsval.IsNullish(obj) {
			return obj
		}
		obj = getProp(obj, k)
	}
	return obj
}

// toPrimitiveNumber is ToNumber after ToPrimitive for the relational operators.
func relNumber(v any) float64 {
	switch x := v.(type) {
	case *ast.Node, *jsval.Object, regexValue:
		return math.NaN()
	case []any, bigintValue:
		return jsval.StringToNumber(jsConcat(x))
	}
	return jsval.ToNumber(v)
}

// compareRel is `a OP b` where b is the selector's literal.
func compareRel(a any, s *selector, op string) bool {
	if as, ok := a.(string); ok && !s.valIsNum {
		ua, ub := ast.UTF16(as), ast.UTF16(s.valStr)
		c := 0
		for i := 0; i < len(ua) && i < len(ub); i++ {
			if ua[i] != ub[i] {
				if ua[i] < ub[i] {
					c = -1
				} else {
					c = 1
				}
				break
			}
		}
		if c == 0 {
			c = len(ua) - len(ub)
		}
		switch op {
		case "<":
			return c < 0
		case "<=":
			return c <= 0
		case ">":
			return c > 0
		}
		return c >= 0
	}
	x := relNumber(a)
	y := s.valNum
	if !s.valIsNum {
		y = jsval.StringToNumber(s.valStr)
	}
	switch op {
	case "<":
		return x < y
	case "<=":
		return x <= y
	case ">":
		return x > y
	}
	return x >= y
}

func matchAttribute(node *ast.Node, s *selector) bool {
	path := strings.Split(s.name, ".")
	v := getPath(node, path)
	switch s.operator {
	case "":
		return !jsval.IsNullish(v)
	case "=", "!=":
		var r bool
		switch s.valType {
		case "regexp":
			str, ok := v.(string)
			if s.operator == "=" {
				return ok && s.re.MatchString(str)
			}
			// !selector.value.value.test(getPath(...)): test() stringifies its argument
			return !s.re.MatchString(jsConcat(v))
		case "literal":
			r = s.valStr == jsConcat(v)
		case "type":
			r = s.valStr == jsTypeof(v)
		}
		if s.operator == "=" {
			return r
		}
		return !r
	}
	return compareRel(v, s, s.operator)
}
