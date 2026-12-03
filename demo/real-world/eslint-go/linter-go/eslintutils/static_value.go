// Ports @eslint-community/eslint-utils 4.10.1 index.js: getStaticValue (operations,
// getStaticValueR, getElementValues, isBuiltinGlobal, canBeConsideredConst,
// isEffectivelyConst, hasMutationInProperty, getStaticPropertyNameValue, isGetter) and
// getStringIfConstant.

package eslintutils

import (
	"math"
	"math/big"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/scope"
)

// StaticValue is getStaticValue's result: {value} or {value: undefined, optional: true}.
type StaticValue struct {
	Value    any
	Optional bool
}

// maxDepth bounds the evaluation's nesting: deeper than this, Node.js's stack might overflow
// (getStaticValue then returns null) where the port's does not, so it declines.
const maxDepth = 1000

type evaluator struct {
	scope  *scope.Scope
	active map[*ast.Node]bool
	depth  int
}

// GetStaticValue is getStaticValue(node, initialScope): the value of the node if it is static,
// or nil (JavaScript's null). initialScope may be nil. The error is an *Unsupported when the
// port cannot reproduce the value exactly.
func GetStaticValue(node *ast.Node, initialScope *scope.Scope) (result *StaticValue, err error) {
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case throwSignal:
				result, err = nil, nil
			case *Unsupported:
				result, err = nil, x
			default:
				panic(r)
			}
		}
	}()
	e := &evaluator{scope: initialScope, active: map[*ast.Node]bool{}}
	return e.r(node), nil
}

// GetStringIfConstant is getStringIfConstant(node, initialScope): String(value) of the
// node's static value; ok is false where the JavaScript returns null.
func GetStringIfConstant(node *ast.Node, initialScope *scope.Scope) (s string, ok bool, err error) {
	if node != nil && node.Type == "Literal" && node.LitKind == ast.LitRegExp && node.RegexValueNull {
		return "/" + node.Regex.Pattern + "/" + node.Regex.Flags, true, nil
	}
	v, err := GetStaticValue(node, initialScope)
	if err != nil || v == nil {
		return "", false, err
	}
	return ValueToString(v.Value)
}

// ValueToString is String(value) for a value GetStaticValue returned (ok false where String()
// would throw).
func ValueToString(v any) (s string, ok bool, err error) {
	return protect(func() string { return toString(v) })
}

// protect runs f, turning a JavaScript exception into ok false and a decline into the error.
func protect(f func() string) (s string, ok bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case throwSignal:
				s, ok, err = "", false, nil
			case *Unsupported:
				s, ok, err = "", false, x
			default:
				panic(r)
			}
		}
	}()
	return f(), true, nil
}

func (e *evaluator) r(node *ast.Node) *StaticValue {
	if node == nil {
		return nil
	}
	op, ok := operations[node.Type]
	if !ok {
		return nil
	}
	if e.active[node] {
		// The same node under the same scope again: JavaScript recurses until the stack
		// overflows, and getStaticValue catches the RangeError.
		throwJS("RangeError")
	}
	if e.depth >= maxDepth {
		decline("nesting deeper than %d", maxDepth)
	}
	e.active[node] = true
	e.depth++
	defer func() {
		delete(e.active, node)
		e.depth--
	}()
	return op(e, node)
}

var operations map[string]func(e *evaluator, node *ast.Node) *StaticValue

