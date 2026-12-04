// Ports acorn 8.19.0 (acorn/dist/acorn.js): regexp.js (BranchID, RegExpValidationState and
// every regexp_* validation function) and unicode-property-data.js.

package parser

import (
	"eslintgo/ast"
)

// ## Unicode property data

const scriptValuesAddedInUnicode = "Berf Beria_Erfe Gara Garay Gukh Gurung_Khema Hrkt Katakana_Or_Hiragana Kawi Kirat_Rai Krai Nag_Mundari Nagm Ol_Onal Onao Sidetic Sidt Sunu Sunuwar Tai_Yo Tayo Todhri Todr Tolong_Siki Tols Tulu_Tigalari Tutg Unknown Zzzz"

const ecma9BinaryProperties = "ASCII ASCII_Hex_Digit AHex Alphabetic Alpha Any Assigned Bidi_Control Bidi_C Bidi_Mirrored Bidi_M Case_Ignorable CI Cased Changes_When_Casefolded CWCF Changes_When_Casemapped CWCM Changes_When_Lowercased CWL Changes_When_NFKC_Casefolded CWKCF Changes_When_Titlecased CWT Changes_When_Uppercased CWU Dash Default_Ignorable_Code_Point DI Deprecated Dep Diacritic Dia Emoji Emoji_Component Emoji_Modifier Emoji_Modifier_Base Emoji_Presentation Extender Ext Grapheme_Base Gr_Base Grapheme_Extend Gr_Ext Hex_Digit Hex IDS_Binary_Operator IDSB IDS_Trinary_Operator IDST ID_Continue IDC ID_Start IDS Ideographic Ideo Join_Control Join_C Logical_Order_Exception LOE Lowercase Lower Math Noncharacter_Code_Point NChar Pattern_Syntax Pat_Syn Pattern_White_Space Pat_WS Quotation_Mark QMark Radical Regional_Indicator RI Sentence_Terminal STerm Soft_Dotted SD Terminal_Punctuation Term Unified_Ideograph UIdeo Uppercase Upper Variation_Selector VS White_Space space XID_Continue XIDC XID_Start XIDS"
const ecma10BinaryProperties = ecma9BinaryProperties + " Extended_Pictographic"
const ecma11BinaryProperties = ecma10BinaryProperties
const ecma12BinaryProperties = ecma11BinaryProperties + " EBase EComp EMod EPres ExtPict"
const ecma13BinaryProperties = ecma12BinaryProperties
const ecma14BinaryProperties = ecma13BinaryProperties

const ecma14BinaryPropertiesOfStrings = "Basic_Emoji Emoji_Keycap_Sequence RGI_Emoji_Modifier_Sequence RGI_Emoji_Flag_Sequence RGI_Emoji_Tag_Sequence RGI_Emoji_ZWJ_Sequence RGI_Emoji"

const unicodeGeneralCategoryValues = "Cased_Letter LC Close_Punctuation Pe Connector_Punctuation Pc Control Cc cntrl Currency_Symbol Sc Dash_Punctuation Pd Decimal_Number Nd digit Enclosing_Mark Me Final_Punctuation Pf Format Cf Initial_Punctuation Pi Letter L Letter_Number Nl Line_Separator Zl Lowercase_Letter Ll Mark M Combining_Mark Math_Symbol Sm Modifier_Letter Lm Modifier_Symbol Sk Nonspacing_Mark Mn Number N Open_Punctuation Ps Other C Other_Letter Lo Other_Number No Other_Punctuation Po Other_Symbol So Paragraph_Separator Zp Private_Use Co Punctuation P punct Separator Z Space_Separator Zs Spacing_Mark Mc Surrogate Cs Symbol S Titlecase_Letter Lt Unassigned Cn Uppercase_Letter Lu"

const ecma9ScriptValues = "Adlam Adlm Ahom Anatolian_Hieroglyphs Hluw Arabic Arab Armenian Armn Avestan Avst Balinese Bali Bamum Bamu Bassa_Vah Bass Batak Batk Bengali Beng Bhaiksuki Bhks Bopomofo Bopo Brahmi Brah Braille Brai Buginese Bugi Buhid Buhd Canadian_Aboriginal Cans Carian Cari Caucasian_Albanian Aghb Chakma Cakm Cham Cham Cherokee Cher Common Zyyy Coptic Copt Qaac Cuneiform Xsux Cypriot Cprt Cyrillic Cyrl Deseret Dsrt Devanagari Deva Duployan Dupl Egyptian_Hieroglyphs Egyp Elbasan Elba Ethiopic Ethi Georgian Geor Glagolitic Glag Gothic Goth Grantha Gran Greek Grek Gujarati Gujr Gurmukhi Guru Han Hani Hangul Hang Hanunoo Hano Hatran Hatr Hebrew Hebr Hiragana Hira Imperial_Aramaic Armi Inherited Zinh Qaai Inscriptional_Pahlavi Phli Inscriptional_Parthian Prti Javanese Java Kaithi Kthi Kannada Knda Katakana Kana Kayah_Li Kali Kharoshthi Khar Khmer Khmr Khojki Khoj Khudawadi Sind Lao Laoo Latin Latn Lepcha Lepc Limbu Limb Linear_A Lina Linear_B Linb Lisu Lisu Lycian Lyci Lydian Lydi Mahajani Mahj Malayalam Mlym Mandaic Mand Manichaean Mani Marchen Marc Masaram_Gondi Gonm Meetei_Mayek Mtei Mende_Kikakui Mend Meroitic_Cursive Merc Meroitic_Hieroglyphs Mero Miao Plrd Modi Mongolian Mong Mro Mroo Multani Mult Myanmar Mymr Nabataean Nbat New_Tai_Lue Talu Newa Newa Nko Nkoo Nushu Nshu Ogham Ogam Ol_Chiki Olck Old_Hungarian Hung Old_Italic Ital Old_North_Arabian Narb Old_Permic Perm Old_Persian Xpeo Old_South_Arabian Sarb Old_Turkic Orkh Oriya Orya Osage Osge Osmanya Osma Pahawh_Hmong Hmng Palmyrene Palm Pau_Cin_Hau Pauc Phags_Pa Phag Phoenician Phnx Psalter_Pahlavi Phlp Rejang Rjng Runic Runr Samaritan Samr Saurashtra Saur Sharada Shrd Shavian Shaw Siddham Sidd SignWriting Sgnw Sinhala Sinh Sora_Sompeng Sora Soyombo Soyo Sundanese Sund Syloti_Nagri Sylo Syriac Syrc Tagalog Tglg Tagbanwa Tagb Tai_Le Tale Tai_Tham Lana Tai_Viet Tavt Takri Takr Tamil Taml Tangut Tang Telugu Telu Thaana Thaa Thai Thai Tibetan Tibt Tifinagh Tfng Tirhuta Tirh Ugaritic Ugar Vai Vaii Warang_Citi Wara Yi Yiii Zanabazar_Square Zanb"
const ecma10ScriptValues = ecma9ScriptValues + " Dogra Dogr Gunjala_Gondi Gong Hanifi_Rohingya Rohg Makasar Maka Medefaidrin Medf Old_Sogdian Sogo Sogdian Sogd"
const ecma11ScriptValues = ecma10ScriptValues + " Elymaic Elym Nandinagari Nand Nyiakeng_Puachue_Hmong Hmnp Wancho Wcho"
const ecma12ScriptValues = ecma11ScriptValues + " Chorasmian Chrs Diak Dives_Akuru Khitan_Small_Script Kits Yezi Yezidi"
const ecma13ScriptValues = ecma12ScriptValues + " Cypro_Minoan Cpmn Old_Uyghur Ougr Tangsa Tnsa Toto Vithkuqi Vith"
const ecma14ScriptValues = ecma13ScriptValues + " " + scriptValuesAddedInUnicode

