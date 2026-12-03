// Port of micromark-core-commonmark 2.0.4 lib/{html-text,label-end,label-start-image,
// label-start-link}.js, and Prettier 3.10.1
// src/language-markdown/parse/micromark/micromark-extension-html-text.js (html-text without
// eating the line prefix after a line ending).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark is MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-micromark).
package markdown

var (
	htmlTextC          = &construct{name: "htmlText"}
	htmlTextPrettierC  = &construct{name: "htmlText"}
	labelEndC          = &construct{name: "labelEnd"}
	resourceC          = &construct{}
	referenceFullC     = &construct{}
	referenceCollapseC = &construct{}
	labelStartImageC   = &construct{name: "labelStartImage"}
	labelStartLinkC    = &construct{name: "labelStartLink"}
	labelEndResolver   = &resolver{}
)

func init() {
	htmlTextC.tokenize = func(c *tc, e *effects, ok, nok state) state { return tokenizeHtmlText(c, e, ok, nok, false) }
	htmlTextPrettierC.tokenize = func(c *tc, e *effects, ok, nok state) state { return tokenizeHtmlText(c, e, ok, nok, true) }
	labelEndResolver.fn = resolveAllLabelEnd
	labelEndC.resolveAll = labelEndResolver
	labelEndC.resolveTo = resolveToLabelEnd
	labelEndC.tokenize = tokenizeLabelEnd
	resourceC.tokenize = tokenizeResource
	referenceFullC.tokenize = tokenizeReferenceFull
	referenceCollapseC.tokenize = tokenizeReferenceCollapsed
	labelStartImageC.resolveAll = labelEndResolver
	labelStartImageC.tokenize = tokenizeLabelStartImage
	labelStartLinkC.resolveAll = labelEndResolver
	labelStartLinkC.tokenize = tokenizeLabelStartLink
}

