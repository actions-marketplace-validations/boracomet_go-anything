// Ports node_modules/@eslint-community/regexpp/index.js: RegExpParserState, RegExpParser,
// parseRegExpLiteral, validateRegExpLiteral.

package regexpp

func isClassSetOperand(n *Node) bool {
	switch n.Type {
	case TypeCharacter, TypeCharacterSet, TypeCharacterClass, TypeExpressionCharacterClass, TypeClassStringDisjunction:
		return true
	}
	return false
}

func unknown() { panic(unknownError{}) }

// parserState is RegExpParserState: the validator's handler that builds the AST.
type parserState struct {
	node                *Node
	expressionBufferMap map[*Node]*Node
	flags               *Node
	backreferences      []*Node
	capturingGroups     []*Node
	source              []uint16
}

func (s *parserState) raw(start, end int) string { return wtf8(sliceUnits(s.source, start, end)) }

func (s *parserState) pattern() *Node {
	if s.node == nil || s.node.Type != TypePattern {
		unknown()
	}
	return s.node
}

func (s *parserState) getFlags() *Node {
	if s.flags == nil || s.flags.Type != TypeFlags {
		unknown()
	}
	return s.flags
}

func (s *parserState) onLiteralEnter(int)      {}
func (s *parserState) onLiteralLeave(int, int) {}

func (s *parserState) onRegExpFlags(start, end int, f RegExpFlags) {
	s.flags = &Node{
		Type: TypeFlags, Start: start, End: end, Raw: s.raw(start, end),
		Global: f.Global, IgnoreCase: f.IgnoreCase, Multiline: f.Multiline, Unicode: f.Unicode,
		Sticky: f.Sticky, DotAll: f.DotAll, HasIndices: f.HasIndices, UnicodeSets: f.UnicodeSets,
	}
}

func (s *parserState) onPatternEnter(start int) {
	s.node = &Node{Type: TypePattern, Start: start, End: start, Alternatives: []*Node{}}
	s.backreferences = s.backreferences[:0]
	s.capturingGroups = s.capturingGroups[:0]
}

func (s *parserState) onPatternLeave(start, end int) {
	s.node.End = end
	s.node.Raw = s.raw(start, end)
	for _, reference := range s.backreferences {
		var groups []*Node
		if !reference.RefIsName {
			i := reference.RefNum - 1
			if i < 0 || i >= len(s.capturingGroups) {
				// regexpp would push to `undefined.references` and throw a TypeError.
				unknown()
			}
			groups = []*Node{s.capturingGroups[i]}
		} else {
			for _, g := range s.capturingGroups {
				if g.HasName && g.Name == reference.RefName {
					groups = append(groups, g)
				}
			}
		}
		if len(groups) == 1 {
			reference.Ambiguous = false
		} else {
			reference.Ambiguous = true
		}
		reference.Resolved = groups
		for _, g := range groups {
			g.References = append(g.References, reference)
		}
	}
}

func (s *parserState) onDisjunctionEnter(int)      {}
func (s *parserState) onDisjunctionLeave(int, int) {}

func (s *parserState) onAlternativeEnter(start, _ int) {
	parent := s.node
	if parent.Type != TypeAssertion && parent.Type != TypeCapturingGroup && parent.Type != TypeGroup && parent.Type != TypePattern {
		unknown()
	}
	s.node = &Node{Type: TypeAlternative, Parent: parent, Start: start, End: start, Elements: []*Node{}}
	parent.Alternatives = append(parent.Alternatives, s.node)
}

func (s *parserState) onAlternativeLeave(start, end, _ int) {
	node := s.node
	if node.Type != TypeAlternative {
		unknown()
	}
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = node.Parent
}

func (s *parserState) onGroupEnter(start int) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	s.node = &Node{Type: TypeGroup, Parent: parent, Start: start, End: start, Alternatives: []*Node{}}
	parent.Elements = append(parent.Elements, s.node)
}

func (s *parserState) onGroupLeave(start, end int) {
	node := s.node
	if node.Type != TypeGroup || node.Parent.Type != TypeAlternative {
		unknown()
	}
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = node.Parent
}

func (s *parserState) onModifiersEnter(start int) {
	parent := s.node
	if parent.Type != TypeGroup {
		unknown()
	}
	s.node = &Node{Type: TypeModifiers, Parent: parent, Start: start, End: start}
	parent.Modifiers = s.node
}

