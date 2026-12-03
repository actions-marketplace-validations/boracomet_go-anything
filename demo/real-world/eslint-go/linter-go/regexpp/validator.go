// Ports node_modules/@eslint-community/regexpp/index.js: RegExpValidator,
// GroupSpecifiersAsES2018, GroupSpecifiersAsES2025, BranchID.

package regexpp

import (
	"math"
	"strings"
)

// LatestEcmaVersion is regexpp's latestEcmaVersion.
const LatestEcmaVersion = 2025

// Options are the RegExpValidator / RegExpParser options.
type Options struct {
	// Strict disables Annex B (`strict`).
	Strict bool
	// EcmaVersion is 5, 2015, ..., 2025; 0 means LatestEcmaVersion.
	EcmaVersion int
}

// PatternFlags is validatePattern's / parsePattern's `uFlagOrFlags`: the object form
// ({unicode, unicodeSets}); the boolean form `true` is {Unicode: true}, `undefined` and `false`
// are the zero value.
type PatternFlags struct {
	Unicode     bool
	UnicodeSets bool
}

// RegExpFlags is the flags object of onRegExpFlags (and the fields of a Flags node).
type RegExpFlags struct {
	Global, IgnoreCase, Multiline, Unicode, Sticky, DotAll, HasIndices, UnicodeSets bool
}

// ModifierFlagSet is the flags object of onAddModifiers / onRemoveModifiers.
type ModifierFlagSet struct {
	IgnoreCase, Multiline, DotAll bool
}

// Ref is a backreference's ref: a group number, or a group name when IsName.
type Ref struct {
	Num    int
	Name   string
	IsName bool
}

// Handlers are RegExpValidator's onXxx callbacks; nil ones are not called. Offsets are UTF-16.
type Handlers struct {
	OnLiteralEnter                func(start int)
	OnLiteralLeave                func(start, end int)
	OnRegExpFlags                 func(start, end int, flags RegExpFlags)
	OnFlags                       func(start, end int, global, ignoreCase, multiline, unicode, sticky, dotAll, hasIndices bool)
	OnPatternEnter                func(start int)
	OnPatternLeave                func(start, end int)
	OnDisjunctionEnter            func(start int)
	OnDisjunctionLeave            func(start, end int)
	OnAlternativeEnter            func(start, index int)
	OnAlternativeLeave            func(start, end, index int)
	OnGroupEnter                  func(start int)
	OnGroupLeave                  func(start, end int)
	OnModifiersEnter              func(start int)
	OnModifiersLeave              func(start, end int)
	OnAddModifiers                func(start, end int, flags ModifierFlagSet)
	OnRemoveModifiers             func(start, end int, flags ModifierFlagSet)
	OnCapturingGroupEnter         func(start int, name string, hasName bool)
	OnCapturingGroupLeave         func(start, end int, name string, hasName bool)
	OnQuantifier                  func(start, end int, min, max float64, greedy bool)
	OnLookaroundAssertionEnter    func(start int, kind string, negate bool)
	OnLookaroundAssertionLeave    func(start, end int, kind string, negate bool)
	OnEdgeAssertion               func(start, end int, kind string)
	OnWordBoundaryAssertion       func(start, end int, kind string, negate bool)
	OnAnyCharacterSet             func(start, end int, kind string)
	OnEscapeCharacterSet          func(start, end int, kind string, negate bool)
	OnUnicodePropertyCharacterSet func(start, end int, kind, key, value string, hasValue, negate, strings bool)
	OnCharacter                   func(start, end, value int)
	OnBackreference               func(start, end int, ref Ref)
	OnCharacterClassEnter         func(start int, negate, unicodeSets bool)
	OnCharacterClassLeave         func(start, end int, negate bool)
	OnCharacterClassRange         func(start, end, min, max int)
	OnClassIntersection           func(start, end int)
	OnClassSubtraction            func(start, end int)
	OnClassStringDisjunctionEnter func(start int)
	OnClassStringDisjunctionLeave func(start, end int)
	OnStringAlternativeEnter      func(start, index int)
	OnStringAlternativeLeave      func(start, end, index int)
}

// handler is what the validator calls: Handlers (through funcHandlers) or the parser's state.
type handler interface {
	onLiteralEnter(start int)
	onLiteralLeave(start, end int)
	onRegExpFlags(start, end int, flags RegExpFlags)
	onPatternEnter(start int)
	onPatternLeave(start, end int)
	onDisjunctionEnter(start int)
	onDisjunctionLeave(start, end int)
	onAlternativeEnter(start, index int)
	onAlternativeLeave(start, end, index int)
	onGroupEnter(start int)
	onGroupLeave(start, end int)
	onModifiersEnter(start int)
	onModifiersLeave(start, end int)
	onAddModifiers(start, end int, flags ModifierFlagSet)
	onRemoveModifiers(start, end int, flags ModifierFlagSet)
	onCapturingGroupEnter(start int, name string, hasName bool)
	onCapturingGroupLeave(start, end int, name string, hasName bool)
	onQuantifier(start, end int, min, max float64, greedy bool)
	onLookaroundAssertionEnter(start int, kind string, negate bool)
	onLookaroundAssertionLeave(start, end int, kind string, negate bool)
	onEdgeAssertion(start, end int, kind string)
	onWordBoundaryAssertion(start, end int, kind string, negate bool)
	onAnyCharacterSet(start, end int, kind string)
	onEscapeCharacterSet(start, end int, kind string, negate bool)
	onUnicodePropertyCharacterSet(start, end int, kind, key, value string, hasValue, negate, strings bool)
	onCharacter(start, end, value int)
	onBackreference(start, end int, ref Ref)
	onCharacterClassEnter(start int, negate, unicodeSets bool)
	onCharacterClassLeave(start, end int, negate bool)
	onCharacterClassRange(start, end, min, max int)
	onClassIntersection(start, end int)
	onClassSubtraction(start, end int)
	onClassStringDisjunctionEnter(start int)
	onClassStringDisjunctionLeave(start, end int)
	onStringAlternativeEnter(start, index int)
	onStringAlternativeLeave(start, end, index int)
}

type funcHandlers struct{ h *Handlers }

