// Ports eslint/lib/languages/js/source-code/token-store/ (index.js, cursors.js, cursor.js,
// forward-token-cursor.js, backward-token-cursor.js, forward-token-comment-cursor.js,
// backward-token-comment-cursor.js, decorative-cursor.js, filter-cursor.js, limit-cursor.js,
// skip-cursor.js, padded-token-cursor.js, utils.js) of ESLint 10.15.0.

package source

import "eslintgo/ast"

// Ranged is anything with a range: *ast.Node, *ast.Token, Range.
type Ranged interface {
	Start() int
	End() int
}

// Range is a bare [start, end) range that can stand where the JavaScript passes an object
// with only `range`.
type Range [2]int

// Start and End are the range's ends.
func (r Range) Start() int { return r[0] }
func (r Range) End() int   { return r[1] }

// Opts are the token store methods' options. The JavaScript also takes a number (skip or
// count: set Skip or Count with HasCount) or a function (Filter).
type Opts struct {
	IncludeComments bool
	// Skip is options.skip (getFirstToken, getTokenBefore, ...).
	Skip int
	// Count is options.count (getFirstTokens, getTokensBefore, ...); it applies only with
	// HasCount (a count of 0 returns nothing).
	Count    int
	HasCount bool
	Filter   func(*ast.Token) bool
}

// N is the option for a count (getFirstTokens(node, n)).
func N(count int) *Opts { return &Opts{Count: count, HasCount: true} }

// Skip is the option for a skip (getFirstToken(node, n)).
func Skip(n int) *Opts { return &Opts{Skip: n} }

// Filter is the option for a filter (getTokenBefore(node, fn)).
func Filter(fn func(*ast.Token) bool) *Opts { return &Opts{Filter: fn} }

// IncludeComments is the option {includeComments: true}.
var IncludeComments = &Opts{IncludeComments: true}

// tokenStore is the TokenStore class.
type tokenStore struct {
	tokens   []*ast.Token
	comments []*ast.Token
	indexMap map[int]int
}

func newTokenStore(tokens, comments []*ast.Token) tokenStore {
	return tokenStore{tokens: tokens, comments: comments, indexMap: createIndexMap(tokens, comments)}
}

// createIndexMap maps each token's and comment's start and end-1 to the index of the token
// at or after it.
func createIndexMap(tokens, comments []*ast.Token) map[int]int {
	m := make(map[int]int, 2*(len(tokens)+len(comments)))
	tokenIndex, commentIndex := 0, 0
	const maxSafe = 1<<53 - 1
	for tokenIndex < len(tokens) || commentIndex < len(comments) {
		nextStart := maxSafe
		if commentIndex < len(comments) {
			nextStart = comments[commentIndex].Range[0]
		}
		for tokenIndex < len(tokens) && tokens[tokenIndex].Range[0] < nextStart {
			r := tokens[tokenIndex].Range
			m[r[0]] = tokenIndex
			m[r[1]-1] = tokenIndex
			tokenIndex++
		}
		nextStart = maxSafe
		if tokenIndex < len(tokens) {
			nextStart = tokens[tokenIndex].Range[0]
		}
		for commentIndex < len(comments) && comments[commentIndex].Range[0] < nextStart {
			r := comments[commentIndex].Range
			m[r[0]] = tokenIndex
			m[r[1]-1] = tokenIndex
			commentIndex++
		}
	}
	return m
}

// search finds the index of the first token at or after location (utils.search).
func search(tokens []*ast.Token, location int) int {
	for minIndex, maxIndex := 0, len(tokens)-1; minIndex <= maxIndex; {
		index := (minIndex + maxIndex) / 2
		tokenStartLocation := tokens[index].Range[0]
		if location <= tokenStartLocation {
			if index == minIndex {
				return index
			}
			maxIndex = index
		} else {
			minIndex = index + 1
		}
	}
	return len(tokens)
}