type unicodeData struct {
	binary          wordSet
	binaryOfStrings wordSet
	nonBinary       map[string]wordSet
}

var unicodePropertyData = map[int]*unicodeData{}

func init() {
	binary := map[int]string{9: ecma9BinaryProperties, 10: ecma10BinaryProperties, 11: ecma11BinaryProperties,
		12: ecma12BinaryProperties, 13: ecma13BinaryProperties, 14: ecma14BinaryProperties}
	ofStrings := map[int]string{9: "", 10: "", 11: "", 12: "", 13: "", 14: ecma14BinaryPropertiesOfStrings}
	scripts := map[int]string{9: ecma9ScriptValues, 10: ecma10ScriptValues, 11: ecma11ScriptValues,
		12: ecma12ScriptValues, 13: ecma13ScriptValues, 14: ecma14ScriptValues}
	for v := 9; v <= 14; v++ {
		gc := wordsSet(unicodeGeneralCategoryValues)
		sc := wordsSet(scripts[v])
		d := &unicodeData{
			binary:          wordsSet(binary[v] + " " + unicodeGeneralCategoryValues),
			binaryOfStrings: wordsSet(ofStrings[v]),
			nonBinary: map[string]wordSet{
				"General_Category": gc, "Script": sc, "Script_Extensions": sc,
				"gc": gc, "sc": sc, "scx": sc,
			},
		}
		unicodePropertyData[v] = d
	}
}

// ## Validation state

type branchID struct {
	parent *branchID
	base   *branchID
}

func newBranchID(parent, base *branchID) *branchID {
	b := &branchID{parent: parent, base: base}
	if base == nil {
		b.base = b
	}
	return b
}

func (b *branchID) separatedFrom(alt *branchID) bool {
	for self := b; self != nil; self = self.parent {
		for other := alt; other != nil; other = other.parent {
			if self.base == other.base && self != other {
				return true
			}
		}
	}
	return false
}

func (b *branchID) sibling() *branchID { return newBranchID(b.parent, b.base) }

type regExpValidationState struct {
	parser                      *parser
	validFlags                  string
	unicodeProperties           *unicodeData
	source                      []uint16
	sourceStr                   string
	flags                       string
	start                       int
	switchU, switchV, switchN   bool
	pos                         int
	lastIntValue                int
	lastStringValue             []uint16
	lastAssertionIsQuantifiable bool
	numCapturingParens          int
	maxBackReference            int
	groupNames                  map[string][]*branchID
	groupNamesSet               map[string]bool
	backReferenceNames          []string
	branchID                    *branchID
	// v8Rejects: the pattern uses a property value V8 (Node 26) does not know, so
	// `new RegExp(pattern, flags)` throws and espree's Literal value is null.
	v8Rejects bool
}

func newRegExpValidationState(p *parser) *regExpValidationState {
	v := p.options.ecmaVersion
	flags := "gim"
	if v >= 6 {
		flags += "uy"
	}
	if v >= 9 {
		flags += "s"
	}
	if v >= 13 {
		flags += "d"
	}
	if v >= 15 {
		flags += "v"
	}
	pv := v
	if pv >= 14 {
		pv = 14
	}
	return &regExpValidationState{parser: p, validFlags: flags, unicodeProperties: unicodePropertyData[pv]}
}

func containsByte(s string, c byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return true
		}
	}
	return false
}

func (s *regExpValidationState) reset(start int, pattern []uint16, patternStr string, flags string) {
	unicodeSets := containsByte(flags, 'v')
	unicode := containsByte(flags, 'u')
	s.start = start
	s.source = pattern
	s.sourceStr = patternStr
	s.flags = flags
	s.v8Rejects = false
	if unicodeSets && s.parser.options.ecmaVersion >= 15 {
		s.switchU = true
		s.switchV = true
		s.switchN = true
	} else {
		s.switchU = unicode && s.parser.options.ecmaVersion >= 6
		s.switchV = false
		s.switchN = unicode && s.parser.options.ecmaVersion >= 9
	}
}

