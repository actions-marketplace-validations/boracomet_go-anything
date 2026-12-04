// Port of micromark-extension-gfm 3.0.0 and its parts: micromark-extension-gfm-autolink-literal
// 2.1.0, -footnote 2.1.0, -strikethrough 2.1.0, -table 2.1.2, -task-list-item 2.1.0 (syntax
// only).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark-extension-gfm* are MIT licensed, Copyright (c) Titus Wormer
// <tituswormer@gmail.com> (LICENSE-micromark-extension-gfm).
package markdown

import "strings"

var (
	wwwPrefixC           = &construct{partial: true}
	domainC              = &construct{partial: true}
	pathC                = &construct{partial: true}
	trailC               = &construct{partial: true}
	emailDomainDotTrailC = &construct{partial: true}
	wwwAutolinkC         = &construct{name: "wwwAutolink"}
	protocolAutolinkC    = &construct{name: "protocolAutolink"}
	emailAutolinkC       = &construct{name: "emailAutolink"}

	footnoteDefinitionC    = &construct{name: "gfmFootnoteDefinition"}
	footnoteIndentC        = &construct{partial: true}
	footnoteCallC          = &construct{name: "gfmFootnoteCall"}
	potentialFootnoteCallC = &construct{name: "gfmPotentialFootnoteCall", addAfter: true}

	strikethroughC = &construct{name: "strikethrough"}
	tableC         = &construct{name: "table"}
	tasklistCheckC = &construct{name: "tasklistCheck"}
)

func init() {
	wwwPrefixC.tokenize = tokenizeWwwPrefix
	domainC.tokenize = tokenizeDomain
	pathC.tokenize = tokenizePath
	trailC.tokenize = tokenizeTrail
	emailDomainDotTrailC.tokenize = func(c *tc, e *effects, ok, nok state) state {
		after := func(code int) state {
			if asciiAlphanumeric(code) {
				return nok(code)
			}
			return ok(code)
		}
		return func(code int) state {
			e.consume(code)
			return after
		}
	}
	wwwAutolinkC.tokenize = tokenizeWwwAutolink
	wwwAutolinkC.previous = func(c *tc, code int) bool { return previousWww(code) }
	protocolAutolinkC.tokenize = tokenizeProtocolAutolink
	protocolAutolinkC.previous = func(c *tc, code int) bool { return !asciiAlpha(code) }
	emailAutolinkC.tokenize = tokenizeEmailAutolink
	emailAutolinkC.previous = func(c *tc, code int) bool { return previousEmail(code) }

	footnoteDefinitionC.tokenize = tokenizeFootnoteDefinitionStart
	footnoteDefinitionC.continuation = &construct{tokenize: func(c *tc, e *effects, ok, nok state) state {
		return e.check(blankLine, ok, e.attempt(footnoteIndentC, ok, nok))
	}}
	footnoteDefinitionC.exit = func(c *tc, e *effects) { e.exit("gfmFootnoteDefinition") }
	footnoteIndentC.tokenize = func(self *tc, e *effects, ok, nok state) state {
		afterPrefix := func(code int) state {
			if tail, has := tailIs(self, "gfmFootnoteDefinitionIndent"); has && utf16Len(tail.ctx.sliceSerialize(tail.tok, true)) == 4 {
				return ok(code)
			}
			return nok(code)
		}
		return factorySpace(e, afterPrefix, "gfmFootnoteDefinitionIndent", 5)
	}
	footnoteCallC.tokenize = tokenizeGfmFootnoteCall
	potentialFootnoteCallC.tokenize = tokenizePotentialGfmFootnoteCall
	potentialFootnoteCallC.resolveTo = resolveToPotentialGfmFootnoteCall

	strikethroughC.tokenize = tokenizeStrikethrough
	strikethroughC.resolveAll = &resolver{fn: resolveAllStrikethrough}
	tableC.tokenize = tokenizeTable
	tableC.resolveAll = &resolver{fn: resolveTable}
	tasklistCheckC.tokenize = tokenizeTasklistCheck
}

func gfmExtension() extension {
	text := map[int][]*construct{}
	for code := int('0'); code < '{'; {
		text[code] = []*construct{emailAutolinkC}
		code++
		if code == ':' {
			code = 'A'
		} else if code == '[' {
			code = 'a'
		}
	}
	text['+'] = []*construct{emailAutolinkC}
	text['-'] = []*construct{emailAutolinkC}
	text['.'] = []*construct{emailAutolinkC}
	text['_'] = []*construct{emailAutolinkC}
	text['H'] = []*construct{emailAutolinkC, protocolAutolinkC}
	text['h'] = []*construct{emailAutolinkC, protocolAutolinkC}
	text['W'] = []*construct{emailAutolinkC, wwwAutolinkC}
	text['w'] = []*construct{emailAutolinkC, wwwAutolinkC}
	// combineExtensions([autolinkLiteral, footnote, strikethrough, table, tasklist])
	var all extensionRecords
	all.add(extension{text: text})
	all.add(extension{
		document: map[int][]*construct{'[': {footnoteDefinitionC}},
		text:     map[int][]*construct{'[': {footnoteCallC}, ']': {potentialFootnoteCallC}},
	})
	all.add(extension{
		text:             map[int][]*construct{'~': {strikethroughC}},
		insideSpan:       []*resolver{strikethroughC.resolveAll},
		attentionMarkers: []int{'~'},
	})
	all.add(extension{flow: map[int][]*construct{codeEOF: {tableC}}})
	all.add(extension{text: map[int][]*construct{'[': {tasklistCheckC}}})
	return all.toExtension()
}