func (s *parserState) onModifiersLeave(start, end int) {
	node := s.node
	if node.Type != TypeModifiers || node.Parent.Type != TypeGroup {
		unknown()
	}
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = node.Parent
}

func (s *parserState) modifierFlags(parent *Node, start, end int, f ModifierFlagSet) *Node {
	return &Node{
		Type: TypeModifierFlags, Parent: parent, Start: start, End: end, Raw: s.raw(start, end),
		IgnoreCase: f.IgnoreCase, Multiline: f.Multiline, DotAll: f.DotAll,
	}
}

func (s *parserState) onAddModifiers(start, end int, f ModifierFlagSet) {
	parent := s.node
	if parent.Type != TypeModifiers {
		unknown()
	}
	parent.Add = s.modifierFlags(parent, start, end, f)
}

func (s *parserState) onRemoveModifiers(start, end int, f ModifierFlagSet) {
	parent := s.node
	if parent.Type != TypeModifiers {
		unknown()
	}
	parent.Remove = s.modifierFlags(parent, start, end, f)
}

func (s *parserState) onCapturingGroupEnter(start int, name string, hasName bool) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	s.node = &Node{
		Type: TypeCapturingGroup, Parent: parent, Start: start, End: start,
		Name: name, HasName: hasName, Alternatives: []*Node{}, References: []*Node{},
	}
	parent.Elements = append(parent.Elements, s.node)
	s.capturingGroups = append(s.capturingGroups, s.node)
}

func (s *parserState) onCapturingGroupLeave(start, end int, _ string, _ bool) {
	node := s.node
	if node.Type != TypeCapturingGroup || node.Parent.Type != TypeAlternative {
		unknown()
	}
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = node.Parent
}

func (s *parserState) onQuantifier(start, end int, min, max float64, greedy bool) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	n := len(parent.Elements)
	if n == 0 {
		unknown()
	}
	element := parent.Elements[n-1]
	parent.Elements = parent.Elements[:n-1]
	if element.Type == TypeQuantifier || (element.Type == TypeAssertion && element.Kind != "lookahead") {
		unknown()
	}
	node := &Node{
		Type: TypeQuantifier, Parent: parent, Start: element.Start, End: end,
		Raw: s.raw(element.Start, end), Min: min, Max: max, Greedy: greedy, Element: element,
	}
	parent.Elements = append(parent.Elements, node)
	element.Parent = node
}

func (s *parserState) onLookaroundAssertionEnter(start int, kind string, negate bool) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	s.node = &Node{Type: TypeAssertion, Parent: parent, Start: start, End: start, Kind: kind, Negate: negate, Alternatives: []*Node{}}
	parent.Elements = append(parent.Elements, s.node)
}

func (s *parserState) onLookaroundAssertionLeave(start, end int, _ string, _ bool) {
	node := s.node
	if node.Type != TypeAssertion || node.Parent.Type != TypeAlternative {
		unknown()
	}
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = node.Parent
}

func (s *parserState) onEdgeAssertion(start, end int, kind string) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	parent.Elements = append(parent.Elements, &Node{Type: TypeAssertion, Parent: parent, Start: start, End: end, Raw: s.raw(start, end), Kind: kind})
}

func (s *parserState) onWordBoundaryAssertion(start, end int, kind string, negate bool) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	parent.Elements = append(parent.Elements, &Node{Type: TypeAssertion, Parent: parent, Start: start, End: end, Raw: s.raw(start, end), Kind: kind, Negate: negate})
}

func (s *parserState) onAnyCharacterSet(start, end int, kind string) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	parent.Elements = append(parent.Elements, &Node{Type: TypeCharacterSet, Parent: parent, Start: start, End: end, Raw: s.raw(start, end), Kind: kind})
}

func (s *parserState) onEscapeCharacterSet(start, end int, kind string, negate bool) {
	parent := s.node
	if parent.Type != TypeAlternative && parent.Type != TypeCharacterClass {
		unknown()
	}
	parent.Elements = append(parent.Elements, &Node{Type: TypeCharacterSet, Parent: parent, Start: start, End: end, Raw: s.raw(start, end), Kind: kind, Negate: negate})
}