func (f funcHandlers) onLiteralEnter(start int) {
	if f.h.OnLiteralEnter != nil {
		f.h.OnLiteralEnter(start)
	}
}
func (f funcHandlers) onLiteralLeave(start, end int) {
	if f.h.OnLiteralLeave != nil {
		f.h.OnLiteralLeave(start, end)
	}
}
func (f funcHandlers) onRegExpFlags(start, end int, fl RegExpFlags) {
	if f.h.OnRegExpFlags != nil {
		f.h.OnRegExpFlags(start, end, fl)
	}
	if f.h.OnFlags != nil {
		f.h.OnFlags(start, end, fl.Global, fl.IgnoreCase, fl.Multiline, fl.Unicode, fl.Sticky, fl.DotAll, fl.HasIndices)
	}
}
func (f funcHandlers) onPatternEnter(start int) {
	if f.h.OnPatternEnter != nil {
		f.h.OnPatternEnter(start)
	}
}
func (f funcHandlers) onPatternLeave(start, end int) {
	if f.h.OnPatternLeave != nil {
		f.h.OnPatternLeave(start, end)
	}
}
func (f funcHandlers) onDisjunctionEnter(start int) {
	if f.h.OnDisjunctionEnter != nil {
		f.h.OnDisjunctionEnter(start)
	}
}
func (f funcHandlers) onDisjunctionLeave(start, end int) {
	if f.h.OnDisjunctionLeave != nil {
		f.h.OnDisjunctionLeave(start, end)
	}
}
func (f funcHandlers) onAlternativeEnter(start, index int) {
	if f.h.OnAlternativeEnter != nil {
		f.h.OnAlternativeEnter(start, index)
	}
}
func (f funcHandlers) onAlternativeLeave(start, end, index int) {
	if f.h.OnAlternativeLeave != nil {
		f.h.OnAlternativeLeave(start, end, index)
	}
}
func (f funcHandlers) onGroupEnter(start int) {
	if f.h.OnGroupEnter != nil {
		f.h.OnGroupEnter(start)
	}
}
func (f funcHandlers) onGroupLeave(start, end int) {
	if f.h.OnGroupLeave != nil {
		f.h.OnGroupLeave(start, end)
	}
}
func (f funcHandlers) onModifiersEnter(start int) {
	if f.h.OnModifiersEnter != nil {
		f.h.OnModifiersEnter(start)
	}
}
func (f funcHandlers) onModifiersLeave(start, end int) {
	if f.h.OnModifiersLeave != nil {
		f.h.OnModifiersLeave(start, end)
	}
}
func (f funcHandlers) onAddModifiers(start, end int, fl ModifierFlagSet) {
	if f.h.OnAddModifiers != nil {
		f.h.OnAddModifiers(start, end, fl)
	}
}
func (f funcHandlers) onRemoveModifiers(start, end int, fl ModifierFlagSet) {
	if f.h.OnRemoveModifiers != nil {
		f.h.OnRemoveModifiers(start, end, fl)
	}
}
func (f funcHandlers) onCapturingGroupEnter(start int, name string, hasName bool) {
	if f.h.OnCapturingGroupEnter != nil {
		f.h.OnCapturingGroupEnter(start, name, hasName)
	}
}
func (f funcHandlers) onCapturingGroupLeave(start, end int, name string, hasName bool) {
	if f.h.OnCapturingGroupLeave != nil {
		f.h.OnCapturingGroupLeave(start, end, name, hasName)
	}
}
func (f funcHandlers) onQuantifier(start, end int, min, max float64, greedy bool) {
	if f.h.OnQuantifier != nil {
		f.h.OnQuantifier(start, end, min, max, greedy)
	}
}
func (f funcHandlers) onLookaroundAssertionEnter(start int, kind string, negate bool) {
	if f.h.OnLookaroundAssertionEnter != nil {
		f.h.OnLookaroundAssertionEnter(start, kind, negate)
	}
}
func (f funcHandlers) onLookaroundAssertionLeave(start, end int, kind string, negate bool) {
	if f.h.OnLookaroundAssertionLeave != nil {
		f.h.OnLookaroundAssertionLeave(start, end, kind, negate)
	}
}
func (f funcHandlers) onEdgeAssertion(start, end int, kind string) {
	if f.h.OnEdgeAssertion != nil {
		f.h.OnEdgeAssertion(start, end, kind)
	}
}
func (f funcHandlers) onWordBoundaryAssertion(start, end int, kind string, negate bool) {
	if f.h.OnWordBoundaryAssertion != nil {
		f.h.OnWordBoundaryAssertion(start, end, kind, negate)
	}
}
func (f funcHandlers) onAnyCharacterSet(start, end int, kind string) {
	if f.h.OnAnyCharacterSet != nil {
		f.h.OnAnyCharacterSet(start, end, kind)
	}
}
func (f funcHandlers) onEscapeCharacterSet(start, end int, kind string, negate bool) {
	if f.h.OnEscapeCharacterSet != nil {
		f.h.OnEscapeCharacterSet(start, end, kind, negate)
	}
}
func (f funcHandlers) onUnicodePropertyCharacterSet(start, end int, kind, key, value string, hasValue, negate, strings bool) {
	if f.h.OnUnicodePropertyCharacterSet != nil {
		f.h.OnUnicodePropertyCharacterSet(start, end, kind, key, value, hasValue, negate, strings)
	}
}
func (f funcHandlers) onCharacter(start, end, value int) {
	if f.h.OnCharacter != nil {
		f.h.OnCharacter(start, end, value)
	}
}
func (f funcHandlers) onBackreference(start, end int, ref Ref) {
	if f.h.OnBackreference != nil {
		f.h.OnBackreference(start, end, ref)
	}
}
func (f funcHandlers) onCharacterClassEnter(start int, negate, unicodeSets bool) {
	if f.h.OnCharacterClassEnter != nil {
		f.h.OnCharacterClassEnter(start, negate, unicodeSets)
	}
}
func (f funcHandlers) onCharacterClassLeave(start, end int, negate bool) {
	if f.h.OnCharacterClassLeave != nil {
		f.h.OnCharacterClassLeave(start, end, negate)
	}
}
func (f funcHandlers) onCharacterClassRange(start, end, min, max int) {
	if f.h.OnCharacterClassRange != nil {
		f.h.OnCharacterClassRange(start, end, min, max)
	}
}
func (f funcHandlers) onClassIntersection(start, end int) {
	if f.h.OnClassIntersection != nil {
		f.h.OnClassIntersection(start, end)
	}
}
func (f funcHandlers) onClassSubtraction(start, end int) {
	if f.h.OnClassSubtraction != nil {
		f.h.OnClassSubtraction(start, end)
	}
}
func (f funcHandlers) onClassStringDisjunctionEnter(start int) {
	if f.h.OnClassStringDisjunctionEnter != nil {
		f.h.OnClassStringDisjunctionEnter(start)
	}
}
func (f funcHandlers) onClassStringDisjunctionLeave(start, end int) {
	if f.h.OnClassStringDisjunctionLeave != nil {
		f.h.OnClassStringDisjunctionLeave(start, end)
	}
}
func (f funcHandlers) onStringAlternativeEnter(start, index int) {
	if f.h.OnStringAlternativeEnter != nil {
		f.h.OnStringAlternativeEnter(start, index)
	}
}
func (f funcHandlers) onStringAlternativeLeave(start, end, index int) {
	if f.h.OnStringAlternativeLeave != nil {
		f.h.OnStringAlternativeLeave(start, end, index)
	}
}

// --- group specifiers ----------------------------------------------------------------------

type groupSpecifiers interface {
	clear()
	isEmpty() bool
	hasInPattern(name string) bool
	hasInScope(name string) bool
	addToScope(name string)
	enterDisjunction()
	enterAlternative(index int)
	leaveDisjunction()
}

type groupSpecifiersAsES2018 struct{ groupName map[string]bool }

func (g *groupSpecifiersAsES2018) clear()                        { g.groupName = map[string]bool{} }
func (g *groupSpecifiersAsES2018) isEmpty() bool                 { return len(g.groupName) == 0 }
func (g *groupSpecifiersAsES2018) hasInPattern(name string) bool { return g.groupName[name] }
func (g *groupSpecifiersAsES2018) hasInScope(name string) bool   { return g.hasInPattern(name) }
func (g *groupSpecifiersAsES2018) addToScope(name string)        { g.groupName[name] = true }
func (g *groupSpecifiersAsES2018) enterDisjunction()             {}
func (g *groupSpecifiersAsES2018) enterAlternative(int)          {}
func (g *groupSpecifiersAsES2018) leaveDisjunction()             {}

type branchID struct {
	mark        *branchID
	markedChild *branchID
	parent      *branchID
	base        *branchID
}

func newBranchID(parent, base *branchID) *branchID {
	b := &branchID{parent: parent, base: base}
	if base == nil {
		b.base = b
	}
	return b
}