// extensionRecords accumulates combined extensions (combineExtensions).
type extensionRecords struct {
	document, contentInitial, flowInitial, flow, str, text constructRecord
	attentionMarkers                                       []int
	insideSpan                                             []*resolver
}

func (r *extensionRecords) add(x extension) {
	if x.document != nil {
		combineInto(&r.document, x.document)
	}
	if x.contentInitial != nil {
		combineInto(&r.contentInitial, x.contentInitial)
	}
	if x.flowInitial != nil {
		combineInto(&r.flowInitial, x.flowInitial)
	}
	if x.flow != nil {
		combineInto(&r.flow, x.flow)
	}
	if x.str != nil {
		combineInto(&r.str, x.str)
	}
	if x.text != nil {
		combineInto(&r.text, x.text)
	}
	// insideSpan and attentionMarkers are lists under `null`: new ones go before.
	if x.insideSpan != nil {
		r.insideSpan = append(append([]*resolver(nil), x.insideSpan...), r.insideSpan...)
	}
	if x.attentionMarkers != nil {
		r.attentionMarkers = append(append([]int(nil), x.attentionMarkers...), r.attentionMarkers...)
	}
}

func (r *extensionRecords) toExtension() extension {
	return extension{document: r.document, contentInitial: r.contentInitial, flowInitial: r.flowInitial,
		flow: r.flow, str: r.str, text: r.text, attentionMarkers: r.attentionMarkers, insideSpan: r.insideSpan}
}

func gfmAtext(code int) bool {
	return code == '+' || code == '-' || code == '.' || code == '_' || asciiAlphanumeric(code)
}

func previousWww(code int) bool {
	return code == codeEOF || code == '(' || code == '*' || code == '_' || code == '[' || code == ']' || code == '~' || markdownLineEndingOrSpace(code)
}

func previousEmail(code int) bool { return !(code == '/' || gfmAtext(code)) }

func previousUnbalanced(c *tc) bool {
	events := c.events
	result := false
	for index := len(events) - 1; index >= 0; index-- {
		tok := events[index].tok
		if (tok.typ == tLabelLink || tok.typ == tLabelImage) && !tok.balanced {
			result = true
			break
		}
		if tok.walkedInto {
			result = false
			break
		}
	}
	if len(events) > 0 && !result {
		events[len(events)-1].tok.walkedInto = true
	}
	return result
}

func tokenizeEmailAutolink(self *tc, e *effects, ok, nok state) state {
	dot, data := false, false
	var atext, emailDomain, emailDomainDot, emailDomainAfter state
	atext = func(code int) state {
		if gfmAtext(code) {
			e.consume(code)
			return atext
		}
		if code == '@' {
			e.consume(code)
			return emailDomain
		}
		return nok(code)
	}
	emailDomain = func(code int) state {
		if code == '.' {
			return e.check(emailDomainDotTrailC, emailDomainAfter, emailDomainDot)(code)
		}
		if code == '-' || code == '_' || asciiAlphanumeric(code) {
			data = true
			e.consume(code)
			return emailDomain
		}
		return emailDomainAfter(code)
	}
	emailDomainDot = func(code int) state {
		e.consume(code)
		dot = true
		return emailDomain
	}
	emailDomainAfter = func(code int) state {
		if data && dot && asciiAlpha(self.previous) {
			e.exit("literalAutolinkEmail")
			e.exit("literalAutolink")
			return ok(code)
		}
		return nok(code)
	}
	return func(code int) state {
		if !gfmAtext(code) || !previousEmail(self.previous) || previousUnbalanced(self) {
			return nok(code)
		}
		e.enter("literalAutolink")
		e.enter("literalAutolinkEmail")
		return atext(code)
	}
}

func tokenizeWwwAutolink(self *tc, e *effects, ok, nok state) state {
	wwwAfter := func(code int) state {
		e.exit("literalAutolinkWww")
		e.exit("literalAutolink")
		return ok(code)
	}
	return func(code int) state {
		if (code != 'W' && code != 'w') || !previousWww(self.previous) || previousUnbalanced(self) {
			return nok(code)
		}
		e.enter("literalAutolink")
		e.enter("literalAutolinkWww")
		return e.check(wwwPrefixC, e.attempt(domainC, e.attempt(pathC, wwwAfter, nil), nok), nok)(code)
	}
}

