// Ports eslint/lib/linter/code-path-analysis/fork-context.js (ESLint 10.15.0).

package codepath

import "fmt"

// forkContext manages the forking of code paths.
type forkContext struct {
	// idGenerator generates the ids of new segments.
	idGenerator *IDGenerator
	// upper is the preceding fork context.
	upper *forkContext
	// count is the number of parallel segments in each element of segmentsList: 1, or a
	// multiple of 2 inside `finally` blocks.
	count int
	// segmentsList holds `count` segments per step: [[a, b], [c, d]] is the paths a->c, b->d.
	segmentsList [][]*CodePathSegment
}

type segmentFactory func(id string, allPrevSegments []*CodePathSegment) *CodePathSegment

// createSegments creates a new segment for each fork and appends it to the end of the
// segments in [startIndex, endIndex] of the context (negative indices count from the end).
func createSegments(context *forkContext, startIndex, endIndex int, create segmentFactory) []*CodePathSegment {
	list := context.segmentsList
	normalizedBegin := startIndex
	if startIndex < 0 {
		normalizedBegin = len(list) + startIndex
	}
	normalizedEnd := endIndex
	if endIndex < 0 {
		normalizedEnd = len(list) + endIndex
	}
	return createSegmentsIn(context, normalizedBegin, normalizedEnd, create)
}

func createSegmentsIn(context *forkContext, begin, end int, create segmentFactory) []*CodePathSegment {
	list := context.segmentsList
	segments := make([]*CodePathSegment, 0, context.count)
	for i := 0; i < context.count; i++ {
		allPrevSegments := []*CodePathSegment{}
		for j := begin; j <= end; j++ {
			allPrevSegments = append(allPrevSegments, list[j][i])
		}
		segments = append(segments, create(context.idGenerator.Next(), allPrevSegments))
	}
	return segments
}

// mergeExtraSegments merges parallel paths (inside `finally`) until at most count remain.
func mergeExtraSegments(context *forkContext, segments []*CodePathSegment) []*CodePathSegment {
	current := segments
	for len(current) > context.count {
		length := len(current) / 2
		merged := make([]*CodePathSegment, 0, length)
		for i := 0; i < length; i++ {
			merged = append(merged, segmentNewNext(context.idGenerator.Next(), []*CodePathSegment{current[i], current[i+length]}))
		}
		current = merged
	}
	return current
}

func newForkContext(idGenerator *IDGenerator, upper *forkContext, count int) *forkContext {
	return &forkContext{idGenerator: idGenerator, upper: upper, count: count, segmentsList: [][]*CodePathSegment{}}
}

// head is the segments that begin this fork context (the last element of segmentsList).
func (c *forkContext) head() []*CodePathSegment {
	if len(c.segmentsList) == 0 {
		return []*CodePathSegment{}
	}
	return c.segmentsList[len(c.segmentsList)-1]
}

// empty says whether the context holds no segments.
func (c *forkContext) empty() bool { return len(c.segmentsList) == 0 }

// reachable says whether any head segment is reachable.
func (c *forkContext) reachable() bool {
	segments := c.head()
	return len(segments) > 0 && someReachable(segments)
}

func (c *forkContext) makeNext(startIndex, endIndex int) []*CodePathSegment {
	return createSegments(c, startIndex, endIndex, segmentNewNext)
}

func (c *forkContext) makeUnreachable(startIndex, endIndex int) []*CodePathSegment {
	return createSegments(c, startIndex, endIndex, segmentNewUnreachable)
}

// makeUnreachableNoArgs is `makeUnreachable()` called without indices: both normalize to
// NaN, so each new segment has no previous segments (only the ids are spent).
func (c *forkContext) makeUnreachableNoArgs() []*CodePathSegment {
	return createSegmentsIn(c, 0, -1, segmentNewUnreachable)
}

func (c *forkContext) makeDisconnected(startIndex, endIndex int) []*CodePathSegment {
	return createSegments(c, startIndex, endIndex, segmentNewDisconnected)
}

func assertCount(n, count int) {
	if n < count {
		panic(fmt.Sprintf("AssertionError: %d >= %d", n, count))
	}
}

// add adds segments to the head of this context.
func (c *forkContext) add(segments []*CodePathSegment) {
	assertCount(len(segments), c.count)
	c.segmentsList = append(c.segmentsList, mergeExtraSegments(c, segments))
}

// replaceHead replaces the head segments (on an empty context it adds them, as splice(-1, 1)
// does).
func (c *forkContext) replaceHead(replacement []*CodePathSegment) {
	assertCount(len(replacement), c.count)
	merged := mergeExtraSegments(c, replacement)
	if len(c.segmentsList) == 0 {
		c.segmentsList = append(c.segmentsList, merged)
		return
	}
	c.segmentsList[len(c.segmentsList)-1] = merged
}

// addAll adds all segments of another fork context into this context.
func (c *forkContext) addAll(other *forkContext) {
	if other.count != c.count {
		panic("AssertionError")
	}
	c.segmentsList = append(c.segmentsList, other.segmentsList...)
}

// clear clears all segments in this context.
func (c *forkContext) clear() {
	c.segmentsList = [][]*CodePathSegment{}
}

// forkContextNewRoot creates a root context holding one root segment.
func forkContextNewRoot(idGenerator *IDGenerator) *forkContext {
	context := newForkContext(idGenerator, nil, 1)
	context.add([]*CodePathSegment{segmentNewRoot(idGenerator.Next())})
	return context
}

// forkContextNewEmpty creates an empty fork context preceded by parent; inside a `finally`
// block (shouldForkLeavingPath) the count doubles.
func forkContextNewEmpty(parent *forkContext, shouldForkLeavingPath bool) *forkContext {
	n := 1
	if shouldForkLeavingPath {
		n = 2
	}
	return newForkContext(parent.idGenerator, parent, n*parent.count)
}