func tokenizeHtmlText(self *tc, e *effects, ok, nok state, prettier bool) state {
	marker := codeEOF
	index := 0
	var returnState state
	var open, declarationOpen, commentOpenInside, comment, commentClose, commentEnd, cdataOpenInside, cdata,
		cdataClose, cdataEnd, declaration, instruction, instructionClose, tagCloseStart, tagClose,
		tagCloseBetween, tagOpen, tagOpenBetween, tagOpenAttributeName, tagOpenAttributeNameAfter,
		tagOpenAttributeValueBefore, tagOpenAttributeValueQuoted, tagOpenAttributeValueUnquoted,
		tagOpenAttributeValueQuotedAfter, end, lineEndingBefore, lineEndingAfter, lineEndingAfterPrefix state

	open = func(code int) state {
		switch {
		case code == '!':
			e.consume(code)
			return declarationOpen
		case code == '/':
			e.consume(code)
			return tagCloseStart
		case code == '?':
			e.consume(code)
			return instruction
		case asciiAlpha(code):
			e.consume(code)
			return tagOpen
		}
		return nok(code)
	}
	declarationOpen = func(code int) state {
		if code == '-' {
			e.consume(code)
			return commentOpenInside
		}
		if code == '[' {
			e.consume(code)
			index = 0
			return cdataOpenInside
		}
		if asciiAlpha(code) {
			e.consume(code)
			return declaration
		}
		return nok(code)
	}
	commentOpenInside = func(code int) state {
		if code == '-' {
			e.consume(code)
			return commentEnd
		}
		return nok(code)
	}
	comment = func(code int) state {
		if code == codeEOF {
			return nok(code)
		}
		if code == '-' {
			e.consume(code)
			return commentClose
		}
		if markdownLineEnding(code) {
			returnState = comment
			return lineEndingBefore(code)
		}
		e.consume(code)
		return comment
	}
	commentClose = func(code int) state {
		if code == '-' {
			e.consume(code)
			return commentEnd
		}
		return comment(code)
	}
	commentEnd = func(code int) state {
		if code == '>' {
			return end(code)
		}
		if code == '-' {
			return commentClose(code)
		}
		return comment(code)
	}
	cdataOpenInside = func(code int) state {
		const value = "CDATA["
		i := index
		index++
		if i < len(value) && code == int(value[i]) {
			e.consume(code)
			if index == len(value) {
				return cdata
			}
			return cdataOpenInside
		}
		return nok(code)
	}
	cdata = func(code int) state {
		if code == codeEOF {
			return nok(code)
		}
		if code == ']' {
			e.consume(code)
			return cdataClose
		}
		if markdownLineEnding(code) {
			returnState = cdata
			return lineEndingBefore(code)
		}
		e.consume(code)
		return cdata
	}
	cdataClose = func(code int) state {
		if code == ']' {
			e.consume(code)
			return cdataEnd
		}
		return cdata(code)
	}
	cdataEnd = func(code int) state {
		if code == '>' {
			return end(code)
		}
		if code == ']' {
			e.consume(code)
			return cdataEnd
		}
		return cdata(code)
	}
	declaration = func(code int) state {
		if code == codeEOF || code == '>' {
			return end(code)
		}
		if markdownLineEnding(code) {
			returnState = declaration
			return lineEndingBefore(code)
		}
		e.consume(code)
		return declaration
	}
	instruction = func(code int) state {
		if code == codeEOF {
			return nok(code)
		}
		if code == '?' {
			e.consume(code)
			return instructionClose
		}
		if markdownLineEnding(code) {
			returnState = instruction
			return lineEndingBefore(code)
		}
		e.consume(code)
		return instruction
	}
	instructionClose = func(code int) state {
		if code == '>' {
			return end(code)
		}
		return instruction(code)
	}
	tagCloseStart = func(code int) state {
		if asciiAlpha(code) {
			e.consume(code)
			return tagClose
		}
		return nok(code)
	}
	tagClose = func(code int) state {
		if code == '-' || asciiAlphanumeric(code) {
			e.consume(code)
			return tagClose
		}
		return tagCloseBetween(code)
	}
	tagCloseBetween = func(code int) state {
		if markdownLineEnding(code) {
			returnState = tagCloseBetween
			return lineEndingBefore(code)
		}
		if markdownSpace(code) {
			e.consume(code)
			return tagCloseBetween
		}
		return end(code)
	}
	tagOpen = func(code int) state {
		if code == '-' || asciiAlphanumeric(code) {
			e.consume(code)
			return tagOpen
		}
		if code == '/' || code == '>' || markdownLineEndingOrSpace(code) {
			return tagOpenBetween(code)
		}
		return nok(code)
	}
	tagOpenBetween = func(code int) state {
		if code == '/' {
			e.consume(code)
			return end
		}
		if code == ':' || code == '_' || asciiAlpha(code) {
			e.consume(code)
			return tagOpenAttributeName
		}
		if markdownLineEnding(code) {
			returnState = tagOpenBetween
			return lineEndingBefore(code)
		}
		if markdownSpace(code) {
			e.consume(code)
			return tagOpenBetween
		}
		return end(code)
	}
	tagOpenAttributeName = func(code int) state {
		if code == '-' || code == '.' || code == ':' || code == '_' || asciiAlphanumeric(code) {
			e.consume(code)
			return tagOpenAttributeName
		}
		return tagOpenAttributeNameAfter(code)
	}
	tagOpenAttributeNameAfter = func(code int) state {
		if code == '=' {
			e.consume(code)
			return tagOpenAttributeValueBefore
		}
		if markdownLineEnding(code) {
			returnState = tagOpenAttributeNameAfter
			return lineEndingBefore(code)
		}
		if markdownSpace(code) {
			e.consume(code)
			return tagOpenAttributeNameAfter
		}
		return tagOpenBetween(code)
	}
	tagOpenAttributeValueBefore = func(code int) state {
		if code == codeEOF || code == '<' || code == '=' || code == '>' || code == '`' {
			return nok(code)
		}
		if code == '"' || code == '\'' {
			e.consume(code)
			marker = code
			return tagOpenAttributeValueQuoted
		}
		if markdownLineEnding(code) {
			returnState = tagOpenAttributeValueBefore
			return lineEndingBefore(code)
		}
		if markdownSpace(code) {
			e.consume(code)
			return tagOpenAttributeValueBefore
		}
		e.consume(code)
		return tagOpenAttributeValueUnquoted
	}
	tagOpenAttributeValueQuoted = func(code int) state {
		if code == marker {
			e.consume(code)
			marker = codeEOF
			return tagOpenAttributeValueQuotedAfter
		}
		if code == codeEOF {
			return nok(code)
		}
		if markdownLineEnding(code) {
			returnState = tagOpenAttributeValueQuoted
			return lineEndingBefore(code)
		}
		e.consume(code)
		return tagOpenAttributeValueQuoted
	}
	tagOpenAttributeValueUnquoted = func(code int) state {
		if code == codeEOF || code == '"' || code == '\'' || code == '<' || code == '=' || code == '`' {
			return nok(code)
		}
		if code == '/' || code == '>' || markdownLineEndingOrSpace(code) {
			return tagOpenBetween(code)
		}
		e.consume(code)
		return tagOpenAttributeValueUnquoted
	}
	tagOpenAttributeValueQuotedAfter = func(code int) state {
		if code == '/' || code == '>' || markdownLineEndingOrSpace(code) {
			return tagOpenBetween(code)
		}
		return nok(code)
	}
	end = func(code int) state {
		if code == '>' {
			e.consume(code)
			e.exit(tHtmlTextData)
			e.exit(tHtmlText)
			return ok
		}
		return nok(code)
	}
	lineEndingBefore = func(code int) state {
		e.exit(tHtmlTextData)
		e.enter(tLineEnding)
		e.consume(code)
		e.exit(tLineEnding)
		return lineEndingAfter
	}
	lineEndingAfter = func(code int) state {
		if !prettier && markdownSpace(code) {
			max := 4
			if self.parser.disabled("codeIndented") {
				max = 0
			}
			return factorySpace(e, lineEndingAfterPrefix, tLinePrefix, max)(code)
		}
		return lineEndingAfterPrefix(code)
	}
	lineEndingAfterPrefix = func(code int) state {
		e.enter(tHtmlTextData)
		return returnState(code)
	}
	return func(code int) state {
		e.enter(tHtmlText)
		e.enter(tHtmlTextData)
		e.consume(code)
		return open
	}
}