func tokenizeProtocolAutolink(self *tc, e *effects, ok, nok state) state {
	buffer := ""
	seen := false
	var protocolPrefixInside, protocolSlashesInside, afterProtocol, protocolAfter state
	protocolPrefixInside = func(code int) state {
		if asciiAlpha(code) && len(buffer) < 5 {
			buffer += string(rune(code))
			e.consume(code)
			return protocolPrefixInside
		}
		if code == ':' {
			p := strings.ToLower(buffer)
			if p == "http" || p == "https" {
				e.consume(code)
				return protocolSlashesInside
			}
		}
		return nok(code)
	}
	protocolSlashesInside = func(code int) state {
		if code == '/' {
			e.consume(code)
			if seen {
				return afterProtocol
			}
			seen = true
			return protocolSlashesInside
		}
		return nok(code)
	}
	afterProtocol = func(code int) state {
		if code == codeEOF || asciiControl(code) || markdownLineEndingOrSpace(code) || unicodeWhitespace(code) || unicodePunctuation(code) {
			return nok(code)
		}
		return e.attempt(domainC, e.attempt(pathC, protocolAfter, nil), nok)(code)
	}
	protocolAfter = func(code int) state {
		e.exit("literalAutolinkHttp")
		e.exit("literalAutolink")
		return ok(code)
	}
	return func(code int) state {
		if (code == 'H' || code == 'h') && !asciiAlpha(self.previous) && !previousUnbalanced(self) {
			e.enter("literalAutolink")
			e.enter("literalAutolinkHttp")
			buffer += string(rune(code))
			e.consume(code)
			return protocolPrefixInside
		}
		return nok(code)
	}
}

func tokenizeWwwPrefix(c *tc, e *effects, ok, nok state) state {
	size := 0
	var inside, after state
	inside = func(code int) state {
		if (code == 'W' || code == 'w') && size < 3 {
			size++
			e.consume(code)
			return inside
		}
		if code == '.' && size == 3 {
			e.consume(code)
			return after
		}
		return nok(code)
	}
	after = func(code int) state {
		if code == codeEOF {
			return nok(code)
		}
		return ok(code)
	}
	return inside
}

func tokenizeDomain(c *tc, e *effects, ok, nok state) state {
	underscoreInLastSegment, underscoreInLastLastSegment, seen := false, false, false
	var domainInside, domainAtPunctuation, domainAfter state
	domainInside = func(code int) state {
		if code == '.' || code == '_' {
			return e.check(trailC, domainAfter, domainAtPunctuation)(code)
		}
		if code == codeEOF || markdownLineEndingOrSpace(code) || unicodeWhitespace(code) || (code != '-' && unicodePunctuation(code)) {
			return domainAfter(code)
		}
		seen = true
		e.consume(code)
		return domainInside
	}
	domainAtPunctuation = func(code int) state {
		if code == '_' {
			underscoreInLastSegment = true
		} else {
			underscoreInLastLastSegment = underscoreInLastSegment
			underscoreInLastSegment = false
		}
		e.consume(code)
		return domainInside
	}
	domainAfter = func(code int) state {
		if underscoreInLastLastSegment || underscoreInLastSegment || !seen {
			return nok(code)
		}
		return ok(code)
	}
	return domainInside
}

func tokenizePath(c *tc, e *effects, ok, nok state) state {
	sizeOpen, sizeClose := 0, 0
	var pathInside, pathAtPunctuation state
	pathInside = func(code int) state {
		if code == '(' {
			sizeOpen++
			e.consume(code)
			return pathInside
		}
		if code == ')' && sizeClose < sizeOpen {
			return pathAtPunctuation(code)
		}
		switch code {
		case '!', '"', '&', '\'', ')', '*', ',', '.', ':', ';', '<', '?', ']', '_', '~':
			return e.check(trailC, ok, pathAtPunctuation)(code)
		}
		if code == codeEOF || markdownLineEndingOrSpace(code) || unicodeWhitespace(code) {
			return ok(code)
		}
		e.consume(code)
		return pathInside
	}
	pathAtPunctuation = func(code int) state {
		if code == ')' {
			sizeClose++
		}
		e.consume(code)
		return pathInside
	}
	return pathInside
}

