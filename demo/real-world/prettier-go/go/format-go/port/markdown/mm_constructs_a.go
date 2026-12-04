// Port of micromark-core-commonmark 2.0.4 lib/{attention,autolink,blank-line,block-quote,
// character-escape,character-reference,code-fenced,code-indented,code-text,hard-break-escape,
// heading-atx,line-ending,partial-non-lazy-continuation,thematic-break}.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark is MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-micromark).
package markdown

var (
	attentionC          = &construct{name: "attention"}
	autolinkC           = &construct{name: "autolink"}
	blankLine           = &construct{partial: true}
	blockQuoteC         = &construct{name: "blockQuote"}
	characterEscapeC    = &construct{name: "characterEscape"}
	characterReferenceC = &construct{name: "characterReference"}
	codeFencedC         = &construct{name: "codeFenced", concrete: true}
	codeIndentedC       = &construct{name: "codeIndented"}
	codeIndentedFurther = &construct{partial: true}
	codeTextC           = &construct{name: "codeText"}
	hardBreakEscapeC    = &construct{name: "hardBreakEscape"}
	headingAtxC         = &construct{name: "headingAtx"}
	lineEndingC         = &construct{name: "lineEnding"}
	nonLazyContinuation = &construct{partial: true}
	thematicBreakC      = &construct{name: "thematicBreak"}
)

func init() {
	attentionC.resolveAll = &resolver{fn: resolveAllAttention}
	attentionC.tokenize = tokenizeAttention
	autolinkC.tokenize = tokenizeAutolink
	blankLine.tokenize = func(c *tc, e *effects, ok, nok state) state {
		after := func(code int) state {
			if code == codeEOF || markdownLineEnding(code) {
				return ok(code)
			}
			return nok(code)
		}
		return func(code int) state {
			if markdownSpace(code) {
				return factorySpace(e, after, tLinePrefix, 0)(code)
			}
			return after(code)
		}
	}
	blockQuoteC.tokenize = tokenizeBlockQuoteStart
	blockQuoteC.continuation = &construct{tokenize: tokenizeBlockQuoteContinuation}
	blockQuoteC.exit = func(c *tc, e *effects) { e.exit(tBlockQuote) }
	characterEscapeC.tokenize = func(c *tc, e *effects, ok, nok state) state {
		inside := func(code int) state {
			if asciiPunctuation(code) {
				e.enter(tCharacterEscapeValue)
				e.consume(code)
				e.exit(tCharacterEscapeValue)
				e.exit(tCharacterEscape)
				return ok
			}
			return nok(code)
		}
		return func(code int) state {
			e.enter(tCharacterEscape)
			e.enter(tEscapeMarker)
			e.consume(code)
			e.exit(tEscapeMarker)
			return inside
		}
	}
	characterReferenceC.tokenize = tokenizeCharacterReference
	codeFencedC.tokenize = tokenizeCodeFenced
	codeIndentedC.tokenize = tokenizeCodeIndented
	codeIndentedFurther.tokenize = tokenizeCodeIndentedFurtherStart
	codeTextC.tokenize = tokenizeCodeText
	codeTextC.resolve = resolveCodeText
	codeTextC.previous = func(c *tc, code int) bool {
		return code != '`' || c.events[len(c.events)-1].tok.typ == tCharacterEscape
	}
	hardBreakEscapeC.tokenize = func(c *tc, e *effects, ok, nok state) state {
		after := func(code int) state {
			if markdownLineEnding(code) {
				e.exit(tHardBreakEscape)
				return ok(code)
			}
			return nok(code)
		}
		return func(code int) state {
			e.enter(tHardBreakEscape)
			e.consume(code)
			return after
		}
	}
	headingAtxC.tokenize = tokenizeHeadingAtx
	headingAtxC.resolve = resolveHeadingAtx
	lineEndingC.tokenize = func(c *tc, e *effects, ok, nok state) state {
		return func(code int) state {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return factorySpace(e, ok, tLinePrefix, 0)
		}
	}
	nonLazyContinuation.tokenize = func(c *tc, e *effects, ok, nok state) state {
		after := func(code int) state {
			if c.parser.lazy[c.now().line] {
				return nok(code)
			}
			return ok(code)
		}
		return func(code int) state {
			if code == codeEOF {
				return nok(code)
			}
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return after
		}
	}
	thematicBreakC.tokenize = tokenizeThematicBreak
}