func getFirstIndex(tokens []*ast.Token, indexMap map[int]int, startLoc int) int {
	if startLoc == -1 {
		return 0
	}
	if i, ok := indexMap[startLoc]; ok {
		return i
	}
	if index, ok := indexMap[startLoc-1]; ok {
		if index >= len(tokens) {
			return len(tokens)
		}
		if tokens[index].Range[0] >= startLoc {
			return index
		}
		return index + 1
	}
	if startLoc == 0 {
		return 0
	}
	return len(tokens)
}

func getLastIndex(tokens []*ast.Token, indexMap map[int]int, endLoc int) int {
	if endLoc == -1 {
		return len(tokens) - 1
	}
	if i, ok := indexMap[endLoc]; ok {
		return i - 1
	}
	if index, ok := indexMap[endLoc-1]; ok {
		if index >= len(tokens) {
			return len(tokens) - 1
		}
		if tokens[index].Range[1] > endLoc {
			return index - 1
		}
		return index
	}
	if endLoc == 0 {
		return -1
	}
	return len(tokens) - 1
}

// cursor is the Cursor interface: moveNext and current.
type cursor interface {
	moveNext() bool
	cur() *ast.Token
}

func getOneToken(c cursor) *ast.Token {
	if c.moveNext() {
		return c.cur()
	}
	return nil
}

func getAllTokens(c cursor) []*ast.Token {
	tokens := []*ast.Token{}
	for c.moveNext() {
		tokens = append(tokens, c.cur())
	}
	return tokens
}

type forwardTokenCursor struct {
	tokens          []*ast.Token
	index, indexEnd int
	current         *ast.Token
}

func newForwardTokenCursor(tokens []*ast.Token, indexMap map[int]int, startLoc, endLoc int) *forwardTokenCursor {
	return &forwardTokenCursor{tokens: tokens, index: getFirstIndex(tokens, indexMap, startLoc), indexEnd: getLastIndex(tokens, indexMap, endLoc)}
}

func (c *forwardTokenCursor) moveNext() bool {
	if c.index <= c.indexEnd {
		c.current = c.tokens[c.index]
		c.index++
		return true
	}
	return false
}
func (c *forwardTokenCursor) cur() *ast.Token { return c.current }

type backwardTokenCursor struct {
	tokens          []*ast.Token
	index, indexEnd int
	current         *ast.Token
}

func newBackwardTokenCursor(tokens []*ast.Token, indexMap map[int]int, startLoc, endLoc int) *backwardTokenCursor {
	return &backwardTokenCursor{tokens: tokens, index: getLastIndex(tokens, indexMap, endLoc), indexEnd: getFirstIndex(tokens, indexMap, startLoc)}
}

func (c *backwardTokenCursor) moveNext() bool {
	if c.index >= c.indexEnd {
		c.current = c.tokens[c.index]
		c.index--
		return true
	}
	return false
}
func (c *backwardTokenCursor) cur() *ast.Token { return c.current }

type forwardTokenCommentCursor struct {
	tokens, comments         []*ast.Token
	tokenIndex, commentIndex int
	border                   int
	current                  *ast.Token
}

func newForwardTokenCommentCursor(tokens, comments []*ast.Token, indexMap map[int]int, startLoc, endLoc int) *forwardTokenCommentCursor {
	return &forwardTokenCommentCursor{tokens: tokens, comments: comments, tokenIndex: getFirstIndex(tokens, indexMap, startLoc), commentIndex: search(comments, startLoc), border: endLoc}
}

func (c *forwardTokenCommentCursor) moveNext() bool {
	var token, comment *ast.Token
	if c.tokenIndex < len(c.tokens) {
		token = c.tokens[c.tokenIndex]
	}
	if c.commentIndex < len(c.comments) {
		comment = c.comments[c.commentIndex]
	}
	switch {
	case token != nil && (comment == nil || token.Range[0] < comment.Range[0]):
		c.current = token
		c.tokenIndex++
	case comment != nil:
		c.current = comment
		c.commentIndex++
	default:
		c.current = nil
	}
	return c.current != nil && (c.border == -1 || c.current.Range[1] <= c.border)
}
func (c *forwardTokenCommentCursor) cur() *ast.Token { return c.current }