func branchesAreSeparated(first, second *branchID) bool {
	var child *branchID
	for branch := first; branch != nil; branch = branch.parent {
		branch.mark = first
		branch.markedChild = child
		child = branch
	}
	child = nil
	for branch := second; branch != nil; branch = branch.parent {
		if branch.mark == first {
			return child != nil && branch.markedChild != nil && branch.markedChild.base == child.base
		}
		child = branch
	}
	return false
}

func (b *branchID) child() *branchID   { return newBranchID(b, nil) }
func (b *branchID) sibling() *branchID { return newBranchID(b.parent, b.base) }

type groupSpecifiersAsES2025 struct {
	branchID   *branchID
	groupNames map[string][]*branchID
}

func (g *groupSpecifiersAsES2025) clear() {
	g.branchID = newBranchID(nil, nil)
	g.groupNames = map[string][]*branchID{}
}
func (g *groupSpecifiersAsES2025) isEmpty() bool     { return len(g.groupNames) == 0 }
func (g *groupSpecifiersAsES2025) enterDisjunction() { g.branchID = g.branchID.child() }
func (g *groupSpecifiersAsES2025) enterAlternative(index int) {
	if index == 0 {
		return
	}
	g.branchID = g.branchID.sibling()
}
func (g *groupSpecifiersAsES2025) leaveDisjunction() { g.branchID = g.branchID.parent }
func (g *groupSpecifiersAsES2025) hasInPattern(name string) bool {
	_, ok := g.groupNames[name]
	return ok
}
func (g *groupSpecifiersAsES2025) hasInScope(name string) bool {
	for _, branch := range g.groupNames[name] {
		if !branchesAreSeparated(branch, g.branchID) {
			return true
		}
	}
	return false
}
func (g *groupSpecifiersAsES2025) addToScope(name string) {
	g.groupNames[name] = append(g.groupNames[name], g.branchID)
}

// --- the validator -------------------------------------------------------------------------

// Validator is regexpp's RegExpValidator.
type Validator struct {
	h       handler
	strictO bool
	ecma    int

	r                           reader
	unicodeMode                 bool
	unicodeSetsMode             bool
	nFlag                       bool
	lastIntValue                float64
	lastRangeMin, lastRangeMax  float64
	lastStrValue                string
	lastAssertionIsQuantifiable bool
	numCapturingParens          int
	backreferenceNames          []string
	backreferenceNameSet        map[string]bool
	srcCtx                      *srcCtx
	groupSpecifiers             groupSpecifiers
}

// NewValidator is `new RegExpValidator(options)`; handlers may be nil.
func NewValidator(opts Options, handlers *Handlers) *Validator {
	if handlers == nil {
		handlers = &Handlers{}
	}
	return newValidator(opts, funcHandlers{handlers})
}

func newValidator(opts Options, h handler) *Validator {
	v := &Validator{h: h, strictO: opts.Strict, ecma: opts.EcmaVersion}
	if v.ecma == 0 {
		v.ecma = LatestEcmaVersion
	}
	v.lastRangeMax = math.Inf(1)
	if v.ecma >= 2025 {
		g := &groupSpecifiersAsES2025{}
		g.clear()
		v.groupSpecifiers = g
	} else {
		g := &groupSpecifiersAsES2018{}
		g.clear()
		v.groupSpecifiers = g
	}
	return v
}

// run calls fn, turning a raise (or an UnknownError of the parser state) into an error.
func run(fn func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case *RegExpSyntaxError:
				err = e
			case unknownError:
				err = ErrUnknown
			default:
				panic(r)
			}
		}
	}()
	fn()
	return nil
}

type unknownError struct{}

func normEnd(src []uint16, end int) int {
	if end < 0 {
		return len(src)
	}
	return end
}

// ValidateLiteral is validateLiteral(source, start, end); end < 0 means the whole string.
func (v *Validator) ValidateLiteral(source string, start, end int) error {
	src := toUTF16(source)
	return run(func() { v.validateLiteral(src, start, normEnd(src, end)) })
}

// ValidateFlags is validateFlags(source, start, end); end < 0 means the whole string.
func (v *Validator) ValidateFlags(source string, start, end int) error {
	src := toUTF16(source)
	return run(func() { v.validateFlags(src, start, normEnd(src, end)) })
}

// ValidatePattern is validatePattern(source, start, end, uFlagOrFlags); end < 0 means the
// whole string.
func (v *Validator) ValidatePattern(source string, start, end int, flags PatternFlags) error {
	src := toUTF16(source)
	return run(func() { v.validatePattern(src, start, normEnd(src, end), flags) })
}

func (v *Validator) validateLiteral(source []uint16, start, end int) {
	v.srcCtx = &srcCtx{source: source, start: start, end: end, kind: srcLiteral}
	v.unicodeSetsMode, v.unicodeMode, v.nFlag = false, false, false
	v.reset(source, start, end)
	v.h.onLiteralEnter(start)
	if v.eat(chSolidus) && v.eatRegExpBody() && v.eat(chSolidus) {
		flagStart := v.index()
		unicode := includesUnit(source, 'u', flagStart)
		unicodeSets := includesUnit(source, 'v', flagStart)
		v.validateFlagsInternal(source, flagStart, end)
		v.validatePatternInternal(source, start+1, flagStart-1, PatternFlags{Unicode: unicode, UnicodeSets: unicodeSets})
	} else if start >= end {
		v.raise("Empty")
	} else {
		c := fromCodePoint(v.currentCodePoint())
		v.raise("Unexpected character '" + c + "'")
	}
	v.h.onLiteralLeave(start, end)
}

func includesUnit(s []uint16, c uint16, from int) bool {
	if from < 0 {
		from = 0
	}
	for i := from; i < len(s); i++ {
		if s[i] == c {
			return true
		}
	}
	return false
}

func (v *Validator) validateFlags(source []uint16, start, end int) {
	v.srcCtx = &srcCtx{source: source, start: start, end: end, kind: srcFlags}
	v.validateFlagsInternal(source, start, end)
}

func (v *Validator) validatePattern(source []uint16, start, end int, flags PatternFlags) {
	v.srcCtx = &srcCtx{source: source, start: start, end: end, kind: srcPattern}
	v.validatePatternInternal(source, start, end, flags)
}

func (v *Validator) validatePatternInternal(source []uint16, start, end int, flags PatternFlags) {
	unicodeMode, nFlag, unicodeSetsMode := v.parseFlagsOptionToMode(flags, end)
	v.unicodeMode = unicodeMode
	v.nFlag = nFlag
	v.unicodeSetsMode = unicodeSetsMode
	v.reset(source, start, end)
	v.consumePattern()
	if !v.nFlag && v.ecma >= 2018 && !v.groupSpecifiers.isEmpty() {
		v.nFlag = true
		v.rewind(start)
		v.consumePattern()
	}
}

func (v *Validator) validateFlagsInternal(source []uint16, start, end int) {
	flags := v.parseFlags(source, start, end)
	v.h.onRegExpFlags(start, end, flags)
}

func (v *Validator) parseFlagsOptionToMode(f PatternFlags, sourceEnd int) (unicodeMode, nFlag, unicodeSetsMode bool) {
	unicode := false
	unicodeSets := false
	if v.ecma >= 2015 {
		unicode = f.Unicode
		if v.ecma >= 2024 {
			unicodeSets = f.UnicodeSets
		}
	}
	if unicode && unicodeSets {
		v.raiseFlags("Invalid regular expression flags", sourceEnd+1, unicode, unicodeSets)
	}
	unicodeMode = unicode || unicodeSets
	nFlag = (unicode && v.ecma >= 2018) || unicodeSets || (v.strictO && v.ecma >= 2023)
	unicodeSetsMode = unicodeSets
	return
}

