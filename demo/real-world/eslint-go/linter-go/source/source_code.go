// Ports eslint/lib/languages/js/source-code/source-code.js (ESLint 10.15.0), with
// lib/shared/ast-utils.js's line break and shebang patterns.

// Package source is ESLint's SourceCode for JavaScript: the text, lines and locations, the
// token store, scopes, inline configuration comments and globals, and the traversal steps
// (node visits interleaved with the code path analyzer's events).
package source

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/jsval"
	"eslintgo/scope"
)

// GlobalEntry is one global of conf/globals.js: its name and whether it is writable.
type GlobalEntry struct {
	Name     string
	Writable bool
}

// SourceCode is ESLint's SourceCode.
type SourceCode struct {
	tokenStore

	// Text is the source text without a BOM; Units is the same as UTF-16 code units, which
	// every range and column counts.
	Text  string
	Units []uint16
	// HasBOM says whether the text had a BOM.
	HasBOM bool
	AST    *ast.Node
	// ParserServices is parserServices: espree gives none.
	ParserServices map[string]any
	ScopeManager   *scope.ScopeManager
	VisitorKeys    map[string][]string
	// TokensAndComments are the tokens and comments in order.
	TokensAndComments []*ast.Token
	// Lines are the lines of Text (split at \r\n, \r, \n, U+2028, U+2029).
	Lines []string
	// LineStartIndices are the UTF-16 offsets of each line's start.
	LineStartIndices []int

	scopeCache      map[*ast.Node]*scope.Scope
	isGlobalRefMemo map[*ast.Node]bool
	configNodes     []*ast.Token
	configNodesDone bool
	disableDirs     *DisableDirectives

	configGlobals     []GlobalSetting
	inlineGlobals     []inlineGlobal
	exportedVariables []string
	varsSet           struct{ inline, exported bool }

	steps []Step
}

// GlobalSetting is a configured global: its name and normalized value ("readonly",
// "writable" or "off").
type GlobalSetting struct {
	Name  string
	Value string
}

type inlineGlobal struct {
	name     string
	comments []*ast.Token
	value    string
}

// New is `new SourceCode({text, ast, hasBOM, parserServices, scopeManager, visitorKeys})`.
// text may start with a BOM; the AST's tokens and comments must be set. A leading comment
// that is the shebang gets type "Shebang", as the JavaScript does.
func New(text string, program *ast.Node, hasBOM bool, scopeManager *scope.ScopeManager) *SourceCode {
	s := &SourceCode{
		tokenStore:      newTokenStore(program.Tokens, program.Comments),
		AST:             program,
		ParserServices:  map[string]any{},
		ScopeManager:    scopeManager,
		VisitorKeys:     ast.VisitorKeys,
		scopeCache:      map[*ast.Node]*scope.Scope{},
		isGlobalRefMemo: map[*ast.Node]bool{},
	}
	textHasBOM := strings.HasPrefix(text, "\uFEFF")
	s.HasBOM = textHasBOM || hasBOM
	if textHasBOM {
		text = text[len("\uFEFF"):]
	}
	s.Text = text
	s.Units = ast.UTF16(text)

	// shebang
	if m, ok := matchShebang(s.Units); ok && len(program.Comments) > 0 && program.Comments[0].Value == m {
		program.Comments[0].Type = "Shebang"
	}
	s.TokensAndComments = sortedMerge(program.Tokens, program.Comments)

	s.LineStartIndices = []int{0}
	u := s.Units
	lineStart := 0
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c == '\r' || c == '\n' || c == 0x2028 || c == 0x2029 {
			s.Lines = append(s.Lines, s.Slice(lineStart, i))
			end := i + 1
			if c == '\r' && i+1 < len(u) && u[i+1] == '\n' {
				end++
				i++
			}
			lineStart = end
			s.LineStartIndices = append(s.LineStartIndices, end)
		}
	}
	s.Lines = append(s.Lines, s.Slice(lineStart, len(u)))
	return s
}

// matchShebang is astUtils.shebangPattern (/^#!([^\r\n  ]*)/u): the captured text.
func matchShebang(u []uint16) (string, bool) {
	if len(u) < 2 || u[0] != '#' || u[1] != '!' {
		return "", false
	}
	i := 2
	for i < len(u) && u[i] != '\r' && u[i] != '\n' && u[i] != 0x2028 && u[i] != 0x2029 {
		i++
	}
	return string(ast.WTF8(nil, u[2:i])), true
}