type backwardTokenCommentCursor struct {
	tokens, comments         []*ast.Token
	tokenIndex, commentIndex int
	border                   int
	current                  *ast.Token
}

func newBackwardTokenCommentCursor(tokens, comments []*ast.Token, indexMap map[int]int, startLoc, endLoc int) *backwardTokenCommentCursor {
	return &backwardTokenCommentCursor{tokens: tokens, comments: comments, tokenIndex: getLastIndex(tokens, indexMap, endLoc), commentIndex: search(comments, endLoc) - 1, border: startLoc}
}

func (c *backwardTokenCommentCursor) moveNext() bool {
	var token, comment *ast.Token
	if c.tokenIndex >= 0 {
		token = c.tokens[c.tokenIndex]
	}
	if c.commentIndex >= 0 {
		comment = c.comments[c.commentIndex]
	}
	switch {
	case token != nil && (comment == nil || token.Range[1] > comment.Range[1]):
		c.current = token
		c.tokenIndex--
	case comment != nil:
		c.current = comment
		c.commentIndex--
	default:
		c.current = nil
	}
	return c.current != nil && (c.border == -1 || c.current.Range[0] >= c.border)
}
func (c *backwardTokenCommentCursor) cur() *ast.Token { return c.current }

type filterCursor struct {
	inner     cursor
	predicate func(*ast.Token) bool
	current   *ast.Token
}

func (c *filterCursor) moveNext() bool {
	for {
		ok := c.inner.moveNext()
		c.current = c.inner.cur()
		if !ok {
			return false
		}
		if c.predicate(c.current) {
			return true
		}
	}
}
func (c *filterCursor) cur() *ast.Token { return c.current }

type skipCursor struct {
	inner   cursor
	count   int
	current *ast.Token
}

func (c *skipCursor) moveNext() bool {
	for c.count > 0 {
		c.count--
		ok := c.inner.moveNext()
		c.current = c.inner.cur()
		if !ok {
			return false
		}
	}
	ok := c.inner.moveNext()
	c.current = c.inner.cur()
	return ok
}
func (c *skipCursor) cur() *ast.Token { return c.current }

type limitCursor struct {
	inner   cursor
	count   int
	current *ast.Token
}

func (c *limitCursor) moveNext() bool {
	if c.count > 0 {
		c.count--
		ok := c.inner.moveNext()
		c.current = c.inner.cur()
		return ok
	}
	return false
}
func (c *limitCursor) cur() *ast.Token { return c.current }

// createBaseCursor is CursorFactory#createBaseCursor.
func (s *tokenStore) createBaseCursor(backward bool, startLoc, endLoc int, includeComments bool) cursor {
	switch {
	case backward && includeComments:
		return newBackwardTokenCommentCursor(s.tokens, s.comments, s.indexMap, startLoc, endLoc)
	case backward:
		return newBackwardTokenCursor(s.tokens, s.indexMap, startLoc, endLoc)
	case includeComments:
		return newForwardTokenCommentCursor(s.tokens, s.comments, s.indexMap, startLoc, endLoc)
	}
	return newForwardTokenCursor(s.tokens, s.indexMap, startLoc, endLoc)
}

// createCursor is CursorFactory#createCursor.
func (s *tokenStore) createCursor(backward bool, startLoc, endLoc int, includeComments bool, filter func(*ast.Token) bool, skip, count int) cursor {
	c := s.createBaseCursor(backward, startLoc, endLoc, includeComments)
	if filter != nil {
		c = &filterCursor{inner: c, predicate: filter}
	}
	if skip >= 1 {
		c = &skipCursor{inner: c, count: skip}
	}
	if count >= 0 {
		c = &limitCursor{inner: c, count: count}
	}
	return c
}

