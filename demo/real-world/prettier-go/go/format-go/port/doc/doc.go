// Package doc is Prettier 3.10.1's document IR (src/document/builders, src/document/utilities)
// and its printer (src/document/printer), typed for Go. Every language printer of the port
// builds a Doc and prints it with PrintDocToString.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
//
// A Doc is one of: string, []Doc (an array), *Group, *Fill, *IfBreak, *IndentIfBreak, *Indent,
// *Align, *LineSuffix, *Label, *Line, and the singletons BreakParent, LineSuffixBoundary,
// Trim and Cursor. nil is the empty doc ("" in Prettier's `[]` / `""` sense).
package doc

// Doc is a document: see the package comment for the kinds.
type Doc = any

// GroupID is a group's id (a Symbol in Prettier): compared by identity.
type GroupID struct{ name string }

// NewID returns a fresh group id.
func NewID(name string) *GroupID { return &GroupID{name: name} }

// Group is `group(contents, {shouldBreak, id, expandedStates})`.
type Group struct {
	Contents       Doc
	Break          bool
	ID             *GroupID
	ExpandedStates []Doc
}

// Fill is `fill(parts)`: content and separators alternating.
type Fill struct {
	Parts []Doc
}

// IfBreak is `ifBreak(breakContents, flatContents, {groupId})`.
type IfBreak struct {
	BreakContents Doc
	FlatContents  Doc
	GroupID       *GroupID
}

// IndentIfBreak is `indentIfBreak(contents, {groupId, negate})`.
type IndentIfBreak struct {
	Contents Doc
	GroupID  *GroupID
	Negate   bool
}

// Indent is `indent(contents)`.
type Indent struct{ Contents Doc }

// AlignKind says what an Align adds.
type AlignKind int

const (
	// AlignWidth adds N spaces (or a dedent when N < 0).
	AlignWidth AlignKind = iota
	// AlignString adds the string S.
	AlignString
	// AlignRoot is markAsRoot.
	AlignRoot
	// AlignDedentToRoot is dedentToRoot (n = -Infinity).
	AlignDedentToRoot
)

// Align is `align(n, contents)`.
type Align struct {
	Kind     AlignKind
	N        int
	S        string
	Contents Doc
}

// LineSuffix is `lineSuffix(contents)`.
type LineSuffix struct{ Contents Doc }

// Label is `label(label, contents)`.
type Label struct {
	Label    string
	Contents Doc
}

// Line is a line break: soft, hard or literal.
type Line struct {
	Soft    bool
	Hard    bool
	Literal bool
}

type singleton int

const (
	breakParentKind singleton = iota + 1
	lineSuffixBoundaryKind
	trimKind
	cursorKind
)

// The singletons.
var (
	BreakParent        Doc = breakParentKind
	LineSuffixBoundary Doc = lineSuffixBoundaryKind
	Trim               Doc = trimKind
	Cursor             Doc = cursorKind
)

var (
	lineDoc                       = &Line{}
	softlineDoc                   = &Line{Soft: true}
	hardlineWithoutBreakParentDoc = &Line{Hard: true}
	literallineWithoutBreakParent = &Line{Hard: true, Literal: true}
)

// The line builders.
var (
	LineD                         Doc = lineDoc
	Softline                      Doc = softlineDoc
	HardlineWithoutBreakParent    Doc = hardlineWithoutBreakParentDoc
	LiterallineWithoutBreakParent Doc = literallineWithoutBreakParent
	Hardline                      Doc = []Doc{hardlineWithoutBreakParentDoc, BreakParent}
	Literalline                   Doc = []Doc{literallineWithoutBreakParent, BreakParent}
)

// Line returns `line`.
func LineB() Doc { return lineDoc }

// GroupB is `group(contents)`.
func GroupB(contents Doc) *Group { return &Group{Contents: contents} }

// GroupOpts is `group(contents, opts)`.
func GroupOpts(contents Doc, shouldBreak bool, id *GroupID) *Group {
	return &Group{Contents: contents, Break: shouldBreak, ID: id}
}

// ConditionalGroup is `conditionalGroup(states, opts)`.
func ConditionalGroup(states []Doc, shouldBreak bool) *Group {
	return &Group{Contents: states[0], ExpandedStates: states, Break: shouldBreak}
}

// IndentB is `indent(contents)`.
func IndentB(contents Doc) Doc { return &Indent{Contents: contents} }

// AlignN is `align(n, contents)` with a number.
func AlignN(n int, contents Doc) Doc { return &Align{Kind: AlignWidth, N: n, Contents: contents} }

// AlignS is `align(string, contents)`.
func AlignS(s string, contents Doc) Doc { return &Align{Kind: AlignString, S: s, Contents: contents} }

// Dedent is `dedent(contents)` (align(-1)).
func Dedent(contents Doc) Doc { return &Align{Kind: AlignWidth, N: -1, Contents: contents} }

// DedentToRoot is `dedentToRoot(contents)`.
func DedentToRoot(contents Doc) Doc { return &Align{Kind: AlignDedentToRoot, Contents: contents} }

// MarkAsRoot is `markAsRoot(contents)`.
func MarkAsRoot(contents Doc) Doc { return &Align{Kind: AlignRoot, Contents: contents} }

// FillB is `fill(parts)`.
func FillB(parts []Doc) *Fill { return &Fill{Parts: parts} }

// IfBreakB is `ifBreak(breakContents, flatContents)`.
func IfBreakB(breakContents, flatContents Doc) *IfBreak {
	return &IfBreak{BreakContents: breakContents, FlatContents: flatContents}
}

// IfBreakID is `ifBreak(breakContents, flatContents, {groupId})`.
func IfBreakID(breakContents, flatContents Doc, id *GroupID) *IfBreak {
	return &IfBreak{BreakContents: breakContents, FlatContents: flatContents, GroupID: id}
}

// IndentIfBreakB is `indentIfBreak(contents, {groupId, negate})`.
func IndentIfBreakB(contents Doc, id *GroupID, negate bool) Doc {
	return &IndentIfBreak{Contents: contents, GroupID: id, Negate: negate}
}

// LineSuffixB is `lineSuffix(contents)`.
func LineSuffixB(contents Doc) Doc { return &LineSuffix{Contents: contents} }

// LabelB is `label(label, contents)`: no label gives the contents back.
func LabelB(label string, contents Doc) Doc {
	if label == "" {
		return contents
	}
	return &Label{Label: label, Contents: contents}
}

// Join is `join(separator, docs)`.
func Join(sep Doc, docs []Doc) []Doc {
	out := make([]Doc, 0, len(docs)*2)
	for i, d := range docs {
		if i > 0 {
			out = append(out, sep)
		}
		out = append(out, d)
	}
	return out
}

// Concat makes an array doc.
func Concat(parts ...Doc) []Doc { return parts }

// IsLine reports whether d is a *Line.
func IsLine(d Doc) bool { _, ok := d.(*Line); return ok }