func tokenizeTrail(c *tc, e *effects, ok, nok state) state {
	var trail, trailBracketAfter, trailCharacterReferenceStart, trailCharacterReferenceInside state
	trail = func(code int) state {
		switch code {
		case '!', '"', '\'', ')', '*', ',', '.', ':', ';', '?', '_', '~':
			e.consume(code)
			return trail
		case '&':
			e.consume(code)
			return trailCharacterReferenceStart
		case ']':
			e.consume(code)
			return trailBracketAfter
		}
		if code == '<' || code == codeEOF || markdownLineEndingOrSpace(code) || unicodeWhitespace(code) {
			return ok(code)
		}
		return nok(code)
	}
	trailBracketAfter = func(code int) state {
		if code == codeEOF || code == '(' || code == '[' || markdownLineEndingOrSpace(code) || unicodeWhitespace(code) {
			return ok(code)
		}
		return trail(code)
	}
	trailCharacterReferenceStart = func(code int) state {
		if asciiAlpha(code) {
			return trailCharacterReferenceInside(code)
		}
		return nok(code)
	}
	trailCharacterReferenceInside = func(code int) state {
		if code == ';' {
			e.consume(code)
			return trail
		}
		if asciiAlpha(code) {
			e.consume(code)
			return trailCharacterReferenceInside
		}
		return nok(code)
	}
	return trail
}

// ---- footnotes ----

func tokenizePotentialGfmFootnoteCall(self *tc, e *effects, ok, nok state) state {
	var labelStart *token
	for index := len(self.events) - 1; index >= 0; index-- {
		tok := self.events[index].tok
		if tok.typ == tLabelImage {
			labelStart = tok
			break
		}
		if tok.typ == "gfmFootnoteCall" || tok.typ == tLabelLink || tok.typ == tLabel || tok.typ == tImage || tok.typ == tLink {
			break
		}
	}
	return func(code int) state {
		if labelStart == nil || !labelStart.balanced {
			return nok(code)
		}
		id := normalizeIdentifier(self.sliceSerialize(&token{start: labelStart.end, end: self.now()}, false))
		if !strings.HasPrefix(id, "^") || !containsString(self.parser.gfmFootnotes, id[1:]) {
			return nok(code)
		}
		e.enter("gfmFootnoteCallLabelMarker")
		e.consume(code)
		e.exit("gfmFootnoteCallLabelMarker")
		return ok(code)
	}
}

func resolveToPotentialGfmFootnoteCall(events []event, c *tc) []event {
	index := len(events) - 1
	for ; index >= 0; index-- {
		if events[index].tok.typ == tLabelImage && events[index].enter {
			break
		}
	}
	if index < 0 {
		panic(errParse("expected labelStart"))
	}
	events[index+1].tok.typ = tData
	events[index+3].tok.typ = "gfmFootnoteCallLabelMarker"
	call := &token{typ: "gfmFootnoteCall", start: events[index+3].tok.start, end: events[len(events)-1].tok.end}
	marker := &token{typ: "gfmFootnoteCallMarker", start: events[index+3].tok.end, end: events[index+3].tok.end}
	marker.end.column++
	marker.end.offset++
	marker.end.bufIndex++
	str := &token{typ: "gfmFootnoteCallString", start: marker.end, end: events[len(events)-1].tok.start}
	ch := &token{typ: tChunkString, contentType: "string", start: str.start, end: str.end}
	replacement := []event{
		events[index+1], events[index+2], ev(true, call, c), events[index+3], events[index+4],
		ev(true, marker, c), ev(false, marker, c), ev(true, str, c), ev(true, ch, c), ev(false, ch, c), ev(false, str, c),
		events[len(events)-2], events[len(events)-1], ev(false, call, c),
	}
	out := append([]event(nil), events[:index]...)
	return append(out, replacement...)
}

func tokenizeGfmFootnoteCall(self *tc, e *effects, ok, nok state) state {
	size := 0
	data := false
	var callStart, callData, callEscape state
	callStart = func(code int) state {
		if code != '^' {
			return nok(code)
		}
		e.enter("gfmFootnoteCallMarker")
		e.consume(code)
		e.exit("gfmFootnoteCallMarker")
		e.enter("gfmFootnoteCallString")
		e.enter(tChunkString).contentType = "string"
		return callData
	}
	callData = func(code int) state {
		if size > 999 || (code == ']' && !data) || code == codeEOF || code == '[' || markdownLineEndingOrSpace(code) {
			return nok(code)
		}
		if code == ']' {
			e.exit(tChunkString)
			tok := e.exit("gfmFootnoteCallString")
			if !containsString(self.parser.gfmFootnotes, normalizeIdentifier(self.sliceSerialize(tok, false))) {
				return nok(code)
			}
			e.enter("gfmFootnoteCallLabelMarker")
			e.consume(code)
			e.exit("gfmFootnoteCallLabelMarker")
			e.exit("gfmFootnoteCall")
			return ok
		}
		if !markdownLineEndingOrSpace(code) {
			data = true
		}
		size++
		e.consume(code)
		if code == '\\' {
			return callEscape
		}
		return callData
	}
	callEscape = func(code int) state {
		if code == '[' || code == '\\' || code == ']' {
			e.consume(code)
			size++
			return callData
		}
		return callData(code)
	}
	return func(code int) state {
		e.enter("gfmFootnoteCall")
		e.enter("gfmFootnoteCallLabelMarker")
		e.consume(code)
		e.exit("gfmFootnoteCallLabelMarker")
		return callStart
	}
}