func (s *tokenStore) cursorWithSkip(backward bool, startLoc, endLoc int, o *Opts) cursor {
	includeComments, skip := false, 0
	var filter func(*ast.Token) bool
	if o != nil {
		includeComments, skip, filter = o.IncludeComments, o.Skip, o.Filter
	}
	if skip < 0 {
		panic("options.skip should be zero or a positive integer.")
	}
	return s.createCursor(backward, startLoc, endLoc, includeComments, filter, skip, -1)
}

func (s *tokenStore) cursorWithCount(backward bool, startLoc, endLoc int, o *Opts) cursor {
	includeComments, count := false, -1
	var filter func(*ast.Token) bool
	if o != nil {
		includeComments, filter = o.IncludeComments, o.Filter
		if o.HasCount {
			count = o.Count
			if count < 0 {
				panic("options.count should be zero or a positive integer.")
			}
		}
	}
	return s.createCursor(backward, startLoc, endLoc, includeComments, filter, 0, count)
}

func opt(o []*Opts) *Opts {
	if len(o) > 0 {
		return o[0]
	}
	return nil
}

// GetTokenByRangeStart gets the token starting at offset.
func (s *tokenStore) GetTokenByRangeStart(offset int, o ...*Opts) *ast.Token {
	op := opt(o)
	token := getOneToken(s.createBaseCursor(false, offset, -1, op != nil && op.IncludeComments))
	if token != nil && token.Range[0] == offset {
		return token
	}
	return nil
}

// GetFirstToken gets the first token of the node.
func (s *tokenStore) GetFirstToken(n Ranged, o ...*Opts) *ast.Token {
	return getOneToken(s.cursorWithSkip(false, n.Start(), n.End(), opt(o)))
}

// GetLastToken gets the last token of the node.
func (s *tokenStore) GetLastToken(n Ranged, o ...*Opts) *ast.Token {
	return getOneToken(s.cursorWithSkip(true, n.Start(), n.End(), opt(o)))
}

// GetTokenBefore gets the token that precedes a node or token.
func (s *tokenStore) GetTokenBefore(n Ranged, o ...*Opts) *ast.Token {
	return getOneToken(s.cursorWithSkip(true, -1, n.Start(), opt(o)))
}

// GetTokenAfter gets the token that follows a node or token.
func (s *tokenStore) GetTokenAfter(n Ranged, o ...*Opts) *ast.Token {
	return getOneToken(s.cursorWithSkip(false, n.End(), -1, opt(o)))
}

// GetFirstTokenBetween gets the first token between two non-overlapping nodes.
func (s *tokenStore) GetFirstTokenBetween(left, right Ranged, o ...*Opts) *ast.Token {
	return getOneToken(s.cursorWithSkip(false, left.End(), right.Start(), opt(o)))
}

// GetLastTokenBetween gets the last token between two non-overlapping nodes.
func (s *tokenStore) GetLastTokenBetween(left, right Ranged, o ...*Opts) *ast.Token {
	return getOneToken(s.cursorWithSkip(true, left.End(), right.Start(), opt(o)))
}

// GetFirstTokens gets the first tokens of the node.
func (s *tokenStore) GetFirstTokens(n Ranged, o ...*Opts) []*ast.Token {
	return getAllTokens(s.cursorWithCount(false, n.Start(), n.End(), opt(o)))
}

// GetLastTokens gets the last tokens of the node.
func (s *tokenStore) GetLastTokens(n Ranged, o ...*Opts) []*ast.Token {
	return reverse(getAllTokens(s.cursorWithCount(true, n.Start(), n.End(), opt(o))))
}

// GetTokensBefore gets the tokens that precede a node or token.
func (s *tokenStore) GetTokensBefore(n Ranged, o ...*Opts) []*ast.Token {
	return reverse(getAllTokens(s.cursorWithCount(true, -1, n.Start(), opt(o))))
}

// GetTokensAfter gets the tokens that follow a node or token.
func (s *tokenStore) GetTokensAfter(n Ranged, o ...*Opts) []*ast.Token {
	return getAllTokens(s.cursorWithCount(false, n.End(), -1, opt(o)))
}