func (s *regExpValidationState) raise(message string) {
	s.parser.raiseRecoverable(s.start, "Invalid regular expression: /"+s.sourceStr+"/: "+message)
}

func (s *regExpValidationState) at(i int, forceU bool) int {
	l := len(s.source)
	if i >= l {
		return -1
	}
	c := int(s.source[i])
	if !(forceU || s.switchU) || c <= 0xD7FF || c >= 0xE000 || i+1 >= l {
		return c
	}
	next := int(s.source[i+1])
	if next >= 0xDC00 && next <= 0xDFFF {
		return (c << 10) + next - 0x35FDC00
	}
	return c
}

func (s *regExpValidationState) nextIndex(i int, forceU bool) int {
	l := len(s.source)
	if i >= l {
		return l
	}
	c := int(s.source[i])
	if !(forceU || s.switchU) || c <= 0xD7FF || c >= 0xE000 || i+1 >= l {
		return i + 1
	}
	next := int(s.source[i+1])
	if next < 0xDC00 || next > 0xDFFF {
		return i + 1
	}
	return i + 2
}

func (s *regExpValidationState) current() int        { return s.at(s.pos, false) }
func (s *regExpValidationState) currentU(f bool) int { return s.at(s.pos, f) }
func (s *regExpValidationState) lookahead() int {
	return s.at(s.nextIndex(s.pos, false), false)
}
func (s *regExpValidationState) advance()        { s.pos = s.nextIndex(s.pos, false) }
func (s *regExpValidationState) advanceU(f bool) { s.pos = s.nextIndex(s.pos, f) }
func (s *regExpValidationState) eat(ch int) bool { return s.eatU(ch, false) }
func (s *regExpValidationState) eatU(ch int, forceU bool) bool {
	if s.at(s.pos, forceU) == ch {
		s.advanceU(forceU)
		return true
	}
	return false
}

func (s *regExpValidationState) eatChars(chs ...int) bool {
	pos := s.pos
	for _, ch := range chs {
		current := s.at(pos, false)
		if current == -1 || current != ch {
			return false
		}
		pos = s.nextIndex(pos, false)
	}
	s.pos = pos
	return true
}

func (p *parser) validateRegExpFlags(state *regExpValidationState) {
	validFlags := state.validFlags
	flags := state.flags
	u, v := false, false
	for i := 0; i < len(flags); i++ {
		flag := flags[i]
		if !containsByte(validFlags, flag) {
			p.raise(state.start, "Invalid regular expression flag")
		}
		if containsByte(flags[i+1:], flag) {
			p.raise(state.start, "Duplicate regular expression flag")
		}
		if flag == 'u' {
			u = true
		}
		if flag == 'v' {
			v = true
		}
	}
	if p.options.ecmaVersion >= 15 && u && v {
		p.raise(state.start, "Invalid regular expression flag")
	}
}

func (p *parser) validateRegExpPattern(state *regExpValidationState) {
	p.regexpPattern(state)
	if !state.switchN && p.options.ecmaVersion >= 9 && len(state.groupNamesSet) > 0 {
		state.switchN = true
		p.regexpPattern(state)
	}
}

func (p *parser) regexpPattern(state *regExpValidationState) {
	state.pos = 0
	state.lastIntValue = 0
	state.lastStringValue = nil
	state.lastAssertionIsQuantifiable = false
	state.numCapturingParens = 0
	state.maxBackReference = 0
	state.groupNames = map[string][]*branchID{}
	state.groupNamesSet = map[string]bool{}
	state.backReferenceNames = state.backReferenceNames[:0]
	state.branchID = nil

	p.regexpDisjunction(state)

	if state.pos != len(state.source) {
		if state.eat(0x29) {
			state.raise("Unmatched ')'")
		}
		if state.eat(0x5D) || state.eat(0x7D) {
			state.raise("Lone quantifier brackets")
		}
	}
	if state.maxBackReference > state.numCapturingParens {
		state.raise("Invalid escape")
	}
	for _, name := range state.backReferenceNames {
		if !state.groupNamesSet[name] {
			state.raise("Invalid named capture referenced")
		}
	}
}

func (p *parser) regexpDisjunction(state *regExpValidationState) {
	trackDisjunction := p.options.ecmaVersion >= 16
	if trackDisjunction {
		state.branchID = newBranchID(state.branchID, nil)
	}
	p.regexpAlternative(state)
	for state.eat(0x7C) {
		if trackDisjunction {
			state.branchID = state.branchID.sibling()
		}
		p.regexpAlternative(state)
	}
	if trackDisjunction {
		state.branchID = state.branchID.parent
	}
	if p.regexpEatQuantifier(state, true) {
		state.raise("Nothing to repeat")
	}
	if state.eat(0x7B) {
		state.raise("Lone quantifier brackets")
	}
}

func (p *parser) regexpAlternative(state *regExpValidationState) {
	for state.pos < len(state.source) && p.regexpEatTerm(state) {
	}
}

func (p *parser) regexpEatTerm(state *regExpValidationState) bool {
	if p.regexpEatAssertion(state) {
		if state.lastAssertionIsQuantifiable && p.regexpEatQuantifier(state, false) {
			if state.switchU {
				state.raise("Invalid quantifier")
			}
		}
		return true
	}
	var ok bool
	if state.switchU {
		ok = p.regexpEatAtom(state)
	} else {
		ok = p.regexpEatExtendedAtom(state)
	}
	if ok {
		p.regexpEatQuantifier(state, false)
		return true
	}
	return false
}