func tokenizeFootnoteDefinitionStart(self *tc, e *effects, ok, nok state) state {
	var identifier string
	size := 0
	data := false
	var labelAtMarker, labelInside, labelEscape, labelAfter state
	labelAtMarker = func(code int) state {
		if code == '^' {
			e.enter("gfmFootnoteDefinitionMarker")
			e.consume(code)
			e.exit("gfmFootnoteDefinitionMarker")
			e.enter("gfmFootnoteDefinitionLabelString")
			e.enter(tChunkString).contentType = "string"
			return labelInside
		}
		return nok(code)
	}
	labelInside = func(code int) state {
		if size > 999 || (code == ']' && !data) || code == codeEOF || code == '[' || markdownLineEndingOrSpace(code) {
			return nok(code)
		}
		if code == ']' {
			e.exit(tChunkString)
			tok := e.exit("gfmFootnoteDefinitionLabelString")
			identifier = normalizeIdentifier(self.sliceSerialize(tok, false))
			e.enter("gfmFootnoteDefinitionLabelMarker")
			e.consume(code)
			e.exit("gfmFootnoteDefinitionLabelMarker")
			e.exit("gfmFootnoteDefinitionLabel")
			return labelAfter
		}
		if !markdownLineEndingOrSpace(code) {
			data = true
		}
		size++
		e.consume(code)
		if code == '\\' {
			return labelEscape
		}
		return labelInside
	}
	labelEscape = func(code int) state {
		if code == '[' || code == '\\' || code == ']' {
			e.consume(code)
			size++
			return labelInside
		}
		return labelInside(code)
	}
	labelAfter = func(code int) state {
		if code == ':' {
			e.enter("definitionMarker")
			e.consume(code)
			e.exit("definitionMarker")
			if !containsString(self.parser.gfmFootnotes, identifier) {
				self.parser.gfmFootnotes = append(self.parser.gfmFootnotes, identifier)
			}
			return factorySpace(e, func(code int) state { return ok(code) }, "gfmFootnoteDefinitionWhitespace", 0)
		}
		return nok(code)
	}
	return func(code int) state {
		e.enter("gfmFootnoteDefinition").container = true
		e.enter("gfmFootnoteDefinitionLabel")
		e.enter("gfmFootnoteDefinitionLabelMarker")
		e.consume(code)
		e.exit("gfmFootnoteDefinitionLabelMarker")
		return labelAtMarker
	}
}

// ---- strikethrough (singleTilde: false) ----

func resolveAllStrikethrough(events []event, c *tc) []event {
	for index := 0; index < len(events); index++ {
		if events[index].enter && events[index].tok.typ == "strikethroughSequenceTemporary" && events[index].tok.close {
			open := index
			for open > 0 {
				open--
				if !events[open].enter && events[open].tok.typ == "strikethroughSequenceTemporary" && events[open].tok.open &&
					tokLen(events[index].tok) == tokLen(events[open].tok) {
					events[index].tok.typ = "strikethroughSequence"
					events[open].tok.typ = "strikethroughSequence"
					st := &token{typ: "strikethrough", start: events[open].tok.start, end: events[index].tok.end}
					text := &token{typ: "strikethroughText", start: events[open].tok.end, end: events[index].tok.start}
					next := []event{ev(true, st, c), ev(true, events[open].tok, c), ev(false, events[open].tok, c), ev(true, text, c)}
					between := append([]event(nil), events[open+1:index]...)
					next = append(next, resolveAllResolvers(c.parser.constructs.insideSpan, between, c)...)
					next = append(next, ev(false, text, c), ev(true, events[index].tok, c), ev(false, events[index].tok, c), ev(false, st, c))
					events = spliceEvents(events, open-1, index-open+3, next)
					index = open + len(next) - 2
					break
				}
			}
		}
	}
	for i := range events {
		if events[i].tok.typ == "strikethroughSequenceTemporary" {
			events[i].tok.typ = tData
		}
	}
	return events
}

func tokenizeStrikethrough(self *tc, e *effects, ok, nok state) state {
	previous := self.previous
	events := self.events
	size := 0
	var more state
	more = func(code int) state {
		before := classifyCharacter(previous)
		if code == '~' {
			if size > 1 {
				return nok(code)
			}
			e.consume(code)
			size++
			return more
		}
		if size < 2 {
			return nok(code)
		}
		tok := e.exit("strikethroughSequenceTemporary")
		after := classifyCharacter(code)
		tok.open = after == 0 || (after == 2 && before != 0)
		tok.close = before == 0 || (before == 2 && after != 0)
		return ok(code)
	}
	return func(code int) state {
		if previous == '~' && events[len(events)-1].tok.typ != tCharacterEscape {
			return nok(code)
		}
		e.enter("strikethroughSequenceTemporary")
		return more(code)
	}
}

// ---- task list item ----

