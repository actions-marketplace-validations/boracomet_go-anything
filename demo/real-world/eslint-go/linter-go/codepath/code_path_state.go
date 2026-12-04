// Ports eslint/lib/linter/code-path-analysis/code-path-state.js (ESLint 10.15.0).

package codepath

//------------------------------------------------------------------------------
// Contexts
//------------------------------------------------------------------------------

// breakContext tracks the paths that `break` statements exit through.
type breakContext struct {
	upper             *breakContext
	breakable         bool
	label             string // "" for none
	brokenForkContext *forkContext
}

func newBreakContext(upper *breakContext, breakable bool, label string, fc *forkContext) *breakContext {
	return &breakContext{upper: upper, breakable: breakable, label: label, brokenForkContext: forkContextNewEmpty(fc, false)}
}

// chainContext tracks the optional choices of a ChainExpression.
type chainContext struct {
	upper              *chainContext
	choiceContextCount int
}

// choiceContext tracks a ConditionalExpression, LogicalExpression, IfStatement or loop test.
type choiceContext struct {
	upper              *choiceContext
	kind               string // "&&", "||", "??", "test", "loop"
	isForkingAsResult  bool
	trueForkContext    *forkContext
	falseForkContext   *forkContext
	nullishForkContext *forkContext
	processed          bool
}

func newChoiceContext(upper *choiceContext, kind string, isForkingAsResult bool, fc *forkContext) *choiceContext {
	return &choiceContext{
		upper:              upper,
		kind:               kind,
		isForkingAsResult:  isForkingAsResult,
		trueForkContext:    forkContextNewEmpty(fc, false),
		falseForkContext:   forkContextNewEmpty(fc, false),
		nullishForkContext: forkContextNewEmpty(fc, false),
	}
}

// loopContext is the JavaScript's WhileLoopContext, DoWhileLoopContext, ForLoopContext,
// ForInLoopContext and ForOfLoopContext in one struct (typ says which). A nil slice field
// is the JavaScript's null.
type loopContext struct {
	upper             *loopContext
	typ               string
	label             string
	brokenForkContext *forkContext

	// testIsTrue is `test === true` (test is the boolean value of a literal test, else
	// undefined).
	testIsTrue bool

	continueDestSegments []*CodePathSegment
	// DoWhileStatement
	entrySegments       []*CodePathSegment
	continueForkContext *forkContext
	// ForStatement
	endOfInitSegments   []*CodePathSegment
	testSegments        []*CodePathSegment
	endOfTestSegments   []*CodePathSegment
	updateSegments      []*CodePathSegment
	endOfUpdateSegments []*CodePathSegment
	// ForInStatement, ForOfStatement
	prevSegments      []*CodePathSegment
	leftSegments      []*CodePathSegment
	endOfLeftSegments []*CodePathSegment
}

// switchContext tracks a SwitchStatement.
type switchContext struct {
	upper               *switchContext
	hasCase             bool
	defaultSegments     []*CodePathSegment
	defaultBodySegments []*CodePathSegment
	foundEmptyDefault   bool
	lastIsDefault       bool
	forkCount           int
}

// tryContext tracks a TryStatement.
type tryContext struct {
	upper                  *tryContext
	hasFinalizer           bool
	position               string // "try", "catch", "finally"
	returnedForkContext    *forkContext
	thrownForkContext      *forkContext
	lastOfTryIsReachable   bool
	lastOfCatchIsReachable bool
}

func newTryContext(upper *tryContext, hasFinalizer bool, fc *forkContext) *tryContext {
	c := &tryContext{upper: upper, hasFinalizer: hasFinalizer, position: "try", thrownForkContext: forkContextNewEmpty(fc, false)}
	if hasFinalizer {
		c.returnedForkContext = forkContextNewEmpty(fc, false)
	}
	return c
}

//------------------------------------------------------------------------------
// Helpers
//------------------------------------------------------------------------------