func sortedMerge(tokens, comments []*ast.Token) []*ast.Token {
	result := make([]*ast.Token, 0, len(tokens)+len(comments))
	ti, ci := 0, 0
	for ti < len(tokens) || ci < len(comments) {
		if ci >= len(comments) || (ti < len(tokens) && tokens[ti].Range[0] < comments[ci].Range[0]) {
			result = append(result, tokens[ti])
			ti++
		} else {
			result = append(result, comments[ci])
			ci++
		}
	}
	return result
}

// Slice is this.text.slice(start, end) for 0 <= start <= end <= len(Units) (clamped).
func (s *SourceCode) Slice(start, end int) string {
	start = max(0, min(start, len(s.Units)))
	end = max(start, min(end, len(s.Units)))
	return string(ast.WTF8(nil, s.Units[start:end]))
}

// Len is this.text.length.
func (s *SourceCode) Len() int { return len(s.Units) }

// GetText is getText(node, beforeCount, afterCount); with a nil node, the whole text.
func (s *SourceCode) GetText(node Ranged, counts ...int) string {
	if node == nil {
		return s.Text
	}
	before, after := 0, 0
	if len(counts) > 0 {
		before = counts[0]
	}
	if len(counts) > 1 {
		after = counts[1]
	}
	return s.Slice(max(node.Start()-before, 0), node.End()+after)
}

// GetLines is getLines().
func (s *SourceCode) GetLines() []string { return s.Lines }

// GetAllComments is getAllComments().
func (s *SourceCode) GetAllComments() []*ast.Token { return s.AST.Comments }

// GetNodeByRangeIndex is getNodeByRangeIndex(index): the deepest node containing index.
func (s *SourceCode) GetNodeByRangeIndex(index int) *ast.Node {
	var result *ast.Node
	var walk func(n *ast.Node) bool // returns false to break
	walk = func(n *ast.Node) bool {
		if n.Range[0] <= index && index < n.Range[1] {
			result = n
		} else {
			return true // skip
		}
		cont := true
		n.EachChild(func(c *ast.Node) {
			if cont {
				cont = walk(c)
			}
		})
		if !cont {
			return false
		}
		return n != result
	}
	walk(s.AST)
	return result
}

func nodesOrTokensOverlap(first, second Ranged) bool {
	return (first.Start() <= second.Start() && first.End() >= second.Start()) ||
		(second.Start() <= first.Start() && second.End() >= first.Start())
}

// IsSpaceBetween is isSpaceBetween(first, second).
func (s *SourceCode) IsSpaceBetween(first, second Ranged) bool {
	if nodesOrTokensOverlap(first, second) {
		return false
	}
	start, end := first, second
	if !(first.End() <= second.Start()) {
		start, end = second, first
	}
	var firstToken, finalToken Ranged = start, end
	if t := s.GetLastToken(start); t != nil {
		firstToken = t
	}
	if t := s.GetFirstToken(end); t != nil {
		finalToken = t
	}
	current := firstToken
	for !sameRanged(current, finalToken) {
		next := s.GetTokenAfter(current, IncludeComments)
		if current.End() != next.Range[0] {
			return true
		}
		current = next
	}
	return false
}

func sameRanged(a, b Ranged) bool {
	if ta, ok := a.(*ast.Token); ok {
		tb, ok := b.(*ast.Token)
		return ok && ta == tb
	}
	if na, ok := a.(*ast.Node); ok {
		nb, ok := b.(*ast.Node)
		return ok && na == nb
	}
	return a == b
}

func findLineNumberBinarySearch(lineStartIndices []int, target int) int {
	low, high := 0, len(lineStartIndices)
	for low < high {
		mid := (low + high) / 2
		if target < lineStartIndices[mid] {
			high = mid
		} else {
			low = mid + 1
		}
	}
	return low
}

