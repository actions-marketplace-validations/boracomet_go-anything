// Ports eslint/lib/linter/code-path-analysis/code-path.js (ESLint 10.15.0).

package codepath

// CodePath is the code path of a program, function, class field initializer or class static
// block.
type CodePath struct {
	// ID is the identifier of this code path ("s1").
	ID string
	// Origin is why the code path was started: "program", "function",
	// "class-field-initializer" or "class-static-block".
	Origin string
	// Upper is the code path of the upper function scope (nil for the program).
	Upper *CodePath
	// ChildCodePaths are the code paths of nested function scopes.
	ChildCodePaths []*CodePath

	internal *CodePathState
}

func newCodePath(id, origin string, upper *CodePath, onLooped func(from, to *CodePathSegment)) *CodePath {
	cp := &CodePath{
		ID:             id,
		Origin:         origin,
		Upper:          upper,
		ChildCodePaths: []*CodePath{},
		internal:       newCodePathState(NewIDGenerator(id+"_"), onLooped),
	}
	if upper != nil {
		upper.ChildCodePaths = append(upper.ChildCodePaths, cp)
	}
	return cp
}

// State is CodePath.getState: the analysis state of the code path.
func (c *CodePath) State() *CodePathState { return c.internal }

// InitialSegment is the segment at the head of the code path.
func (c *CodePath) InitialSegment() *CodePathSegment { return c.internal.initialSegment }

// FinalSegments are the terminal segments: ReturnedSegments and ThrownSegments, all reachable.
func (c *CodePath) FinalSegments() []*CodePathSegment { return c.internal.finalSegments }

// ReturnedSegments are the final segments of normal completion (explicit and implicit
// returns, return-like exits from `yield`).
func (c *CodePath) ReturnedSegments() []*CodePathSegment { return c.internal.returnedForkContext }

// ThrownSegments are the final segments of `throw` statements and throw-like exits from
// `yield`.
func (c *CodePath) ThrownSegments() []*CodePathSegment { return c.internal.thrownForkContext }

// TraverseOptions are traverseSegments' optional first and last segments.
type TraverseOptions struct {
	First *CodePathSegment
	Last  *CodePathSegment
}

// TraverseController is the controller traverseSegments passes to its callback.
type TraverseController struct {
	t *traversal
}

// Skip skips the following segments in this branch.
func (c *TraverseController) Skip() { c.t.skipped[c.t.segment] = true }

// Break stops the traversal.
func (c *TraverseController) Break() { c.t.broken = true }

type traversal struct {
	segment *CodePathSegment
	skipped map[*CodePathSegment]bool
	broken  bool
}

type traverseRecord struct {
	segment *CodePathSegment
	index   int
}

// TraverseSegments traverses all segments of the code path in order from the head (from
// opts.First when given, stopping a branch after opts.Last). opts may be nil.
func (c *CodePath) TraverseSegments(opts *TraverseOptions, callback func(segment *CodePathSegment, controller *TraverseController)) {
	if opts == nil {
		opts = &TraverseOptions{}
	}
	startSegment := opts.First
	if startSegment == nil {
		startSegment = c.internal.initialSegment
	}
	lastSegment := opts.Last

	t := &traversal{skipped: map[*CodePathSegment]bool{}}
	controller := &TraverseController{t: t}
	visited := map[*CodePathSegment]bool{}
	stack := []*traverseRecord{{startSegment, 0}}

	isVisited := func(prev *CodePathSegment) bool {
		return visited[prev] || t.segment.IsLoopedPrevSegment(prev)
	}
	isSkipped := func(prev *CodePathSegment) bool {
		return t.skipped[prev] || t.segment.IsLoopedPrevSegment(prev)
	}
	every := func(list []*CodePathSegment, f func(*CodePathSegment) bool) bool {
		for _, s := range list {
			if !f(s) {
				return false
			}
		}
		return true
	}

	for len(stack) > 0 {
		record := stack[len(stack)-1]
		t.segment = record.segment
		segment := t.segment
		index := record.index

		if index == 0 {
			if visited[segment] {
				stack = stack[:len(stack)-1]
				continue
			}
			if segment != startSegment && len(segment.PrevSegments) > 0 && !every(segment.PrevSegments, isVisited) {
				stack = stack[:len(stack)-1]
				continue
			}
			visited[segment] = true

			shouldSkip := len(t.skipped) > 0 && len(segment.PrevSegments) > 0 && every(segment.PrevSegments, isSkipped)
			if !shouldSkip {
				callback(segment, controller)
				if segment == lastSegment {
					controller.Skip()
				}
				if t.broken {
					break
				}
			} else {
				t.skipped[segment] = true
			}
		}

		end := len(segment.NextSegments) - 1
		if index < end {
			record.index++
			stack = append(stack, &traverseRecord{segment.NextSegments[index], 0})
		} else if index == end {
			record.segment = segment.NextSegments[index]
			record.index = 0
		} else {
			stack = stack[:len(stack)-1]
		}
	}
}
