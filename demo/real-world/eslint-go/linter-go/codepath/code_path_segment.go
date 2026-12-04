// Ports eslint/lib/linter/code-path-analysis/code-path-segment.js (ESLint 10.15.0).

package codepath

// CodePathSegment is a code path segment.
//
// Each segment is arranged in a series of linked lists (slices) that keep track of the
// previous and next segments in a code path. When first created, a segment knows the
// segments that came before it but those segments don't know that this new segment follows
// it; only markUsed makes it part of the code path.
type CodePathSegment struct {
	// ID is the identifier of this segment ("s1_2").
	ID string
	// NextSegments are the next reachable segments.
	NextSegments []*CodePathSegment
	// PrevSegments are the previous reachable segments.
	PrevSegments []*CodePathSegment
	// AllNextSegments are all next segments, reachable and unreachable.
	AllNextSegments []*CodePathSegment
	// AllPrevSegments are all previous segments, reachable and unreachable.
	AllPrevSegments []*CodePathSegment
	// Reachable says whether this segment is reachable.
	Reachable bool

	// internal
	used               bool
	loopedPrevSegments []*CodePathSegment
}

func isReachable(s *CodePathSegment) bool { return s.Reachable }

func newCodePathSegment(id string, allPrevSegments []*CodePathSegment, reachable bool) *CodePathSegment {
	prev := make([]*CodePathSegment, 0, len(allPrevSegments))
	for _, s := range allPrevSegments {
		if isReachable(s) {
			prev = append(prev, s)
		}
	}
	return &CodePathSegment{
		ID:              id,
		NextSegments:    []*CodePathSegment{},
		PrevSegments:    prev,
		AllNextSegments: []*CodePathSegment{},
		AllPrevSegments: allPrevSegments,
		Reachable:       reachable,
	}
}

// IsLoopedPrevSegment says whether the given previous segment comes from the end of a loop.
func (s *CodePathSegment) IsLoopedPrevSegment(segment *CodePathSegment) bool {
	for _, x := range s.loopedPrevSegments {
		if x == segment {
			return true
		}
	}
	return false
}

func someReachable(segments []*CodePathSegment) bool {
	for _, s := range segments {
		if s.Reachable {
			return true
		}
	}
	return false
}

// segmentNewRoot is CodePathSegment.newRoot.
func segmentNewRoot(id string) *CodePathSegment {
	return newCodePathSegment(id, []*CodePathSegment{}, true)
}

// segmentNewNext is CodePathSegment.newNext.
func segmentNewNext(id string, allPrevSegments []*CodePathSegment) *CodePathSegment {
	return newCodePathSegment(id, flattenUnusedSegments(allPrevSegments), someReachable(allPrevSegments))
}

// segmentNewUnreachable is CodePathSegment.newUnreachable.
func segmentNewUnreachable(id string, allPrevSegments []*CodePathSegment) *CodePathSegment {
	segment := newCodePathSegment(id, flattenUnusedSegments(allPrevSegments), false)
	// In `if (a) return a; foo();` case, the unreachable segment preceded by the return
	// statement is not used but must not be removed.
	markUsed(segment)
	return segment
}

// segmentNewDisconnected is CodePathSegment.newDisconnected.
func segmentNewDisconnected(id string, allPrevSegments []*CodePathSegment) *CodePathSegment {
	return newCodePathSegment(id, []*CodePathSegment{}, someReachable(allPrevSegments))
}

// markUsed is CodePathSegment.markUsed: it registers the segment into its previous segments
// as a next.
func markUsed(segment *CodePathSegment) {
	if segment.used {
		return
	}
	segment.used = true
	if segment.Reachable {
		for _, prev := range segment.AllPrevSegments {
			prev.AllNextSegments = append(prev.AllNextSegments, segment)
			prev.NextSegments = append(prev.NextSegments, segment)
		}
	} else {
		for _, prev := range segment.AllPrevSegments {
			prev.AllNextSegments = append(prev.AllNextSegments, segment)
		}
	}
}

// markPrevSegmentAsLooped is CodePathSegment.markPrevSegmentAsLooped.
func markPrevSegmentAsLooped(segment, prevSegment *CodePathSegment) {
	segment.loopedPrevSegments = append(segment.loopedPrevSegments, prevSegment)
}

// flattenUnusedSegments is CodePathSegment.flattenUnusedSegments: unused segments are
// replaced by their previous segments; duplicates are dropped, first occurrence kept.
func flattenUnusedSegments(segments []*CodePathSegment) []*CodePathSegment {
	done := make(map[*CodePathSegment]bool)
	out := []*CodePathSegment{}
	add := func(s *CodePathSegment) {
		if !done[s] {
			done[s] = true
			out = append(out, s)
		}
	}
	for _, segment := range segments {
		if done[segment] {
			continue
		}
		if !segment.used {
			for _, prev := range segment.AllPrevSegments {
				add(prev)
			}
		} else {
			add(segment)
		}
	}
	return out
}
