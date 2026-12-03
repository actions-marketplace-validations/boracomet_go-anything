// Ports node_modules/@eslint-community/regexpp/index.js (the AST shapes of index.d.ts's
// `AST` namespace, built by RegExpParserState).

// Package regexpp is a port of @eslint-community/regexpp 4.12.x (the copy in ESLint 10.15.0's
// node_modules, package.json version 4.12.4): the ECMAScript regular expression validator,
// parser, AST and visitor ESLint's rules use.
//
// Patterns are JavaScript strings, which are UTF-16. The API takes them as Go strings (UTF-8,
// or WTF-8 when they hold lone surrogates) and works on their UTF-16 code units internally,
// reading code points with the u and v flags and code units otherwise, as regexpp does. Every
// offset (start, end, the index of an error, callback positions) counts UTF-16 code units, and
// every `raw` (and other text taken from the source) is a Go string in WTF-8.
//
// The API:
//
//	p := regexpp.NewParser(regexpp.Options{})            // EcmaVersion 0 = LatestEcmaVersion (2025)
//	pat, err := p.ParsePattern(src, 0, -1, regexpp.PatternFlags{Unicode: true}) // end -1 = whole string
//	lit, err := p.ParseLiteral("/a+/gu", 0, -1)
//	fl, err := p.ParseFlags("gimsuy", 0, -1)
//
//	v := regexpp.NewValidator(regexpp.Options{EcmaVersion: 2018}, &regexpp.Handlers{
//		OnCharacter: func(start, end, cp int) { ... },
//	})
//	err = v.ValidatePattern(src, 0, -1, regexpp.PatternFlags{UnicodeSets: true})
//	err = v.ValidateLiteral(src, 0, -1); err = v.ValidateFlags(src, 0, -1)
//
//	regexpp.Visit(pat, &regexpp.VisitHandlers{OnCharacterEnter: func(n *regexpp.Node) { ... }})
//
// Errors are *RegExpSyntaxError with regexpp's exact message ("Invalid regular expression:
// /(/: Unterminated group") and index. An internal inconsistency regexpp reports with
// `new Error("UnknownError")` comes back as ErrUnknown.
package regexpp

// Node types (the `type` of each node).
const (
	TypeAlternative              = "Alternative"
	TypeAssertion                = "Assertion"
	TypeBackreference            = "Backreference"
	TypeCapturingGroup           = "CapturingGroup"
	TypeCharacter                = "Character"
	TypeCharacterClass           = "CharacterClass"
	TypeCharacterClassRange      = "CharacterClassRange"
	TypeCharacterSet             = "CharacterSet"
	TypeClassIntersection        = "ClassIntersection"
	TypeClassStringDisjunction   = "ClassStringDisjunction"
	TypeClassSubtraction         = "ClassSubtraction"
	TypeExpressionCharacterClass = "ExpressionCharacterClass"
	TypeFlags                    = "Flags"
	TypeGroup                    = "Group"
	TypeModifierFlags            = "ModifierFlags"
	TypeModifiers                = "Modifiers"
	TypePattern                  = "Pattern"
	TypeQuantifier               = "Quantifier"
	TypeRegExpLiteral            = "RegExpLiteral"
	TypeStringAlternative        = "StringAlternative"
)

// Node is one regexpp AST node. One struct holds every type; a field is set only on the types
// its comment names (the property of the same name in regexpp's AST unless said otherwise).
type Node struct {
	Type   string
	Parent *Node
	Start  int // UTF-16 offset
	End    int // UTF-16 offset
	Raw    string

	// Pattern, Group, CapturingGroup, Assertion (lookahead/lookbehind), ClassStringDisjunction:
	// alternatives (Alternative nodes; StringAlternative nodes for ClassStringDisjunction).
	Alternatives []*Node
	// Alternative, CharacterClass, StringAlternative: elements.
	Elements []*Node

	// CapturingGroup: name; HasName is false when name is null.
	Name    string
	HasName bool
	// CapturingGroup: references (Backreference nodes).
	References []*Node

	// Group: modifiers (a Modifiers node), nil when null.
	Modifiers *Node
	// Modifiers: add (ModifierFlags), remove (ModifierFlags or nil).
	Add    *Node
	Remove *Node

	// Quantifier: min, max (max may be +Inf; both are JavaScript numbers), greedy, element.
	Min     float64
	Max     float64
	Greedy  bool
	Element *Node

	// Assertion: "start", "end", "word", "lookahead", "lookbehind".
	// CharacterSet: "any", "digit", "space", "word", "property".
	Kind string
	// Assertion (word, lookahead, lookbehind), CharacterSet (not "any"), CharacterClass,
	// ExpressionCharacterClass: negate.
	Negate bool

	// Character: value (a code point, or a code unit outside the u and v modes).
	Value int

	// CharacterSet (property): key, value (PropertyValue; HasPropertyValue false when null),
	// strings.
	Key              string
	PropertyValue    string
	HasPropertyValue bool
	Strings          bool

	// CharacterClass, Flags: unicodeSets.
	UnicodeSets bool

	// CharacterClassRange: min, max (Character nodes).
	MinChar *Node
	MaxChar *Node

	// ClassIntersection, ClassSubtraction: left, right.
	Left  *Node
	Right *Node
	// ExpressionCharacterClass: expression (ClassIntersection or ClassSubtraction).
	Expression *Node

	// Backreference: ref (RefNum when !RefIsName, RefName otherwise), ambiguous, resolved
	// (one CapturingGroup when !Ambiguous, several otherwise; see ResolvedGroup).
	RefNum    int
	RefName   string
	RefIsName bool
	Ambiguous bool
	Resolved  []*Node

	// RegExpLiteral: pattern, flags.
	Pattern *Node
	Flags   *Node

	// Flags: the flags (and UnicodeSets above). ModifierFlags: IgnoreCase, Multiline, DotAll.
	Global     bool
	IgnoreCase bool
	Multiline  bool
	Unicode    bool
	Sticky     bool
	DotAll     bool
	HasIndices bool
}

// ResolvedGroup returns a non-ambiguous Backreference's group (`resolved`), nil otherwise.
func (n *Node) ResolvedGroup() *Node {
	if n.Ambiguous || len(n.Resolved) != 1 {
		return nil
	}
	return n.Resolved[0]
}
