// Package ast is the tree every other package of the port reads: espree's ESTree nodes, tokens
// and comments (espree 11.2.0 on acorn 8.19.0, with acorn-jsx), with the child order of
// eslint-visitor-keys 5.0.1.
//
// One struct holds every node type. A field is set only on the types whose ESTree property it
// stands for (the comment on each field names them); where ESTree uses one property name for
// a node in one type and a list or a scalar in another, the list or scalar has its own field
// (Body / BodyList, Consequent / ConsequentList, Value / Literal fields, Name / NameNode,
// Expression / ExpressionBody).
//
// Offsets are JavaScript's: Range and Loc columns count UTF-16 code units, lines start at 1
// and columns at 0, as espree reports them. Strings that come from the source (names,
// literal values, token values) are Go strings; a lone surrogate (which JavaScript strings
// can hold) is kept in WTF-8 (its three-byte encoding), see ast.WTF8.
package ast

// Position is a line (from 1) and a column (from 0, in UTF-16 units).
type Position struct {
	Line   int
	Column int
}

// SourceLocation is a node's or token's loc.
type SourceLocation struct {
	Start Position
	End   Position
}

// LitKind says what a Literal's value is.
type LitKind uint8

const (
	LitNone   LitKind = iota // not a Literal
	LitString                // Str
	LitNumber                // Num
	LitBool                  // Bool
	LitNull                  // null
	LitRegExp                // Regex; RegexValueNull when the engine cannot build it
	LitBigInt                // Bigint (the digits without `n` and separators, as espree's `bigint`)
)

// Regex is a regular expression literal's `regex` (and a RegularExpression token's).
type Regex struct {
	Pattern string
	Flags   string
}