func (p *parser) regexpEatAssertion(state *regExpValidationState) bool {
	start := state.pos
	state.lastAssertionIsQuantifiable = false

	if state.eat(0x5E) || state.eat(0x24) {
		return true
	}
	if state.eat(0x5C) {
		if state.eat(0x42) || state.eat(0x62) {
			return true
		}
		state.pos = start
	}
	if state.eat(0x28) && state.eat(0x3F) {
		lookbehind := false
		if p.options.ecmaVersion >= 9 {
			lookbehind = state.eat(0x3C)
		}
		if state.eat(0x3D) || state.eat(0x21) {
			p.regexpDisjunction(state)
			if !state.eat(0x29) {
				state.raise("Unterminated group")
			}
			state.lastAssertionIsQuantifiable = !lookbehind
			return true
		}
	}
	state.pos = start
	return false
}

func (p *parser) regexpEatQuantifier(state *regExpValidationState, noError bool) bool {
	if p.regexpEatQuantifierPrefix(state, noError) {
		state.eat(0x3F)
		return true
	}
	return false
}

func (p *parser) regexpEatQuantifierPrefix(state *regExpValidationState, noError bool) bool {
	return state.eat(0x2A) || state.eat(0x2B) || state.eat(0x3F) || p.regexpEatBracedQuantifier(state, noError)
}

func (p *parser) regexpEatBracedQuantifier(state *regExpValidationState, noError bool) bool {
	start := state.pos
	if state.eat(0x7B) {
		min, max := 0, -1
		if p.regexpEatDecimalDigits(state) {
			min = state.lastIntValue
			if state.eat(0x2C) && p.regexpEatDecimalDigits(state) {
				max = state.lastIntValue
			}
			if state.eat(0x7D) {
				if max != -1 && max < min && !noError {
					state.raise("numbers out of order in {} quantifier")
				}
				return true
			}
		}
		if state.switchU && !noError {
			state.raise("Incomplete quantifier")
		}
		state.pos = start
	}
	return false
}

func (p *parser) regexpEatAtom(state *regExpValidationState) bool {
	return p.regexpEatPatternCharacters(state) ||
		state.eat(0x2E) ||
		p.regexpEatReverseSolidusAtomEscape(state) ||
		p.regexpEatCharacterClass(state) ||
		p.regexpEatUncapturingGroup(state) ||
		p.regexpEatCapturingGroup(state)
}

func (p *parser) regexpEatReverseSolidusAtomEscape(state *regExpValidationState) bool {
	start := state.pos
	if state.eat(0x5C) {
		if p.regexpEatAtomEscape(state) {
			return true
		}
		state.pos = start
	}
	return false
}

func (p *parser) regexpEatUncapturingGroup(state *regExpValidationState) bool {
	start := state.pos
	if state.eat(0x28) {
		if state.eat(0x3F) {
			if p.options.ecmaVersion >= 16 {
				addModifiers := p.regexpEatModifiers(state)
				hasHyphen := state.eat(0x2D)
				if addModifiers != "" || hasHyphen {
					for i := 0; i < len(addModifiers); i++ {
						if containsByte(addModifiers[i+1:], addModifiers[i]) {
							state.raise("Duplicate regular expression modifiers")
						}
					}
					if hasHyphen {
						removeModifiers := p.regexpEatModifiers(state)
						if addModifiers == "" && removeModifiers == "" && state.current() == 0x3A {
							state.raise("Invalid regular expression modifiers")
						}
						for i := 0; i < len(removeModifiers); i++ {
							m := removeModifiers[i]
							if containsByte(removeModifiers[i+1:], m) || containsByte(addModifiers, m) {
								state.raise("Duplicate regular expression modifiers")
							}
						}
					}
				}
			}
			if state.eat(0x3A) {
				p.regexpDisjunction(state)
				if state.eat(0x29) {
					return true
				}
				state.raise("Unterminated group")
			}
		}
		state.pos = start
	}
	return false
}

func (p *parser) regexpEatCapturingGroup(state *regExpValidationState) bool {
	if state.eat(0x28) {
		if p.options.ecmaVersion >= 9 {
			p.regexpGroupSpecifier(state)
		} else if state.current() == 0x3F {
			state.raise("Invalid group")
		}
		p.regexpDisjunction(state)
		if state.eat(0x29) {
			state.numCapturingParens++
			return true
		}
		state.raise("Unterminated group")
	}
	return false
}

func (p *parser) regexpEatModifiers(state *regExpValidationState) string {
	modifiers := ""
	for {
		ch := state.current()
		if ch == -1 || !(ch == 0x69 || ch == 0x6d || ch == 0x73) {
			break
		}
		modifiers += string(rune(ch))
		state.advance()
	}
	return modifiers
}

func (p *parser) regexpEatExtendedAtom(state *regExpValidationState) bool {
	return state.eat(0x2E) ||
		p.regexpEatReverseSolidusAtomEscape(state) ||
		p.regexpEatCharacterClass(state) ||
		p.regexpEatUncapturingGroup(state) ||
		p.regexpEatCapturingGroup(state) ||
		p.regexpEatInvalidBracedQuantifier(state) ||
		p.regexpEatExtendedPatternCharacter(state)
}

func (p *parser) regexpEatInvalidBracedQuantifier(state *regExpValidationState) bool {
	if p.regexpEatBracedQuantifier(state, true) {
		state.raise("Nothing to repeat")
	}
	return false
}

func (p *parser) regexpEatSyntaxCharacter(state *regExpValidationState) bool {
	ch := state.current()
	if isSyntaxCharacter(ch) {
		state.lastIntValue = ch
		state.advance()
		return true
	}
	return false
}

func isSyntaxCharacter(ch int) bool {
	return ch == 0x24 || ch >= 0x28 && ch <= 0x2B || ch == 0x2E || ch == 0x3F || ch >= 0x5B && ch <= 0x5E || ch >= 0x7B && ch <= 0x7D
}

func (p *parser) regexpEatPatternCharacters(state *regExpValidationState) bool {
	start := state.pos
	for {
		ch := state.current()
		if ch == -1 || isSyntaxCharacter(ch) {
			break
		}
		state.advance()
	}
	return state.pos != start
}

