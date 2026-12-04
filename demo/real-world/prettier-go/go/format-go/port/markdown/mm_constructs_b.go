// Port of micromark-core-commonmark 2.0.4 lib/{content,definition,list,setext-underline,
// html-flow}.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark is MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-micromark).
package markdown

import "strings"

var (
	contentConstruct      = &construct{}
	contentContinuation   = &construct{partial: true}
	definitionC           = &construct{name: "definition"}
	titleBeforeC          = &construct{partial: true}
	listC                 = &construct{name: "list"}
	listItemPrefixWSC     = &construct{partial: true}
	listIndentC           = &construct{partial: true}
	setextUnderlineC      = &construct{name: "setextUnderline"}
	htmlFlowC             = &construct{name: "htmlFlow", concrete: true}
	htmlFlowBlankLineBefo = &construct{partial: true}
)

func init() {
	contentConstruct.tokenize = tokenizeContent
	contentConstruct.resolve = func(events []event, c *tc) []event {
		events, _ = subtokenize(events)
		return events
	}
	contentContinuation.tokenize = tokenizeContentContinuation
	definitionC.tokenize = tokenizeDefinition
	titleBeforeC.tokenize = tokenizeTitleBefore
	listC.tokenize = tokenizeListStart
	listC.continuation = &construct{tokenize: tokenizeListContinuation}
	listC.exit = func(c *tc, e *effects) { e.exit(c.containerState.typ) }
	listItemPrefixWSC.tokenize = tokenizeListItemPrefixWhitespace
	listIndentC.tokenize = tokenizeListIndent
	setextUnderlineC.tokenize = tokenizeSetextUnderline
	setextUnderlineC.resolveTo = resolveToSetextUnderline
	htmlFlowC.tokenize = tokenizeHtmlFlow
	htmlFlowC.resolveTo = resolveToHtmlFlow
	htmlFlowBlankLineBefo.tokenize = func(c *tc, e *effects, ok, nok state) state {
		return func(code int) state {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return e.attempt(blankLine, ok, nok)
		}
	}
}

func tokenizeContent(c *tc, e *effects, ok, nok state) state {
	var previous *token
	var chunkInside, contentEnd, contentContinue state
	chunkInside = func(code int) state {
		if code == codeEOF {
			return contentEnd(code)
		}
		if markdownLineEnding(code) {
			return e.check(contentContinuation, contentContinue, contentEnd)(code)
		}
		e.consume(code)
		return chunkInside
	}
	contentEnd = func(code int) state {
		e.exit(tChunkContent)
		e.exit(tContent)
		return ok(code)
	}
	contentContinue = func(code int) state {
		e.consume(code)
		e.exit(tChunkContent)
		n := &token{typ: tChunkContent, contentType: "content", previous: previous}
		previous.next = e.enterTok(n)
		previous = previous.next
		return chunkInside
	}
	return func(code int) state {
		e.enter(tContent)
		previous = e.enter(tChunkContent)
		previous.contentType = "content"
		return chunkInside(code)
	}
}

func tokenizeContentContinuation(self *tc, e *effects, ok, nok state) state {
	prefixed := func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return nok(code)
		}
		if n := len(self.events); !self.parser.disabled("codeIndented") && n > 0 && self.events[n-1].tok.typ == tLinePrefix &&
			utf16Len(self.events[n-1].ctx.sliceSerialize(self.events[n-1].tok, true)) >= 4 {
			return ok(code)
		}
		return e.interrupt(self.parser.constructs.flow, nok, ok)(code)
	}
	return func(code int) state {
		e.exit(tChunkContent)
		e.enter(tLineEnding)
		e.consume(code)
		e.exit(tLineEnding)
		return factorySpace(e, prefixed, tLinePrefix, 0)
	}
}