func (v *Validator) strict() bool { return v.strictO || v.unicodeMode }

func (v *Validator) index() int            { return v.r.i }
func (v *Validator) currentCodePoint() int { return v.r.cp1 }
func (v *Validator) nextCodePoint() int    { return v.r.cp2 }
func (v *Validator) nextCodePoint2() int   { return v.r.cp3 }
func (v *Validator) nextCodePoint3() int   { return v.r.cp4 }
func (v *Validator) reset(source []uint16, start, end int) {
	v.r.reset(source, start, end, v.unicodeMode)
}
func (v *Validator) rewind(index int)            { v.r.rewind(index) }
func (v *Validator) advance()                    { v.r.advance() }
func (v *Validator) eat(cp int) bool             { return v.r.eat(cp) }
func (v *Validator) eat2(cp1, cp2 int) bool      { return v.r.eat2(cp1, cp2) }
func (v *Validator) eat3(cp1, cp2, cp3 int) bool { return v.r.eat3(cp1, cp2, cp3) }

func (v *Validator) raise(message string) {
	panic(newRegExpSyntaxError(v.srcCtx, v.unicodeMode && !v.unicodeSetsMode, v.unicodeSetsMode, v.index(), message))
}

func (v *Validator) raiseIndex(message string, index int) {
	panic(newRegExpSyntaxError(v.srcCtx, v.unicodeMode && !v.unicodeSetsMode, v.unicodeSetsMode, index, message))
}

func (v *Validator) raiseFlags(message string, index int, unicode, unicodeSets bool) {
	panic(newRegExpSyntaxError(v.srcCtx, unicode, unicodeSets, index, message))
}

func (v *Validator) eatRegExpBody() bool {
	start := v.index()
	inClass := false
	escaped := false
	for {
		cp := v.currentCodePoint()
		if cp == -1 || isLineTerminator(cp) {
			kind := "regular expression"
			if inClass {
				kind = "character class"
			}
			v.raise("Unterminated " + kind)
		}
		if escaped {
			escaped = false
		} else if cp == chBackslash {
			escaped = true
		} else if cp == chLeftSquare {
			inClass = true
		} else if cp == chRightSquare {
			inClass = false
		} else if (cp == chSolidus && !inClass) || (cp == chAsterisk && v.index() == start) {
			break
		}
		v.advance()
	}
	return v.index() != start
}

func (v *Validator) consumePattern() {
	start := v.index()
	v.numCapturingParens = v.countCapturingParens()
	v.groupSpecifiers.clear()
	v.backreferenceNames = v.backreferenceNames[:0]
	v.backreferenceNameSet = map[string]bool{}
	v.h.onPatternEnter(start)
	v.consumeDisjunction()
	cp := v.currentCodePoint()
	if v.currentCodePoint() != -1 {
		if cp == chRightParen {
			v.raise("Unmatched ')'")
		}
		if cp == chBackslash {
			v.raise("\\ at end of pattern")
		}
		if cp == chRightSquare || cp == chRightCurly {
			v.raise("Lone quantifier brackets")
		}
		c := fromCodePoint(cp)
		v.raise("Unexpected character '" + c + "'")
	}
	for _, name := range v.backreferenceNames {
		if !v.groupSpecifiers.hasInPattern(name) {
			v.raise("Invalid named capture referenced")
		}
	}
	v.h.onPatternLeave(start, v.index())
}

func (v *Validator) countCapturingParens() int {
	start := v.index()
	inClass := false
	escaped := false
	count := 0
	for {
		cp := v.currentCodePoint()
		if cp == -1 {
			break
		}
		if escaped {
			escaped = false
		} else if cp == chBackslash {
			escaped = true
		} else if cp == chLeftSquare {
			inClass = true
		} else if cp == chRightSquare {
			inClass = false
		} else if cp == chLeftParen && !inClass &&
			(v.nextCodePoint() != chQuestion ||
				(v.nextCodePoint2() == chLessThan && v.nextCodePoint3() != chEquals && v.nextCodePoint3() != chExclamation)) {
			count++
		}
		v.advance()
	}
	v.rewind(start)
	return count
}

func (v *Validator) consumeDisjunction() {
	start := v.index()
	i := 0
	v.groupSpecifiers.enterDisjunction()
	v.h.onDisjunctionEnter(start)
	for {
		v.consumeAlternative(i)
		i++
		if !v.eat(chVerticalLine) {
			break
		}
	}
	if v.consumeQuantifier(true) {
		v.raise("Nothing to repeat")
	}
	if v.eat(chLeftCurly) {
		v.raise("Lone quantifier brackets")
	}
	v.h.onDisjunctionLeave(start, v.index())
	v.groupSpecifiers.leaveDisjunction()
}

func (v *Validator) consumeAlternative(i int) {
	start := v.index()
	v.groupSpecifiers.enterAlternative(i)
	v.h.onAlternativeEnter(start, i)
	for v.currentCodePoint() != -1 && v.consumeTerm() {
	}
	v.h.onAlternativeLeave(start, v.index(), i)
}

func (v *Validator) consumeTerm() bool {
	if v.unicodeMode || v.strict() {
		return v.consumeAssertion() || (v.consumeAtom() && v.consumeOptionalQuantifier())
	}
	return (v.consumeAssertion() && (!v.lastAssertionIsQuantifiable || v.consumeOptionalQuantifier())) ||
		(v.consumeExtendedAtom() && v.consumeOptionalQuantifier())
}

func (v *Validator) consumeOptionalQuantifier() bool {
	v.consumeQuantifier(false)
	return true
}