func ev(enter bool, t *token, c *tc) event { return event{enter: enter, tok: t, ctx: c.tokenizer} }

func tokLen(t *token) int { return t.end.offset - t.start.offset }

func movePoint(p *point, offset int) {
	p.column += offset
	p.offset += offset
	p.bufIndex += offset
}

func resolveAllAttention(events []event, c *tc) []event {
	for index := 0; index < len(events); index++ {
		if events[index].enter && events[index].tok.typ == "attentionSequence" && events[index].tok.close {
			open := index
			for open > 0 {
				open--
				if !events[open].enter && events[open].tok.typ == "attentionSequence" && events[open].tok.open &&
					firstRune(c.sliceSerialize(events[open].tok, false)) == firstRune(c.sliceSerialize(events[index].tok, false)) {
					oT, cT := events[open].tok, events[index].tok
					if (oT.close || cT.open) && tokLen(cT)%3 != 0 && (tokLen(oT)+tokLen(cT))%3 == 0 {
						continue
					}
					use := 1
					if tokLen(oT) > 1 && tokLen(cT) > 1 {
						use = 2
					}
					start := oT.end
					end := cT.start
					movePoint(&start, -use)
					movePoint(&end, use)
					seqType, textType, groupType := tEmphasisSequence, tEmphasisText, tEmphasis
					if use > 1 {
						seqType, textType, groupType = tStrongSequence, tStrongText, tStrong
					}
					openingSequence := &token{typ: seqType, start: start, end: oT.end}
					closingSequence := &token{typ: seqType, start: cT.start, end: end}
					text := &token{typ: textType, start: oT.end, end: cT.start}
					group := &token{typ: groupType, start: openingSequence.start, end: closingSequence.end}
					oT.end = openingSequence.start
					cT.start = closingSequence.end
					var next []event
					if tokLen(oT) != 0 {
						next = append(next, ev(true, oT, c), ev(false, oT, c))
					}
					next = append(next, ev(true, group, c), ev(true, openingSequence, c), ev(false, openingSequence, c), ev(true, text, c))
					between := append([]event(nil), events[open+1:index]...)
					next = append(next, resolveAllResolvers(c.parser.constructs.insideSpan, between, c)...)
					next = append(next, ev(false, text, c), ev(true, closingSequence, c), ev(false, closingSequence, c), ev(false, group, c))
					offset := 0
					if tokLen(cT) != 0 {
						offset = 2
						next = append(next, ev(true, cT, c), ev(false, cT, c))
					}
					events = spliceEvents(events, open-1, index-open+3, next)
					index = open + len(next) - offset - 2
					break
				}
			}
		}
	}
	for i := range events {
		if events[i].tok.typ == "attentionSequence" {
			events[i].tok.typ = tData
		}
	}
	return events
}

func resolveAllResolvers(rs []*resolver, events []event, c *tc) []event {
	var called []*resolver
	for _, r := range rs {
		seen := false
		for _, y := range called {
			if y == r {
				seen = true
			}
		}
		if !seen {
			events = r.fn(events, c)
			called = append(called, r)
		}
	}
	return events
}

func containsCode(list []int, code int) bool {
	for _, x := range list {
		if x == code {
			return true
		}
	}
	return false
}