func containsSegment(list []*CodePathSegment, s *CodePathSegment) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// addReturned is `returnedForkContext.add(segments)` on the context getReturnContext gave
// (nil is the state itself, whose add is addToReturnedOrThrown).
func (s *CodePathState) addReturned(context *tryContext, segments []*CodePathSegment) {
	if context != nil {
		context.returnedForkContext.add(segments)
		return
	}
	for _, segment := range segments {
		s.returnedForkContext = append(s.returnedForkContext, segment)
		if !containsSegment(s.thrownForkContext, segment) {
			s.finalSegments = append(s.finalSegments, segment)
		}
	}
}

// addThrown is addReturned for thrownForkContext.
func (s *CodePathState) addThrown(context *tryContext, segments []*CodePathSegment) {
	if context != nil {
		context.thrownForkContext.add(segments)
		return
	}
	for _, segment := range segments {
		s.thrownForkContext = append(s.thrownForkContext, segment)
		if !containsSegment(s.returnedForkContext, segment) {
			s.finalSegments = append(s.finalSegments, segment)
		}
	}
}

func getContinueContext(state *CodePathState, label string) *loopContext {
	if label == "" {
		return state.loopContext
	}
	for context := state.loopContext; context != nil; context = context.upper {
		if context.label == label {
			return context
		}
	}
	return nil
}

func getBreakContext(state *CodePathState, label string) *breakContext {
	for context := state.breakContext; context != nil; context = context.upper {
		if label != "" {
			if context.label == label {
				return context
			}
		} else if context.breakable {
			return context
		}
	}
	return nil
}

// getReturnContext returns the try context a `return` goes through, or nil for the state.
func getReturnContext(state *CodePathState) *tryContext {
	for context := state.tryContext; context != nil; context = context.upper {
		if context.hasFinalizer && context.position != "finally" {
			return context
		}
	}
	return nil
}

// getThrowContext returns the try context a `throw` goes to, or nil for the state.
func getThrowContext(state *CodePathState) *tryContext {
	for context := state.tryContext; context != nil; context = context.upper {
		if context.position == "try" || (context.hasFinalizer && context.position == "catch") {
			return context
		}
	}
	return nil
}

// removeFromArray is `elements.splice(elements.indexOf(value), 1)`: when value is missing,
// indexOf is -1 and the last element goes.
func removeFromArray(elements []*CodePathSegment, value *CodePathSegment) []*CodePathSegment {
	i := -1
	for k, x := range elements {
		if x == value {
			i = k
			break
		}
	}
	if i < 0 {
		i = len(elements) + i
		if i < 0 {
			i = 0
		}
	}
	if i >= len(elements) {
		return elements
	}
	return append(elements[:i], elements[i+1:]...)
}

func disconnectSegments(prevSegments, nextSegments []*CodePathSegment) {
	for i := range prevSegments {
		prevSegment := prevSegments[i]
		nextSegment := nextSegments[i]
		prevSegment.NextSegments = removeFromArray(prevSegment.NextSegments, nextSegment)
		prevSegment.AllNextSegments = removeFromArray(prevSegment.AllNextSegments, nextSegment)
		nextSegment.PrevSegments = removeFromArray(nextSegment.PrevSegments, prevSegment)
		nextSegment.AllPrevSegments = removeFromArray(nextSegment.AllPrevSegments, prevSegment)
	}
}

// makeLooped creates looping paths from the ends of unflattenedFromSegments to the
// unflattenedToSegments.
func makeLooped(state *CodePathState, unflattenedFromSegments, unflattenedToSegments []*CodePathSegment) {
	fromSegments := flattenUnusedSegments(unflattenedFromSegments)
	toSegments := flattenUnusedSegments(unflattenedToSegments)
	end := min(len(fromSegments), len(toSegments))
	for i := 0; i < end; i++ {
		fromSegment := fromSegments[i]
		toSegment := toSegments[i]
		if toSegment.Reachable {
			fromSegment.NextSegments = append(fromSegment.NextSegments, toSegment)
		}
		if fromSegment.Reachable {
			toSegment.PrevSegments = append(toSegment.PrevSegments, fromSegment)
		}
		fromSegment.AllNextSegments = append(fromSegment.AllNextSegments, toSegment)
		toSegment.AllPrevSegments = append(toSegment.AllPrevSegments, fromSegment)
		if len(toSegment.AllPrevSegments) >= 2 {
			markPrevSegmentAsLooped(toSegment, fromSegment)
		}
		state.notifyLooped(fromSegment, toSegment)
	}
}