func resolveAllLabelEnd(events []event, c *tc) []event {
	var newEvents []event
	for index := 0; index < len(events); index++ {
		tok := events[index].tok
		newEvents = append(newEvents, events[index])
		if tok.typ == tLabelImage || tok.typ == tLabelLink || tok.typ == tLabelEnd {
			offset := 2
			if tok.typ == tLabelImage {
				offset = 4
			}
			tok.typ = tData
			index += offset
		}
	}
	if len(events) != len(newEvents) {
		return newEvents
	}
	return events
}

func resolveToLabelEnd(events []event, c *tc) []event {
	offset := 0
	open, close := -1, -1
	for index := len(events) - 1; index >= 0; index-- {
		tok := events[index].tok
		if open > 0 {
			if tok.typ == tLink || (tok.typ == tLabelLink && tok.inactive) {
				break
			}
			if events[index].enter && tok.typ == tLabelLink {
				tok.inactive = true
			}
		} else if close > 0 {
			if events[index].enter && (tok.typ == tLabelImage || tok.typ == tLabelLink) && !tok.balanced {
				open = index
				if tok.typ != tLabelLink {
					offset = 2
					break
				}
			}
		} else if tok.typ == tLabelEnd {
			close = index
		}
	}
	if open < 0 || close < 0 {
		panic(errParse("label end: open/close not found"))
	}
	groupType := tImage
	if events[open].tok.typ == tLabelLink {
		groupType = tLink
	}
	group := &token{typ: groupType, start: events[open].tok.start, end: events[len(events)-1].tok.end}
	label := &token{typ: tLabel, start: events[open].tok.start, end: events[close].tok.end}
	text := &token{typ: tLabelText, start: events[open+offset+2].tok.end, end: events[close-2].tok.start}
	media := []event{ev(true, group, c), ev(true, label, c)}
	media = append(media, events[open+1:open+offset+3]...)
	media = append(media, ev(true, text, c))
	inner := append([]event(nil), events[open+offset+4:close-3]...)
	media = append(media, resolveAllResolvers(c.parser.constructs.insideSpan, inner, c)...)
	media = append(media, ev(false, text, c), events[close-2], events[close-1], ev(false, label, c))
	media = append(media, events[close+1:]...)
	media = append(media, ev(false, group, c))
	out := append([]event(nil), events[:open]...)
	return append(out, media...)
}

