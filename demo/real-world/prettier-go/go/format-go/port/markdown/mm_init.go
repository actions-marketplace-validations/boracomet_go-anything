// Port of micromark 4.0.3 lib/initialize/{document,flow,content,text}.js and
// micromark-util-edit-map 1.0.0.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark is MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-micromark).
package markdown

import "sort"

// ---- edit map ----

type editChange struct {
	at, remove int
	add        []event
}

type editMap struct {
	index map[int]*editChange
	m     []*editChange
}

func newEditMap() *editMap { return &editMap{index: map[int]*editChange{}} }

func (em *editMap) add(at, remove int, add []event) { em.addImpl(at, remove, add, false) }

func (em *editMap) addImpl(at, remove int, add []event, before bool) {
	if remove == 0 && len(add) == 0 {
		return
	}
	if ex, ok := em.index[at]; ok {
		ex.remove += remove
		if before {
			ex.add = append(append([]event(nil), add...), ex.add...)
		} else {
			ex.add = append(ex.add, add...)
		}
		return
	}
	c := &editChange{at: at, remove: remove, add: append([]event(nil), add...)}
	em.m = append(em.m, c)
	em.index[at] = c
}

func (em *editMap) consume(events []event) []event {
	sort.SliceStable(em.m, func(i, j int) bool { return em.m[i].at < em.m[j].at })
	if len(em.m) == 0 {
		return events
	}
	var vecs [][]event
	for index := len(em.m) - 1; index >= 0; index-- {
		c := em.m[index]
		start := c.at + c.remove
		if start > len(events) {
			start = len(events)
		}
		vecs = append(vecs, append([]event(nil), events[start:]...), c.add)
		if c.at < len(events) {
			events = events[:c.at]
		}
	}
	vecs = append(vecs, append([]event(nil), events...))
	out := make([]event, 0, len(events))
	for i := len(vecs) - 1; i >= 0; i-- {
		out = append(out, vecs[i]...)
	}
	em.m = nil
	em.index = map[int]*editChange{}
	return out
}

// ---- document ----

var documentInitial = &construct{}
var containerConstruct = &construct{}

type stackItem struct {
	c  *construct
	st *containerState
}

func init() {
	documentInitial.tokenize = initializeDocument
	containerConstruct.tokenize = func(c *tc, e *effects, ok, nok state) state {
		max := 4
		if c.parser.disabled("codeIndented") {
			max = 0
		}
		return factorySpace(e, e.attempt(c.parser.constructs.document, ok, nok), tLinePrefix, max)
	}
	flowInitialConstruct.tokenize = initializeFlow
	contentInitialConstruct.tokenize = initializeContent
	stringInitialConstruct.tokenize = initializeTextFactory("string")
	stringInitialConstruct.resolveAll = &resolver{fn: createTextResolver(false)}
	textInitialConstruct.tokenize = initializeTextFactory("text")
	textInitialConstruct.resolveAll = &resolver{fn: createTextResolver(true)}
	textResolver.fn = createTextResolver(false)
}

func (p *parser) disabled(name string) bool {
	for _, d := range p.constructs.disable {
		if d == name {
			return true
		}
	}
	return false
}