func (s *parserState) onUnicodePropertyCharacterSet(start, end int, kind, key, value string, hasValue, negate, strings bool) {
	parent := s.node
	if parent.Type != TypeAlternative && parent.Type != TypeCharacterClass {
		unknown()
	}
	if strings {
		if (parent.Type == TypeCharacterClass && !parent.UnicodeSets) || negate || hasValue {
			unknown()
		}
	}
	parent.Elements = append(parent.Elements, &Node{
		Type: TypeCharacterSet, Parent: parent, Start: start, End: end, Raw: s.raw(start, end),
		Kind: kind, Strings: strings, Key: key, PropertyValue: value, HasPropertyValue: hasValue, Negate: negate,
	})
}

func (s *parserState) onCharacter(start, end, value int) {
	parent := s.node
	if parent.Type != TypeAlternative && parent.Type != TypeCharacterClass && parent.Type != TypeStringAlternative {
		unknown()
	}
	parent.Elements = append(parent.Elements, &Node{Type: TypeCharacter, Parent: parent, Start: start, End: end, Raw: s.raw(start, end), Value: value})
}

func (s *parserState) onBackreference(start, end int, ref Ref) {
	parent := s.node
	if parent.Type != TypeAlternative {
		unknown()
	}
	node := &Node{
		Type: TypeBackreference, Parent: parent, Start: start, End: end, Raw: s.raw(start, end),
		RefNum: ref.Num, RefName: ref.Name, RefIsName: ref.IsName,
	}
	parent.Elements = append(parent.Elements, node)
	s.backreferences = append(s.backreferences, node)
}

func (s *parserState) onCharacterClassEnter(start int, negate, unicodeSets bool) {
	parent := s.node
	node := &Node{Type: TypeCharacterClass, Parent: parent, Start: start, End: start, UnicodeSets: unicodeSets, Negate: negate, Elements: []*Node{}}
	if parent.Type == TypeAlternative || (parent.Type == TypeCharacterClass && parent.UnicodeSets && unicodeSets) {
		s.node = node
		parent.Elements = append(parent.Elements, node)
	} else {
		unknown()
	}
}

func (s *parserState) onCharacterClassLeave(start, end int, _ bool) {
	node := s.node
	if node.Type != TypeCharacterClass || (node.Parent.Type != TypeAlternative && node.Parent.Type != TypeCharacterClass) {
		unknown()
	}
	parent := node.Parent
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = parent
	expression, ok := s.expressionBufferMap[node]
	if !ok {
		return
	}
	if len(node.Elements) > 0 {
		unknown()
	}
	delete(s.expressionBufferMap, node)
	newNode := &Node{
		Type: TypeExpressionCharacterClass, Parent: parent, Start: node.Start, End: node.End,
		Raw: node.Raw, Negate: node.Negate, Expression: expression,
	}
	expression.Parent = newNode
	n := len(parent.Elements)
	if n == 0 || parent.Elements[n-1] != node {
		unknown()
	}
	parent.Elements[n-1] = newNode
}

func (s *parserState) onCharacterClassRange(start, end, _, _ int) {
	parent := s.node
	if parent.Type != TypeCharacterClass {
		unknown()
	}
	pop := func() *Node {
		n := len(parent.Elements)
		if n == 0 {
			return nil
		}
		e := parent.Elements[n-1]
		parent.Elements = parent.Elements[:n-1]
		return e
	}
	max := pop()
	if max == nil || max.Type != TypeCharacter {
		unknown()
	}
	if !parent.UnicodeSets {
		hyphen := pop()
		if hyphen == nil || hyphen.Type != TypeCharacter || hyphen.Value != chHyphen {
			unknown()
		}
	}
	min := pop()
	if min == nil || min.Type != TypeCharacter {
		unknown()
	}
	node := &Node{Type: TypeCharacterClassRange, Parent: parent, Start: start, End: end, Raw: s.raw(start, end), MinChar: min, MaxChar: max}
	min.Parent = node
	max.Parent = node
	parent.Elements = append(parent.Elements, node)
}

func (s *parserState) classSetOperation(typ string, start, end int) {
	parent := s.node
	if parent.Type != TypeCharacterClass || !parent.UnicodeSets {
		unknown()
	}
	var right, left *Node
	if n := len(parent.Elements); n > 0 {
		right = parent.Elements[n-1]
		parent.Elements = parent.Elements[:n-1]
	}
	if l, ok := s.expressionBufferMap[parent]; ok {
		left = l
	} else if n := len(parent.Elements); n > 0 {
		left = parent.Elements[n-1]
		parent.Elements = parent.Elements[:n-1]
	}
	other := TypeClassSubtraction
	if typ == TypeClassSubtraction {
		other = TypeClassIntersection
	}
	if left == nil || right == nil || left.Type == other || (left.Type != typ && !isClassSetOperand(left)) || !isClassSetOperand(right) {
		unknown()
	}
	node := &Node{Type: typ, Parent: parent, Start: start, End: end, Raw: s.raw(start, end), Left: left, Right: right}
	left.Parent = node
	right.Parent = node
	s.expressionBufferMap[parent] = node
}