func tokenizeDefinition(self *tc, e *effects, ok, nok state) state {
	var identifier string
	var labelAfter, markerAfter, destinationBefore, destinationAfter, after, afterWhitespace state
	labelAfter = func(code int) state {
		s := self.sliceSerialize(self.events[len(self.events)-1].tok, false)
		identifier = normalizeIdentifier(s[1 : len(s)-1])
		if code == ':' {
			e.enter(tDefinitionMarker)
			e.consume(code)
			e.exit(tDefinitionMarker)
			return markerAfter
		}
		return nok(code)
	}
	markerAfter = func(code int) state {
		if markdownLineEndingOrSpace(code) {
			return factoryWhitespace(e, destinationBefore)(code)
		}
		return destinationBefore(code)
	}
	destinationBefore = func(code int) state {
		return factoryDestination(e, destinationAfter, nok, tDefinitionDestination, tDefinitionDestinationLiteral,
			tDefinitionDestinationLiteralMarker, tDefinitionDestinationRaw, tDefinitionDestinationString, 0)(code)
	}
	destinationAfter = func(code int) state {
		return e.attempt(titleBeforeC, after, after)(code)
	}
	after = func(code int) state {
		if markdownSpace(code) {
			return factorySpace(e, afterWhitespace, tWhitespace, 0)(code)
		}
		return afterWhitespace(code)
	}
	afterWhitespace = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tDefinition)
			self.parser.defined = append(self.parser.defined, identifier)
			return ok(code)
		}
		return nok(code)
	}
	return func(code int) state {
		e.enter(tDefinition)
		return factoryLabel(self, e, labelAfter, nok, tDefinitionLabel, tDefinitionLabelMarker, tDefinitionLabelString)(code)
	}
}

func tokenizeTitleBefore(c *tc, e *effects, ok, nok state) state {
	var beforeMarker, titleAfter, titleAfterOptionalWhitespace state
	beforeMarker = func(code int) state {
		return factoryTitle(e, titleAfter, nok, tDefinitionTitle, tDefinitionTitleMarker, tDefinitionTitleString)(code)
	}
	titleAfter = func(code int) state {
		if markdownSpace(code) {
			return factorySpace(e, titleAfterOptionalWhitespace, tWhitespace, 0)(code)
		}
		return titleAfterOptionalWhitespace(code)
	}
	titleAfterOptionalWhitespace = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return ok(code)
		}
		return nok(code)
	}
	return func(code int) state {
		if markdownLineEndingOrSpace(code) {
			return factoryWhitespace(e, beforeMarker)(code)
		}
		return nok(code)
	}
}

func tailIs(self *tc, typ string) (event, bool) {
	if n := len(self.events); n > 0 && self.events[n-1].tok.typ == typ {
		return self.events[n-1], true
	}
	return event{}, false
}