// GetLocFromIndex is getLocFromIndex(index). It panics with the JavaScript's RangeError text
// for an index out of range.
func (s *SourceCode) GetLocFromIndex(index int) ast.Position {
	if index < 0 || index > len(s.Units) {
		panic("RangeError: Index out of range")
	}
	if index == len(s.Units) {
		return ast.Position{Line: len(s.Lines), Column: len(ast.UTF16(s.Lines[len(s.Lines)-1]))}
	}
	var lineNumber int
	if index >= s.LineStartIndices[len(s.LineStartIndices)-1] {
		lineNumber = len(s.LineStartIndices)
	} else {
		lineNumber = findLineNumberBinarySearch(s.LineStartIndices, index)
	}
	return ast.Position{Line: lineNumber, Column: index - s.LineStartIndices[lineNumber-1]}
}

// GetIndexFromLoc is getIndexFromLoc(loc). It panics on a location out of range.
func (s *SourceCode) GetIndexFromLoc(loc ast.Position) int {
	if loc.Line <= 0 || loc.Line > len(s.LineStartIndices) || loc.Column < 0 {
		panic("RangeError: location out of range")
	}
	lineStartIndex := s.LineStartIndices[loc.Line-1]
	lineEndIndex := len(s.Units)
	if loc.Line != len(s.LineStartIndices) {
		lineEndIndex = s.LineStartIndices[loc.Line]
	}
	positionIndex := lineStartIndex + loc.Column
	if (loc.Line == len(s.LineStartIndices) && positionIndex > lineEndIndex) ||
		(loc.Line < len(s.LineStartIndices) && positionIndex >= lineEndIndex) {
		panic("RangeError: column out of range")
	}
	return positionIndex
}

// GetScope is getScope(node): the innermost scope containing node.
func (s *SourceCode) GetScope(currentNode *ast.Node) *scope.Scope {
	if sc, ok := s.scopeCache[currentNode]; ok {
		return sc
	}
	inner := currentNode.Type != "Program"
	for node := currentNode; node != nil; node = node.Parent {
		if sc := s.ScopeManager.Acquire(node, inner); sc != nil {
			if sc.Type == "function-expression-name" {
				s.scopeCache[currentNode] = sc.ChildScopes[0]
				return sc.ChildScopes[0]
			}
			s.scopeCache[currentNode] = sc
			return sc
		}
	}
	s.scopeCache[currentNode] = s.ScopeManager.Scopes[0]
	return s.ScopeManager.Scopes[0]
}

// GetDeclaredVariables is getDeclaredVariables(node).
func (s *SourceCode) GetDeclaredVariables(node *ast.Node) []*scope.Variable {
	return s.ScopeManager.GetDeclaredVariables(node)
}