func init() {
	operations = map[string]func(e *evaluator, node *ast.Node) *StaticValue{
		"ArrayExpression":          (*evaluator).arrayExpression,
		"AssignmentExpression":     (*evaluator).assignmentExpression,
		"BinaryExpression":         (*evaluator).binaryExpression,
		"CallExpression":           (*evaluator).callExpression,
		"ConditionalExpression":    (*evaluator).conditionalExpression,
		"ExpressionStatement":      func(e *evaluator, n *ast.Node) *StaticValue { return e.r(n.Expression) },
		"Identifier":               (*evaluator).identifier,
		"Literal":                  (*evaluator).literal,
		"LogicalExpression":        (*evaluator).logicalExpression,
		"MemberExpression":         (*evaluator).memberExpression,
		"ChainExpression":          (*evaluator).chainExpression,
		"NewExpression":            (*evaluator).newExpression,
		"ObjectExpression":         (*evaluator).objectExpression,
		"SequenceExpression":       func(e *evaluator, n *ast.Node) *StaticValue { return e.r(n.Expressions[len(n.Expressions)-1]) },
		"TaggedTemplateExpression": (*evaluator).taggedTemplateExpression,
		"TemplateLiteral":          (*evaluator).templateLiteral,
		"UnaryExpression":          (*evaluator).unaryExpression,
	}
}

// getElementValues returns the values of a node list (nil when one is not static).
func (e *evaluator) getElementValues(nodeList []*ast.Node) []any {
	valueList := []any{}
	for i, elementNode := range nodeList {
		if elementNode == nil {
			for len(valueList) < i+1 {
				valueList = append(valueList, Hole)
			}
		} else if elementNode.Type == "SpreadElement" {
			argument := e.r(elementNode.Argument)
			if argument == nil {
				return nil
			}
			valueList = append(valueList, iterate(argument.Value)...)
		} else {
			element := e.r(elementNode)
			if element == nil {
				return nil
			}
			valueList = append(valueList, element.Value)
		}
	}
	return valueList
}

// iterate is the spread of an iterable.
func iterate(v any) []any {
	switch x := v.(type) {
	case *Array:
		out := make([]any, len(x.Elems))
		for i, el := range x.Elems {
			if el == Hole {
				el = jsval.Undefined
			}
			out[i] = el
		}
		return out
	case string:
		var out []any
		u := utf16(x)
		for i := 0; i < len(u); i++ {
			if u[i] >= 0xD800 && u[i] <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
				out = append(out, fromUTF16(u[i:i+2]))
				i++
			} else {
				out = append(out, fromUTF16(u[i:i+1]))
			}
		}
		return out
	case *builtinObj:
		decline("spread of a builtin")
	case *jsval.Object, *RegExp, float64, bool, *BigInt, nil:
		throwJS("TypeError")
	}
	if isUndefined(v) {
		throwJS("TypeError")
	}
	decline("spread of %T", v)
	return nil
}

// isBuiltinGlobal checks if a variable is a built-in global.
func isBuiltinGlobal(variable *scope.Variable) bool {
	return variable != nil && len(variable.Defs) == 0 && builtinGlobals[variable.Name]
}

// canBeConsideredConst checks if a variable can be considered as a constant.
func canBeConsideredConst(variable *scope.Variable) bool {
	if len(variable.Defs) != 1 {
		return false
	}
	def := variable.Defs[0]
	return def.Parent != nil && def.Type == "Variable" && (def.Parent.Kind == "const" || isEffectivelyConst(variable))
}

// isEffectivelyConst returns whether the variable is never written to after initialization.
func isEffectivelyConst(variable *scope.Variable) bool {
	refs := variable.References
	inits, reads := 0, 0
	for _, r := range refs {
		if r.Init {
			inits++
		}
		if r.IsReadOnly() {
			reads++
		}
	}
	return inits == 1 && reads+inits == len(refs)
}

// hasMutationInProperty checks if a variable has mutation in its property.
func (e *evaluator) hasMutationInProperty(variable *scope.Variable) bool {
	for _, ref := range variable.References {
		node := ref.Identifier
		for node != nil && node.Parent != nil && node.Parent.Type == "MemberExpression" {
			node = node.Parent
		}
		if node == nil || node.Parent == nil {
			continue
		}
		p := node.Parent
		if (p.Type == "AssignmentExpression" && p.Left == node) || (p.Type == "UpdateExpression" && p.Argument == node) {
			return true
		}
		if p.Type == "CallExpression" && p.Callee == node && node.Type == "MemberExpression" {
			methodName := e.getStaticPropertyNameValue(node)
			if isNameOfMutationArrayMethod(methodName) {
				return true
			}
		}
	}
	return false
}