// Node is one ESTree node.
type Node struct {
	Type   string
	Range  [2]int
	Loc    SourceLocation
	Parent *Node

	// Identifier, PrivateIdentifier, JSXIdentifier: name.
	Name string
	// JSXNamespacedName: name. JSXAttribute, JSXOpeningElement, JSXClosingElement: name.
	NameNode *Node
	// JSXNamespacedName: namespace.
	Namespace *Node

	// Literal: the value, by LitKind. JSXText: Str is its value.
	LitKind LitKind
	Str     string
	Num     float64
	Bool    bool
	Regex   *Regex
	// Literal with LitRegExp: true when `value` is null (espree could not build the RegExp).
	RegexValueNull bool
	Bigint         string
	// Literal, JSXText, TemplateElement (value.raw): raw.
	Raw string
	// TemplateElement: value.cooked; CookedNull when cooked is null (an invalid escape in a
	// tagged template).
	Cooked     string
	CookedNull bool
	// TemplateElement: tail.
	Tail bool

	// Unary, Update, Binary, Logical, Assignment expressions: operator.
	Operator string
	// UpdateExpression, UnaryExpression: prefix.
	Prefix bool

	// Program, BlockStatement, ClassBody, StaticBlock: body.
	BodyList []*Node
	// Functions, ArrowFunctionExpression, loops, LabeledStatement, WithStatement, CatchClause,
	// ClassDeclaration/ClassExpression (ClassBody): body.
	Body *Node

	// Binary, Logical, Assignment expressions, AssignmentPattern, ForIn/ForOf: left, right.
	Left  *Node
	Right *Node
	// Unary, Update, Spread, Rest, Return, Throw, Await, Yield, JSXSpreadAttribute,
	// ExperimentalRestProperty/SpreadProperty: argument.
	Argument *Node
	// If, Conditional, While, DoWhile, For, SwitchCase: test.
	Test *Node
	// IfStatement, ConditionalExpression: consequent.
	Consequent *Node
	// SwitchCase: consequent.
	ConsequentList []*Node
	// IfStatement, ConditionalExpression: alternate.
	Alternate *Node

	// CallExpression, NewExpression: callee, arguments.
	Callee    *Node
	Arguments []*Node
	// Member, Call, ChainExpression members: optional.
	Optional bool
	// MemberExpression, Property, MethodDefinition, PropertyDefinition: computed.
	Computed bool

	// MemberExpression, JSXMemberExpression, WithStatement: object. MetaProperty, MemberExpression,
	// JSXMemberExpression: property.
	Object   *Node
	Property *Node
	// MetaProperty: meta.
	Meta *Node

	// ArrayExpression, ArrayPattern: elements (nil for a hole).
	Elements []*Node
	// ObjectExpression, ObjectPattern: properties.
	Properties []*Node
	// SequenceExpression, TemplateLiteral: expressions.
	Expressions []*Node
	// TemplateLiteral: quasis.
	Quasis []*Node
	// TaggedTemplateExpression: tag, quasi.
	Tag   *Node
	Quasi *Node

	// ExpressionStatement, ChainExpression, JSXExpressionContainer, JSXSpreadChild: expression.
	Expression *Node
	// ArrowFunctionExpression: expression (the body is an expression).
	ExpressionBody bool
	// ExpressionStatement: directive (HasDirective says the property is there).
	Directive    string
	HasDirective bool

	// Functions, classes, VariableDeclarator: id.
	ID *Node
	// Functions, ArrowFunctionExpression: params.
	Params []*Node
	// Functions: async, generator. ArrowFunctionExpression: async (generator false).
	Async     bool
	Generator bool

	// VariableDeclaration: declarations. kind: var, let, const, using, await using.
	// MethodDefinition kind: constructor, method, get, set. Property kind: init, get, set.
	Declarations []*Node
	Kind         string
	// VariableDeclarator, ForStatement: init.
	Init *Node
	// ForStatement: update.
	Update *Node

	// Classes: superClass.
	SuperClass *Node
	// Property, MethodDefinition, PropertyDefinition, ImportAttribute: key; value.
	Key   *Node
	Value *Node
	// Property: method, shorthand.
	Method    bool
	Shorthand bool
	// MethodDefinition, PropertyDefinition: static.
	Static bool

	// Labeled, Break, Continue statements: label.
	Label *Node
	// SwitchStatement: discriminant, cases.
	Discriminant *Node
	Cases        []*Node
	// TryStatement: block, handler, finalizer. CatchClause: param (nil without one).
	Block     *Node
	Handler   *Node
	Finalizer *Node
	Param     *Node
	// YieldExpression: delegate.
	Delegate bool
	// ForOfStatement: await.
	Await bool

	// Import/Export declarations: source, specifiers, attributes, declaration; ImportExpression:
	// source, options. ExportAllDeclaration: exported. Specifiers: local, imported, exported.
	// JSXOpeningElement: attributes.
	Source      *Node
	Options     *Node
	Specifiers  []*Node
	Attributes  []*Node
	Declaration *Node
	Exported    *Node
	Local       *Node
	Imported    *Node

	// JSXElement, JSXFragment: children and their opening and closing parts. JSXOpeningElement:
	// selfClosing.
	Children        []*Node
	OpeningElement  *Node
	ClosingElement  *Node
	OpeningFragment *Node
	ClosingFragment *Node
	SelfClosing     bool

	// Program: sourceType ("script" or "module"; ESLint's "commonjs" parses as "script" with
	// globalReturn), tokens, comments.
	SourceType string
	Tokens     []*Token
	Comments   []*Token
}

// Token is one of espree's tokens or comments. Type is one of: Boolean, Null, Identifier,
// Keyword, Punctuator, Numeric, String, RegularExpression, Template, PrivateIdentifier,
// JSXIdentifier, JSXText (tokens), or Line, Block, Shebang (comments).
type Token struct {
	Type  string
	Value string
	Range [2]int
	Loc   SourceLocation
	// RegularExpression tokens: regex.
	Regex *Regex
}

// IsComment says whether the token is a comment.
func (t *Token) IsComment() bool {
	return t.Type == "Line" || t.Type == "Block" || t.Type == "Shebang"
}

// Start and End are the range's ends.
func (n *Node) Start() int { return n.Range[0] }
func (n *Node) End() int   { return n.Range[1] }

// Start and End are the range's ends.
func (t *Token) Start() int { return t.Range[0] }
func (t *Token) End() int   { return t.Range[1] }