func initializeDocument(self *tc, e *effects, _, _ state) state {
	var stack []stackItem
	continued := 0
	var childFlow *tokenizer
	var childToken *token
	var lineStartOffset int

	var start, documentContinue, checkNewContainers, thereIsANewContainer, thereIsNoNewContainer,
		documentContinued, containerContinue, flowStart, flowContinue state

	exitContainers := func(size int) {
		for index := len(stack) - 1; index >= size; index-- {
			entry := stack[index]
			self.containerState = entry.st
			entry.c.exit(self, e)
		}
		stack = stack[:size]
	}

	closeFlow := func() {
		childFlow.write([]chunk{{code: codeEOF}})
		childToken = nil
		childFlow = nil
		self.containerState.closeFlow = false
	}

	moveExits := func(indexBeforeFlow int, p point) {
		indexBeforeExits := len(self.events)
		exitContainers(continued)
		index := indexBeforeExits
		for index < len(self.events) {
			self.events[index].tok.end = p
			index++
		}
		em := newEditMap()
		em.add(indexBeforeFlow+1, 0, append([]event(nil), self.events[indexBeforeExits:]...))
		em.add(indexBeforeExits, index-indexBeforeExits, nil)
		self.events = em.consume(self.events)
	}

	writeToChild := func(tok *token, endOfFile bool) {
		stream := self.sliceStream(tok)
		if endOfFile {
			stream = append(stream, chunk{code: codeEOF})
		}
		tok.previous = childToken
		if childToken != nil {
			childToken.next = tok
		}
		childToken = tok
		childFlow.defineSkip(tok.start)
		childFlow.write(stream)

		if self.parser.lazy[tok.start.line] {
			for index := len(childFlow.events) - 1; index >= 0; index-- {
				t := childFlow.events[index].tok
				if t.start.offset < lineStartOffset && (!t.hasEnd() || t.end.offset > lineStartOffset) {
					return
				}
			}
			indexBeforeExits := len(self.events)
			indexBeforeFlow := indexBeforeExits
			seen := false
			var p point
			found := false
			for indexBeforeFlow > 0 {
				indexBeforeFlow--
				if !self.events[indexBeforeFlow].enter && self.events[indexBeforeFlow].tok.typ == tChunkFlow {
					if seen {
						p = self.events[indexBeforeFlow].tok.end
						found = true
						break
					}
					seen = true
				}
			}
			if !found {
				panic(errParse("could not find previous flow chunk"))
			}
			moveExits(indexBeforeFlow, p)
		}
	}

	start = func(code int) state {
		if continued < len(stack) {
			item := stack[continued]
			self.containerState = item.st
			return e.attempt(item.c.continuation, documentContinue, checkNewContainers)(code)
		}
		return checkNewContainers(code)
	}

	documentContinue = func(code int) state {
		continued++
		if self.containerState.closeFlow {
			self.containerState.closeFlow = false
			if childFlow != nil {
				closeFlow()
			}
			indexBeforeFlow := len(self.events)
			var p point
			found := false
			for indexBeforeFlow > 0 {
				indexBeforeFlow--
				if !self.events[indexBeforeFlow].enter && self.events[indexBeforeFlow].tok.typ == tChunkFlow {
					p = self.events[indexBeforeFlow].tok.end
					found = true
					break
				}
			}
			if !found {
				panic(errParse("could not find previous flow chunk"))
			}
			moveExits(indexBeforeFlow, p)
			return checkNewContainers(code)
		}
		return start(code)
	}

	checkNewContainers = func(code int) state {
		if continued == len(stack) {
			if childFlow == nil {
				return documentContinued(code)
			}
			if childFlow.currentConstruct != nil && childFlow.currentConstruct.concrete {
				return flowStart(code)
			}
			self.setInterrupt(childFlow.currentConstruct != nil && !childFlow.gfmTableDynamicInterruptHack)
		}
		self.containerState = &containerState{}
		return e.check(containerConstruct, thereIsANewContainer, thereIsNoNewContainer)(code)
	}

	thereIsANewContainer = func(code int) state {
		if childFlow != nil {
			closeFlow()
		}
		exitContainers(continued)
		return documentContinued(code)
	}

	thereIsNoNewContainer = func(code int) state {
		self.parser.lazy[self.now().line] = continued != len(stack)
		lineStartOffset = self.now().offset
		return flowStart(code)
	}

	documentContinued = func(code int) state {
		self.containerState = &containerState{}
		return e.attempt(containerConstruct, containerContinue, flowStart)(code)
	}

	containerContinue = func(code int) state {
		continued++
		stack = append(stack, stackItem{self.currentConstruct, self.containerState})
		return documentContinued(code)
	}

	flowStart = func(code int) state {
		if code == codeEOF {
			if childFlow != nil {
				closeFlow()
			}
			exitContainers(0)
			e.consume(code)
			return nil
		}
		if childFlow == nil {
			n := self.now()
			childFlow = self.parser.create("flow", &n)
		}
		tok := e.enter(tChunkFlow)
		tok.tokenizer = childFlow
		tok.contentType = "flow"
		tok.previous = childToken
		return flowContinue(code)
	}

	flowContinue = func(code int) state {
		if code == codeEOF {
			writeToChild(e.exit(tChunkFlow), true)
			exitContainers(0)
			e.consume(code)
			return nil
		}
		if markdownLineEnding(code) {
			e.consume(code)
			writeToChild(e.exit(tChunkFlow), false)
			continued = 0
			self.setInterrupt(false)
			return start
		}
		e.consume(code)
		return flowContinue
	}

	return start
}

// hasEnd reports whether the token was exited (JS: `token.end` is set).
func (t *token) hasEnd() bool { return t.end.line != 0 }

// ---- flow ----

var flowInitialConstruct = &construct{}

func initializeFlow(self *tc, e *effects, _, _ state) state {
	var initial state
	atBlankEnding := func(code int) state {
		if code == codeEOF {
			e.consume(code)
			return nil
		}
		e.enter(tLineEndingBlank)
		e.consume(code)
		e.exit(tLineEndingBlank)
		self.currentConstruct = nil
		return initial
	}
	afterConstruct := func(code int) state {
		if code == codeEOF {
			e.consume(code)
			return nil
		}
		e.enter(tLineEnding)
		e.consume(code)
		e.exit(tLineEnding)
		self.currentConstruct = nil
		return initial
	}
	initial = e.attempt(blankLine, atBlankEnding,
		e.attempt(self.parser.constructs.flowInitial, afterConstruct,
			factorySpace(e,
				e.attempt(self.parser.constructs.flow, afterConstruct, e.attempt(contentConstruct, afterConstruct, nil)),
				tLinePrefix, 0)))
	return initial
}

// ---- content ----