func (p *parser) regexpEatExtendedPatternCharacter(state *regExpValidationState) bool {
	ch := state.current()
	if ch != -1 && ch != 0x24 && !(ch >= 0x28 && ch <= 0x2B) && ch != 0x2E && ch != 0x3F && ch != 0x5B && ch != 0x5E && ch != 0x7C {
		state.advance()
		return true
	}
	return false
}

func (p *parser) regexpGroupSpecifier(state *regExpValidationState) {
	if state.eat(0x3F) {
		if !p.regexpEatGroupName(state) {
			state.raise("Invalid group")
		}
		trackDisjunction := p.options.ecmaVersion >= 16
		name := string(ast.WTF8(nil, state.lastStringValue))
		if state.groupNamesSet[name] {
			if trackDisjunction {
				for _, altID := range state.groupNames[name] {
					if !altID.separatedFrom(state.branchID) {
						state.raise("Duplicate capture group name")
					}
				}
			} else {
				state.raise("Duplicate capture group name")
			}
		}
		state.groupNamesSet[name] = true
		if trackDisjunction {
			state.groupNames[name] = append(state.groupNames[name], state.branchID)
		}
	}
}

func (p *parser) regexpEatGroupName(state *regExpValidationState) bool {
	state.lastStringValue = nil
	if state.eat(0x3C) {
		if p.regexpEatRegExpIdentifierName(state) && state.eat(0x3E) {
			return true
		}
		state.raise("Invalid capture group name")
	}
	return false
}

func (p *parser) regexpEatRegExpIdentifierName(state *regExpValidationState) bool {
	state.lastStringValue = nil
	if p.regexpEatRegExpIdentifierStart(state) {
		state.lastStringValue = appendCodePoint(state.lastStringValue, state.lastIntValue)
		for p.regexpEatRegExpIdentifierPart(state) {
			state.lastStringValue = appendCodePoint(state.lastStringValue, state.lastIntValue)
		}
		return true
	}
	return false
}

func (p *parser) regexpEatRegExpIdentifierStart(state *regExpValidationState) bool {
	start := state.pos
	forceU := p.options.ecmaVersion >= 11
	ch := state.currentU(forceU)
	state.advanceU(forceU)
	if ch == 0x5C && p.regexpEatRegExpUnicodeEscapeSequence(state, forceU) {
		ch = state.lastIntValue
	}
	if isRegExpIdentifierStart(ch) {
		state.lastIntValue = ch
		return true
	}
	state.pos = start
	return false
}

func isRegExpIdentifierStart(ch int) bool {
	return isIdentifierStart(ch, true) || ch == 0x24 || ch == 0x5F
}

func (p *parser) regexpEatRegExpIdentifierPart(state *regExpValidationState) bool {
	start := state.pos
	forceU := p.options.ecmaVersion >= 11
	ch := state.currentU(forceU)
	state.advanceU(forceU)
	if ch == 0x5C && p.regexpEatRegExpUnicodeEscapeSequence(state, forceU) {
		ch = state.lastIntValue
	}
	if isRegExpIdentifierPart(ch) {
		state.lastIntValue = ch
		return true
	}
	state.pos = start
	return false
}

func isRegExpIdentifierPart(ch int) bool {
	return isIdentifierChar(ch, true) || ch == 0x24 || ch == 0x5F || ch == 0x200C || ch == 0x200D
}

func (p *parser) regexpEatAtomEscape(state *regExpValidationState) bool {
	if p.regexpEatBackReference(state) ||
		p.regexpEatCharacterClassEscape(state) != charSetNone ||
		p.regexpEatCharacterEscape(state) ||
		(state.switchN && p.regexpEatKGroupName(state)) {
		return true
	}
	if state.switchU {
		if state.current() == 0x63 {
			state.raise("Invalid unicode escape")
		}
		state.raise("Invalid escape")
	}
	return false
}

func (p *parser) regexpEatBackReference(state *regExpValidationState) bool {
	start := state.pos
	if p.regexpEatDecimalEscape(state) {
		n := state.lastIntValue
		if state.switchU {
			if n > state.maxBackReference {
				state.maxBackReference = n
			}
			return true
		}
		if n <= state.numCapturingParens {
			return true
		}
		state.pos = start
	}
	return false
}

func (p *parser) regexpEatKGroupName(state *regExpValidationState) bool {
	if state.eat(0x6B) {
		if p.regexpEatGroupName(state) {
			state.backReferenceNames = append(state.backReferenceNames, string(ast.WTF8(nil, state.lastStringValue)))
			return true
		}
		state.raise("Invalid named reference")
	}
	return false
}

func (p *parser) regexpEatCharacterEscape(state *regExpValidationState) bool {
	return p.regexpEatControlEscape(state) ||
		p.regexpEatCControlLetter(state) ||
		p.regexpEatZero(state) ||
		p.regexpEatHexEscapeSequence(state) ||
		p.regexpEatRegExpUnicodeEscapeSequence(state, false) ||
		(!state.switchU && p.regexpEatLegacyOctalEscapeSequence(state)) ||
		p.regexpEatIdentityEscape(state)
}

func (p *parser) regexpEatCControlLetter(state *regExpValidationState) bool {
	start := state.pos
	if state.eat(0x63) {
		if p.regexpEatControlLetter(state) {
			return true
		}
		state.pos = start
	}
	return false
}

func (p *parser) regexpEatZero(state *regExpValidationState) bool {
	if state.current() == 0x30 && !isDecimalDigit(state.lookahead()) {
		state.lastIntValue = 0
		state.advance()
		return true
	}
	return false
}

func (p *parser) regexpEatControlEscape(state *regExpValidationState) bool {
	switch state.current() {
	case 0x74:
		state.lastIntValue = 0x09
	case 0x6E:
		state.lastIntValue = 0x0A
	case 0x76:
		state.lastIntValue = 0x0B
	case 0x66:
		state.lastIntValue = 0x0C
	case 0x72:
		state.lastIntValue = 0x0D
	default:
		return false
	}
	state.advance()
	return true
}

