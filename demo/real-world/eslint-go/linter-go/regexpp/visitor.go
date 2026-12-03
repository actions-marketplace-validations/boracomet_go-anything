// Ports node_modules/@eslint-community/regexpp/index.js: RegExpVisitor, visitRegExpAST.

package regexpp

import "fmt"

// VisitHandlers are RegExpVisitor's handlers; nil ones are not called.
type VisitHandlers struct {
	OnAlternativeEnter, OnAlternativeLeave                           func(*Node)
	OnAssertionEnter, OnAssertionLeave                               func(*Node)
	OnBackreferenceEnter, OnBackreferenceLeave                       func(*Node)
	OnCapturingGroupEnter, OnCapturingGroupLeave                     func(*Node)
	OnCharacterEnter, OnCharacterLeave                               func(*Node)
	OnCharacterClassEnter, OnCharacterClassLeave                     func(*Node)
	OnCharacterClassRangeEnter, OnCharacterClassRangeLeave           func(*Node)
	OnCharacterSetEnter, OnCharacterSetLeave                         func(*Node)
	OnClassIntersectionEnter, OnClassIntersectionLeave               func(*Node)
	OnClassStringDisjunctionEnter, OnClassStringDisjunctionLeave     func(*Node)
	OnClassSubtractionEnter, OnClassSubtractionLeave                 func(*Node)
	OnExpressionCharacterClassEnter, OnExpressionCharacterClassLeave func(*Node)
	OnFlagsEnter, OnFlagsLeave                                       func(*Node)
	OnGroupEnter, OnGroupLeave                                       func(*Node)
	OnModifiersEnter, OnModifiersLeave                               func(*Node)
	OnModifierFlagsEnter, OnModifierFlagsLeave                       func(*Node)
	OnPatternEnter, OnPatternLeave                                   func(*Node)
	OnQuantifierEnter, OnQuantifierLeave                             func(*Node)
	OnRegExpLiteralEnter, OnRegExpLiteralLeave                       func(*Node)
	OnStringAlternativeEnter, OnStringAlternativeLeave               func(*Node)
}

// Visit is visitRegExpAST(node, handlers).
func Visit(node *Node, handlers *VisitHandlers) {
	(&visitor{h: handlers}).visit(node)
}

type visitor struct{ h *VisitHandlers }

func call(fn func(*Node), n *Node) {
	if fn != nil {
		fn(n)
	}
}

func (v *visitor) visitAll(nodes []*Node) {
	for _, n := range nodes {
		v.visit(n)
	}
}

func (v *visitor) visit(node *Node) {
	h := v.h
	switch node.Type {
	case TypeAlternative:
		call(h.OnAlternativeEnter, node)
		v.visitAll(node.Elements)
		call(h.OnAlternativeLeave, node)
	case TypeAssertion:
		call(h.OnAssertionEnter, node)
		if node.Kind == "lookahead" || node.Kind == "lookbehind" {
			v.visitAll(node.Alternatives)
		}
		call(h.OnAssertionLeave, node)
	case TypeBackreference:
		call(h.OnBackreferenceEnter, node)
		call(h.OnBackreferenceLeave, node)
	case TypeCapturingGroup:
		call(h.OnCapturingGroupEnter, node)
		v.visitAll(node.Alternatives)
		call(h.OnCapturingGroupLeave, node)
	case TypeCharacter:
		v.visitCharacter(node)
	case TypeCharacterClass:
		call(h.OnCharacterClassEnter, node)
		v.visitAll(node.Elements)
		call(h.OnCharacterClassLeave, node)
	case TypeCharacterClassRange:
		call(h.OnCharacterClassRangeEnter, node)
		v.visitCharacter(node.MinChar)
		v.visitCharacter(node.MaxChar)
		call(h.OnCharacterClassRangeLeave, node)
	case TypeCharacterSet:
		call(h.OnCharacterSetEnter, node)
		call(h.OnCharacterSetLeave, node)
	case TypeClassIntersection:
		call(h.OnClassIntersectionEnter, node)
		v.visit(node.Left)
		v.visit(node.Right)
		call(h.OnClassIntersectionLeave, node)
	case TypeClassStringDisjunction:
		call(h.OnClassStringDisjunctionEnter, node)
		v.visitAll(node.Alternatives)
		call(h.OnClassStringDisjunctionLeave, node)
	case TypeClassSubtraction:
		call(h.OnClassSubtractionEnter, node)
		v.visit(node.Left)
		v.visit(node.Right)
		call(h.OnClassSubtractionLeave, node)
	case TypeExpressionCharacterClass:
		call(h.OnExpressionCharacterClassEnter, node)
		v.visit(node.Expression)
		call(h.OnExpressionCharacterClassLeave, node)
	case TypeFlags:
		v.visitFlags(node)
	case TypeGroup:
		call(h.OnGroupEnter, node)
		if node.Modifiers != nil {
			v.visit(node.Modifiers)
		}
		v.visitAll(node.Alternatives)
		call(h.OnGroupLeave, node)
	case TypeModifiers:
		call(h.OnModifiersEnter, node)
		if node.Add != nil {
			v.visit(node.Add)
		}
		if node.Remove != nil {
			v.visit(node.Remove)
		}
		call(h.OnModifiersLeave, node)
	case TypeModifierFlags:
		call(h.OnModifierFlagsEnter, node)
		call(h.OnModifierFlagsLeave, node)
	case TypePattern:
		v.visitPattern(node)
	case TypeQuantifier:
		call(h.OnQuantifierEnter, node)
		v.visit(node.Element)
		call(h.OnQuantifierLeave, node)
	case TypeRegExpLiteral:
		call(h.OnRegExpLiteralEnter, node)
		v.visitPattern(node.Pattern)
		v.visitFlags(node.Flags)
		call(h.OnRegExpLiteralLeave, node)
	case TypeStringAlternative:
		call(h.OnStringAlternativeEnter, node)
		v.visitAll(node.Elements)
		call(h.OnStringAlternativeLeave, node)
	default:
		panic(fmt.Sprintf("Unknown type: %s", node.Type))
	}
}

func (v *visitor) visitCharacter(node *Node) {
	call(v.h.OnCharacterEnter, node)
	call(v.h.OnCharacterLeave, node)
}

func (v *visitor) visitFlags(node *Node) {
	call(v.h.OnFlagsEnter, node)
	call(v.h.OnFlagsLeave, node)
}

func (v *visitor) visitPattern(node *Node) {
	call(v.h.OnPatternEnter, node)
	v.visitAll(node.Alternatives)
	call(v.h.OnPatternLeave, node)
}