func tokenizeTasklistCheck(self *tc, e *effects, ok, nok state) state {
	var inside, closeS, after state
	inside = func(code int) state {
		if markdownLineEndingOrSpace(code) {
			e.enter("taskListCheckValueUnchecked")
			e.consume(code)
			e.exit("taskListCheckValueUnchecked")
			return closeS
		}
		if code == 'X' || code == 'x' {
			e.enter("taskListCheckValueChecked")
			e.consume(code)
			e.exit("taskListCheckValueChecked")
			return closeS
		}
		return nok(code)
	}
	closeS = func(code int) state {
		if code == ']' {
			e.enter("taskListCheckMarker")
			e.consume(code)
			e.exit("taskListCheckMarker")
			e.exit("taskListCheck")
			return after
		}
		return nok(code)
	}
	spaceThenNonSpace := &construct{tokenize: func(c *tc, e *effects, ok, nok state) state {
		return factorySpace(e, func(code int) state {
			if code == codeEOF {
				return nok(code)
			}
			return ok(code)
		}, tWhitespace, 0)
	}}
	after = func(code int) state {
		if markdownLineEnding(code) {
			return ok(code)
		}
		if markdownSpace(code) {
			return e.check(spaceThenNonSpace, ok, nok)(code)
		}
		return nok(code)
	}
	return func(code int) state {
		if self.previous != codeEOF || !self.gfmTasklistFirstContentOfListItem {
			return nok(code)
		}
		e.enter("taskListCheck")
		e.enter("taskListCheckMarker")
		e.consume(code)
		e.exit("taskListCheckMarker")
		return inside
	}
}

// ---- table ----

func tokenizeTable(self *tc, e *effects, ok, nok state) state {
	size, sizeB := 0, 0
	seen := false
	var headRowBefore, headRowStart, headRowBreak, headRowData, headRowEscape, headDelimiterStart, headDelimiterBefore,
		headDelimiterCellBefore, headDelimiterValueBefore, headDelimiterLeftAlignmentAfter, headDelimiterFiller,
		headDelimiterRightAlignmentAfter, headDelimiterCellAfter, headDelimiterNok, bodyRowStart, bodyRowBreak,
		bodyRowData, bodyRowEscape state
	headRowBefore = func(code int) state {
		e.enter("tableHead")
		e.enter("tableRow")
		return headRowStart(code)
	}
	headRowStart = func(code int) state {
		if code == '|' {
			return headRowBreak(code)
		}
		seen = true
		sizeB++
		return headRowBreak(code)
	}
	headRowBreak = func(code int) state {
		if code == codeEOF {
			return nok(code)
		}
		if markdownLineEnding(code) {
			if sizeB > 1 {
				sizeB = 0
				self.setInterrupt(true)
				e.exit("tableRow")
				e.enter(tLineEnding)
				e.consume(code)
				e.exit(tLineEnding)
				return headDelimiterStart
			}
			return nok(code)
		}
		if markdownSpace(code) {
			return factorySpace(e, headRowBreak, tWhitespace, 0)(code)
		}
		sizeB++
		if seen {
			seen = false
			size++
		}
		if code == '|' {
			e.enter("tableCellDivider")
			e.consume(code)
			e.exit("tableCellDivider")
			seen = true
			return headRowBreak
		}
		e.enter(tData)
		return headRowData(code)
	}
	headRowData = func(code int) state {
		if code == codeEOF || code == '|' || markdownLineEndingOrSpace(code) {
			e.exit(tData)
			return headRowBreak(code)
		}
		e.consume(code)
		if code == '\\' {
			return headRowEscape
		}
		return headRowData
	}
	headRowEscape = func(code int) state {
		if code == '\\' || code == '|' {
			e.consume(code)
			return headRowData
		}
		return headRowData(code)
	}
	headDelimiterStart = func(code int) state {
		self.setInterrupt(false)
		if self.parser.lazy[self.now().line] {
			return nok(code)
		}
		e.enter("tableDelimiterRow")
		seen = false
		if markdownSpace(code) {
			max := 4
			if self.parser.disabled("codeIndented") {
				max = 0
			}
			return factorySpace(e, headDelimiterBefore, tLinePrefix, max)(code)
		}
		return headDelimiterBefore(code)
	}
	headDelimiterBefore = func(code int) state {
		if code == '-' || code == ':' {
			return headDelimiterValueBefore(code)
		}
		if code == '|' {
			seen = true
			e.enter("tableCellDivider")
			e.consume(code)
			e.exit("tableCellDivider")
			return headDelimiterCellBefore
		}
		return headDelimiterNok(code)
	}
	headDelimiterCellBefore = func(code int) state {
		if markdownSpace(code) {
			return factorySpace(e, headDelimiterValueBefore, tWhitespace, 0)(code)
		}
		return headDelimiterValueBefore(code)
	}
	headDelimiterValueBefore = func(code int) state {
		if code == ':' {
			sizeB++
			seen = true
			e.enter("tableDelimiterMarker")
			e.consume(code)
			e.exit("tableDelimiterMarker")
			return headDelimiterLeftAlignmentAfter
		}
		if code == '-' {
			sizeB++
			return headDelimiterLeftAlignmentAfter(code)
		}
		if code == codeEOF || markdownLineEnding(code) {
			return headDelimiterCellAfter(code)
		}
		return headDelimiterNok(code)
	}
	headDelimiterLeftAlignmentAfter = func(code int) state {
		if code == '-' {
			e.enter("tableDelimiterFiller")
			return headDelimiterFiller(code)
		}
		return headDelimiterNok(code)
	}
	headDelimiterFiller = func(code int) state {
		if code == '-' {
			e.consume(code)
			return headDelimiterFiller
		}
		if code == ':' {
			seen = true
			e.exit("tableDelimiterFiller")
			e.enter("tableDelimiterMarker")
			e.consume(code)
			e.exit("tableDelimiterMarker")
			return headDelimiterRightAlignmentAfter
		}
		e.exit("tableDelimiterFiller")
		return headDelimiterRightAlignmentAfter(code)
	}
	headDelimiterRightAlignmentAfter = func(code int) state {
		if markdownSpace(code) {
			return factorySpace(e, headDelimiterCellAfter, tWhitespace, 0)(code)
		}
		return headDelimiterCellAfter(code)
	}
	headDelimiterCellAfter = func(code int) state {
		if code == '|' {
			return headDelimiterBefore(code)
		}
		if code == codeEOF || markdownLineEnding(code) {
			if !seen || size != sizeB {
				return headDelimiterNok(code)
			}
			e.exit("tableDelimiterRow")
			e.exit("tableHead")
			return ok(code)
		}
		return headDelimiterNok(code)
	}
	headDelimiterNok = func(code int) state { return nok(code) }
	bodyRowStart = func(code int) state {
		e.enter("tableRow")
		return bodyRowBreak(code)
	}
	bodyRowBreak = func(code int) state {
		if code == '|' {
			e.enter("tableCellDivider")
			e.consume(code)
			e.exit("tableCellDivider")
			return bodyRowBreak
		}
		if code == codeEOF || markdownLineEnding(code) {
			e.exit("tableRow")
			return ok(code)
		}
		if markdownSpace(code) {
			return factorySpace(e, bodyRowBreak, tWhitespace, 0)(code)
		}
		e.enter(tData)
		return bodyRowData(code)
	}
	bodyRowData = func(code int) state {
		if code == codeEOF || code == '|' || markdownLineEndingOrSpace(code) {
			e.exit(tData)
			return bodyRowBreak(code)
		}
		e.consume(code)
		if code == '\\' {
			return bodyRowEscape
		}
		return bodyRowData
	}
	bodyRowEscape = func(code int) state {
		if code == '\\' || code == '|' {
			e.consume(code)
			return bodyRowData
		}
		return bodyRowData(code)
	}
	return func(code int) state {
		index := len(self.events) - 1
		for index > -1 {
			t := self.events[index].tok.typ
			if t == tLineEnding || t == tLinePrefix {
				index--
			} else {
				break
			}
		}
		tail := ""
		if index > -1 {
			tail = self.events[index].tok.typ
		}
		if tail == "tableHead" || tail == "tableRow" {
			if self.parser.lazy[self.now().line] {
				return nok(code)
			}
			return bodyRowStart(code)
		}
		return headRowBefore(code)
	}
}