func isNameOfMutationArrayMethod(methodName *StaticValue) bool {
	if methodName == nil || isNullish(methodName.Value) {
		return false
	}
	name, ok := methodName.Value.(string)
	if !ok {
		return false
	}
	switch name {
	case "copyWithin", "fill", "pop", "push", "reverse", "shift", "sort", "splice", "unshift":
		return true
	}
	return false
}

// getStaticPropertyNameValue gets the static value of the property name of a
// MemberExpression or a Property.
func (e *evaluator) getStaticPropertyNameValue(node *ast.Node) *StaticValue {
	nameNode := node.Property
	if node.Type == "Property" {
		nameNode = node.Key
	}
	if node.Computed {
		return e.r(nameNode)
	}
	if nameNode.Type == "Identifier" {
		return &StaticValue{Value: nameNode.Name}
	}
	if nameNode.Type == "Literal" {
		if nameNode.LitKind == ast.LitBigInt {
			return &StaticValue{Value: nameNode.Bigint}
		}
		return &StaticValue{Value: toString(literalValue(nameNode))}
	}
	return nil
}

// literalValue is a Literal's value (regular expressions as new RegExp objects).
func literalValue(n *ast.Node) any {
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
		return &RegExp{Source: n.Regex.Pattern, Flags: n.Regex.Flags}
	case ast.LitBigInt:
		x, ok := stringToBigInt(n.Bigint)
		if !ok {
			decline("bigint literal %s", n.Bigint)
		}
		return newBig(x)
	}
	decline("literal of kind %d", n.LitKind)
	return nil
}

// isGetter checks if a property is a getter (it walks objects only, as getPropertyDescriptor
// does).
func isGetter(object any, name string) bool {
	if !isObjectLike(object) {
		return false
	}
	_, getter := lookup(object, name)
	return getter
}

// ---------------------------------------------------------------------------
// Operations.

func (e *evaluator) arrayExpression(node *ast.Node) *StaticValue {
	elements := e.getElementValues(node.Elements)
	if elements == nil {
		return nil
	}
	return &StaticValue{Value: &Array{Elems: elements}}
}

func (e *evaluator) assignmentExpression(node *ast.Node) *StaticValue {
	if node.Operator == "=" {
		return e.r(node.Right)
	}
	return nil
}

func (e *evaluator) binaryExpression(node *ast.Node) *StaticValue {
	if node.Operator == "in" || node.Operator == "instanceof" {
		return nil
	}
	left := e.r(node.Left)
	right := e.r(node.Right)
	if left == nil || right == nil {
		return nil
	}
	l, r := left.Value, right.Value
	switch node.Operator {
	case "==":
		return &StaticValue{Value: looseEquals(l, r)}
	case "!=":
		return &StaticValue{Value: !looseEquals(l, r)}
	case "===":
		return &StaticValue{Value: strictEquals(l, r)}
	case "!==":
		return &StaticValue{Value: !strictEquals(l, r)}
	case "<":
		return &StaticValue{Value: lessThan(l, r, true) == 1}
	case "<=":
		return &StaticValue{Value: lessThan(r, l, false) == 0}
	case ">":
		return &StaticValue{Value: lessThan(r, l, false) == 1}
	case ">=":
		return &StaticValue{Value: lessThan(l, r, true) == 0}
	case "+":
		return &StaticValue{Value: add(l, r)}
	case "-", "*", "/", "%", "**", "<<", ">>", ">>>", "|", "^", "&":
		return &StaticValue{Value: numericOp(node.Operator, l, r)}
	}
	return nil
}