func finalizeTestSegmentsOfFor(context *loopContext, choice *choiceContext, head []*CodePathSegment) {
	if !choice.processed {
		choice.trueForkContext.add(head)
		choice.falseForkContext.add(head)
		choice.nullishForkContext.add(head)
	}
	if !context.testIsTrue {
		context.brokenForkContext.addAll(choice.falseForkContext)
	}
	context.endOfTestSegments = choice.trueForkContext.makeNext(0, -1)
}

//------------------------------------------------------------------------------
// Public Interface
//------------------------------------------------------------------------------

// CodePathState is the state of a code path while it is being analyzed.
type CodePathState struct {
	idGenerator  *IDGenerator
	notifyLooped func(from, to *CodePathSegment)

	forkContext   *forkContext
	choiceContext *choiceContext
	switchContext *switchContext
	tryContext    *tryContext
	loopContext   *loopContext
	breakContext  *breakContext
	chainContext  *chainContext

	currentSegments     []*CodePathSegment
	initialSegment      *CodePathSegment
	finalSegments       []*CodePathSegment
	returnedForkContext []*CodePathSegment
	thrownForkContext   []*CodePathSegment
}

func newCodePathState(idGenerator *IDGenerator, onLooped func(from, to *CodePathSegment)) *CodePathState {
	s := &CodePathState{
		idGenerator:         idGenerator,
		notifyLooped:        onLooped,
		forkContext:         forkContextNewRoot(idGenerator),
		currentSegments:     []*CodePathSegment{},
		finalSegments:       []*CodePathSegment{},
		returnedForkContext: []*CodePathSegment{},
		thrownForkContext:   []*CodePathSegment{},
	}
	s.initialSegment = s.forkContext.head()[0]
	return s
}

// CurrentSegments is the segments the analysis is in.
func (s *CodePathState) CurrentSegments() []*CodePathSegment { return s.currentSegments }

// HeadSegments is the head segments of the current fork context.
func (s *CodePathState) HeadSegments() []*CodePathSegment { return s.forkContext.head() }

func (s *CodePathState) parentForkContext() *forkContext {
	if s.forkContext == nil {
		return nil
	}
	return s.forkContext.upper
}

func (s *CodePathState) pushForkContext(forkLeavingPath bool) *forkContext {
	s.forkContext = forkContextNewEmpty(s.forkContext, forkLeavingPath)
	return s.forkContext
}

func (s *CodePathState) popForkContext() *forkContext {
	lastContext := s.forkContext
	s.forkContext = lastContext.upper
	s.forkContext.replaceHead(lastContext.makeNext(0, -1))
	return lastContext
}

func (s *CodePathState) forkPath() {
	s.forkContext.add(s.parentForkContext().makeNext(-1, -1))
}

func (s *CodePathState) forkBypassPath() {
	s.forkContext.add(s.parentForkContext().head())
}

//--------------------------------------------------------------------------
// ConditionalExpression, LogicalExpression, IfStatement
//--------------------------------------------------------------------------

func (s *CodePathState) pushChoiceContext(kind string, isForkingAsResult bool) {
	s.choiceContext = newChoiceContext(s.choiceContext, kind, isForkingAsResult, s.forkContext)
}

func (s *CodePathState) popChoiceContext() *choiceContext {
	popped := s.choiceContext
	fc := s.forkContext
	head := fc.head()
	s.choiceContext = popped.upper

	switch popped.kind {
	case "&&", "||", "??":
		if !popped.processed {
			popped.trueForkContext.add(head)
			popped.falseForkContext.add(head)
			popped.nullishForkContext.add(head)
		}
		if popped.isForkingAsResult {
			parent := s.choiceContext
			parent.trueForkContext.addAll(popped.trueForkContext)
			parent.falseForkContext.addAll(popped.falseForkContext)
			parent.nullishForkContext.addAll(popped.nullishForkContext)
			parent.processed = true
			return popped
		}
	case "test":
		if !popped.processed {
			popped.trueForkContext.clear()
			popped.trueForkContext.add(head)
		} else {
			popped.falseForkContext.clear()
			popped.falseForkContext.add(head)
		}
	case "loop":
		return popped
	default:
		panic("unreachable")
	}

	combined := popped.trueForkContext
	combined.addAll(popped.falseForkContext)
	fc.replaceHead(combined.makeNext(0, -1))
	return popped
}