// GetAncestors is getAncestors(node): from the root to the parent.
func (s *SourceCode) GetAncestors(node *ast.Node) []*ast.Node {
	var out []*ast.Node
	for a := node.Parent; a != nil; a = a.Parent {
		out = append(out, a)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if out == nil {
		out = []*ast.Node{}
	}
	return out
}

// IsGlobalReference is isGlobalReference(node).
func (s *SourceCode) IsGlobalReference(node *ast.Node) bool {
	if r, ok := s.isGlobalRefMemo[node]; ok {
		return r
	}
	result := false
	if node.Type == "Identifier" {
		v := s.ScopeManager.Scopes[0].Set[node.Name]
		if v != nil && len(v.Defs) == 0 {
			for _, ref := range v.References {
				if ref.Identifier == node {
					result = true
					break
				}
			}
		}
	}
	s.isGlobalRefMemo[node] = result
	return result
}

// GetLoc is getLoc(nodeOrToken).
func (s *SourceCode) GetLoc(n any) ast.SourceLocation {
	switch x := n.(type) {
	case *ast.Node:
		return x.Loc
	case *ast.Token:
		return x.Loc
	}
	panic("source: GetLoc of a value without loc")
}

// GetRange is getRange(nodeOrToken).
func (s *SourceCode) GetRange(n Ranged) [2]int { return [2]int{n.Start(), n.End()} }

// MarkVariableAsUsed is markVariableAsUsed(name, refNode); refNode nil means the Program.
func (s *SourceCode) MarkVariableAsUsed(name string, refNode *ast.Node) bool {
	if refNode == nil {
		refNode = s.AST
	}
	currentScope := s.GetScope(refNode)
	initialScope := currentScope
	if currentScope.Type == "global" && len(currentScope.ChildScopes) > 0 && currentScope.ChildScopes[0].Block == s.AST {
		initialScope = currentScope.ChildScopes[0]
	}
	for sc := initialScope; sc != nil; sc = sc.Upper {
		for _, v := range sc.Variables {
			if v.Name == name {
				v.EslintUsed = true
				return true
			}
		}
	}
	return false
}

// GetInlineConfigNodes is getInlineConfigNodes(): the comments that are directives.
func (s *SourceCode) GetInlineConfigNodes() []*ast.Token {
	if s.configNodesDone {
		return s.configNodes
	}
	s.configNodesDone = true
	for _, comment := range s.AST.Comments {
		if comment.Type == "Shebang" {
			continue
		}
		d, ok := ParseDirective(comment.Value)
		if !ok || !IsDirectiveLabel(d.Label) {
			continue
		}
		if comment.Type != "Line" || d.Label == "eslint-disable-line" || d.Label == "eslint-disable-next-line" {
			s.configNodes = append(s.configNodes, comment)
		}
	}
	return s.configNodes
}

// Directive is plugin-kit's Directive: a disable directive comment.
type Directive struct {
	Type          string // "disable", "enable", "disable-line", "disable-next-line"
	Node          *ast.Token
	Value         string
	Justification string
}

// Problem is a problem found while reading directives: ruleId is always null.
type Problem struct {
	Message string
	Loc     ast.SourceLocation
}

// DisableDirectives is getDisableDirectives()'s result.
type DisableDirectives struct {
	Problems   []Problem
	Directives []*Directive
}

// GetDisableDirectives is getDisableDirectives().
func (s *SourceCode) GetDisableDirectives() *DisableDirectives {
	if s.disableDirs != nil {
		return s.disableDirs
	}
	res := &DisableDirectives{}
	for _, comment := range s.GetInlineConfigNodes() {
		d, _ := ParseDirective(comment.Value)
		lineCommentSupported := d.Label == "eslint-disable-line" || d.Label == "eslint-disable-next-line"
		if comment.Type == "Line" && !lineCommentSupported {
			continue
		}
		if d.Label == "eslint-disable-line" && comment.Loc.Start.Line != comment.Loc.End.Line {
			res.Problems = append(res.Problems, Problem{Message: d.Label + " comment should not span multiple lines.", Loc: comment.Loc})
			continue
		}
		switch d.Label {
		case "eslint-disable", "eslint-enable", "eslint-disable-next-line", "eslint-disable-line":
			res.Directives = append(res.Directives, &Directive{Type: d.Label[len("eslint-"):], Node: comment, Value: d.Value, Justification: d.Justification})
		}
	}
	s.disableDirs = res
	return res
}

// LanguageOptions are the language options applyLanguageOptions reads.
type LanguageOptions struct {
	EcmaVersion int    // normalized: 3, 5, 2015...2026
	SourceType  string // "script", "module", "commonjs"
	// Globals are languageOptions.globals in key order, with their raw values
	// (true/false/null or strings).
	Globals []RawGlobal
}

// RawGlobal is a configured global with its value as configured.
type RawGlobal struct {
	Name  string
	Value any
}

// GetGlobalsForEcmaVersion is getGlobalsForEcmaVersion.
func GetGlobalsForEcmaVersion(ecmaVersion int) []GlobalEntry {
	switch ecmaVersion {
	case 3:
		return confGlobals["es3"]
	case 5:
		return confGlobals["es5"]
	}
	if ecmaVersion < 2015 {
		ecmaVersion += 2009
	}
	return confGlobals["es"+jsval.NumberToString(float64(ecmaVersion))]
}

// NormalizeConfigGlobal is normalizeConfigGlobal; ok is false for an invalid value, whose
// message is `'<value>' is not a valid configuration for a global (use 'readonly', 'writable', or 'off')`.
func NormalizeConfigGlobal(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		switch x {
		case "off":
			return "off", true
		case "true", "writeable", "writable":
			return "writable", true
		case "false", "readable", "readonly":
			return "readonly", true
		}
	case bool:
		if x {
			return "writable", true
		}
		return "readonly", true
	case nil:
		return "readonly", true
	}
	return "", false
}