func getPoint(events []event, index int) point {
	if events[index].enter {
		return events[index].tok.start
	}
	return events[index].tok.end
}

func resolveTable(events []event, c *tc) []event {
	inFirstCellAwaitingPipe := true
	rowKind := 0
	lastCell := [4]int{}
	cell := [4]int{}
	afterHeadAwaitingFirstBodyRow := false
	lastTableEnd := 0
	var currentTable, currentBody, currentCell *token
	m := newEditMap()
	for index := 0; index < len(events); index++ {
		evt := events[index]
		tok := evt.tok
		if evt.enter {
			if tok.typ == "tableHead" {
				afterHeadAwaitingFirstBodyRow = false
				if lastTableEnd != 0 {
					flushTableEnd(m, c, events, lastTableEnd, currentTable, currentBody)
					currentBody = nil
					lastTableEnd = 0
				}
				currentTable = &token{typ: "table", start: tok.start, end: tok.end}
				m.add(index, 0, []event{ev(true, currentTable, c)})
			} else if tok.typ == "tableRow" || tok.typ == "tableDelimiterRow" {
				inFirstCellAwaitingPipe = true
				currentCell = nil
				lastCell = [4]int{}
				cell = [4]int{0, index + 1, 0, 0}
				if afterHeadAwaitingFirstBodyRow {
					afterHeadAwaitingFirstBodyRow = false
					currentBody = &token{typ: "tableBody", start: tok.start, end: tok.end}
					m.add(index, 0, []event{ev(true, currentBody, c)})
				}
				if tok.typ == "tableDelimiterRow" {
					rowKind = 2
				} else if currentBody != nil {
					rowKind = 3
				} else {
					rowKind = 1
				}
			} else if rowKind != 0 && (tok.typ == tData || tok.typ == "tableDelimiterMarker" || tok.typ == "tableDelimiterFiller") {
				inFirstCellAwaitingPipe = false
				if cell[2] == 0 {
					if lastCell[1] != 0 {
						cell[0] = cell[1]
						currentCell = flushCell(m, c, events, lastCell, rowKind, -1, currentCell)
						lastCell = [4]int{}
					}
					cell[2] = index
				}
			} else if tok.typ == "tableCellDivider" {
				if inFirstCellAwaitingPipe {
					inFirstCellAwaitingPipe = false
				} else {
					if lastCell[1] != 0 {
						cell[0] = cell[1]
						currentCell = flushCell(m, c, events, lastCell, rowKind, -1, currentCell)
					}
					lastCell = cell
					cell = [4]int{lastCell[1], index, 0, 0}
				}
			}
		} else if tok.typ == "tableHead" {
			afterHeadAwaitingFirstBodyRow = true
			lastTableEnd = index
		} else if tok.typ == "tableRow" || tok.typ == "tableDelimiterRow" {
			lastTableEnd = index
			if lastCell[1] != 0 {
				cell[0] = cell[1]
				currentCell = flushCell(m, c, events, lastCell, rowKind, index, currentCell)
			} else if cell[1] != 0 {
				currentCell = flushCell(m, c, events, cell, rowKind, index, currentCell)
			}
			rowKind = 0
		} else if rowKind != 0 && (tok.typ == tData || tok.typ == "tableDelimiterMarker" || tok.typ == "tableDelimiterFiller") {
			cell[3] = index
		}
	}
	if lastTableEnd != 0 {
		flushTableEnd(m, c, events, lastTableEnd, currentTable, currentBody)
	}
	events = m.consume(events)
	c.events = events
	for index := range events {
		if events[index].enter && events[index].tok.typ == "table" {
			events[index].tok.align = gfmTableAlign(events, index)
		}
	}
	return events
}