func tokenizeAttention(c *tc, e *effects, ok, nok state) state {
	attentionMarkers := c.parser.constructs.attentionMarkers
	previous := c.previous
	before := classifyCharacter(previous)
	var marker int
	var inside state
	inside = func(code int) state {
		if code == marker {
			e.consume(code)
			return inside
		}
		tok := e.exit("attentionSequence")
		after := classifyCharacter(code)
		open := after == 0 || (after == groupPunctuation && before != 0) ||
			(containsCode(attentionMarkers, code) && code != '*' && code != '_')
		closeB := before == 0 || (before == groupPunctuation && after != 0) ||
			(containsCode(attentionMarkers, previous) && previous != '*' && previous != '_')
		if marker == '*' {
			tok.open = open
			tok.close = closeB
		} else {
			tok.open = open && (before != 0 || !closeB)
			tok.close = closeB && (after != 0 || !open)
		}
		return ok(code)
	}
	return func(code int) state {
		marker = code
		e.enter("attentionSequence")
		return inside(code)
	}
}

func tokenizeAutolink(c *tc, e *effects, ok, nok state) state {
	size := 0
	var open, schemeOrEmailAtext, schemeInsideOrEmailAtext, urlInside, emailAtext, emailAtSignOrDot, emailLabel, emailValue state
	isScheme := func(code int) bool { return code == '+' || code == '-' || code == '.' || asciiAlphanumeric(code) }
	open = func(code int) state {
		if asciiAlpha(code) {
			e.consume(code)
			return schemeOrEmailAtext
		}
		if code == '@' {
			return nok(code)
		}
		return emailAtext(code)
	}
	schemeOrEmailAtext = func(code int) state {
		if isScheme(code) {
			size = 1
			return schemeInsideOrEmailAtext(code)
		}
		return emailAtext(code)
	}
	schemeInsideOrEmailAtext = func(code int) state {
		if code == ':' {
			e.consume(code)
			size = 0
			return urlInside
		}
		if isScheme(code) {
			s := size
			size++
			if s < 32 {
				e.consume(code)
				return schemeInsideOrEmailAtext
			}
		}
		size = 0
		return emailAtext(code)
	}
	urlInside = func(code int) state {
		if code == '>' {
			e.exit(tAutolinkProtocol)
			e.enter(tAutolinkMarker)
			e.consume(code)
			e.exit(tAutolinkMarker)
			e.exit(tAutolink)
			return ok
		}
		if code == codeEOF || code == ' ' || code == '<' || asciiControl(code) {
			return nok(code)
		}
		e.consume(code)
		return urlInside
	}
	emailAtext = func(code int) state {
		if code == '@' {
			e.consume(code)
			return emailAtSignOrDot
		}
		if asciiAtext(code) {
			e.consume(code)
			return emailAtext
		}
		return nok(code)
	}
	emailAtSignOrDot = func(code int) state {
		if asciiAlphanumeric(code) {
			return emailLabel(code)
		}
		return nok(code)
	}
	emailLabel = func(code int) state {
		if code == '.' {
			e.consume(code)
			size = 0
			return emailAtSignOrDot
		}
		if code == '>' {
			e.exit(tAutolinkProtocol).typ = tAutolinkEmail
			e.enter(tAutolinkMarker)
			e.consume(code)
			e.exit(tAutolinkMarker)
			e.exit(tAutolink)
			return ok
		}
		return emailValue(code)
	}
	emailValue = func(code int) state {
		if code == '-' || asciiAlphanumeric(code) {
			s := size
			size++
			if s < 63 {
				next := emailLabel
				if code == '-' {
					next = emailValue
				}
				e.consume(code)
				return next
			}
		}
		return nok(code)
	}
	return func(code int) state {
		e.enter(tAutolink)
		e.enter(tAutolinkMarker)
		e.consume(code)
		e.exit(tAutolinkMarker)
		e.enter(tAutolinkProtocol)
		return open
	}
}

func tokenizeBlockQuoteStart(c *tc, e *effects, ok, nok state) state {
	after := func(code int) state {
		if markdownSpace(code) {
			e.enter(tBlockQuotePrefixWhitespace)
			e.consume(code)
			e.exit(tBlockQuotePrefixWhitespace)
			e.exit(tBlockQuotePrefix)
			return ok
		}
		e.exit(tBlockQuotePrefix)
		return ok(code)
	}
	return func(code int) state {
		if code == '>' {
			st := c.containerState
			if !st.open {
				e.enter(tBlockQuote).container = true
				st.open = true
			}
			e.enter(tBlockQuotePrefix)
			e.enter(tBlockQuoteMarker)
			e.consume(code)
			e.exit(tBlockQuoteMarker)
			return after
		}
		return nok(code)
	}
}