func (s *parserState) onClassIntersection(start, end int) {
	s.classSetOperation(TypeClassIntersection, start, end)
}

func (s *parserState) onClassSubtraction(start, end int) {
	s.classSetOperation(TypeClassSubtraction, start, end)
}

func (s *parserState) onClassStringDisjunctionEnter(start int) {
	parent := s.node
	if parent.Type != TypeCharacterClass || !parent.UnicodeSets {
		unknown()
	}
	s.node = &Node{Type: TypeClassStringDisjunction, Parent: parent, Start: start, End: start, Alternatives: []*Node{}}
	parent.Elements = append(parent.Elements, s.node)
}

func (s *parserState) onClassStringDisjunctionLeave(start, end int) {
	node := s.node
	if node.Type != TypeClassStringDisjunction || node.Parent.Type != TypeCharacterClass {
		unknown()
	}
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = node.Parent
}

func (s *parserState) onStringAlternativeEnter(start, _ int) {
	parent := s.node
	if parent.Type != TypeClassStringDisjunction {
		unknown()
	}
	s.node = &Node{Type: TypeStringAlternative, Parent: parent, Start: start, End: start, Elements: []*Node{}}
	parent.Alternatives = append(parent.Alternatives, s.node)
}

func (s *parserState) onStringAlternativeLeave(start, end, _ int) {
	node := s.node
	if node.Type != TypeStringAlternative {
		unknown()
	}
	node.End = end
	node.Raw = s.raw(start, end)
	s.node = node.Parent
}

// Parser is regexpp's RegExpParser.
type Parser struct {
	state     *parserState
	validator *Validator
}

// NewParser is `new RegExpParser(options)`.
func NewParser(opts Options) *Parser {
	st := &parserState{expressionBufferMap: map[*Node]*Node{}}
	return &Parser{state: st, validator: newValidator(opts, st)}
}

// ParseLiteral is parseLiteral(source, start, end): a RegExpLiteral node whose Raw is the whole
// source (as regexpp sets it). end < 0 means the whole string.
func (p *Parser) ParseLiteral(source string, start, end int) (lit *Node, err error) {
	src := toUTF16(source)
	end = normEnd(src, end)
	err = run(func() {
		p.state.source = src
		p.validator.validateLiteral(src, start, end)
		pattern := p.state.pattern()
		flags := p.state.getFlags()
		lit = &Node{Type: TypeRegExpLiteral, Start: start, End: end, Raw: source, Pattern: pattern, Flags: flags}
		pattern.Parent = lit
		flags.Parent = lit
	})
	if err != nil {
		return nil, err
	}
	return lit, nil
}

// ParseFlags is parseFlags(source, start, end); end < 0 means the whole string.
func (p *Parser) ParseFlags(source string, start, end int) (flags *Node, err error) {
	src := toUTF16(source)
	end = normEnd(src, end)
	err = run(func() {
		p.state.source = src
		p.validator.validateFlags(src, start, end)
		flags = p.state.getFlags()
	})
	if err != nil {
		return nil, err
	}
	return flags, nil
}

// ParsePattern is parsePattern(source, start, end, uFlagOrFlags); end < 0 means the whole
// string.
func (p *Parser) ParsePattern(source string, start, end int, flags PatternFlags) (pattern *Node, err error) {
	src := toUTF16(source)
	end = normEnd(src, end)
	err = run(func() {
		p.state.source = src
		p.validator.validatePattern(src, start, end, flags)
		pattern = p.state.pattern()
	})
	if err != nil {
		return nil, err
	}
	return pattern, nil
}

// ParseRegExpLiteral is parseRegExpLiteral(source, options).
func ParseRegExpLiteral(source string, opts Options) (*Node, error) {
	return NewParser(opts).ParseLiteral(source, 0, -1)
}

// ValidateRegExpLiteral is validateRegExpLiteral(source, options).
func ValidateRegExpLiteral(source string, opts Options) error {
	return NewValidator(opts, nil).ValidateLiteral(source, 0, -1)
}