// GetFirstTokensBetween gets the first tokens between two non-overlapping nodes.
func (s *tokenStore) GetFirstTokensBetween(left, right Ranged, o ...*Opts) []*ast.Token {
	return getAllTokens(s.cursorWithCount(false, left.End(), right.Start(), opt(o)))
}

// GetLastTokensBetween gets the last tokens between two non-overlapping nodes.
func (s *tokenStore) GetLastTokensBetween(left, right Ranged, o ...*Opts) []*ast.Token {
	return reverse(getAllTokens(s.cursorWithCount(true, left.End(), right.Start(), opt(o))))
}

// GetTokens gets all tokens of the node, with beforeCount and afterCount more around it
// (getTokens(node, beforeCount, afterCount)).
func (s *tokenStore) GetTokens(n Ranged, padding ...int) []*ast.Token {
	return getAllTokens(s.paddingCursor(n.Start(), n.End(), padding))
}

// GetTokensOpts is getTokens(node, options) with an options object.
func (s *tokenStore) GetTokensOpts(n Ranged, o *Opts) []*ast.Token {
	return getAllTokens(s.cursorWithCount(false, n.Start(), n.End(), o))
}

// GetTokensBetween gets the tokens between two non-overlapping nodes, padding more on each
// side (getTokensBetween(left, right, padding)).
func (s *tokenStore) GetTokensBetween(left, right Ranged, padding ...int) []*ast.Token {
	if len(padding) == 1 {
		padding = []int{padding[0], padding[0]}
	}
	return getAllTokens(s.paddingCursor(left.End(), right.Start(), padding))
}

// GetTokensBetweenOpts is getTokensBetween(left, right, options) with an options object.
func (s *tokenStore) GetTokensBetweenOpts(left, right Ranged, o *Opts) []*ast.Token {
	return getAllTokens(s.cursorWithCount(false, left.End(), right.Start(), o))
}

// paddingCursor is createCursorWithPadding for numeric (or absent) counts.
func (s *tokenStore) paddingCursor(startLoc, endLoc int, padding []int) cursor {
	c := newForwardTokenCursor(s.tokens, s.indexMap, startLoc, endLoc)
	if len(padding) == 0 {
		return c
	}
	before, after := padding[0], 0
	if len(padding) > 1 {
		after = padding[1]
	}
	c.index = max(0, c.index-before)
	c.indexEnd = min(len(s.tokens)-1, c.indexEnd+after)
	return c
}

// CommentsExistBetween checks whether any comments exist between two nodes.
func (s *tokenStore) CommentsExistBetween(left, right Ranged) bool {
	index := search(s.comments, left.End())
	return index < len(s.comments) && s.comments[index].Range[1] <= right.Start()
}

func getAdjacentCommentTokensFromCursor(c cursor) []*ast.Token {
	tokens := []*ast.Token{}
	current := getOneToken(c)
	for current != nil && current.IsComment() {
		tokens = append(tokens, current)
		current = getOneToken(c)
	}
	return tokens
}

// GetCommentsBefore gets all comment tokens directly before the node or token.
func (s *tokenStore) GetCommentsBefore(n Ranged) []*ast.Token {
	c := s.cursorWithCount(true, -1, n.Start(), IncludeComments)
	return reverse(getAdjacentCommentTokensFromCursor(c))
}

// GetCommentsAfter gets all comment tokens directly after the node or token.
func (s *tokenStore) GetCommentsAfter(n Ranged) []*ast.Token {
	c := s.cursorWithCount(false, n.End(), -1, IncludeComments)
	return getAdjacentCommentTokensFromCursor(c)
}

// GetCommentsInside gets all comment tokens inside the node.
func (s *tokenStore) GetCommentsInside(n Ranged) []*ast.Token {
	return s.GetTokensOpts(n, &Opts{IncludeComments: true, Filter: (*ast.Token).IsComment})
}

func reverse(t []*ast.Token) []*ast.Token {
	for i, j := 0, len(t)-1; i < j; i, j = i+1, j-1 {
		t[i], t[j] = t[j], t[i]
	}
	return t
}