// Note: flushCell reads `context.events` in JS, which is the same array as `events` here.
func flushCell(m *editMap, c *tc, events []event, rng [4]int, rowKind int, rowEnd int, previousCell *token) *token {
	groupName := "tableData"
	if rowKind == 1 {
		groupName = "tableHeader"
	} else if rowKind == 2 {
		groupName = "tableDelimiter"
	}
	if rng[0] != 0 {
		previousCell.end = getPoint(events, rng[0])
		m.add(rng[0], 0, []event{ev(false, previousCell, c)})
	}
	now := getPoint(events, rng[1])
	previousCell = &token{typ: groupName, start: now, end: now}
	m.add(rng[1], 0, []event{ev(true, previousCell, c)})
	if rng[2] != 0 {
		valueToken := &token{typ: "tableContent", start: getPoint(events, rng[2]), end: getPoint(events, rng[3])}
		m.add(rng[2], 0, []event{ev(true, valueToken, c)})
		if rowKind != 2 {
			start := events[rng[2]]
			end := events[rng[3]]
			start.tok.end = end.tok.end
			start.tok.typ = tChunkText
			start.tok.contentType = "text"
			if rng[3] > rng[2]+1 {
				m.add(rng[2]+1, rng[3]-rng[2]-1, nil)
			}
		}
		m.add(rng[3]+1, 0, []event{ev(false, valueToken, c)})
	}
	if rowEnd >= 0 {
		previousCell.end = getPoint(events, rowEnd)
		m.add(rowEnd, 0, []event{ev(false, previousCell, c)})
		previousCell = nil
	}
	return previousCell
}

func flushTableEnd(m *editMap, c *tc, events []event, index int, table, tableBody *token) {
	var exits []event
	related := getPoint(events, index)
	if tableBody != nil {
		tableBody.end = related
		exits = append(exits, ev(false, tableBody, c))
	}
	table.end = related
	exits = append(exits, ev(false, table, c))
	m.add(index+1, 0, exits)
}

func gfmTableAlign(events []event, index int) []string {
	inDelimiterRow := false
	var align []string
	for index < len(events) {
		evt := events[index]
		if inDelimiterRow {
			if evt.enter {
				if evt.tok.typ == "tableContent" {
					if events[index+1].tok.typ == "tableDelimiterMarker" {
						align = append(align, "left")
					} else {
						align = append(align, "none")
					}
				}
			} else if evt.tok.typ == "tableContent" {
				if events[index-1].tok.typ == "tableDelimiterMarker" {
					i := len(align) - 1
					if align[i] == "left" {
						align[i] = "center"
					} else {
						align[i] = "right"
					}
				}
			} else if evt.tok.typ == "tableDelimiterRow" {
				break
			}
		} else if evt.enter && evt.tok.typ == "tableDelimiterRow" {
			inDelimiterRow = true
		}
		index++
	}
	return align
}