func tokenizeLabelEnd(self *tc, e *effects, ok, nok state) state {
	var labelStart *token
	defined := false
	for len(self.labelStarts) > 0 && self.labelStarts[len(self.labelStarts)-1].balanced {
		self.labelStarts = self.labelStarts[:len(self.labelStarts)-1]
	}
	if len(self.labelStarts) > 0 {
		labelStart = self.labelStarts[len(self.labelStarts)-1]
	}
	var after, referenceNotFull, labelEndOk, labelEndNok state
	after = func(code int) state {
		if code == '(' {
			alt := labelEndNok
			if defined {
				alt = labelEndOk
			}
			return e.attempt(resourceC, labelEndOk, alt)(code)
		}
		if code == '[' {
			alt := labelEndNok
			if defined {
				alt = referenceNotFull
			}
			return e.attempt(referenceFullC, labelEndOk, alt)(code)
		}
		if defined {
			return labelEndOk(code)
		}
		return labelEndNok(code)
	}
	referenceNotFull = func(code int) state {
		return e.attempt(referenceCollapseC, labelEndOk, labelEndNok)(code)
	}
	labelEndOk = func(code int) state {
		if n := len(self.labelStarts); n > 0 {
			self.labelStarts = self.labelStarts[:n-1]
		}
		return ok(code)
	}
	labelEndNok = func(code int) state {
		labelStart.balanced = true
		return nok(code)
	}
	return func(code int) state {
		if labelStart == nil {
			return nok(code)
		}
		if labelStart.inactive {
			return labelEndNok(code)
		}
		id := normalizeIdentifier(self.sliceSerialize(&token{start: labelStart.end, end: self.now()}, false))
		defined = containsString(self.parser.defined, id)
		e.enter(tLabelEnd)
		e.enter(tLabelMarker)
		e.consume(code)
		e.exit(tLabelMarker)
		e.exit(tLabelEnd)
		return after
	}
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func tokenizeResource(c *tc, e *effects, ok, nok state) state {
	var resourceBefore, resourceOpen, resourceDestinationAfter, resourceBetween, resourceTitleAfter, resourceEnd state
	resourceBefore = func(code int) state {
		if markdownLineEndingOrSpace(code) {
			return factoryWhitespace(e, resourceOpen)(code)
		}
		return resourceOpen(code)
	}
	resourceOpen = func(code int) state {
		if code == ')' {
			return resourceEnd(code)
		}
		return factoryDestination(e, resourceDestinationAfter, nok, tResourceDestination, tResourceDestinationLiteral,
			tResourceDestinationLiteralMarker, tResourceDestinationRaw, tResourceDestinationString, 32)(code)
	}
	resourceDestinationAfter = func(code int) state {
		if markdownLineEndingOrSpace(code) {
			return factoryWhitespace(e, resourceBetween)(code)
		}
		return resourceEnd(code)
	}
	resourceBetween = func(code int) state {
		if code == '"' || code == '\'' || code == '(' {
			return factoryTitle(e, resourceTitleAfter, nok, tResourceTitle, tResourceTitleMarker, tResourceTitleString)(code)
		}
		return resourceEnd(code)
	}
	resourceTitleAfter = func(code int) state {
		if markdownLineEndingOrSpace(code) {
			return factoryWhitespace(e, resourceEnd)(code)
		}
		return resourceEnd(code)
	}
	resourceEnd = func(code int) state {
		if code == ')' {
			e.enter(tResourceMarker)
			e.consume(code)
			e.exit(tResourceMarker)
			e.exit(tResource)
			return ok
		}
		return nok(code)
	}
	return func(code int) state {
		e.enter(tResource)
		e.enter(tResourceMarker)
		e.consume(code)
		e.exit(tResourceMarker)
		return resourceBefore
	}
}

func tokenizeReferenceFull(self *tc, e *effects, ok, nok state) state {
	referenceFullAfter := func(code int) state {
		s := self.sliceSerialize(self.events[len(self.events)-1].tok, false)
		if containsString(self.parser.defined, normalizeIdentifier(s[1:len(s)-1])) {
			return ok(code)
		}
		return nok(code)
	}
	return func(code int) state {
		return factoryLabel(self, e, referenceFullAfter, nok, tReference, tReferenceMarker, tReferenceString)(code)
	}
}

func tokenizeReferenceCollapsed(c *tc, e *effects, ok, nok state) state {
	open := func(code int) state {
		if code == ']' {
			e.enter(tReferenceMarker)
			e.consume(code)
			e.exit(tReferenceMarker)
			e.exit(tReference)
			return ok
		}
		return nok(code)
	}
	return func(code int) state {
		e.enter(tReference)
		e.enter(tReferenceMarker)
		e.consume(code)
		e.exit(tReferenceMarker)
		return open
	}
}

func hiddenFootnoteSupport(p *parser) bool { return false }

func tokenizeLabelStartImage(self *tc, e *effects, ok, nok state) state {
	var labelImage *token
	after := func(code int) state {
		if code == '^' && hiddenFootnoteSupport(self.parser) {
			return nok(code)
		}
		self.labelStarts = append(self.labelStarts, labelImage)
		return ok(code)
	}
	open := func(code int) state {
		if code == '[' {
			e.enter(tLabelMarker)
			e.consume(code)
			e.exit(tLabelMarker)
			labelImage = e.exit(tLabelImage)
			return after
		}
		return nok(code)
	}
	return func(code int) state {
		e.enter(tLabelImage)
		e.enter(tLabelImageMarker)
		e.consume(code)
		e.exit(tLabelImageMarker)
		return open
	}
}

func tokenizeLabelStartLink(self *tc, e *effects, ok, nok state) state {
	var labelLink *token
	after := func(code int) state {
		if code == '^' && hiddenFootnoteSupport(self.parser) {
			return nok(code)
		}
		self.labelStarts = append(self.labelStarts, labelLink)
		return ok(code)
	}
	return func(code int) state {
		e.enter(tLabelLink)
		e.enter(tLabelMarker)
		e.consume(code)
		e.exit(tLabelMarker)
		labelLink = e.exit(tLabelLink)
		return after
	}
}