// lessThan is IsLessThan(x, y, leftFirst): 1 true, 0 false, -1 undefined.
func lessThan(x, y any, leftFirst bool) int {
	var px, py any
	if leftFirst {
		px = toPrimitive(x, "number")
		py = toPrimitive(y, "number")
	} else {
		py = toPrimitive(y, "number")
		px = toPrimitive(x, "number")
	}
	if sx, ok := px.(string); ok {
		if sy, ok := py.(string); ok {
			if compareUTF16(sx, sy) < 0 {
				return 1
			}
			return 0
		}
		if by, ok := py.(*BigInt); ok {
			n, ok := stringToBigInt(sx)
			if !ok {
				return -1
			}
			return b2i(n.Cmp(by.V) < 0)
		}
	}
	if bx, ok := px.(*BigInt); ok {
		if sy, ok := py.(string); ok {
			n, ok := stringToBigInt(sy)
			if !ok {
				return -1
			}
			return b2i(bx.V.Cmp(n) < 0)
		}
	}
	nx := toNumeric(px)
	ny := toNumeric(py)
	switch a := nx.(type) {
	case float64:
		switch b := ny.(type) {
		case float64:
			if math.IsNaN(a) || math.IsNaN(b) {
				return -1
			}
			return b2i(a < b)
		case *BigInt:
			c := compareBigNumber(b.V, a)
			if c == 2 {
				return -1
			}
			return b2i(c > 0)
		}
	case *BigInt:
		switch b := ny.(type) {
		case float64:
			c := compareBigNumber(a.V, b)
			if c == 2 {
				return -1
			}
			return b2i(c < 0)
		case *BigInt:
			return b2i(a.V.Cmp(b.V) < 0)
		}
	}
	return -1
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// compareUTF16 compares strings by UTF-16 code units.
func compareUTF16(a, b string) int {
	if isASCII(a) && isASCII(b) {
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		}
		return 0
	}
	ua, ub := utf16(a), utf16(b)
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			if ua[i] < ub[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(ua) < len(ub):
		return -1
	case len(ua) > len(ub):
		return 1
	}
	return 0
}

// add is the + operator.
func add(l, r any) any {
	lp := toPrimitive(l, "default")
	rp := toPrimitive(r, "default")
	_, ls := lp.(string)
	_, rs := rp.(string)
	if ls || rs {
		return concat(toString(lp), toString(rp))
	}
	return numericOp("+", lp, rp)
}

// numericOp applies an arithmetic or bitwise operator to ToNumeric of both operands.
func numericOp(op string, l, r any) any {
	ln := toNumeric(l)
	rn := toNumeric(r)
	lb, lIsBig := ln.(*BigInt)
	rb, rIsBig := rn.(*BigInt)
	if lIsBig != rIsBig {
		throwJS("TypeError")
	}
	if lIsBig {
		return newBig(bigOp(op, lb.V, rb.V))
	}
	a, b := ln.(float64), rn.(float64)
	switch op {
	case "+":
		return a + b
	case "-":
		return a - b
	case "*":
		return a * b
	case "/":
		return a / b
	case "%":
		return jsMod(a, b)
	case "**":
		return jsPow(a, b)
	case "<<":
		return float64(toInt32(a) << (toUint32(b) & 31))
	case ">>":
		return float64(toInt32(a) >> (toUint32(b) & 31))
	case ">>>":
		return float64(toUint32(a) >> (toUint32(b) & 31))
	case "|":
		return float64(toInt32(a) | toInt32(b))
	case "^":
		return float64(toInt32(a) ^ toInt32(b))
	case "&":
		return float64(toInt32(a) & toInt32(b))
	}
	decline("operator %s", op)
	return nil
}

// jsMod is Number::remainder.
func jsMod(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) || math.IsInf(a, 0) || b == 0 {
		return math.NaN()
	}
	if math.IsInf(b, 0) || a == 0 {
		return a
	}
	return math.Mod(a, b)
}

