// Port of micromark-extension-math 3.1.0 (lib/syntax.js, lib/math-flow.js, lib/math-text.js;
// singleDollarTextMath: false), @braindb/micromark-extension-wiki-link 0.1.0 (dist/syntax.js,
// without alias) and Prettier 3.10.1
// src/language-markdown/parse/micromark/micromark-extension-liquid.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark-extension-math is MIT licensed, Copyright (c) Titus Wormer
// <tituswormer@gmail.com> (LICENSE-micromark-extension-math).
// @braindb/micromark-extension-wiki-link is MIT licensed (LICENSE-braindb-wiki-link).
package markdown

var (
	mathFlowC    = &construct{name: "mathFlow", concrete: true}
	mathNonLazyC = &construct{partial: true}
	mathTextC    = &construct{name: "mathText"}
	wikiLinkC    = &construct{}
	liquidFlowC  = &construct{name: "liquidFlow"}
	liquidTextC  = &construct{name: "liquidText"}
)

func init() {
	mathFlowC.tokenize = tokenizeMathFenced
	mathNonLazyC.tokenize = func(self *tc, e *effects, ok, nok state) state {
		lineStart := func(code int) state {
			if self.parser.lazy[self.now().line] {
				return nok(code)
			}
			return ok(code)
		}
		return func(code int) state {
			if code == codeEOF {
				return ok(code)
			}
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return lineStart
		}
	}
	mathTextC.tokenize = tokenizeMathText
	mathTextC.resolve = resolveMathText
	mathTextC.previous = func(c *tc, code int) bool {
		return code != '$' || c.events[len(c.events)-1].tok.typ == tCharacterEscape
	}
	wikiLinkC.tokenize = tokenizeWikiLink
	liquidFlowC.tokenize = func(c *tc, e *effects, ok, nok state) state { return tokenizeLiquid(c, e, ok, nok, true) }
	liquidTextC.tokenize = func(c *tc, e *effects, ok, nok state) state { return tokenizeLiquid(c, e, ok, nok, false) }
}

func tokenizeMathFenced(self *tc, e *effects, ok, nok state) state {
	initialSize := 0
	if tail, has := tailIs(self, tLinePrefix); has {
		initialSize = utf16Len(tail.ctx.sliceSerialize(tail.tok, true))
	}
	sizeOpen := 0
	var sequenceOpen, metaBefore, meta, metaAfter, beforeNonLazyContinuation, contentStart, beforeContentChunk, contentChunk, after state
	closingFence := &construct{partial: true}
	closingFence.tokenize = func(_ *tc, e *effects, ok, nok state) state {
		size := 0
		var sequenceClose, afterSequenceClose state
		beforeSequenceClose := func(code int) state {
			e.enter("mathFlowFence")
			e.enter("mathFlowFenceSequence")
			return sequenceClose(code)
		}
		sequenceClose = func(code int) state {
			if code == '$' {
				size++
				e.consume(code)
				return sequenceClose
			}
			if size < sizeOpen {
				return nok(code)
			}
			e.exit("mathFlowFenceSequence")
			return factorySpace(e, afterSequenceClose, tWhitespace, 0)(code)
		}
		afterSequenceClose = func(code int) state {
			if code == codeEOF || markdownLineEnding(code) {
				e.exit("mathFlowFence")
				return ok(code)
			}
			return nok(code)
		}
		max := 4
		if self.parser.disabled("codeIndented") {
			max = 0
		}
		return factorySpace(e, beforeSequenceClose, tLinePrefix, max)
	}
	sequenceOpen = func(code int) state {
		if code == '$' {
			e.consume(code)
			sizeOpen++
			return sequenceOpen
		}
		if sizeOpen < 2 {
			return nok(code)
		}
		e.exit("mathFlowFenceSequence")
		return factorySpace(e, metaBefore, tWhitespace, 0)(code)
	}
	metaBefore = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return metaAfter(code)
		}
		e.enter("mathFlowFenceMeta")
		e.enter(tChunkString).contentType = "string"
		return meta(code)
	}
	meta = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit(tChunkString)
			e.exit("mathFlowFenceMeta")
			return metaAfter(code)
		}
		if code == '$' {
			return nok(code)
		}
		e.consume(code)
		return meta
	}
	metaAfter = func(code int) state {
		e.exit("mathFlowFence")
		if self.interrupt() {
			return ok(code)
		}
		return e.attempt(mathNonLazyC, beforeNonLazyContinuation, after)(code)
	}
	beforeNonLazyContinuation = func(code int) state {
		return e.attempt(closingFence, after, contentStart)(code)
	}
	contentStart = func(code int) state {
		if initialSize != 0 {
			return factorySpace(e, beforeContentChunk, tLinePrefix, initialSize+1)(code)
		}
		return beforeContentChunk(code)
	}
	beforeContentChunk = func(code int) state {
		if code == codeEOF {
			return after(code)
		}
		if markdownLineEnding(code) {
			return e.attempt(mathNonLazyC, beforeNonLazyContinuation, after)(code)
		}
		e.enter("mathFlowValue")
		return contentChunk(code)
	}
	contentChunk = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			e.exit("mathFlowValue")
			return beforeContentChunk(code)
		}
		e.consume(code)
		return contentChunk
	}
	after = func(code int) state {
		e.exit("mathFlow")
		return ok(code)
	}
	return func(code int) state {
		e.enter("mathFlow")
		e.enter("mathFlowFence")
		e.enter("mathFlowFenceSequence")
		return sequenceOpen(code)
	}
}