func (s *CodePathState) makeLogicalRight() {
	current := s.choiceContext
	fc := s.forkContext
	if current.processed {
		var prev *forkContext
		switch current.kind {
		case "&&":
			prev = current.trueForkContext
		case "||":
			prev = current.falseForkContext
		case "??":
			prev = current.nullishForkContext
		default:
			panic("unreachable")
		}
		fc.replaceHead(prev.makeNext(0, -1))
		prev.clear()
		current.processed = false
	} else {
		switch current.kind {
		case "&&":
			current.falseForkContext.add(fc.head())
			current.nullishForkContext.add(fc.head())
		case "||":
			current.trueForkContext.add(fc.head())
		case "??":
			current.trueForkContext.add(fc.head())
			current.falseForkContext.add(fc.head())
		default:
			panic("unreachable")
		}
		fc.replaceHead(fc.makeNext(-1, -1))
	}
}

func (s *CodePathState) makeIfConsequent() {
	context := s.choiceContext
	fc := s.forkContext
	if !context.processed {
		context.trueForkContext.add(fc.head())
		context.falseForkContext.add(fc.head())
		context.nullishForkContext.add(fc.head())
	}
	context.processed = false
	fc.replaceHead(context.trueForkContext.makeNext(0, -1))
}

func (s *CodePathState) makeIfAlternate() {
	context := s.choiceContext
	fc := s.forkContext
	context.trueForkContext.clear()
	context.trueForkContext.add(fc.head())
	context.processed = true
	fc.replaceHead(context.falseForkContext.makeNext(0, -1))
}

//--------------------------------------------------------------------------
// ChainExpression
//--------------------------------------------------------------------------

func (s *CodePathState) pushChainContext() {
	s.chainContext = &chainContext{upper: s.chainContext}
}

func (s *CodePathState) popChainContext() {
	context := s.chainContext
	s.chainContext = context.upper
	for i := context.choiceContextCount; i > 0; i-- {
		s.popChoiceContext()
	}
}

func (s *CodePathState) makeOptionalNode() {
	if s.chainContext != nil {
		s.chainContext.choiceContextCount++
		s.pushChoiceContext("??", false)
	}
}

func (s *CodePathState) makeOptionalRight() {
	if s.chainContext != nil {
		s.makeLogicalRight()
	}
}

//--------------------------------------------------------------------------
// SwitchStatement
//--------------------------------------------------------------------------

func (s *CodePathState) pushSwitchContext(hasCase bool, label string) {
	s.switchContext = &switchContext{upper: s.switchContext, hasCase: hasCase}
	s.pushBreakContext(true, label)
}

func (s *CodePathState) popSwitchContext() {
	context := s.switchContext
	s.switchContext = context.upper
	fc := s.forkContext
	broken := s.popBreakContext().brokenForkContext

	if context.forkCount == 0 {
		if !broken.empty() {
			broken.add(fc.makeNext(-1, -1))
			fc.replaceHead(broken.makeNext(0, -1))
		}
		return
	}

	lastSegments := fc.head()
	s.forkBypassPath()
	lastCaseSegments := fc.head()

	broken.add(lastSegments)

	if !context.lastIsDefault {
		if context.defaultBodySegments != nil {
			disconnectSegments(context.defaultSegments, context.defaultBodySegments)
			makeLooped(s, lastCaseSegments, context.defaultBodySegments)
		} else {
			broken.add(lastCaseSegments)
		}
	}

	for i := 0; i < context.forkCount; i++ {
		s.forkContext = s.forkContext.upper
	}

	s.forkContext.replaceHead(broken.makeNext(0, -1))
}

func (s *CodePathState) makeSwitchCaseBody(isCaseBodyEmpty, isDefaultCase bool) {
	context := s.switchContext
	if !context.hasCase {
		return
	}

	parent := s.forkContext
	fc := s.pushForkContext(false)
	fc.add(parent.makeNext(0, -1))

	if isDefaultCase {
		context.defaultSegments = parent.head()
		if isCaseBodyEmpty {
			context.foundEmptyDefault = true
		} else {
			context.defaultBodySegments = fc.head()
		}
	} else if !isCaseBodyEmpty && context.foundEmptyDefault {
		context.foundEmptyDefault = false
		context.defaultBodySegments = fc.head()
	}

	context.lastIsDefault = isDefaultCase
	context.forkCount++
}