// jsPow is Number::exponentiate where its result is exact; it declines elsewhere (V8's pow
// may differ from Go's in the last bit).
func jsPow(base, exp float64) float64 {
	if math.IsNaN(exp) {
		return math.NaN()
	}
	if exp == 0 {
		return 1
	}
	if math.IsNaN(base) {
		return math.NaN()
	}
	if base == math.Trunc(base) && exp == math.Trunc(exp) && exp > 0 && exp <= 1100 && math.Abs(base) < 1<<53 {
		if base == 0 {
			if math.Signbit(base) && math.Mod(exp, 2) == 1 {
				return math.Copysign(0, -1)
			}
			return 0
		}
		x := new(big.Int).Exp(big.NewInt(int64(base)), big.NewInt(int64(exp)), nil)
		if x.CmpAbs(new(big.Int).Lsh(big.NewInt(1), 53)) <= 0 {
			return float64(x.Int64())
		}
		f, acc := new(big.Float).SetInt(x).Float64()
		if acc == big.Exact {
			return f
		}
	}
	decline("exponentiation %v ** %v", base, exp)
	return 0
}

// bigOp is a BigInt operator.
func bigOp(op string, a, b *big.Int) *big.Int {
	z := new(big.Int)
	switch op {
	case "+":
		return z.Add(a, b)
	case "-":
		return z.Sub(a, b)
	case "*":
		return z.Mul(a, b)
	case "/":
		if b.Sign() == 0 {
			throwJS("RangeError")
		}
		return z.Quo(a, b)
	case "%":
		if b.Sign() == 0 {
			throwJS("RangeError")
		}
		return z.Rem(a, b)
	case "**":
		if b.Sign() < 0 {
			throwJS("RangeError")
		}
		if b.BitLen() > 16 || a.BitLen()*int(b.Int64()) > 1<<20 {
			decline("large bigint power")
		}
		return z.Exp(a, b, nil)
	case "<<", ">>":
		if b.BitLen() > 20 {
			decline("large bigint shift")
		}
		n := b.Int64()
		if op == ">>" {
			n = -n
		}
		if n >= 0 {
			if a.BitLen()+int(n) > 1<<20 {
				decline("large bigint shift")
			}
			return z.Lsh(a, uint(n))
		}
		return z.Rsh(a, uint(-n))
	case ">>>":
		throwJS("TypeError")
	case "|":
		return z.Or(a, b)
	case "^":
		return z.Xor(a, b)
	case "&":
		return z.And(a, b)
	}
	decline("bigint operator %s", op)
	return nil
}

func (e *evaluator) callExpression(node *ast.Node) *StaticValue {
	calleeNode := node.Callee
	args := e.getElementValues(node.Arguments)
	if args == nil {
		return nil
	}
	if calleeNode.Type == "MemberExpression" {
		if calleeNode.Property.Type == "PrivateIdentifier" {
			return nil
		}
		object := e.r(calleeNode.Object)
		if object == nil {
			return nil
		}
		if isNullish(object.Value) && (object.Optional || node.Optional) {
			return &StaticValue{Value: jsval.Undefined, Optional: true}
		}
		property := e.getStaticPropertyNameValue(calleeNode)
		if property == nil {
			return nil
		}
		receiver := object.Value
		key := toPropertyKey(property.Value)
		fn := getMethod(receiver, key)
		if b, ok := fn.(*builtinObj); ok {
			if callAllowed[b] {
				return &StaticValue{Value: callBuiltin(b, receiver, args)}
			}
			if callPassThrough[b] {
				return &StaticValue{Value: argAt(args, 0)}
			}
		}
		return nil
	}
	callee := e.r(calleeNode)
	if callee == nil {
		return nil
	}
	if isNullish(callee.Value) && node.Optional {
		return &StaticValue{Value: jsval.Undefined, Optional: true}
	}
	if b, ok := callee.Value.(*builtinObj); ok {
		if callAllowed[b] {
			return &StaticValue{Value: callBuiltin(b, jsval.Undefined, args)}
		}
		if callPassThrough[b] {
			return &StaticValue{Value: argAt(args, 0)}
		}
	}
	return nil
}