// ApplyLanguageOptions is applyLanguageOptions(languageOptions). It returns false with the
// JavaScript's error message when a configured global has an invalid value (the JavaScript
// throws).
func (s *SourceCode) ApplyLanguageOptions(lo LanguageOptions) (string, bool) {
	var raw []RawGlobal
	for _, g := range GetGlobalsForEcmaVersion(lo.EcmaVersion) {
		raw = append(raw, RawGlobal{g.Name, g.Writable})
	}
	if lo.SourceType == "commonjs" {
		for _, g := range confGlobals["commonjs"] {
			raw = append(raw, RawGlobal{g.Name, g.Writable})
		}
	}
	raw = append(raw, lo.Globals...)
	var out []GlobalSetting
	// Object.assign semantics: first position, last value.
	vals := map[string]any{}
	var order []string
	for _, g := range raw {
		if _, ok := vals[g.Name]; !ok {
			order = append(order, g.Name)
		}
		vals[g.Name] = g.Value
	}
	for _, name := range order {
		norm, ok := NormalizeConfigGlobal(vals[name])
		if !ok {
			return "'" + jsval.ToString(vals[name]) + "' is not a valid configuration for a global (use 'readonly', 'writable', or 'off')", false
		}
		out = append(out, GlobalSetting{name, norm})
	}
	s.configGlobals = out
	return "", true
}

// InlineConfig is one `/* eslint ... */` comment's rules and its location.
type InlineConfig struct {
	// Rules are the rule settings, in the order levn or JSON.parse gave them.
	Rules *jsval.Object
	Loc   ast.SourceLocation
}

// InlineConfigResult is applyInlineConfig()'s result.
type InlineConfigResult struct {
	Configs  []InlineConfig
	Problems []Problem
}

// ParseJSONLikeConfig is ConfigCommentParser#parseJSONLikeConfig; it is set by the linter
// (it needs levn and V8's JSON.parse messages). ok false gives the problem message; err is
// for what the port cannot answer.
var ParseJSONLikeConfig func(value string) (config *jsval.Object, problem string, err error)

// ApplyInlineConfig is applyInlineConfig(). err reports something the port does not answer.
func (s *SourceCode) ApplyInlineConfig() (*InlineConfigResult, error) {
	res := &InlineConfigResult{}
	exportedSeen := map[string]bool{}
	inlineIndex := map[string]int{}
	s.inlineGlobals = nil
	s.exportedVariables = nil
	for _, comment := range s.GetInlineConfigNodes() {
		d, _ := ParseDirective(comment.Value)
		switch d.Label {
		case "exported":
			for _, name := range ParseListConfig(d.Value) {
				if !exportedSeen[name] {
					exportedSeen[name] = true
					s.exportedVariables = append(s.exportedVariables, name)
				}
			}
		case "globals", "global":
			for _, e := range ParseStringConfig(d.Value) {
				var v any = e.Value
				if e.IsNull {
					v = nil
				}
				norm, ok := NormalizeConfigGlobal(v)
				if !ok {
					res.Problems = append(res.Problems, Problem{Loc: comment.Loc, Message: "'" + jsval.ToString(v) + "' is not a valid configuration for a global (use 'readonly', 'writable', or 'off')"})
					continue
				}
				if i, ok := inlineIndex[e.Key]; ok {
					s.inlineGlobals[i].comments = append(s.inlineGlobals[i].comments, comment)
					s.inlineGlobals[i].value = norm
				} else {
					inlineIndex[e.Key] = len(s.inlineGlobals)
					s.inlineGlobals = append(s.inlineGlobals, inlineGlobal{name: e.Key, comments: []*ast.Token{comment}, value: norm})
				}
			}
		case "eslint":
			cfg, problem, err := ParseJSONLikeConfig(d.Value)
			if err != nil {
				return nil, err
			}
			if cfg != nil {
				res.Configs = append(res.Configs, InlineConfig{Rules: cfg, Loc: comment.Loc})
			} else {
				res.Problems = append(res.Problems, Problem{Loc: comment.Loc, Message: problem})
			}
		case "eslint-env":
			res.Problems = append(res.Problems, Problem{Loc: comment.Loc, Message: "/* eslint-env */ comments are no longer supported."})
		}
	}
	s.varsSet.inline = true
	s.varsSet.exported = true
	return res, nil
}