func (p *parser) regexpEatControlLetter(state *regExpValidationState) bool {
	ch := state.current()
	if isControlLetter(ch) {
		state.lastIntValue = ch % 0x20
		state.advance()
		return true
	}
	return false
}

func isControlLetter(ch int) bool {
	return ch >= 0x41 && ch <= 0x5A || ch >= 0x61 && ch <= 0x7A
}

func (p *parser) regexpEatRegExpUnicodeEscapeSequence(state *regExpValidationState, forceU bool) bool {
	start := state.pos
	switchU := forceU || state.switchU
	if state.eat(0x75) {
		if p.regexpEatFixedHexDigits(state, 4) {
			lead := state.lastIntValue
			if switchU && lead >= 0xD800 && lead <= 0xDBFF {
				leadSurrogateEnd := state.pos
				if state.eat(0x5C) && state.eat(0x75) && p.regexpEatFixedHexDigits(state, 4) {
					trail := state.lastIntValue
					if trail >= 0xDC00 && trail <= 0xDFFF {
						state.lastIntValue = (lead-0xD800)*0x400 + (trail - 0xDC00) + 0x10000
						return true
					}
				}
				state.pos = leadSurrogateEnd
				state.lastIntValue = lead
			}
			return true
		}
		if switchU && state.eat(0x7B) && p.regexpEatHexDigits(state) && state.eat(0x7D) && isValidUnicode(state.lastIntValue) {
			return true
		}
		if switchU {
			state.raise("Invalid unicode escape")
		}
		state.pos = start
	}
	return false
}

func isValidUnicode(ch int) bool { return ch >= 0 && ch <= 0x10FFFF }

func (p *parser) regexpEatIdentityEscape(state *regExpValidationState) bool {
	if state.switchU {
		if p.regexpEatSyntaxCharacter(state) {
			return true
		}
		if state.eat(0x2F) {
			state.lastIntValue = 0x2F
			return true
		}
		return false
	}
	ch := state.current()
	if ch != 0x63 && (!state.switchN || ch != 0x6B) {
		state.lastIntValue = ch
		state.advance()
		return true
	}
	return false
}

func (p *parser) regexpEatDecimalEscape(state *regExpValidationState) bool {
	state.lastIntValue = 0
	ch := state.current()
	if ch >= 0x31 && ch <= 0x39 {
		for {
			state.lastIntValue = 10*state.lastIntValue + (ch - 0x30)
			if state.lastIntValue > 1<<40 {
				state.lastIntValue = 1 << 40
			}
			state.advance()
			ch = state.current()
			if !(ch >= 0x30 && ch <= 0x39) {
				break
			}
		}
		return true
	}
	return false
}

const (
	charSetNone   = 0
	charSetOk     = 1
	charSetString = 2
)

func (p *parser) regexpEatCharacterClassEscape(state *regExpValidationState) int {
	ch := state.current()
	if isCharacterClassEscape(ch) {
		state.lastIntValue = -1
		state.advance()
		return charSetOk
	}
	negate := false
	if state.switchU && p.options.ecmaVersion >= 9 && (ch == 0x50 || ch == 0x70) {
		negate = ch == 0x50
		state.lastIntValue = -1
		state.advance()
		var result int
		if state.eat(0x7B) {
			result = p.regexpEatUnicodePropertyValueExpression(state)
			if result != charSetNone && state.eat(0x7D) {
				if negate && result == charSetString {
					state.raise("Invalid property name")
				}
				return result
			}
		}
		state.raise("Invalid property name")
	}
	return charSetNone
}

func isCharacterClassEscape(ch int) bool {
	return ch == 0x64 || ch == 0x44 || ch == 0x73 || ch == 0x53 || ch == 0x77 || ch == 0x57
}

func (p *parser) regexpEatUnicodePropertyValueExpression(state *regExpValidationState) int {
	start := state.pos
	if p.regexpEatUnicodePropertyName(state) && state.eat(0x3D) {
		name := string(ast.WTF8(nil, state.lastStringValue))
		if p.regexpEatUnicodePropertyValue(state) {
			value := string(ast.WTF8(nil, state.lastStringValue))
			p.regexpValidateUnicodePropertyNameAndValue(state, name, value)
			return charSetOk
		}
	}
	state.pos = start
	if p.regexpEatLoneUnicodePropertyNameOrValue(state) {
		nameOrValue := string(ast.WTF8(nil, state.lastStringValue))
		return p.regexpValidateUnicodePropertyNameOrValue(state, nameOrValue)
	}
	return charSetNone
}

func (p *parser) regexpValidateUnicodePropertyNameAndValue(state *regExpValidationState, name, value string) {
	set, ok := state.unicodeProperties.nonBinary[name]
	if !ok {
		state.raise("Invalid property name")
	}
	if !set[value] {
		state.raise("Invalid property value")
	}
	// Acorn lists the Script value Katakana_Or_Hiragana (Hrkt), which V8 14.6 rejects.
	if name != "General_Category" && name != "gc" && (value == "Hrkt" || value == "Katakana_Or_Hiragana") {
		state.v8Rejects = true
	}
}

func (p *parser) regexpValidateUnicodePropertyNameOrValue(state *regExpValidationState, nameOrValue string) int {
	if state.unicodeProperties.binary[nameOrValue] {
		return charSetOk
	}
	if state.switchV && state.unicodeProperties.binaryOfStrings[nameOrValue] {
		return charSetString
	}
	state.raise("Invalid property name")
	return charSetNone
}

func (p *parser) regexpEatUnicodePropertyName(state *regExpValidationState) bool {
	state.lastStringValue = nil
	for {
		ch := state.current()
		if !isUnicodePropertyNameCharacter(ch) {
			break
		}
		state.lastStringValue = appendCodePoint(state.lastStringValue, ch)
		state.advance()
	}
	return len(state.lastStringValue) != 0
}