func tokenizeBlockQuoteContinuation(c *tc, e *effects, ok, nok state) state {
	contBefore := func(code int) state {
		return e.attempt(blockQuoteC, ok, nok)(code)
	}
	return func(code int) state {
		if markdownSpace(code) {
			max := 4
			if c.parser.disabled("codeIndented") {
				max = 0
			}
			return factorySpace(e, contBefore, tLinePrefix, max)(code)
		}
		return contBefore(code)
	}
}

func tokenizeCharacterReference(c *tc, e *effects, ok, nok state) state {
	size := 0
	max := 0
	kind := 0 // 0 named, 1 hex, 2 decimal
	test := func(code int) bool {
		switch kind {
		case 1:
			return asciiHexDigit(code)
		case 2:
			return asciiDigit(code)
		}
		return asciiAlphanumeric(code)
	}
	var open, numeric, value state
	value = func(code int) state {
		if code == ';' && size != 0 {
			tok := e.exit(tCharacterReferenceValue)
			if kind == 0 {
				if _, ok := decodeNamedCharacterReference(c.sliceSerialize(tok, false)); !ok {
					return nok(code)
				}
			}
			e.enter(tCharacterReferenceMarker)
			e.consume(code)
			e.exit(tCharacterReferenceMarker)
			e.exit(tCharacterReference)
			return ok
		}
		if test(code) {
			s := size
			size++
			if s < max {
				e.consume(code)
				return value
			}
		}
		return nok(code)
	}
	open = func(code int) state {
		if code == '#' {
			e.enter(tCharacterReferenceMarkerNumeric)
			e.consume(code)
			e.exit(tCharacterReferenceMarkerNumeric)
			return numeric
		}
		e.enter(tCharacterReferenceValue)
		max = 31
		kind = 0
		return value(code)
	}
	numeric = func(code int) state {
		if code == 'X' || code == 'x' {
			e.enter(tCharacterReferenceMarkerHexadecimal)
			e.consume(code)
			e.exit(tCharacterReferenceMarkerHexadecimal)
			e.enter(tCharacterReferenceValue)
			max = 6
			kind = 1
			return value
		}
		e.enter(tCharacterReferenceValue)
		max = 7
		kind = 2
		return value(code)
	}
	return func(code int) state {
		e.enter(tCharacterReference)
		e.enter(tCharacterReferenceMarker)
		e.consume(code)
		e.exit(tCharacterReferenceMarker)
		return open
	}
}