// Finalize is finalize(): adds the configured and inline globals to the global scope and
// marks /* exported */ variables as used.
func (s *SourceCode) Finalize() {
	globalScope := s.ScopeManager.Scopes[0]
	configValue := map[string]string{}
	for _, g := range s.configGlobals {
		configValue[g.Name] = g.Value
	}
	inline := map[string]*inlineGlobal{}
	for i := range s.inlineGlobals {
		inline[s.inlineGlobals[i].name] = &s.inlineGlobals[i]
	}
	// finalGlobals: config globals then inline ones (first position, last value).
	var names []string
	final := map[string]string{}
	if len(s.inlineGlobals) == 0 {
		for _, g := range s.configGlobals {
			final[g.Name] = g.Value
			if g.Value != "off" {
				names = append(names, g.Name)
			}
		}
	} else {
		var order []string
		for _, g := range s.configGlobals {
			if _, ok := final[g.Name]; !ok {
				order = append(order, g.Name)
			}
			final[g.Name] = g.Value
		}
		for _, g := range s.inlineGlobals {
			if _, ok := final[g.name]; !ok {
				order = append(order, g.name)
			}
			final[g.name] = g.value
		}
		for _, n := range order {
			if final[n] != "off" {
				names = append(names, n)
			}
		}
	}
	s.ScopeManager.AddGlobals(names)
	for _, name := range names {
		v := globalScope.Set[name]
		v.EslintImplicitGlobalSetting = configValue[name]
		ig := inline[name]
		v.EslintExplicitGlobal = ig != nil
		if ig != nil {
			v.EslintExplicitGlobalComments = ig.comments
		} else {
			v.EslintExplicitGlobalComments = nil
		}
		w := final[name] == "writable"
		v.Writeable = &w
	}
	if s.varsSet.exported {
		for _, name := range s.exportedVariables {
			if v := globalScope.Set[name]; v != nil {
				v.EslintUsed = true
			}
		}
	}
}

// Step kinds: a node visit or a code path event call.
const (
	StepVisit = 1
	StepCall  = 2
)

// Step is one traversal step: plugin-kit's VisitNodeStep (Kind StepVisit: Target, Phase 1 on
// enter, 2 on exit) or CallMethodStep (Kind StepCall: Event and Args).
type Step struct {
	Kind   int
	Target *ast.Node
	Phase  int
	Event  string
	// Args of an event: the code path or segment(s), then the node.
	CodePath *codepath.CodePath
	Segment  *codepath.CodePathSegment
	ToSeg    *codepath.CodePathSegment // onCodePathSegmentLoop's toSegment
	Node     *ast.Node
}

type stepSink struct{ steps []Step }

func (k *stepSink) EnterNode(n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepVisit, Target: n, Phase: 1})
}
func (k *stepSink) LeaveNode(n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepVisit, Target: n, Phase: 2})
}
func (k *stepSink) OnCodePathStart(cp *codepath.CodePath, n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepCall, Event: "onCodePathStart", CodePath: cp, Node: n})
}
func (k *stepSink) OnCodePathEnd(cp *codepath.CodePath, n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepCall, Event: "onCodePathEnd", CodePath: cp, Node: n})
}
func (k *stepSink) OnCodePathSegmentStart(sg *codepath.CodePathSegment, n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepCall, Event: "onCodePathSegmentStart", Segment: sg, Node: n})
}
func (k *stepSink) OnCodePathSegmentEnd(sg *codepath.CodePathSegment, n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepCall, Event: "onCodePathSegmentEnd", Segment: sg, Node: n})
}
func (k *stepSink) OnUnreachableCodePathSegmentStart(sg *codepath.CodePathSegment, n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepCall, Event: "onUnreachableCodePathSegmentStart", Segment: sg, Node: n})
}
func (k *stepSink) OnUnreachableCodePathSegmentEnd(sg *codepath.CodePathSegment, n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepCall, Event: "onUnreachableCodePathSegmentEnd", Segment: sg, Node: n})
}
func (k *stepSink) OnCodePathSegmentLoop(from, to *codepath.CodePathSegment, n *ast.Node) {
	k.steps = append(k.steps, Step{Kind: StepCall, Event: "onCodePathSegmentLoop", Segment: from, ToSeg: to, Node: n})
}

// Traverse is traverse(): the steps of a traversal of the AST (setting each node's Parent)
// with the code path analyzer's events, computed once.
func (s *SourceCode) Traverse() []Step {
	if s.steps != nil {
		return s.steps
	}
	sink := &stepSink{}
	codepath.Traverse(s.AST, sink)
	s.steps = sink.steps
	return s.steps
}