func tokenizeListStart(self *tc, e *effects, ok, nok state) state {
	initialSize := 0
	if tail, ok := tailIs(self, tLinePrefix); ok {
		initialSize = utf16Len(tail.ctx.sliceSerialize(tail.tok, true))
	}
	size := 0
	var inside, atMarker, onBlank, otherPrefix, endOfPrefix state
	inside = func(code int) state {
		if asciiDigit(code) {
			size++
			if size < 10 {
				e.consume(code)
				return inside
			}
		}
		cs := self.containerState
		markerOK := false
		if cs.marker != 0 {
			markerOK = code == cs.marker
		} else {
			markerOK = code == ')' || code == '.'
		}
		if (!self.interrupt() || size < 2) && markerOK {
			e.exit(tListItemValue)
			return atMarker(code)
		}
		return nok(code)
	}
	atMarker = func(code int) state {
		e.enter(tListItemMarker)
		e.consume(code)
		e.exit(tListItemMarker)
		if self.containerState.marker == 0 {
			self.containerState.marker = code
		}
		var onB state = onBlank
		if self.interrupt() {
			onB = nok
		}
		return e.check(blankLine, onB, e.attempt(listItemPrefixWSC, endOfPrefix, otherPrefix))
	}
	onBlank = func(code int) state {
		self.containerState.initialBlankLine = true
		initialSize++
		return endOfPrefix(code)
	}
	otherPrefix = func(code int) state {
		if markdownSpace(code) {
			e.enter(tListItemPrefixWhitespace)
			e.consume(code)
			e.exit(tListItemPrefixWhitespace)
			return endOfPrefix
		}
		return nok(code)
	}
	endOfPrefix = func(code int) state {
		self.containerState.size = initialSize + utf16Len(self.sliceSerialize(e.exit(tListItemPrefix), true))
		return ok(code)
	}
	return func(code int) state {
		cs := self.containerState
		kind := cs.typ
		if kind == "" {
			if code == '*' || code == '+' || code == '-' {
				kind = tListUnordered
			} else {
				kind = tListOrdered
			}
		}
		var cond bool
		if kind == tListUnordered {
			cond = cs.marker == 0 || code == cs.marker
		} else {
			cond = asciiDigit(code)
		}
		if cond {
			if cs.typ == "" {
				cs.typ = kind
				e.enter(kind).container = true
			}
			if kind == tListUnordered {
				e.enter(tListItemPrefix)
				if code == '*' || code == '-' {
					return e.check(thematicBreakC, nok, atMarker)(code)
				}
				return atMarker(code)
			}
			if !self.interrupt() || code == '1' {
				e.enter(tListItemPrefix)
				e.enter(tListItemValue)
				return inside(code)
			}
		}
		return nok(code)
	}
}

func tokenizeListContinuation(self *tc, e *effects, ok, nok state) state {
	self.containerState.closeFlow = false
	var notInCurrentItem state
	onBlank := func(code int) state {
		cs := self.containerState
		cs.furtherBlankLines = cs.furtherBlankLines || cs.initialBlankLine
		return factorySpace(e, ok, tListItemIndent, cs.size+1)(code)
	}
	notBlank := func(code int) state {
		cs := self.containerState
		if cs.furtherBlankLines || !markdownSpace(code) {
			cs.furtherBlankLines = false
			cs.initialBlankLine = false
			return notInCurrentItem(code)
		}
		cs.furtherBlankLines = false
		cs.initialBlankLine = false
		return e.attempt(listIndentC, ok, notInCurrentItem)(code)
	}
	notInCurrentItem = func(code int) state {
		self.containerState.closeFlow = true
		self.setInterrupt(false)
		max := 4
		if self.parser.disabled("codeIndented") {
			max = 0
		}
		return factorySpace(e, e.attempt(listC, ok, nok), tLinePrefix, max)(code)
	}
	return e.check(blankLine, onBlank, notBlank)
}

func tokenizeListIndent(self *tc, e *effects, ok, nok state) state {
	afterPrefix := func(code int) state {
		if tail, has := tailIs(self, tListItemIndent); has && utf16Len(tail.ctx.sliceSerialize(tail.tok, true)) == self.containerState.size {
			return ok(code)
		}
		return nok(code)
	}
	return factorySpace(e, afterPrefix, tListItemIndent, self.containerState.size+1)
}

func tokenizeListItemPrefixWhitespace(self *tc, e *effects, ok, nok state) state {
	afterPrefix := func(code int) state {
		if _, has := tailIs(self, tListItemPrefixWhitespace); !markdownSpace(code) && has {
			return ok(code)
		}
		return nok(code)
	}
	max := 5
	if self.parser.disabled("codeIndented") {
		max = 0
	}
	return factorySpace(e, afterPrefix, tListItemPrefixWhitespace, max)
}