func (v *Validator) consumeAssertion() bool {
	start := v.index()
	v.lastAssertionIsQuantifiable = false
	if v.eat(chCircumflex) {
		v.h.onEdgeAssertion(start, v.index(), "start")
		return true
	}
	if v.eat(chDollar) {
		v.h.onEdgeAssertion(start, v.index(), "end")
		return true
	}
	if v.eat2(chBackslash, chUpperB) {
		v.h.onWordBoundaryAssertion(start, v.index(), "word", true)
		return true
	}
	if v.eat2(chBackslash, chLowerB) {
		v.h.onWordBoundaryAssertion(start, v.index(), "word", false)
		return true
	}
	if v.eat2(chLeftParen, chQuestion) {
		lookbehind := v.ecma >= 2018 && v.eat(chLessThan)
		negate := false
		if v.eat(chEquals) || func() bool { negate = v.eat(chExclamation); return negate }() {
			kind := "lookahead"
			if lookbehind {
				kind = "lookbehind"
			}
			v.h.onLookaroundAssertionEnter(start, kind, negate)
			v.consumeDisjunction()
			if !v.eat(chRightParen) {
				v.raise("Unterminated group")
			}
			v.lastAssertionIsQuantifiable = !lookbehind && !v.strict()
			v.h.onLookaroundAssertionLeave(start, v.index(), kind, negate)
			return true
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) consumeQuantifier(noConsume bool) bool {
	start := v.index()
	var min, max float64
	if v.eat(chAsterisk) {
		min, max = 0, math.Inf(1)
	} else if v.eat(chPlus) {
		min, max = 1, math.Inf(1)
	} else if v.eat(chQuestion) {
		min, max = 0, 1
	} else if v.eatBracedQuantifier(noConsume) {
		min, max = v.lastRangeMin, v.lastRangeMax
	} else {
		return false
	}
	greedy := !v.eat(chQuestion)
	if !noConsume {
		v.h.onQuantifier(start, v.index(), min, max, greedy)
	}
	return true
}

func (v *Validator) eatBracedQuantifier(noError bool) bool {
	start := v.index()
	if v.eat(chLeftCurly) {
		if v.eatDecimalDigits() {
			min := v.lastIntValue
			max := min
			if v.eat(chComma) {
				if v.eatDecimalDigits() {
					max = v.lastIntValue
				} else {
					max = math.Inf(1)
				}
			}
			if v.eat(chRightCurly) {
				if !noError && max < min {
					v.raise("numbers out of order in {} quantifier")
				}
				v.lastRangeMin, v.lastRangeMax = min, max
				return true
			}
		}
		if !noError && (v.unicodeMode || v.strict()) {
			v.raise("Incomplete quantifier")
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) consumeAtom() bool {
	if v.consumePatternCharacter() || v.consumeDot() || v.consumeReverseSolidusAtomEscape() {
		return true
	}
	if ok, _ := v.consumeCharacterClass(); ok {
		return true
	}
	return v.consumeCapturingGroup() || v.consumeUncapturingGroup()
}

func (v *Validator) consumeDot() bool {
	if v.eat(chFullStop) {
		v.h.onAnyCharacterSet(v.index()-1, v.index(), "any")
		return true
	}
	return false
}

func (v *Validator) consumeReverseSolidusAtomEscape() bool {
	start := v.index()
	if v.eat(chBackslash) {
		if v.consumeAtomEscape() {
			return true
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) consumeUncapturingGroup() bool {
	start := v.index()
	if v.eat2(chLeftParen, chQuestion) {
		v.h.onGroupEnter(start)
		if v.ecma >= 2025 {
			v.consumeModifiers()
		}
		if !v.eat(chColon) {
			v.rewind(start + 1)
			v.raise("Invalid group")
		}
		v.consumeDisjunction()
		if !v.eat(chRightParen) {
			v.raise("Unterminated group")
		}
		v.h.onGroupLeave(start, v.index())
		return true
	}
	return false
}

func (v *Validator) consumeModifiers() bool {
	start := v.index()
	hasAddModifiers := v.eatModifiers()
	addModifiersEnd := v.index()
	hasHyphen := v.eat(chHyphen)
	if !hasAddModifiers && !hasHyphen {
		return false
	}
	v.h.onModifiersEnter(start)
	addModifiers := v.parseModifiers(start, addModifiersEnd)
	v.h.onAddModifiers(start, addModifiersEnd, addModifiers)
	if hasHyphen {
		modifiersStart := v.index()
		if !v.eatModifiers() && !hasAddModifiers && v.currentCodePoint() == chColon {
			v.raise("Invalid empty flags")
		}
		modifiers := v.parseModifiers(modifiersStart, v.index())
		if modifiers.IgnoreCase && addModifiers.IgnoreCase {
			v.raise("Duplicated flag 'i'")
		}
		if modifiers.Multiline && addModifiers.Multiline {
			v.raise("Duplicated flag 'm'")
		}
		if modifiers.DotAll && addModifiers.DotAll {
			v.raise("Duplicated flag 's'")
		}
		v.h.onRemoveModifiers(modifiersStart, v.index(), modifiers)
	}
	v.h.onModifiersLeave(start, v.index())
	return true
}

func (v *Validator) consumeCapturingGroup() bool {
	start := v.index()
	if v.eat(chLeftParen) {
		name, hasName := "", false
		if v.ecma >= 2018 {
			if v.consumeGroupSpecifier() {
				name, hasName = v.lastStrValue, true
			} else if v.currentCodePoint() == chQuestion {
				v.rewind(start)
				return false
			}
		} else if v.currentCodePoint() == chQuestion {
			v.rewind(start)
			return false
		}
		v.h.onCapturingGroupEnter(start, name, hasName)
		v.consumeDisjunction()
		if !v.eat(chRightParen) {
			v.raise("Unterminated group")
		}
		v.h.onCapturingGroupLeave(start, v.index(), name, hasName)
		return true
	}
	return false
}

func (v *Validator) consumeExtendedAtom() bool {
	if v.consumeDot() || v.consumeReverseSolidusAtomEscape() || v.consumeReverseSolidusFollowedByC() {
		return true
	}
	if ok, _ := v.consumeCharacterClass(); ok {
		return true
	}
	return v.consumeCapturingGroup() || v.consumeUncapturingGroup() ||
		v.consumeInvalidBracedQuantifier() || v.consumeExtendedPatternCharacter()
}

func (v *Validator) consumeReverseSolidusFollowedByC() bool {
	start := v.index()
	if v.currentCodePoint() == chBackslash && v.nextCodePoint() == chLowerC {
		v.lastIntValue = float64(v.currentCodePoint())
		v.advance()
		v.h.onCharacter(start, v.index(), chBackslash)
		return true
	}
	return false
}

func (v *Validator) consumeInvalidBracedQuantifier() bool {
	if v.eatBracedQuantifier(true) {
		v.raise("Nothing to repeat")
	}
	return false
}

func (v *Validator) consumePatternCharacter() bool {
	start := v.index()
	cp := v.currentCodePoint()
	if cp != -1 && !isSyntaxCharacter(cp) {
		v.advance()
		v.h.onCharacter(start, v.index(), cp)
		return true
	}
	return false
}

func (v *Validator) consumeExtendedPatternCharacter() bool {
	start := v.index()
	cp := v.currentCodePoint()
	if cp != -1 && cp != chCircumflex && cp != chDollar && cp != chBackslash && cp != chFullStop &&
		cp != chAsterisk && cp != chPlus && cp != chQuestion && cp != chLeftParen &&
		cp != chRightParen && cp != chLeftSquare && cp != chVerticalLine {
		v.advance()
		v.h.onCharacter(start, v.index(), cp)
		return true
	}
	return false
}

func (v *Validator) consumeGroupSpecifier() bool {
	start := v.index()
	if v.eat(chQuestion) {
		if v.eatGroupName() {
			if !v.groupSpecifiers.hasInScope(v.lastStrValue) {
				v.groupSpecifiers.addToScope(v.lastStrValue)
				return true
			}
			v.raise("Duplicate capture group name")
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) consumeAtomEscape() bool {
	if v.consumeBackreference() {
		return true
	}
	if ok, _ := v.consumeCharacterClassEscape(); ok {
		return true
	}
	if v.consumeCharacterEscape() || (v.nFlag && v.consumeKGroupName()) {
		return true
	}
	if v.strict() || v.unicodeMode {
		v.raise("Invalid escape")
	}
	return false
}

func (v *Validator) consumeBackreference() bool {
	start := v.index()
	if v.eatDecimalEscape() {
		n := v.lastIntValue
		if n <= float64(v.numCapturingParens) {
			v.h.onBackreference(start-1, v.index(), Ref{Num: int(n)})
			return true
		}
		if v.strict() || v.unicodeMode {
			v.raise("Invalid escape")
		}
		v.rewind(start)
	}
	return false
}

// consumeCharacterClassEscape returns (matched, mayContainStrings): regexpp's `{}` /
// `{mayContainStrings}` / null.
func (v *Validator) consumeCharacterClassEscape() (bool, bool) {
	start := v.index()
	type esc struct {
		cp     int
		kind   string
		negate bool
	}
	for _, e := range [...]esc{
		{chLowerD, "digit", false}, {chUpperD, "digit", true},
		{chLowerS, "space", false}, {chUpperS, "space", true},
		{chLowerW, "word", false}, {chUpperW, "word", true},
	} {
		if v.eat(e.cp) {
			v.lastIntValue = -1
			v.h.onEscapeCharacterSet(start-1, v.index(), e.kind, e.negate)
			return true, false
		}
	}
	negate := false
	if v.unicodeMode && v.ecma >= 2018 &&
		(v.eat(chLowerP) || func() bool { negate = v.eat(chUpperP); return negate }()) {
		v.lastIntValue = -1
		if v.eat(chLeftCurly) {
			if res, ok := v.eatUnicodePropertyValueExpression(); ok && v.eat(chRightCurly) {
				if negate && res.strings {
					v.raise("Invalid property name")
				}
				v.h.onUnicodePropertyCharacterSet(start-1, v.index(), "property", res.key, res.value, res.hasValue, negate, res.strings)
				return true, res.strings
			}
		}
		v.raise("Invalid property name")
	}
	return false, false
}

func (v *Validator) consumeCharacterEscape() bool {
	start := v.index()
	if v.eatControlEscape() || v.eatCControlLetter() || v.eatZero() || v.eatHexEscapeSequence() ||
		v.eatRegExpUnicodeEscapeSequence(false) ||
		(!v.strict() && !v.unicodeMode && v.eatLegacyOctalEscapeSequence()) ||
		v.eatIdentityEscape() {
		v.h.onCharacter(start-1, v.index(), int(v.lastIntValue))
		return true
	}
	return false
}

func (v *Validator) consumeKGroupName() bool {
	start := v.index()
	if v.eat(chLowerK) {
		if v.eatGroupName() {
			groupName := v.lastStrValue
			if !v.backreferenceNameSet[groupName] {
				v.backreferenceNameSet[groupName] = true
				v.backreferenceNames = append(v.backreferenceNames, groupName)
			}
			v.h.onBackreference(start-1, v.index(), Ref{Name: groupName, IsName: true})
			return true
		}
		v.raise("Invalid named reference")
	}
	return false
}

// consumeCharacterClass returns (matched, mayContainStrings).
func (v *Validator) consumeCharacterClass() (bool, bool) {
	start := v.index()
	if v.eat(chLeftSquare) {
		negate := v.eat(chCircumflex)
		v.h.onCharacterClassEnter(start, negate, v.unicodeSetsMode)
		mayContainStrings := v.consumeClassContents()
		if !v.eat(chRightSquare) {
			if v.currentCodePoint() == -1 {
				v.raise("Unterminated character class")
			}
			v.raise("Invalid character in character class")
		}
		if negate && mayContainStrings {
			v.raise("Negated character class may contain strings")
		}
		v.h.onCharacterClassLeave(start, v.index(), negate)
		return true, mayContainStrings
	}
	return false, false
}

// consumeClassContents returns mayContainStrings.
func (v *Validator) consumeClassContents() bool {
	if v.unicodeSetsMode {
		if v.currentCodePoint() == chRightSquare {
			return false
		}
		return v.consumeClassSetExpression()
	}
	strict := v.strict() || v.unicodeMode
	for {
		rangeStart := v.index()
		if !v.consumeClassAtom() {
			break
		}
		min := v.lastIntValue
		if !v.eat(chHyphen) {
			continue
		}
		v.h.onCharacter(v.index()-1, v.index(), chHyphen)
		if !v.consumeClassAtom() {
			break
		}
		max := v.lastIntValue
		if min == -1 || max == -1 {
			if strict {
				v.raise("Invalid character class")
			}
			continue
		}
		if min > max {
			v.raise("Range out of order in character class")
		}
		v.h.onCharacterClassRange(rangeStart, v.index(), int(min), int(max))
	}
	return false
}

func (v *Validator) consumeClassAtom() bool {
	start := v.index()
	cp := v.currentCodePoint()
	if cp != -1 && cp != chBackslash && cp != chRightSquare {
		v.advance()
		v.lastIntValue = float64(cp)
		v.h.onCharacter(start, v.index(), cp)
		return true
	}
	if v.eat(chBackslash) {
		if v.consumeClassEscape() {
			return true
		}
		if !v.strict() && v.currentCodePoint() == chLowerC {
			v.lastIntValue = chBackslash
			v.h.onCharacter(start, v.index(), chBackslash)
			return true
		}
		if v.strict() || v.unicodeMode {
			v.raise("Invalid escape")
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) consumeClassEscape() bool {
	start := v.index()
	if v.eat(chLowerB) {
		v.lastIntValue = chBackspace
		v.h.onCharacter(start-1, v.index(), chBackspace)
		return true
	}
	if v.unicodeMode && v.eat(chHyphen) {
		v.lastIntValue = chHyphen
		v.h.onCharacter(start-1, v.index(), chHyphen)
		return true
	}
	if !v.strict() && !v.unicodeMode && v.currentCodePoint() == chLowerC {
		cp := v.nextCodePoint()
		if isDecimalDigit(cp) || cp == chLowLine {
			v.advance()
			v.advance()
			v.lastIntValue = float64(cp % 0x20)
			v.h.onCharacter(start-1, v.index(), cp%0x20)
			return true
		}
	}
	if ok, _ := v.consumeCharacterClassEscape(); ok {
		return true
	}
	return v.consumeCharacterEscape()
}

// consumeClassSetExpression returns mayContainStrings.
func (v *Validator) consumeClassSetExpression() bool {
	start := v.index()
	mayContainStrings := false
	if v.consumeClassSetCharacter() {
		if v.consumeClassSetRangeFromOperator(start) {
			v.consumeClassUnionRight(false)
			return false
		}
		mayContainStrings = false
	} else if ok, s := v.consumeClassSetOperand(); ok {
		mayContainStrings = s
	} else {
		cp := v.currentCodePoint()
		if cp == chBackslash {
			v.advance()
			v.raise("Invalid escape")
		}
		if cp == v.nextCodePoint() && isClassSetReservedDoublePunctuatorCharacter(cp) {
			v.raise("Invalid set operation in character class")
		}
		v.raise("Invalid character in character class")
	}
	if v.eat2(chAmpersand, chAmpersand) {
		for v.currentCodePoint() != chAmpersand {
			ok, s := v.consumeClassSetOperand()
			if !ok {
				break
			}
			v.h.onClassIntersection(start, v.index())
			if !s {
				mayContainStrings = false
			}
			if v.eat2(chAmpersand, chAmpersand) {
				continue
			}
			return mayContainStrings
		}
		v.raise("Invalid character in character class")
	}
	if v.eat2(chHyphen, chHyphen) {
		for {
			if ok, _ := v.consumeClassSetOperand(); !ok {
				break
			}
			v.h.onClassSubtraction(start, v.index())
			if v.eat2(chHyphen, chHyphen) {
				continue
			}
			return mayContainStrings
		}
		v.raise("Invalid character in character class")
	}
	return v.consumeClassUnionRight(mayContainStrings)
}

func (v *Validator) consumeClassUnionRight(mayContainStrings bool) bool {
	for {
		start := v.index()
		if v.consumeClassSetCharacter() {
			v.consumeClassSetRangeFromOperator(start)
			continue
		}
		if ok, s := v.consumeClassSetOperand(); ok {
			if s {
				mayContainStrings = true
			}
			continue
		}
		break
	}
	return mayContainStrings
}

func (v *Validator) consumeClassSetRangeFromOperator(start int) bool {
	currentStart := v.index()
	min := v.lastIntValue
	if v.eat(chHyphen) {
		if v.consumeClassSetCharacter() {
			max := v.lastIntValue
			if min == -1 || max == -1 {
				v.raise("Invalid character class")
			}
			if min > max {
				v.raise("Range out of order in character class")
			}
			v.h.onCharacterClassRange(start, v.index(), int(min), int(max))
			return true
		}
		v.rewind(currentStart)
	}
	return false
}

func (v *Validator) consumeClassSetOperand() (bool, bool) {
	if ok, s := v.consumeNestedClass(); ok {
		return true, s
	}
	if ok, s := v.consumeClassStringDisjunction(); ok {
		return true, s
	}
	if v.consumeClassSetCharacter() {
		return true, false
	}
	return false, false
}

func (v *Validator) consumeNestedClass() (bool, bool) {
	start := v.index()
	if v.eat(chLeftSquare) {
		negate := v.eat(chCircumflex)
		v.h.onCharacterClassEnter(start, negate, true)
		mayContainStrings := v.consumeClassContents()
		if !v.eat(chRightSquare) {
			v.raise("Unterminated character class")
		}
		if negate && mayContainStrings {
			v.raise("Negated character class may contain strings")
		}
		v.h.onCharacterClassLeave(start, v.index(), negate)
		return true, mayContainStrings
	}
	if v.eat(chBackslash) {
		if ok, s := v.consumeCharacterClassEscape(); ok {
			return true, s
		}
		v.rewind(start)
	}
	return false, false
}

func (v *Validator) consumeClassStringDisjunction() (bool, bool) {
	start := v.index()
	if v.eat3(chBackslash, chLowerQ, chLeftCurly) {
		v.h.onClassStringDisjunctionEnter(start)
		i := 0
		mayContainStrings := false
		for {
			if v.consumeClassString(i) {
				mayContainStrings = true
			}
			i++
			if !v.eat(chVerticalLine) {
				break
			}
		}
		if v.eat(chRightCurly) {
			v.h.onClassStringDisjunctionLeave(start, v.index())
			return true, mayContainStrings
		}
		v.raise("Unterminated class string disjunction")
	}
	return false, false
}

func (v *Validator) consumeClassString(i int) bool {
	start := v.index()
	count := 0
	v.h.onStringAlternativeEnter(start, i)
	for v.currentCodePoint() != -1 && v.consumeClassSetCharacter() {
		count++
	}
	v.h.onStringAlternativeLeave(start, v.index(), i)
	return count != 1
}

func (v *Validator) consumeClassSetCharacter() bool {
	start := v.index()
	cp := v.currentCodePoint()
	if cp != v.nextCodePoint() || !isClassSetReservedDoublePunctuatorCharacter(cp) {
		if cp != -1 && !isClassSetSyntaxCharacter(cp) {
			v.lastIntValue = float64(cp)
			v.advance()
			v.h.onCharacter(start, v.index(), cp)
			return true
		}
	}
	if v.eat(chBackslash) {
		if v.consumeCharacterEscape() {
			return true
		}
		if isClassSetReservedPunctuator(v.currentCodePoint()) {
			c := v.currentCodePoint()
			v.lastIntValue = float64(c)
			v.advance()
			v.h.onCharacter(start, v.index(), c)
			return true
		}
		if v.eat(chLowerB) {
			v.lastIntValue = chBackspace
			v.h.onCharacter(start, v.index(), chBackspace)
			return true
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) eatGroupName() bool {
	if v.eat(chLessThan) {
		if v.eatRegExpIdentifierName() && v.eat(chGreaterThan) {
			return true
		}
		v.raise("Invalid capture group name")
	}
	return false
}

func (v *Validator) eatRegExpIdentifierName() bool {
	if v.eatRegExpIdentifierStart() {
		var b strings.Builder
		b.WriteString(fromCodePoint(int(v.lastIntValue)))
		for v.eatRegExpIdentifierPart() {
			b.WriteString(fromCodePoint(int(v.lastIntValue)))
		}
		v.lastStrValue = b.String()
		return true
	}
	return false
}

func (v *Validator) eatRegExpIdentifierStart() bool {
	start := v.index()
	forceUFlag := !v.unicodeMode && v.ecma >= 2020
	cp := v.currentCodePoint()
	v.advance()
	if cp == chBackslash && v.eatRegExpUnicodeEscapeSequence(forceUFlag) {
		cp = int(v.lastIntValue)
	} else if forceUFlag && isLeadSurrogate(cp) && isTrailSurrogate(v.currentCodePoint()) {
		cp = combineSurrogatePair(cp, v.currentCodePoint())
		v.advance()
	}
	if isIdentifierStartChar(cp) {
		v.lastIntValue = float64(cp)
		return true
	}
	if v.index() != start {
		v.rewind(start)
	}
	return false
}

func (v *Validator) eatRegExpIdentifierPart() bool {
	start := v.index()
	forceUFlag := !v.unicodeMode && v.ecma >= 2020
	cp := v.currentCodePoint()
	v.advance()
	if cp == chBackslash && v.eatRegExpUnicodeEscapeSequence(forceUFlag) {
		cp = int(v.lastIntValue)
	} else if forceUFlag && isLeadSurrogate(cp) && isTrailSurrogate(v.currentCodePoint()) {
		cp = combineSurrogatePair(cp, v.currentCodePoint())
		v.advance()
	}
	if isIdentifierPartChar(cp) {
		v.lastIntValue = float64(cp)
		return true
	}
	if v.index() != start {
		v.rewind(start)
	}
	return false
}

func (v *Validator) eatCControlLetter() bool {
	start := v.index()
	if v.eat(chLowerC) {
		if v.eatControlLetter() {
			return true
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) eatZero() bool {
	if v.currentCodePoint() == chDigit0 && !isDecimalDigit(v.nextCodePoint()) {
		v.lastIntValue = 0
		v.advance()
		return true
	}
	return false
}

func (v *Validator) eatControlEscape() bool {
	switch {
	case v.eat(chLowerF):
		v.lastIntValue = chFormFeed
	case v.eat(chLowerN):
		v.lastIntValue = chLineFeed
	case v.eat(chLowerR):
		v.lastIntValue = chCarriageReturn
	case v.eat(chLowerT):
		v.lastIntValue = chTab
	case v.eat(chLowerV):
		v.lastIntValue = chLineTab
	default:
		return false
	}
	return true
}

func (v *Validator) eatControlLetter() bool {
	cp := v.currentCodePoint()
	if isLatinLetter(cp) {
		v.advance()
		v.lastIntValue = float64(cp % 0x20)
		return true
	}
	return false
}

func (v *Validator) eatRegExpUnicodeEscapeSequence(forceUFlag bool) bool {
	start := v.index()
	uFlag := forceUFlag || v.unicodeMode
	if v.eat(chLowerU) {
		if (uFlag && v.eatRegExpUnicodeSurrogatePairEscape()) || v.eatFixedHexDigits(4) ||
			(uFlag && v.eatRegExpUnicodeCodePointEscape()) {
			return true
		}
		if v.strict() || uFlag {
			v.raise("Invalid unicode escape")
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) eatRegExpUnicodeSurrogatePairEscape() bool {
	start := v.index()
	if v.eatFixedHexDigits(4) {
		lead := int(v.lastIntValue)
		if isLeadSurrogate(lead) && v.eat(chBackslash) && v.eat(chLowerU) && v.eatFixedHexDigits(4) {
			trail := int(v.lastIntValue)
			if isTrailSurrogate(trail) {
				v.lastIntValue = float64(combineSurrogatePair(lead, trail))
				return true
			}
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) eatRegExpUnicodeCodePointEscape() bool {
	start := v.index()
	if v.eat(chLeftCurly) && v.eatHexDigits() && v.eat(chRightCurly) && isValidUnicode(v.lastIntValue) {
		return true
	}
	v.rewind(start)
	return false
}

func (v *Validator) eatIdentityEscape() bool {
	cp := v.currentCodePoint()
	if v.isValidIdentityEscape(cp) {
		v.lastIntValue = float64(cp)
		v.advance()
		return true
	}
	return false
}

func (v *Validator) isValidIdentityEscape(cp int) bool {
	if cp == -1 {
		return false
	}
	if v.unicodeMode {
		return isSyntaxCharacter(cp) || cp == chSolidus
	}
	if v.strict() {
		return !isIDContinue(cp)
	}
	if v.nFlag {
		return !(cp == chLowerC || cp == chLowerK)
	}
	return cp != chLowerC
}

func (v *Validator) eatDecimalEscape() bool {
	v.lastIntValue = 0
	cp := v.currentCodePoint()
	if cp >= chDigit1 && cp <= chDigit9 {
		for {
			v.lastIntValue = 10*v.lastIntValue + float64(cp-chDigit0)
			v.advance()
			cp = v.currentCodePoint()
			if !(cp >= chDigit0 && cp <= chDigit9) {
				break
			}
		}
		return true
	}
	return false
}

type propertyResult struct {
	key      string
	value    string
	hasValue bool
	strings  bool
}

func (v *Validator) eatUnicodePropertyValueExpression() (propertyResult, bool) {
	start := v.index()
	if v.eatUnicodePropertyName() && v.eat(chEquals) {
		key := v.lastStrValue
		if v.eatUnicodePropertyValue() {
			value := v.lastStrValue
			if isValidUnicodeProperty(v.ecma, key, value) {
				return propertyResult{key: key, value: value, hasValue: value != ""}, true
			}
			v.raise("Invalid property name")
		}
	}
	v.rewind(start)
	if v.eatLoneUnicodePropertyNameOrValue() {
		nameOrValue := v.lastStrValue
		if isValidUnicodeProperty(v.ecma, "General_Category", nameOrValue) {
			return propertyResult{key: "General_Category", value: nameOrValue, hasValue: nameOrValue != ""}, true
		}
		if isValidLoneUnicodeProperty(v.ecma, nameOrValue) {
			return propertyResult{key: nameOrValue}, true
		}
		if v.unicodeSetsMode && isValidLoneUnicodePropertyOfString(v.ecma, nameOrValue) {
			return propertyResult{key: nameOrValue, strings: true}, true
		}
		v.raise("Invalid property name")
	}
	return propertyResult{}, false
}

func (v *Validator) eatUnicodePropertyName() bool {
	var b strings.Builder
	for isUnicodePropertyNameCharacter(v.currentCodePoint()) {
		b.WriteByte(byte(v.currentCodePoint()))
		v.advance()
	}
	v.lastStrValue = b.String()
	return v.lastStrValue != ""
}

func (v *Validator) eatUnicodePropertyValue() bool {
	var b strings.Builder
	for isUnicodePropertyValueCharacter(v.currentCodePoint()) {
		b.WriteByte(byte(v.currentCodePoint()))
		v.advance()
	}
	v.lastStrValue = b.String()
	return v.lastStrValue != ""
}

func (v *Validator) eatLoneUnicodePropertyNameOrValue() bool { return v.eatUnicodePropertyValue() }

func (v *Validator) eatHexEscapeSequence() bool {
	start := v.index()
	if v.eat(chLowerX) {
		if v.eatFixedHexDigits(2) {
			return true
		}
		if v.unicodeMode || v.strict() {
			v.raise("Invalid escape")
		}
		v.rewind(start)
	}
	return false
}

func (v *Validator) eatDecimalDigits() bool {
	start := v.index()
	v.lastIntValue = 0
	for isDecimalDigit(v.currentCodePoint()) {
		v.lastIntValue = 10*v.lastIntValue + float64(digitToInt(v.currentCodePoint()))
		v.advance()
	}
	return v.index() != start
}

func (v *Validator) eatHexDigits() bool {
	start := v.index()
	v.lastIntValue = 0
	for isHexDigit(v.currentCodePoint()) {
		v.lastIntValue = 16*v.lastIntValue + float64(digitToInt(v.currentCodePoint()))
		v.advance()
	}
	return v.index() != start
}

func (v *Validator) eatLegacyOctalEscapeSequence() bool {
	if v.eatOctalDigit() {
		n1 := v.lastIntValue
		if v.eatOctalDigit() {
			n2 := v.lastIntValue
			if n1 <= 3 && v.eatOctalDigit() {
				v.lastIntValue = n1*64 + n2*8 + v.lastIntValue
			} else {
				v.lastIntValue = n1*8 + n2
			}
		} else {
			v.lastIntValue = n1
		}
		return true
	}
	return false
}

func (v *Validator) eatOctalDigit() bool {
	cp := v.currentCodePoint()
	if isOctalDigit(cp) {
		v.advance()
		v.lastIntValue = float64(cp - chDigit0)
		return true
	}
	v.lastIntValue = 0
	return false
}

func (v *Validator) eatFixedHexDigits(length int) bool {
	start := v.index()
	v.lastIntValue = 0
	for i := 0; i < length; i++ {
		cp := v.currentCodePoint()
		if !isHexDigit(cp) {
			v.rewind(start)
			return false
		}
		v.lastIntValue = 16*v.lastIntValue + float64(digitToInt(cp))
		v.advance()
	}
	return true
}

func (v *Validator) eatModifiers() bool {
	ate := false
	for isRegularExpressionModifier(v.currentCodePoint()) {
		v.advance()
		ate = true
	}
	return ate
}

func (v *Validator) parseModifiers(start, end int) ModifierFlagSet {
	f := v.parseFlags(v.r.s, start, end)
	return ModifierFlagSet{IgnoreCase: f.IgnoreCase, Multiline: f.Multiline, DotAll: f.DotAll}
}

func (v *Validator) parseFlags(source []uint16, start, end int) RegExpFlags {
	var flags RegExpFlags
	for i := start; i < end; i++ {
		var flag uint16
		if i < len(source) {
			flag = source[i]
		}
		var p *bool
		switch {
		case flag == chLowerG:
			p = &flags.Global
		case flag == chLowerI:
			p = &flags.IgnoreCase
		case flag == chLowerM:
			p = &flags.Multiline
		case flag == chLowerU && v.ecma >= 2015:
			p = &flags.Unicode
		case flag == chLowerY && v.ecma >= 2015:
			p = &flags.Sticky
		case flag == chLowerS && v.ecma >= 2018:
			p = &flags.DotAll
		case flag == chLowerD && v.ecma >= 2022:
			p = &flags.HasIndices
		case flag == chLowerV && v.ecma >= 2024:
			p = &flags.UnicodeSets
		}
		ch := wtf8(sliceUnits(source, i, i+1))
		if p != nil {
			if *p {
				v.raiseIndex("Duplicated flag '"+ch+"'", start)
			}
			*p = true
		} else {
			v.raiseIndex("Invalid flag '"+ch+"'", start)
		}
	}
	return flags
}