func tokenizeCodeFenced(self *tc, e *effects, ok, nok state) state {
	initialPrefix := 0
	sizeOpen := 0
	var marker int
	closeStart := &construct{partial: true}
	var sequenceOpen, infoBefore, info, metaBefore, meta, atNonLazyBreak, contentBefore, contentStart, beforeContentChunk, contentChunk, after state

	closeStart.tokenize = func(_ *tc, e *effects, ok, nok state) state {
		size := 0
		var start, beforeSequenceClose, sequenceClose, sequenceCloseAfter state
		start = func(code int) state {
			e.enter(tCodeFencedFence)
			if markdownSpace(code) {
				max := 4
				if self.parser.disabled("codeIndented") {
					max = 0
				}
				return factorySpace(e, beforeSequenceClose, tLinePrefix, max)(code)
			}
			return beforeSequenceClose(code)
		}
		beforeSequenceClose = func(code int) state {
			if code == marker {
				e.enter(tCodeFencedFenceSequence)
				return sequenceClose(code)
			}
			return nok(code)
		}
		sequenceClose = func(code int) state {
			if code == marker {
				size++
				e.consume(code)
				return sequenceClose
			}
			if size >= sizeOpen {
				e.exit(tCodeFencedFenceSequence)
				if markdownSpace(code) {
					return factorySpace(e, sequenceCloseAfter, tWhitespace, 0)(code)
				}
				return sequenceCloseAfter(code)
			}
			return nok(code)
		}
		sequenceCloseAfter = func(code int) state {
			if code == codeEOF || markdownLineEnding(code) {
				e.exit(tCodeFencedFence)
				return ok(code)
			}
			return nok(code)
		}
		return func(code int) state {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return start
		}
	}

	sequenceOpen = func(code int) state {
		if code == marker {
			sizeOpen++
			e.consume(code)
			return sequenceOpen
		}
		if sizeOpen < 3 {
			return nok(code)
		}
		e.exit(tCodeFencedFenceSequence)
		if markdownSpace(code) {
			return factorySpace(e, infoBefore, tWhitespace, 0)(code)
		}
		return infoBefore(code)
	}
	infoBefore = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tCodeFencedFence)
			if self.interrupt() {
				return ok(code)
			}
			return e.check(nonLazyContinuation, atNonLazyBreak, after)(code)
		}
		e.enter(tCodeFencedFenceInfo)
		e.enter(tChunkString).contentType = "string"
		return info(code)
	}
	info = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tChunkString)
			e.exit(tCodeFencedFenceInfo)
			return infoBefore(code)
		}
		if markdownSpace(code) {
			e.exit(tChunkString)
			e.exit(tCodeFencedFenceInfo)
			return factorySpace(e, metaBefore, tWhitespace, 0)(code)
		}
		if code == '`' && code == marker {
			return nok(code)
		}
		e.consume(code)
		return info
	}
	metaBefore = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return infoBefore(code)
		}
		e.enter(tCodeFencedFenceMeta)
		e.enter(tChunkString).contentType = "string"
		return meta(code)
	}
	meta = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tChunkString)
			e.exit(tCodeFencedFenceMeta)
			return infoBefore(code)
		}
		if code == '`' && code == marker {
			return nok(code)
		}
		e.consume(code)
		return meta
	}
	atNonLazyBreak = func(code int) state {
		return e.attempt(closeStart, after, contentBefore)(code)
	}
	contentBefore = func(code int) state {
		e.enter(tLineEnding)
		e.consume(code)
		e.exit(tLineEnding)
		return contentStart
	}
	contentStart = func(code int) state {
		if initialPrefix > 0 && markdownSpace(code) {
			return factorySpace(e, beforeContentChunk, tLinePrefix, initialPrefix+1)(code)
		}
		return beforeContentChunk(code)
	}
	beforeContentChunk = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return e.check(nonLazyContinuation, atNonLazyBreak, after)(code)
		}
		e.enter(tCodeFlowValue)
		return contentChunk(code)
	}
	contentChunk = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tCodeFlowValue)
			return beforeContentChunk(code)
		}
		e.consume(code)
		return contentChunk
	}
	after = func(code int) state {
		e.exit(tCodeFenced)
		return ok(code)
	}
	return func(code int) state {
		if n := len(self.events); n > 0 && self.events[n-1].tok.typ == tLinePrefix {
			tail := self.events[n-1]
			initialPrefix = utf16Len(tail.ctx.sliceSerialize(tail.tok, true))
		} else {
			initialPrefix = 0
		}
		marker = code
		e.enter(tCodeFenced)
		e.enter(tCodeFencedFence)
		e.enter(tCodeFencedFenceSequence)
		return sequenceOpen(code)
	}
}

func tokenizeCodeIndented(c *tc, e *effects, ok, nok state) state {
	var atBreak, inside, after state
	atBreak = func(code int) state {
		if code == codeEOF {
			return after(code)
		}
		if markdownLineEnding(code) {
			return e.attempt(codeIndentedFurther, atBreak, after)(code)
		}
		e.enter(tCodeFlowValue)
		return inside(code)
	}
	inside = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tCodeFlowValue)
			return atBreak(code)
		}
		e.consume(code)
		return inside
	}
	after = func(code int) state {
		e.exit(tCodeIndented)
		return ok(code)
	}
	return func(code int) state {
		e.enter(tCodeIndented)
		return factorySpaceMinMax(e, atBreak, nok, tLinePrefix, 4, 4)(code)
	}
}