func resolveToSetextUnderline(events []event, c *tc) []event {
	em := newEditMap()
	content, text, definition := -1, -1, 0
	for index := len(events) - 1; index >= 0; index-- {
		if events[index].enter {
			if events[index].tok.typ == tContent {
				content = index
				break
			}
			if events[index].tok.typ == tParagraph {
				text = index
			}
		} else {
			if events[index].tok.typ == tContent {
				em.add(index, 1, nil)
			}
			if definition == 0 && events[index].tok.typ == tDefinition {
				definition = index
			}
		}
	}
	if text < 0 || content < 0 {
		panic(errParse("setext: expected text"))
	}
	heading := &token{typ: tSetextHeading, start: events[content].tok.start, end: events[len(events)-1].tok.end}
	events[text].tok.typ = tSetextHeadingText
	if definition != 0 {
		em.add(text, 0, []event{ev(true, heading, c)})
		em.add(definition+1, 0, []event{ev(false, events[content].tok, c)})
		events[content].tok.end = events[definition].tok.end
	} else {
		events[content].tok = heading
	}
	em.add(len(events), 0, []event{ev(false, heading, c)})
	return em.consume(events)
}

func tokenizeSetextUnderline(self *tc, e *effects, ok, nok state) state {
	var marker int
	var inside, after state
	inside = func(code int) state {
		if code == marker {
			e.consume(code)
			return inside
		}
		e.exit(tSetextHeadingLineSequence)
		if markdownSpace(code) {
			return factorySpace(e, after, tLineSuffix, 0)(code)
		}
		return after(code)
	}
	after = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tSetextHeadingLine)
			return ok(code)
		}
		return nok(code)
	}
	return func(code int) state {
		paragraph := false
		for index := len(self.events) - 1; index >= 0; index-- {
			t := self.events[index].tok.typ
			if t != tLineEnding && t != tLinePrefix && t != tContent {
				paragraph = t == tParagraph
				break
			}
		}
		if !self.parser.lazy[self.now().line] && (self.interrupt() || paragraph) {
			e.enter(tSetextHeadingLine)
			marker = code
			e.enter(tSetextHeadingLineSequence)
			return inside(code)
		}
		return nok(code)
	}
}

func resolveToHtmlFlow(events []event, c *tc) []event {
	index := len(events) - 1
	for ; index >= 0; index-- {
		if events[index].enter && events[index].tok.typ == tHtmlFlow {
			break
		}
	}
	if index > 1 && events[index-2].tok.typ == tLinePrefix {
		events[index].tok.start = events[index-2].tok.start
		events[index+1].tok.start = events[index-2].tok.start
		events = spliceEvents(events, index-2, 2, nil)
	}
	return events
}

const (
	htmlRaw         = 1
	htmlComment     = 2
	htmlInstruction = 3
	htmlDeclaration = 4
	htmlCdata       = 5
	htmlBasic       = 6
	htmlComplete    = 7
)