//--------------------------------------------------------------------------
// TryStatement
//--------------------------------------------------------------------------

func (s *CodePathState) pushTryContext(hasFinalizer bool) {
	s.tryContext = newTryContext(s.tryContext, hasFinalizer, s.forkContext)
}

func (s *CodePathState) popTryContext() {
	context := s.tryContext
	s.tryContext = context.upper

	if context.position == "catch" {
		s.popForkContext()
		return
	}

	originalReturned := context.returnedForkContext
	originalThrown := context.thrownForkContext

	if originalReturned.empty() && originalThrown.empty() {
		return
	}

	headSegments := s.forkContext.head()
	s.forkContext = s.forkContext.upper
	half := len(headSegments) / 2
	normalSegments := headSegments[:half:half]
	leavingSegments := headSegments[half:len(headSegments):len(headSegments)]

	if !originalReturned.empty() {
		s.addReturned(getReturnContext(s), leavingSegments)
	}
	if !originalThrown.empty() {
		s.addThrown(getThrowContext(s), leavingSegments)
	}

	s.forkContext.replaceHead(normalSegments)

	if !context.lastOfTryIsReachable && !context.lastOfCatchIsReachable {
		s.forkContext.makeUnreachableNoArgs()
	}
}

func (s *CodePathState) makeCatchBlock() {
	context := s.tryContext
	fc := s.forkContext
	originalThrown := context.thrownForkContext

	context.position = "catch"
	context.thrownForkContext = forkContextNewEmpty(fc, false)
	context.lastOfTryIsReachable = fc.reachable()

	originalThrown.add(fc.head())
	thrownSegments := originalThrown.makeNext(0, -1)

	s.pushForkContext(false)
	s.forkBypassPath()
	s.forkContext.add(thrownSegments)
}

func (s *CodePathState) makeFinallyBlock() {
	context := s.tryContext
	fc := s.forkContext
	originalReturned := context.returnedForkContext
	originalThrown := context.thrownForkContext
	headOfLeavingSegments := fc.head()

	if context.position == "catch" {
		s.popForkContext()
		fc = s.forkContext
		context.lastOfCatchIsReachable = fc.reachable()
	} else {
		context.lastOfTryIsReachable = fc.reachable()
	}
	context.position = "finally"

	if originalReturned.empty() && originalThrown.empty() {
		return
	}

	segments := fc.makeNext(-1, -1)
	for i := 0; i < fc.count; i++ {
		prevSegs := []*CodePathSegment{headOfLeavingSegments[i]}
		for j := range originalReturned.segmentsList {
			prevSegs = append(prevSegs, originalReturned.segmentsList[j][i])
		}
		for j := range originalThrown.segmentsList {
			prevSegs = append(prevSegs, originalThrown.segmentsList[j][i])
		}
		segments = append(segments, segmentNewNext(s.idGenerator.Next(), prevSegs))
	}

	s.pushForkContext(true)
	s.forkContext.add(segments)
}

func (s *CodePathState) makeYield() {
	fc := s.forkContext
	leavingSegments := fc.head()
	if fc.reachable() {
		s.addReturned(getReturnContext(s), leavingSegments)
		s.addThrown(getThrowContext(s), leavingSegments)
		fc.replaceHead(fc.makeNext(-1, -1))
	}
}

func (s *CodePathState) makeFirstThrowablePathInTryOrCatchBlock() {
	fc := s.forkContext
	if !fc.reachable() {
		return
	}
	context := getThrowContext(s)
	if context == nil || !context.thrownForkContext.empty() {
		return
	}
	if context.position != "try" && (context.position != "catch" || !context.hasFinalizer) {
		return
	}
	context.thrownForkContext.add(fc.head())
	fc.replaceHead(fc.makeNext(-1, -1))
}

//--------------------------------------------------------------------------
// Loop Statements
//--------------------------------------------------------------------------