func isUnicodePropertyNameCharacter(ch int) bool {
	return isControlLetter(ch) || ch == 0x5F
}

func (p *parser) regexpEatUnicodePropertyValue(state *regExpValidationState) bool {
	state.lastStringValue = nil
	for {
		ch := state.current()
		if !isUnicodePropertyValueCharacter(ch) {
			break
		}
		state.lastStringValue = appendCodePoint(state.lastStringValue, ch)
		state.advance()
	}
	return len(state.lastStringValue) != 0
}

func isUnicodePropertyValueCharacter(ch int) bool {
	return isUnicodePropertyNameCharacter(ch) || isDecimalDigit(ch)
}

func (p *parser) regexpEatLoneUnicodePropertyNameOrValue(state *regExpValidationState) bool {
	return p.regexpEatUnicodePropertyValue(state)
}

func (p *parser) regexpEatCharacterClass(state *regExpValidationState) bool {
	if state.eat(0x5B) {
		negate := state.eat(0x5E)
		result := p.regexpClassContents(state)
		if !state.eat(0x5D) {
			state.raise("Unterminated character class")
		}
		if negate && result == charSetString {
			state.raise("Negated character class may contain strings")
		}
		return true
	}
	return false
}

func (p *parser) regexpClassContents(state *regExpValidationState) int {
	if state.current() == 0x5D {
		return charSetOk
	}
	if state.switchV {
		return p.regexpClassSetExpression(state)
	}
	p.regexpNonEmptyClassRanges(state)
	return charSetOk
}

func (p *parser) regexpNonEmptyClassRanges(state *regExpValidationState) {
	for p.regexpEatClassAtom(state) {
		left := state.lastIntValue
		if state.eat(0x2D) && p.regexpEatClassAtom(state) {
			right := state.lastIntValue
			if state.switchU && (left == -1 || right == -1) {
				state.raise("Invalid character class")
			}
			if left != -1 && right != -1 && left > right {
				state.raise("Range out of order in character class")
			}
		}
	}
}

func (p *parser) regexpEatClassAtom(state *regExpValidationState) bool {
	start := state.pos
	if state.eat(0x5C) {
		if p.regexpEatClassEscape(state) {
			return true
		}
		if state.switchU {
			ch := state.current()
			if ch == 0x63 || isOctalDigit(ch) {
				state.raise("Invalid class escape")
			}
			state.raise("Invalid escape")
		}
		state.pos = start
	}
	ch := state.current()
	if ch != 0x5D {
		state.lastIntValue = ch
		state.advance()
		return true
	}
	return false
}

func (p *parser) regexpEatClassEscape(state *regExpValidationState) bool {
	start := state.pos
	if state.eat(0x62) {
		state.lastIntValue = 0x08
		return true
	}
	if state.switchU && state.eat(0x2D) {
		state.lastIntValue = 0x2D
		return true
	}
	if !state.switchU && state.eat(0x63) {
		if p.regexpEatClassControlLetter(state) {
			return true
		}
		state.pos = start
	}
	return p.regexpEatCharacterClassEscape(state) != charSetNone || p.regexpEatCharacterEscape(state)
}

func (p *parser) regexpClassSetExpression(state *regExpValidationState) int {
	result := charSetOk
	var subResult int
	if p.regexpEatClassSetRange(state) {
	} else if subResult = p.regexpEatClassSetOperand(state); subResult != charSetNone {
		if subResult == charSetString {
			result = charSetString
		}
		start := state.pos
		for state.eatChars(0x26, 0x26) {
			if state.current() != 0x26 {
				if subResult = p.regexpEatClassSetOperand(state); subResult != charSetNone {
					if subResult != charSetString {
						result = charSetOk
					}
					continue
				}
			}
			state.raise("Invalid character in character class")
		}
		if start != state.pos {
			return result
		}
		for state.eatChars(0x2D, 0x2D) {
			if p.regexpEatClassSetOperand(state) != charSetNone {
				continue
			}
			state.raise("Invalid character in character class")
		}
		if start != state.pos {
			return result
		}
	} else {
		state.raise("Invalid character in character class")
	}
	for {
		if p.regexpEatClassSetRange(state) {
			continue
		}
		subResult = p.regexpEatClassSetOperand(state)
		if subResult == charSetNone {
			return result
		}
		if subResult == charSetString {
			result = charSetString
		}
	}
}

func (p *parser) regexpEatClassSetRange(state *regExpValidationState) bool {
	start := state.pos
	if p.regexpEatClassSetCharacter(state) {
		left := state.lastIntValue
		if state.eat(0x2D) && p.regexpEatClassSetCharacter(state) {
			right := state.lastIntValue
			if left != -1 && right != -1 && left > right {
				state.raise("Range out of order in character class")
			}
			return true
		}
		state.pos = start
	}
	return false
}

func (p *parser) regexpEatClassSetOperand(state *regExpValidationState) int {
	if p.regexpEatClassSetCharacter(state) {
		return charSetOk
	}
	if r := p.regexpEatClassStringDisjunction(state); r != charSetNone {
		return r
	}
	return p.regexpEatNestedClass(state)
}

func (p *parser) regexpEatNestedClass(state *regExpValidationState) int {
	start := state.pos
	if state.eat(0x5B) {
		negate := state.eat(0x5E)
		result := p.regexpClassContents(state)
		if state.eat(0x5D) {
			if negate && result == charSetString {
				state.raise("Negated character class may contain strings")
			}
			return result
		}
		state.pos = start
	}
	if state.eat(0x5C) {
		result := p.regexpEatCharacterClassEscape(state)
		if result != charSetNone {
			return result
		}
		state.pos = start
	}
	return charSetNone
}

func (p *parser) regexpEatClassStringDisjunction(state *regExpValidationState) int {
	start := state.pos
	if state.eatChars(0x5C, 0x71) {
		if state.eat(0x7B) {
			result := p.regexpClassStringDisjunctionContents(state)
			if state.eat(0x7D) {
				return result
			}
		} else {
			state.raise("Invalid escape")
		}
		state.pos = start
	}
	return charSetNone
}