func tokenizeHtmlFlow(self *tc, e *effects, ok, nok state) state {
	var marker int
	closingTag := false
	var buffer string
	index := 0
	markerB := codeEOF
	var open, declarationOpen, commentOpenInside, cdataOpenInside, tagCloseStart, tagName, basicSelfClosing,
		completeClosingTagAfter, completeAttributeNameBefore, completeAttributeName, completeAttributeNameAfter,
		completeAttributeValueBefore, completeAttributeValueQuoted, completeAttributeValueUnquoted,
		completeAttributeValueQuotedAfter, completeEnd, completeAfter, continuation, continuationStart,
		continuationStartNonLazy, continuationBefore, continuationCommentInside, continuationRawTagOpen,
		continuationRawEndTag, continuationCdataInside, continuationDeclarationInside, continuationClose,
		continuationAfter state

	okOr := func(s state) state {
		if self.interrupt() {
			return ok
		}
		return s
	}

	open = func(code int) state {
		if code == '!' {
			e.consume(code)
			return declarationOpen
		}
		if code == '/' {
			e.consume(code)
			closingTag = true
			return tagCloseStart
		}
		if code == '?' {
			e.consume(code)
			marker = htmlInstruction
			return okOr(continuationDeclarationInside)
		}
		if asciiAlpha(code) {
			e.consume(code)
			buffer = string(rune(code))
			return tagName
		}
		return nok(code)
	}
	declarationOpen = func(code int) state {
		if code == '-' {
			e.consume(code)
			marker = htmlComment
			return commentOpenInside
		}
		if code == '[' {
			e.consume(code)
			marker = htmlCdata
			index = 0
			return cdataOpenInside
		}
		if asciiAlpha(code) {
			e.consume(code)
			marker = htmlDeclaration
			return okOr(continuationDeclarationInside)
		}
		return nok(code)
	}
	commentOpenInside = func(code int) state {
		if code == '-' {
			e.consume(code)
			return okOr(continuationDeclarationInside)
		}
		return nok(code)
	}
	cdataOpenInside = func(code int) state {
		const value = "CDATA["
		i := index
		index++
		if i < len(value) && code == int(value[i]) {
			e.consume(code)
			if index == len(value) {
				return okOr(continuation)
			}
			return cdataOpenInside
		}
		return nok(code)
	}
	tagCloseStart = func(code int) state {
		if asciiAlpha(code) {
			e.consume(code)
			buffer = string(rune(code))
			return tagName
		}
		return nok(code)
	}
	tagName = func(code int) state {
		if code == codeEOF || code == '/' || code == '>' || markdownLineEndingOrSpace(code) {
			slash := code == '/'
			name := strings.ToLower(buffer)
			if !slash && !closingTag && htmlRawNames[name] {
				marker = htmlRaw
				if self.interrupt() {
					return ok(code)
				}
				return continuation(code)
			}
			if htmlBlockNames[name] {
				marker = htmlBasic
				if slash {
					e.consume(code)
					return basicSelfClosing
				}
				if self.interrupt() {
					return ok(code)
				}
				return continuation(code)
			}
			marker = htmlComplete
			if self.interrupt() && !self.parser.lazy[self.now().line] {
				return nok(code)
			}
			if closingTag {
				return completeClosingTagAfter(code)
			}
			return completeAttributeNameBefore(code)
		}
		if code == '-' || asciiAlphanumeric(code) {
			e.consume(code)
			buffer += string(rune(code))
			return tagName
		}
		return nok(code)
	}
	basicSelfClosing = func(code int) state {
		if code == '>' {
			e.consume(code)
			return okOr(continuation)
		}
		return nok(code)
	}
	completeClosingTagAfter = func(code int) state {
		if markdownSpace(code) {
			e.consume(code)
			return completeClosingTagAfter
		}
		return completeEnd(code)
	}
	completeAttributeNameBefore = func(code int) state {
		if code == '/' {
			e.consume(code)
			return completeEnd
		}
		if code == ':' || code == '_' || asciiAlpha(code) {
			e.consume(code)
			return completeAttributeName
		}
		if markdownSpace(code) {
			e.consume(code)
			return completeAttributeNameBefore
		}
		return completeEnd(code)
	}
	completeAttributeName = func(code int) state {
		if code == '-' || code == '.' || code == ':' || code == '_' || asciiAlphanumeric(code) {
			e.consume(code)
			return completeAttributeName
		}
		return completeAttributeNameAfter(code)
	}
	completeAttributeNameAfter = func(code int) state {
		if code == '=' {
			e.consume(code)
			return completeAttributeValueBefore
		}
		if markdownSpace(code) {
			e.consume(code)
			return completeAttributeNameAfter
		}
		return completeAttributeNameBefore(code)
	}
	completeAttributeValueBefore = func(code int) state {
		if code == codeEOF || code == '<' || code == '=' || code == '>' || code == '`' {
			return nok(code)
		}
		if code == '"' || code == '\'' {
			e.consume(code)
			markerB = code
			return completeAttributeValueQuoted
		}
		if markdownSpace(code) {
			e.consume(code)
			return completeAttributeValueBefore
		}
		return completeAttributeValueUnquoted(code)
	}
	completeAttributeValueQuoted = func(code int) state {
		if code == markerB {
			e.consume(code)
			markerB = codeEOF
			return completeAttributeValueQuotedAfter
		}
		if code == codeEOF || markdownLineEnding(code) {
			return nok(code)
		}
		e.consume(code)
		return completeAttributeValueQuoted
	}
	completeAttributeValueUnquoted = func(code int) state {
		if code == codeEOF || code == '"' || code == '\'' || code == '/' || code == '<' || code == '=' || code == '>' || code == '`' || markdownLineEndingOrSpace(code) {
			return completeAttributeNameAfter(code)
		}
		e.consume(code)
		return completeAttributeValueUnquoted
	}
	completeAttributeValueQuotedAfter = func(code int) state {
		if code == '/' || code == '>' || markdownSpace(code) {
			return completeAttributeNameBefore(code)
		}
		return nok(code)
	}
	completeEnd = func(code int) state {
		if code == '>' {
			e.consume(code)
			return completeAfter
		}
		return nok(code)
	}
	completeAfter = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return continuation(code)
		}
		if markdownSpace(code) {
			e.consume(code)
			return completeAfter
		}
		return nok(code)
	}
	continuation = func(code int) state {
		if code == '-' && marker == htmlComment {
			e.consume(code)
			return continuationCommentInside
		}
		if code == '<' && marker == htmlRaw {
			e.consume(code)
			return continuationRawTagOpen
		}
		if code == '>' && marker == htmlDeclaration {
			e.consume(code)
			return continuationClose
		}
		if code == '?' && marker == htmlInstruction {
			e.consume(code)
			return continuationDeclarationInside
		}
		if code == ']' && marker == htmlCdata {
			e.consume(code)
			return continuationCdataInside
		}
		if markdownLineEnding(code) && (marker == htmlBasic || marker == htmlComplete) {
			e.exit(tHtmlFlowData)
			return e.check(htmlFlowBlankLineBefo, continuationAfter, continuationStart)(code)
		}
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tHtmlFlowData)
			return continuationStart(code)
		}
		e.consume(code)
		return continuation
	}
	continuationStart = func(code int) state {
		return e.check(nonLazyContinuation, continuationStartNonLazy, continuationAfter)(code)
	}
	continuationStartNonLazy = func(code int) state {
		e.enter(tLineEnding)
		e.consume(code)
		e.exit(tLineEnding)
		return continuationBefore
	}
	continuationBefore = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return continuationStart(code)
		}
		e.enter(tHtmlFlowData)
		return continuation(code)
	}
	continuationCommentInside = func(code int) state {
		if code == '-' {
			e.consume(code)
			return continuationDeclarationInside
		}
		return continuation(code)
	}
	continuationRawTagOpen = func(code int) state {
		if code == '/' {
			e.consume(code)
			buffer = ""
			return continuationRawEndTag
		}
		return continuation(code)
	}
	continuationRawEndTag = func(code int) state {
		if code == '>' {
			if htmlRawNames[strings.ToLower(buffer)] {
				e.consume(code)
				return continuationClose
			}
			return continuation(code)
		}
		if asciiAlpha(code) && len(buffer) < 8 {
			e.consume(code)
			buffer += string(rune(code))
			return continuationRawEndTag
		}
		return continuation(code)
	}
	continuationCdataInside = func(code int) state {
		if code == ']' {
			e.consume(code)
			return continuationDeclarationInside
		}
		return continuation(code)
	}
	continuationDeclarationInside = func(code int) state {
		if code == '>' {
			e.consume(code)
			return continuationClose
		}
		if code == '-' && marker == htmlComment {
			e.consume(code)
			return continuationDeclarationInside
		}
		return continuation(code)
	}
	continuationClose = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tHtmlFlowData)
			return continuationAfter(code)
		}
		e.consume(code)
		return continuationClose
	}
	continuationAfter = func(code int) state {
		e.exit(tHtmlFlow)
		return ok(code)
	}
	return func(code int) state {
		e.enter(tHtmlFlow)
		e.enter(tHtmlFlowData)
		e.consume(code)
		return open
	}
}