func (s *CodePathState) pushLoopContext(typ, label string) {
	fc := s.forkContext
	bc := s.pushBreakContext(true, label)
	context := &loopContext{upper: s.loopContext, typ: typ, label: label, brokenForkContext: bc.brokenForkContext}
	switch typ {
	case "WhileStatement", "ForStatement":
		s.pushChoiceContext("loop", false)
	case "DoWhileStatement":
		s.pushChoiceContext("loop", false)
		context.continueForkContext = forkContextNewEmpty(fc, false)
	case "ForInStatement", "ForOfStatement":
	default:
		panic(`unknown type: "` + typ + `"`)
	}
	s.loopContext = context
}

func (s *CodePathState) popLoopContext() {
	context := s.loopContext
	s.loopContext = context.upper
	fc := s.forkContext
	broken := s.popBreakContext().brokenForkContext

	switch context.typ {
	case "WhileStatement", "ForStatement":
		s.popChoiceContext()
		makeLooped(s, fc.head(), context.continueDestSegments)
	case "DoWhileStatement":
		choice := s.popChoiceContext()
		if !choice.processed {
			choice.trueForkContext.add(fc.head())
			choice.falseForkContext.add(fc.head())
		}
		if !context.testIsTrue {
			broken.addAll(choice.falseForkContext)
		}
		segmentsList := choice.trueForkContext.segmentsList
		for i := range segmentsList {
			makeLooped(s, segmentsList[i], context.entrySegments)
		}
	case "ForInStatement", "ForOfStatement":
		broken.add(fc.head())
		makeLooped(s, fc.head(), context.leftSegments)
	default:
		panic("unreachable")
	}

	if broken.empty() {
		fc.replaceHead(fc.makeUnreachable(-1, -1))
	} else {
		fc.replaceHead(broken.makeNext(0, -1))
	}
}

func (s *CodePathState) makeWhileTest(testIsTrue bool) {
	context := s.loopContext
	fc := s.forkContext
	testSegments := fc.makeNext(0, -1)
	context.testIsTrue = testIsTrue
	context.continueDestSegments = testSegments
	fc.replaceHead(testSegments)
}

func (s *CodePathState) makeWhileBody() {
	context := s.loopContext
	choice := s.choiceContext
	fc := s.forkContext
	if !choice.processed {
		choice.trueForkContext.add(fc.head())
		choice.falseForkContext.add(fc.head())
	}
	if !context.testIsTrue {
		context.brokenForkContext.addAll(choice.falseForkContext)
	}
	fc.replaceHead(choice.trueForkContext.makeNext(0, -1))
}

func (s *CodePathState) makeDoWhileBody() {
	context := s.loopContext
	fc := s.forkContext
	bodySegments := fc.makeNext(-1, -1)
	context.entrySegments = bodySegments
	fc.replaceHead(bodySegments)
}

func (s *CodePathState) makeDoWhileTest(testIsTrue bool) {
	context := s.loopContext
	fc := s.forkContext
	context.testIsTrue = testIsTrue
	if !context.continueForkContext.empty() {
		context.continueForkContext.add(fc.head())
		testSegments := context.continueForkContext.makeNext(0, -1)
		fc.replaceHead(testSegments)
	}
}

func (s *CodePathState) makeForTest(testIsTrue bool) {
	context := s.loopContext
	fc := s.forkContext
	endOfInitSegments := fc.head()
	testSegments := fc.makeNext(-1, -1)
	context.testIsTrue = testIsTrue
	context.endOfInitSegments = endOfInitSegments
	context.testSegments = testSegments
	context.continueDestSegments = testSegments
	fc.replaceHead(testSegments)
}

func (s *CodePathState) makeForUpdate() {
	context := s.loopContext
	choice := s.choiceContext
	fc := s.forkContext
	if context.testSegments != nil {
		finalizeTestSegmentsOfFor(context, choice, fc.head())
	} else {
		context.endOfInitSegments = fc.head()
	}
	updateSegments := fc.makeDisconnected(-1, -1)
	context.updateSegments = updateSegments
	context.continueDestSegments = updateSegments
	fc.replaceHead(updateSegments)
}