func (p *parser) regexpClassStringDisjunctionContents(state *regExpValidationState) int {
	result := p.regexpClassString(state)
	for state.eat(0x7C) {
		if p.regexpClassString(state) == charSetString {
			result = charSetString
		}
	}
	return result
}

func (p *parser) regexpClassString(state *regExpValidationState) int {
	count := 0
	for p.regexpEatClassSetCharacter(state) {
		count++
	}
	if count == 1 {
		return charSetOk
	}
	return charSetString
}

func (p *parser) regexpEatClassSetCharacter(state *regExpValidationState) bool {
	start := state.pos
	if state.eat(0x5C) {
		if p.regexpEatCharacterEscape(state) || p.regexpEatClassSetReservedPunctuator(state) {
			return true
		}
		if state.eat(0x62) {
			state.lastIntValue = 0x08
			return true
		}
		state.pos = start
		return false
	}
	ch := state.current()
	if ch < 0 || ch == state.lookahead() && isClassSetReservedDoublePunctuatorCharacter(ch) {
		return false
	}
	if isClassSetSyntaxCharacter(ch) {
		return false
	}
	state.advance()
	state.lastIntValue = ch
	return true
}

func isClassSetReservedDoublePunctuatorCharacter(ch int) bool {
	return ch == 0x21 || ch >= 0x23 && ch <= 0x26 || ch >= 0x2A && ch <= 0x2C || ch == 0x2E || ch >= 0x3A && ch <= 0x40 || ch == 0x5E || ch == 0x60 || ch == 0x7E
}

func isClassSetSyntaxCharacter(ch int) bool {
	return ch == 0x28 || ch == 0x29 || ch == 0x2D || ch == 0x2F || ch >= 0x5B && ch <= 0x5D || ch >= 0x7B && ch <= 0x7D
}

func (p *parser) regexpEatClassSetReservedPunctuator(state *regExpValidationState) bool {
	ch := state.current()
	if isClassSetReservedPunctuator(ch) {
		state.lastIntValue = ch
		state.advance()
		return true
	}
	return false
}

func isClassSetReservedPunctuator(ch int) bool {
	return ch == 0x21 || ch == 0x23 || ch == 0x25 || ch == 0x26 || ch == 0x2C || ch == 0x2D || ch >= 0x3A && ch <= 0x3E || ch == 0x40 || ch == 0x60 || ch == 0x7E
}

func (p *parser) regexpEatClassControlLetter(state *regExpValidationState) bool {
	ch := state.current()
	if isDecimalDigit(ch) || ch == 0x5F {
		state.lastIntValue = ch % 0x20
		state.advance()
		return true
	}
	return false
}

func (p *parser) regexpEatHexEscapeSequence(state *regExpValidationState) bool {
	start := state.pos
	if state.eat(0x78) {
		if p.regexpEatFixedHexDigits(state, 2) {
			return true
		}
		if state.switchU {
			state.raise("Invalid escape")
		}
		state.pos = start
	}
	return false
}

func (p *parser) regexpEatDecimalDigits(state *regExpValidationState) bool {
	start := state.pos
	state.lastIntValue = 0
	for {
		ch := state.current()
		if !isDecimalDigit(ch) {
			break
		}
		state.lastIntValue = 10*state.lastIntValue + (ch - 0x30)
		if state.lastIntValue > 1<<40 {
			state.lastIntValue = 1 << 40
		}
		state.advance()
	}
	return state.pos != start
}

func isDecimalDigit(ch int) bool { return ch >= 0x30 && ch <= 0x39 }

func (p *parser) regexpEatHexDigits(state *regExpValidationState) bool {
	start := state.pos
	state.lastIntValue = 0
	for {
		ch := state.current()
		if !isHexDigit(ch) {
			break
		}
		state.lastIntValue = 16*state.lastIntValue + hexToInt(ch)
		if state.lastIntValue > 1<<40 {
			state.lastIntValue = 1 << 40
		}
		state.advance()
	}
	return state.pos != start
}

func isHexDigit(ch int) bool {
	return ch >= 0x30 && ch <= 0x39 || ch >= 0x41 && ch <= 0x46 || ch >= 0x61 && ch <= 0x66
}

func hexToInt(ch int) int {
	if ch >= 0x41 && ch <= 0x46 {
		return 10 + (ch - 0x41)
	}
	if ch >= 0x61 && ch <= 0x66 {
		return 10 + (ch - 0x61)
	}
	return ch - 0x30
}

func (p *parser) regexpEatLegacyOctalEscapeSequence(state *regExpValidationState) bool {
	if p.regexpEatOctalDigit(state) {
		n1 := state.lastIntValue
		if p.regexpEatOctalDigit(state) {
			n2 := state.lastIntValue
			if n1 <= 3 && p.regexpEatOctalDigit(state) {
				state.lastIntValue = n1*64 + n2*8 + state.lastIntValue
			} else {
				state.lastIntValue = n1*8 + n2
			}
		} else {
			state.lastIntValue = n1
		}
		return true
	}
	return false
}

func (p *parser) regexpEatOctalDigit(state *regExpValidationState) bool {
	ch := state.current()
	if isOctalDigit(ch) {
		state.lastIntValue = ch - 0x30
		state.advance()
		return true
	}
	state.lastIntValue = 0
	return false
}

func isOctalDigit(ch int) bool { return ch >= 0x30 && ch <= 0x37 }

func (p *parser) regexpEatFixedHexDigits(state *regExpValidationState, length int) bool {
	start := state.pos
	state.lastIntValue = 0
	for i := 0; i < length; i++ {
		ch := state.current()
		if !isHexDigit(ch) {
			state.pos = start
			return false
		}
		state.lastIntValue = 16*state.lastIntValue + hexToInt(ch)
		state.advance()
	}
	return true
}