func tokenizeMathText(self *tc, e *effects, ok, nok state) state {
	sizeOpen := 0
	size := 0
	var tok *token
	var sequenceOpen, between, data, sequenceClose state
	sequenceOpen = func(code int) state {
		if code == '$' {
			e.consume(code)
			sizeOpen++
			return sequenceOpen
		}
		if sizeOpen < 2 {
			return nok(code)
		}
		e.exit("mathTextSequence")
		return between(code)
	}
	between = func(code int) state {
		if code == codeEOF {
			return nok(code)
		}
		if code == '$' {
			tok = e.enter("mathTextSequence")
			size = 0
			return sequenceClose(code)
		}
		if code == ' ' {
			e.enter("space")
			e.consume(code)
			e.exit("space")
			return between
		}
		if markdownLineEnding(code) {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return between
		}
		e.enter("mathTextData")
		return data(code)
	}
	data = func(code int) state {
		if code == codeEOF || code == ' ' || code == '$' || markdownLineEnding(code) {
			e.exit("mathTextData")
			return between(code)
		}
		e.consume(code)
		return data
	}
	sequenceClose = func(code int) state {
		if code == '$' {
			e.consume(code)
			size++
			return sequenceClose
		}
		if size == sizeOpen {
			e.exit("mathTextSequence")
			e.exit("mathText")
			return ok(code)
		}
		tok.typ = "mathTextData"
		return data(code)
	}
	return func(code int) state {
		e.enter("mathText")
		e.enter("mathTextSequence")
		return sequenceOpen(code)
	}
}

func resolveMathText(events []event, c *tc) []event {
	tailExitIndex := len(events) - 4
	headEnterIndex := 3
	isLE := func(i int) bool { return events[i].tok.typ == tLineEnding || events[i].tok.typ == "space" }
	if isLE(headEnterIndex) && isLE(tailExitIndex) {
		for index := headEnterIndex + 1; index < tailExitIndex; index++ {
			if events[index].tok.typ == "mathTextData" {
				events[tailExitIndex].tok.typ = "mathTextPadding"
				events[headEnterIndex].tok.typ = "mathTextPadding"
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
			events[enter].tok.typ = "mathTextData"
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

func tokenizeWikiLink(c *tc, e *effects, ok, nok state) state {
	data := false
	startCursor, endCursor := 0, 0
	const startMarker, endMarker = "[[", "]]"
	var consumeStart, consumeData, consumeTarget, consumeEnd state
	consumeStart = func(code int) state {
		if startCursor == len(startMarker) {
			e.exit("wikiLinkMarker")
			return consumeData(code)
		}
		if code != int(startMarker[startCursor]) {
			return nok(code)
		}
		e.consume(code)
		startCursor++
		return consumeStart
	}
	consumeData = func(code int) state {
		if markdownLineEnding(code) || code == codeEOF {
			return nok(code)
		}
		e.enter("wikiLinkData")
		e.enter("wikiLinkTarget")
		return consumeTarget(code)
	}
	consumeTarget = func(code int) state {
		if code == int(endMarker[endCursor]) {
			if !data {
				return nok(code)
			}
			e.exit("wikiLinkTarget")
			e.exit("wikiLinkData")
			e.enter("wikiLinkMarker")
			return consumeEnd(code)
		}
		if markdownLineEnding(code) || code == codeEOF {
			return nok(code)
		}
		if !markdownLineEndingOrSpace(code) {
			data = true
		}
		e.consume(code)
		return consumeTarget
	}
	consumeEnd = func(code int) state {
		if endCursor == len(endMarker) {
			e.exit("wikiLinkMarker")
			e.exit("wikiLink")
			return ok(code)
		}
		if code != int(endMarker[endCursor]) {
			return nok(code)
		}
		e.consume(code)
		endCursor++
		return consumeEnd
	}
	return func(code int) state {
		if code != int(startMarker[startCursor]) {
			return nok(code)
		}
		e.enter("wikiLink")
		e.enter("wikiLinkMarker")
		return consumeStart(code)
	}
}

func tokenizeLiquid(self *tc, e *effects, ok, nok state, isFlow bool) state {
	var closingCode int
	var inside, afterLineEnding, mayClose, afterClose, afterWhitespace, after state
	inside = func(code int) state {
		switch {
		case code == closingCode:
			e.consume(code)
			return mayClose
		case code == codeEOF:
			return nok(code)
		}
		if markdownLineEnding(code) {
			e.exit(tData)
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			if isFlow {
				return afterLineEnding
			}
			e.enter(tData)
			return inside
		}
		e.consume(code)
		return inside
	}
	afterLineEnding = func(code int) state {
		if self.parser.lazy[self.now().line] {
			return nok(code)
		}
		if markdownLineEnding(code) {
			e.enter(tLineEnding)
			e.consume(code)
			e.exit(tLineEnding)
			return afterLineEnding
		}
		e.enter(tData)
		return inside(code)
	}
	mayClose = func(code int) state {
		if code == '}' {
			e.consume(code)
			e.exit(tData)
			e.exit("liquidNode")
			if isFlow {
				return afterClose
			}
			return ok
		}
		return inside
	}
	afterClose = func(code int) state {
		if markdownSpace(code) {
			e.enter(tWhitespace)
			e.consume(code)
			return afterWhitespace
		}
		return after(code)
	}
	afterWhitespace = func(code int) state {
		if markdownSpace(code) {
			e.consume(code)
			return afterWhitespace
		}
		e.exit(tWhitespace)
		return after(code)
	}
	after = func(code int) state {
		if code == codeEOF || markdownLineEnding(code) {
			return ok(code)
		}
		return nok(code)
	}
	return func(code int) state {
		e.enter("liquidNode")
		e.enter(tData)
		e.consume(code)
		return func(code int) state {
			switch code {
			case '%', '{':
				if code == '%' {
					closingCode = '%'
				} else {
					closingCode = '}'
				}
				e.consume(code)
				return inside
			}
			return nok(code)
		}
	}
}