func (s *CodePathState) makeForBody() {
	context := s.loopContext
	choice := s.choiceContext
	fc := s.forkContext

	if context.updateSegments != nil {
		context.endOfUpdateSegments = fc.head()
		if context.testSegments != nil {
			makeLooped(s, context.endOfUpdateSegments, context.testSegments)
		}
	} else if context.testSegments != nil {
		finalizeTestSegmentsOfFor(context, choice, fc.head())
	} else {
		context.endOfInitSegments = fc.head()
	}

	bodySegments := context.endOfTestSegments
	if bodySegments == nil {
		prev := forkContextNewEmpty(fc, false)
		prev.add(context.endOfInitSegments)
		if context.endOfUpdateSegments != nil {
			prev.add(context.endOfUpdateSegments)
		}
		bodySegments = prev.makeNext(0, -1)
	}

	if context.continueDestSegments == nil {
		context.continueDestSegments = bodySegments
	}
	fc.replaceHead(bodySegments)
}

func (s *CodePathState) makeForInOfLeft() {
	context := s.loopContext
	fc := s.forkContext
	leftSegments := fc.makeDisconnected(-1, -1)
	context.prevSegments = fc.head()
	context.leftSegments = leftSegments
	context.continueDestSegments = leftSegments
	fc.replaceHead(leftSegments)
}

func (s *CodePathState) makeForInOfRight() {
	context := s.loopContext
	fc := s.forkContext
	temp := forkContextNewEmpty(fc, false)
	temp.add(context.prevSegments)
	rightSegments := temp.makeNext(-1, -1)
	context.endOfLeftSegments = fc.head()
	fc.replaceHead(rightSegments)
}

func (s *CodePathState) makeForInOfBody() {
	context := s.loopContext
	fc := s.forkContext
	temp := forkContextNewEmpty(fc, false)
	temp.add(context.endOfLeftSegments)
	bodySegments := temp.makeNext(-1, -1)
	makeLooped(s, fc.head(), context.leftSegments)
	context.brokenForkContext.add(fc.head())
	fc.replaceHead(bodySegments)
}

//--------------------------------------------------------------------------
// Control Statements
//--------------------------------------------------------------------------

func (s *CodePathState) pushBreakContext(breakable bool, label string) *breakContext {
	s.breakContext = newBreakContext(s.breakContext, breakable, label, s.forkContext)
	return s.breakContext
}

func (s *CodePathState) popBreakContext() *breakContext {
	context := s.breakContext
	fc := s.forkContext
	s.breakContext = context.upper
	if !context.breakable {
		broken := context.brokenForkContext
		if !broken.empty() {
			broken.add(fc.head())
			fc.replaceHead(broken.makeNext(0, -1))
		}
	}
	return context
}

func (s *CodePathState) makeBreak(label string) {
	fc := s.forkContext
	if !fc.reachable() {
		return
	}
	context := getBreakContext(s, label)
	if context != nil {
		context.brokenForkContext.add(fc.head())
	}
	fc.replaceHead(fc.makeUnreachable(-1, -1))
}

func (s *CodePathState) makeContinue(label string) {
	fc := s.forkContext
	if !fc.reachable() {
		return
	}
	context := getContinueContext(s, label)
	if context != nil {
		if context.continueDestSegments != nil {
			makeLooped(s, fc.head(), context.continueDestSegments)
			if context.typ == "ForInStatement" || context.typ == "ForOfStatement" {
				context.brokenForkContext.add(fc.head())
			}
		} else {
			context.continueForkContext.add(fc.head())
		}
	}
	fc.replaceHead(fc.makeUnreachable(-1, -1))
}

func (s *CodePathState) makeReturn() {
	fc := s.forkContext
	if fc.reachable() {
		s.addReturned(getReturnContext(s), fc.head())
		fc.replaceHead(fc.makeUnreachable(-1, -1))
	}
}

func (s *CodePathState) makeThrow() {
	fc := s.forkContext
	if fc.reachable() {
		s.addThrown(getThrowContext(s), fc.head())
		fc.replaceHead(fc.makeUnreachable(-1, -1))
	}
}

func (s *CodePathState) makeFinal() {
	segments := s.currentSegments
	if len(segments) > 0 && segments[0].Reachable {
		s.addReturned(nil, segments)
	}
}