// getMethod is `receiver[key]` as the call path reads it (twice, without effects): getters
// on the values here give primitives or prototypes, which are never callAllowed.
func getMethod(receiver any, key string) any {
	if isNullish(receiver) {
		throwJS("TypeError")
	}
	val, getter := lookup(receiver, key)
	if getter {
		if _, ok := receiver.(*builtinObj); ok {
			decline("getter %s on a builtin", key)
		}
		return nil
	}
	return val
}

func argAt(args []any, i int) any {
	if i < len(args) {
		return args[i]
	}
	return jsval.Undefined
}

func (e *evaluator) conditionalExpression(node *ast.Node) *StaticValue {
	test := e.r(node.Test)
	if test == nil {
		return nil
	}
	if Truthy(test.Value) {
		return e.r(node.Consequent)
	}
	return e.r(node.Alternate)
}

func (e *evaluator) identifier(node *ast.Node) *StaticValue {
	if e.scope == nil {
		return nil
	}
	variable := FindVariable(e.scope, node)
	if variable == nil {
		return nil
	}
	if isBuiltinGlobal(variable) {
		return &StaticValue{Value: globalValue(variable.Name)}
	}
	if canBeConsideredConst(variable) {
		def := variable.Defs[0]
		if def.Node.ID.Type == "Identifier" {
			init := e.r(def.Node.Init)
			if init != nil && isObjectLike(init.Value) && TypeOf(init.Value) == "object" {
				if e.hasMutationInProperty(variable) {
					return nil
				}
			}
			return init
		}
	}
	return nil
}

func (e *evaluator) literal(node *ast.Node) *StaticValue {
	if node.LitKind == ast.LitRegExp && node.RegexValueNull {
		return nil
	}
	return &StaticValue{Value: literalValue(node)}
}

func (e *evaluator) logicalExpression(node *ast.Node) *StaticValue {
	left := e.r(node.Left)
	if left == nil {
		return nil
	}
	if (node.Operator == "||" && Truthy(left.Value)) || (node.Operator == "&&" && !Truthy(left.Value)) ||
		(node.Operator == "??" && !isNullish(left.Value)) {
		return left
	}
	return e.r(node.Right)
}

func (e *evaluator) memberExpression(node *ast.Node) *StaticValue {
	if node.Property.Type == "PrivateIdentifier" {
		return nil
	}
	object := e.r(node.Object)
	if object == nil {
		return nil
	}
	if isNullish(object.Value) && (object.Optional || node.Optional) {
		return &StaticValue{Value: jsval.Undefined, Optional: true}
	}
	property := e.getStaticPropertyNameValue(node)
	if property == nil {
		return nil
	}
	v := object.Value
	if isObjectLike(v) {
		key := toPropertyKey(property.Value)
		if !isGetter(v, key) {
			return &StaticValue{Value: get(v, key)}
		}
		if re, ok := v.(*RegExp); ok {
			switch key {
			case "dotAll", "flags", "global", "hasIndices", "ignoreCase", "multiline", "source", "sticky", "unicode":
				g, _ := re.getter(key)
				return &StaticValue{Value: g}
			}
		}
		return nil
	}
	if isNullish(v) {
		throwJS("TypeError")
	}
	return &StaticValue{Value: get(v, toPropertyKey(property.Value))}
}

func (e *evaluator) chainExpression(node *ast.Node) *StaticValue {
	expression := e.r(node.Expression)
	if expression == nil {
		return nil
	}
	return &StaticValue{Value: expression.Value}
}

func (e *evaluator) newExpression(node *ast.Node) *StaticValue {
	callee := e.r(node.Callee)
	args := e.getElementValues(node.Arguments)
	if callee == nil || args == nil {
		return nil
	}
	b, ok := callee.Value.(*builtinObj)
	if !ok || !callAllowed[b] {
		return nil
	}
	return &StaticValue{Value: constructBuiltin(b, args)}
}