var contentInitialConstruct = &construct{}

func initializeContent(self *tc, e *effects, _, _ state) state {
	var previous *token
	var contentStart, lineStart, data state
	afterContentStartConstruct := func(code int) state {
		if code == codeEOF {
			e.consume(code)
			return nil
		}
		e.enter(tLineEnding)
		e.consume(code)
		e.exit(tLineEnding)
		return factorySpace(e, contentStart, tLinePrefix, 0)
	}
	paragraphInitial := func(code int) state {
		e.enter(tParagraph)
		return lineStart(code)
	}
	contentStart = e.attempt(self.parser.constructs.contentInitial, afterContentStartConstruct, paragraphInitial)
	lineStart = func(code int) state {
		tok := e.enter(tChunkText)
		tok.contentType = "text"
		tok.previous = previous
		if previous != nil {
			previous.next = tok
		}
		previous = tok
		return data(code)
	}
	data = func(code int) state {
		if code == codeEOF {
			e.exit(tChunkText)
			e.exit(tParagraph)
			e.consume(code)
			return nil
		}
		if markdownLineEnding(code) {
			e.consume(code)
			e.exit(tChunkText)
			return lineStart
		}
		e.consume(code)
		return data
	}
	return contentStart
}

// ---- text / string ----

var stringInitialConstruct = &construct{}
var textInitialConstruct = &construct{}
var textResolver = &resolver{}

func initializeTextFactory(field string) func(self *tc, e *effects, _, _ state) state {
	return func(self *tc, e *effects, _, _ state) state {
		constructs := self.parser.constructs.text
		if field == "string" {
			constructs = self.parser.constructs.str
		}
		var start, notText, data state
		atBreak := func(code int) bool {
			if code == codeEOF {
				return true
			}
			for _, item := range constructs[code] {
				if item.previous == nil || item.previous(self, self.previous) {
					return true
				}
			}
			return false
		}
		text := e.attempt(constructs, func(code int) state { return start(code) }, func(code int) state { return notText(code) })
		start = func(code int) state {
			if atBreak(code) {
				return text(code)
			}
			return notText(code)
		}
		notText = func(code int) state {
			if code == codeEOF {
				e.consume(code)
				return nil
			}
			e.enter(tData)
			e.consume(code)
			return data
		}
		data = func(code int) state {
			if atBreak(code) {
				e.exit(tData)
				return text(code)
			}
			e.consume(code)
			return data
		}
		return start
	}
}

func createTextResolver(lineSuffixes bool) func(events []event, c *tc) []event {
	return func(events []event, c *tc) []event {
		enter := -1
		for index := 0; index <= len(events); index++ {
			if enter == -1 {
				if index < len(events) && events[index].tok.typ == tData {
					enter = index
					index++
				}
			} else if index >= len(events) || events[index].tok.typ != tData {
				if index != enter+2 {
					events[enter].tok.end = events[index-1].tok.end
					events = spliceEvents(events, enter+2, index-enter-2, nil)
					index = enter + 2
				}
				enter = -1
			}
		}
		if lineSuffixes {
			return resolveAllLineSuffixes(events, c)
		}
		return events
	}
}

func resolveAllLineSuffixes(events []event, c *tc) []event {
	em := newEditMap()
	for eventIndex := 1; eventIndex <= len(events); eventIndex++ {
		if (eventIndex == len(events) || events[eventIndex].tok.typ == tLineEnding) && events[eventIndex-1].tok.typ == tData {
			data := events[eventIndex-1].tok
			chunks := c.sliceStream(data)
			index := len(chunks)
			bufferIndex := -1
			size := 0
			tabs := false
			for {
				if index == 0 {
					index = -1
					break
				}
				index--
				ch := chunks[index]
				if ch.isStr {
					bufferIndex = len(ch.s)
					for bufferIndex > 0 && ch.s[bufferIndex-1] == ' ' {
						size++
						bufferIndex--
					}
					if bufferIndex != 0 {
						break
					}
					bufferIndex = -1
				} else if ch.code == codeHT {
					tabs = true
					size++
				} else if ch.code == codeVS {
					// Empty
				} else {
					index++
					break
				}
			}
			if size > 0 {
				typ := tHardBreakTrailing
				if eventIndex == len(events) || tabs || size < 2 {
					typ = tLineSuffix
				}
				var bi int
				if index != 0 {
					bi = bufferIndex
				} else {
					bi = data.start.bufIndex + bufferIndex
				}
				tok := &token{typ: typ,
					start: point{bufIndex: bi, index: data.start.index + index, line: data.end.line, column: data.end.column - size, offset: data.end.offset - size},
					end:   data.end}
				data.end = tok.start
				if data.start.offset == data.end.offset {
					*data = *tok
				} else {
					em.add(eventIndex, 0, []event{{enter: true, tok: tok, ctx: c.tokenizer}, {enter: false, tok: tok, ctx: c.tokenizer}})
				}
			}
			eventIndex++
		}
	}
	return em.consume(events)
}