func tokenizeCodeIndentedFurtherStart(self *tc, e *effects, ok, nok state) state {
	var furtherStart, onNotEnoughPrefix state
	furtherStart = func(code int) state {
		if self.parser.lazy[self.now().line] {
			return nok(code)
		}
		if markdownLineEnding(code) {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return furtherStart
		}
		return factorySpaceMinMax(e, ok, onNotEnoughPrefix, tLinePrefix, 4, 4)(code)
	}
	onNotEnoughPrefix = func(code int) state {
		if markdownLineEnding(code) {
			return furtherStart(code)
		}
		return nok(code)
	}
	return furtherStart
}

func factorySpaceMinMax(e *effects, ok, nok state, typ string, min, max int) state {
	size := 0
	var prefix, after state
	after = func(code int) state {
		if size >= min {
			return ok(code)
		}
		return nok(code)
	}
	prefix = func(code int) state {
		if markdownSpace(code) && size < max {
			e.consume(code)
			size++
			return prefix
		}
		e.exit(typ)
		return after(code)
	}
	return func(code int) state {
		if max > 0 && markdownSpace(code) {
			e.enter(typ)
			return prefix(code)
		}
		return after(code)
	}
}

func resolveCodeText(events []event, c *tc) []event {
	tailExitIndex := len(events) - 4
	headEnterIndex := 3
	isLE := func(i int) bool { return events[i].tok.typ == tLineEnding || events[i].tok.typ == "space" }
	if isLE(headEnterIndex) && isLE(tailExitIndex) {
		for index := headEnterIndex + 1; index < tailExitIndex; index++ {
			if events[index].tok.typ == tCodeTextData {
				events[headEnterIndex].tok.typ = tCodeTextPadding
				events[tailExitIndex].tok.typ = tCodeTextPadding
				headEnterIndex += 2
				tailExitIndex -= 2
				break
			}
		}
	}
	index := headEnterIndex - 1
	tailExitIndex++
	enter := -1
	for index++; index <= tailExitIndex; index++ {
		if enter == -1 {
			if index != tailExitIndex && events[index].tok.typ != tLineEnding {
				enter = index
			}
		} else if index == tailExitIndex || events[index].tok.typ == tLineEnding {
			events[enter].tok.typ = tCodeTextData
			if index != enter+2 {
				events[enter].tok.end = events[index-1].tok.end
				events = spliceEvents(events, enter+2, index-enter-2, nil)
				tailExitIndex -= index - enter - 2
				index = enter + 2
			}
			enter = -1
		}
	}
	return events
}

func tokenizeCodeText(c *tc, e *effects, ok, nok state) state {
	sizeOpen := 0
	size := 0
	var tok *token
	var sequenceOpen, between, data, sequenceClose state
	sequenceOpen = func(code int) state {
		if code == '`' {
			e.consume(code)
			sizeOpen++
			return sequenceOpen
		}
		e.exit(tCodeTextSequence)
		return between(code)
	}
	between = func(code int) state {
		if code == codeEOF {
			return nok(code)
		}
		if code == ' ' {
			e.enter("space")
			e.consume(code)
			e.exit("space")
			return between
		}
		if code == '`' {
			tok = e.enter(tCodeTextSequence)
			size = 0
			return sequenceClose(code)
		}
		if markdownLineEnding(code) {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return between
		}
		e.enter(tCodeTextData)
		return data(code)
	}
	data = func(code int) state {
		if code == codeEOF || code == ' ' || code == '`' || markdownLineEnding(code) {
			e.exit(tCodeTextData)
			return between(code)
		}
		e.consume(code)
		return data
	}
	sequenceClose = func(code int) state {
		if code == '`' {
			e.consume(code)
			size++
			return sequenceClose
		}
		if size == sizeOpen {
			e.exit(tCodeTextSequence)
			e.exit(tCodeText)
			return ok(code)
		}
		tok.typ = tCodeTextData
		return data(code)
	}
	return func(code int) state {
		e.enter(tCodeText)
		e.enter(tCodeTextSequence)
		return sequenceOpen(code)
	}
}