func (e *evaluator) objectExpression(node *ast.Node) *StaticValue {
	object := jsval.NewObject()
	for _, propertyNode := range node.Properties {
		switch propertyNode.Type {
		case "Property":
			if propertyNode.Kind != "init" {
				return nil
			}
			key := e.getStaticPropertyNameValue(propertyNode)
			value := e.r(propertyNode.Value)
			if key == nil || value == nil {
				return nil
			}
			setProp(object, toPropertyKey(key.Value), value.Value)
		case "SpreadElement", "ExperimentalSpreadProperty":
			argument := e.r(propertyNode.Argument)
			if argument == nil {
				return nil
			}
			assign(object, argument.Value)
		default:
			return nil
		}
	}
	return &StaticValue{Value: object}
}

// setProp is `object[key] = value` on a plain object (whose prototype is Object.prototype).
func setProp(object *jsval.Object, key string, value any) {
	if key == "__proto__" {
		if isObjectLike(value) || value == nil {
			decline("__proto__ set to an object")
		}
		return // the setter ignores other values
	}
	object.Set(key, value)
}

// assign is Object.assign(target, source) for one source.
func assign(target *jsval.Object, source any) {
	switch x := source.(type) {
	case nil, bool, float64, *BigInt:
		return
	case string:
		for i, u := range utf16(x) {
			setProp(target, jsval.NumberToString(float64(i)), fromUTF16([]uint16{u}))
		}
		return
	case *Array:
		for i, el := range x.Elems {
			if el != Hole {
				setProp(target, jsval.NumberToString(float64(i)), el)
			}
		}
		return
	case *jsval.Object:
		for _, k := range x.Keys() {
			setProp(target, k, x.Value(k))
		}
		return
	case *RegExp:
		return
	}
	if isUndefined(source) {
		return
	}
	decline("Object.assign from %T", source)
}

func (e *evaluator) taggedTemplateExpression(node *ast.Node) *StaticValue {
	tag := e.r(node.Tag)
	expressions := e.getElementValues(node.Quasi.Expressions)
	if tag == nil || expressions == nil {
		return nil
	}
	if b, ok := tag.Value.(*builtinObj); ok && b.name == "String.raw" {
		raw := make([]any, len(node.Quasi.Quasis))
		for i, q := range node.Quasi.Quasis {
			raw[i] = q.Raw
		}
		return &StaticValue{Value: stringRaw(&Array{Elems: raw}, expressions)}
	}
	return nil
}

func (e *evaluator) templateLiteral(node *ast.Node) *StaticValue {
	expressions := e.getElementValues(node.Expressions)
	if expressions == nil {
		return nil
	}
	value := cookedValue(node.Quasis[0])
	for i, x := range expressions {
		value = add(value, x)
		value = add(value, cookedValue(node.Quasis[i+1]))
	}
	return &StaticValue{Value: value}
}

func cookedValue(q *ast.Node) any {
	if q.CookedNull {
		return nil
	}
	return q.Cooked
}

func (e *evaluator) unaryExpression(node *ast.Node) *StaticValue {
	switch node.Operator {
	case "delete":
		return nil
	case "void":
		return &StaticValue{Value: jsval.Undefined}
	}
	arg := e.r(node.Argument)
	if arg == nil {
		return nil
	}
	v := arg.Value
	switch node.Operator {
	case "-":
		n := toNumeric(v)
		if b, ok := n.(*BigInt); ok {
			return &StaticValue{Value: newBig(new(big.Int).Neg(b.V))}
		}
		return &StaticValue{Value: -n.(float64)}
	case "+":
		return &StaticValue{Value: toNumber(v)}
	case "!":
		return &StaticValue{Value: !Truthy(v)}
	case "~":
		n := toNumeric(v)
		if b, ok := n.(*BigInt); ok {
			return &StaticValue{Value: newBig(new(big.Int).Not(b.V))}
		}
		return &StaticValue{Value: float64(^toInt32(n.(float64)))}
	case "typeof":
		return &StaticValue{Value: TypeOf(v)}
	}
	return nil
}