func resolveHeadingAtx(events []event, c *tc) []event {
	contentEnd := len(events) - 2
	contentStart := 3
	if events[contentStart].tok.typ == tWhitespace {
		contentStart += 2
	}
	if contentEnd-2 > contentStart && events[contentEnd].tok.typ == tWhitespace {
		contentEnd -= 2
	}
	if events[contentEnd].tok.typ == tAtxHeadingSequence &&
		(contentStart == contentEnd-1 || (contentEnd-4 > contentStart && events[contentEnd-2].tok.typ == tWhitespace)) {
		if contentStart+1 == contentEnd {
			contentEnd -= 2
		} else {
			contentEnd -= 4
		}
	}
	if contentEnd > contentStart {
		content := &token{typ: tAtxHeadingText, start: events[contentStart].tok.start, end: events[contentEnd].tok.end}
		text := &token{typ: tChunkText, start: events[contentStart].tok.start, end: events[contentEnd].tok.end, contentType: "text"}
		events = spliceEvents(events, contentStart, contentEnd-contentStart+1, []event{ev(true, content, c), ev(true, text, c), ev(false, text, c), ev(false, content, c)})
	}
	return events
}

func tokenizeHeadingAtx(c *tc, e *effects, ok, nok state) state {
	size := 0
	var sequenceOpen, atBreak, sequenceFurther, data state
	sequenceOpen = func(code int) state {
		if code == '#' {
			s := size
			size++
			if s < 6 {
				e.consume(code)
				return sequenceOpen
			}
		}
		if code == codeEOF || markdownLineEndingOrSpace(code) {
			e.exit(tAtxHeadingSequence)
			return atBreak(code)
		}
		return nok(code)
	}
	atBreak = func(code int) state {
		if code == '#' {
			e.enter(tAtxHeadingSequence)
			return sequenceFurther(code)
		}
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tAtxHeading)
			return ok(code)
		}
		if markdownSpace(code) {
			return factorySpace(e, atBreak, tWhitespace, 0)(code)
		}
		e.enter(tAtxHeadingText)
		return data(code)
	}
	sequenceFurther = func(code int) state {
		if code == '#' {
			e.consume(code)
			return sequenceFurther
		}
		e.exit(tAtxHeadingSequence)
		return atBreak(code)
	}
	data = func(code int) state {
		if code == codeEOF || code == '#' || markdownLineEndingOrSpace(code) {
			e.exit(tAtxHeadingText)
			return atBreak(code)
		}
		e.consume(code)
		return data
	}
	return func(code int) state {
		e.enter(tAtxHeading)
		e.enter(tAtxHeadingSequence)
		return sequenceOpen(code)
	}
}

func tokenizeThematicBreak(c *tc, e *effects, ok, nok state) state {
	size := 0
	var marker int
	var atBreak, sequence state
	atBreak = func(code int) state {
		if code == marker {
			e.enter(tThematicBreakSequence)
			return sequence(code)
		}
		if size >= 3 && (code == codeEOF || markdownLineEnding(code)) {
			e.exit(tThematicBreak)
			return ok(code)
		}
		return nok(code)
	}
	sequence = func(code int) state {
		if code == marker {
			e.consume(code)
			size++
			return sequence
		}
		e.exit(tThematicBreakSequence)
		if markdownSpace(code) {
			return factorySpace(e, atBreak, tWhitespace, 0)(code)
		}
		return atBreak(code)
	}
	return func(code int) state {
		e.enter(tThematicBreak)
		marker = code
		return atBreak(code)
	}
}
