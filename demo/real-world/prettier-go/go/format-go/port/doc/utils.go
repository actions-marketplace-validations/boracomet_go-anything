package doc

import "strings"

// src/document/utilities/traverse-doc.js and index.js.

type exitMarker struct{ d Doc }

// TraverseDoc walks d depth first, calling onEnter (false skips the children) and onExit.
func TraverseDoc(d Doc, onEnter func(Doc) bool, onExit func(Doc), conditionalGroups bool) {
	stack := []Doc{d}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if m, ok := cur.(exitMarker); ok {
			onExit(m.d)
			continue
		}
		if cur == nil {
			continue
		}
		if onExit != nil {
			stack = append(stack, exitMarker{cur})
		}
		if onEnter != nil && !onEnter(cur) {
			continue
		}
		switch v := cur.(type) {
		case []Doc:
			for i := len(v) - 1; i >= 0; i-- {
				stack = append(stack, v[i])
			}
		case *Fill:
			for i := len(v.Parts) - 1; i >= 0; i-- {
				stack = append(stack, v.Parts[i])
			}
		case *IfBreak:
			stack = append(stack, v.FlatContents, v.BreakContents)
		case *Group:
			if conditionalGroups && v.ExpandedStates != nil {
				for i := len(v.ExpandedStates) - 1; i >= 0; i-- {
					stack = append(stack, v.ExpandedStates[i])
				}
			} else {
				stack = append(stack, v.Contents)
			}
		case *Align:
			stack = append(stack, v.Contents)
		case *Indent:
			stack = append(stack, v.Contents)
		case *IndentIfBreak:
			stack = append(stack, v.Contents)
		case *Label:
			stack = append(stack, v.Contents)
		case *LineSuffix:
			stack = append(stack, v.Contents)
		}
	}
}

// FindInDoc returns the first non-nil result of fn, or def.
func FindInDoc(d Doc, fn func(Doc) (bool, bool), def bool) bool {
	result := def
	done := false
	TraverseDoc(d, func(x Doc) bool {
		if done {
			return false
		}
		if v, ok := fn(x); ok {
			done = true
			result = v
		}
		return true
	}, nil, false)
	return result
}

// WillBreak is willBreak.
func WillBreak(d Doc) bool {
	return FindInDoc(d, func(x Doc) (bool, bool) {
		switch v := x.(type) {
		case *Group:
			if v.Break {
				return true, true
			}
		case *Line:
			if v.Hard {
				return true, true
			}
		case singleton:
			if v == breakParentKind {
				return true, true
			}
		}
		return false, false
	}, false)
}

// CanBreak is canBreak.
func CanBreak(d Doc) bool {
	return FindInDoc(d, func(x Doc) (bool, bool) {
		if _, ok := x.(*Line); ok {
			return true, true
		}
		return false, false
	}, false)
}

func breakParentGroup(stack []*Group) {
	if len(stack) > 0 {
		g := stack[len(stack)-1]
		if g.ExpandedStates == nil && !g.Break {
			g.Break = true
		}
	}
}

// PropagateBreaks is propagateBreaks: marks every group holding a hard break as broken.
func PropagateBreaks(d Doc) {
	visited := map[*Group]bool{}
	var stack []*Group
	TraverseDoc(d, func(x Doc) bool {
		if x == BreakParent {
			breakParentGroup(stack)
		}
		if g, ok := x.(*Group); ok {
			stack = append(stack, g)
			if visited[g] {
				return false
			}
			visited[g] = true
		}
		return true
	}, func(x Doc) {
		if _, ok := x.(*Group); ok {
			g := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if g.Break {
				breakParentGroup(stack)
			}
		}
	}, true)
}

// MapDoc is mapDoc: rebuilds d bottom up through cb, sharing results for shared subtrees.
func MapDoc(d Doc, cb func(Doc) Doc) Doc {
	mapped := map[any]Doc{}
	var rec func(Doc) Doc
	rec = func(d Doc) Doc {
		var k any
		switch v := d.(type) {
		case *Group, *Fill, *IfBreak, *Align, *Indent, *IndentIfBreak, *Label, *LineSuffix:
			k = v
		case []Doc:
			if len(v) > 0 {
				k = &v[0]
			}
		}
		if k != nil {
			if r, ok := mapped[k]; ok {
				return r
			}
		}
		var r Doc
		switch v := d.(type) {
		case []Doc:
			parts := make([]Doc, len(v))
			for i, p := range v {
				parts[i] = rec(p)
			}
			r = cb(parts)
		case *Fill:
			parts := make([]Doc, len(v.Parts))
			for i, p := range v.Parts {
				parts[i] = rec(p)
			}
			r = cb(&Fill{Parts: parts})
		case *IfBreak:
			c := *v
			c.BreakContents = rec(v.BreakContents)
			c.FlatContents = rec(v.FlatContents)
			r = cb(&c)
		case *Group:
			c := *v
			if v.ExpandedStates != nil {
				c.ExpandedStates = make([]Doc, len(v.ExpandedStates))
				for i, s := range v.ExpandedStates {
					c.ExpandedStates[i] = rec(s)
				}
				c.Contents = c.ExpandedStates[0]
			} else {
				c.Contents = rec(v.Contents)
			}
			r = cb(&c)
		case *Align:
			c := *v
			c.Contents = rec(v.Contents)
			r = cb(&c)
		case *Indent:
			r = cb(&Indent{Contents: rec(v.Contents)})
		case *IndentIfBreak:
			c := *v
			c.Contents = rec(v.Contents)
			r = cb(&c)
		case *Label:
			c := *v
			c.Contents = rec(v.Contents)
			r = cb(&c)
		case *LineSuffix:
			r = cb(&LineSuffix{Contents: rec(v.Contents)})
		default:
			r = cb(d)
		}
		if k != nil {
			mapped[k] = r
		}
		return r
	}
	return rec(d)
}

// RemoveLines is removeLines.
func RemoveLines(d Doc) Doc {
	return MapDoc(d, func(x Doc) Doc {
		if l, ok := x.(*Line); ok && !l.Hard {
			if l.Soft {
				return ""
			}
			return " "
		}
		if ib, ok := x.(*IfBreak); ok {
			return ib.FlatContents
		}
		return x
	})
}

func isEmptyString(d Doc) bool {
	if d == nil {
		return true
	}
	s, ok := d.(string)
	return ok && s == ""
}

// truthy is JavaScript truthiness of a doc: "" and undefined are falsy, arrays are truthy.
func truthy(d Doc) bool {
	if d == nil {
		return false
	}
	if s, ok := d.(string); ok {
		return s != ""
	}
	return true
}

func cleanDocFn(d Doc) Doc {
	switch v := d.(type) {
	case *Fill:
		all := true
		for _, p := range v.Parts {
			if !isEmptyString(p) {
				all = false
				break
			}
		}
		if all {
			return ""
		}
		if len(v.Parts) == 1 {
			return v.Parts[0]
		}
	case *Group:
		if !truthy(v.Contents) && v.ID == nil && !v.Break && v.ExpandedStates == nil {
			return ""
		}
		if c, ok := v.Contents.(*Group); ok && c.ID == v.ID && c.Break == v.Break && c.ExpandedStates == nil && v.ExpandedStates == nil {
			return c
		}
	case *Align:
		if !truthy(v.Contents) {
			return ""
		}
	case *Indent:
		if !truthy(v.Contents) {
			return ""
		}
	case *IndentIfBreak:
		if !truthy(v.Contents) {
			return ""
		}
	case *LineSuffix:
		if !truthy(v.Contents) {
			return ""
		}
	case *IfBreak:
		if !truthy(v.FlatContents) && !truthy(v.BreakContents) {
			return ""
		}
	case []Doc:
		var parts []Doc
		for _, part := range v {
			if !truthy(part) {
				continue
			}
			var cur Doc
			var rest []Doc
			if arr, ok := part.([]Doc); ok {
				if len(arr) == 0 {
					// `[currentPart] = []` gives undefined, pushed as is.
					parts = append(parts, nil)
					continue
				}
				cur, rest = arr[0], arr[1:]
			} else {
				cur = part
			}
			if s, ok := cur.(string); ok && len(parts) > 0 {
				if last, ok := parts[len(parts)-1].(string); ok {
					parts[len(parts)-1] = last + s
					parts = append(parts, rest...)
					continue
				}
			}
			parts = append(parts, cur)
			parts = append(parts, rest...)
		}
		if len(parts) == 0 {
			return ""
		}
		if len(parts) == 1 {
			return parts[0]
		}
		return parts
	}
	return d
}

// CleanDoc is cleanDoc.
func CleanDoc(d Doc) Doc { return MapDoc(d, cleanDocFn) }

func stripTrailingHardlineFromParts(parts []Doc) []Doc {
	parts = append([]Doc(nil), parts...)
	for len(parts) >= 2 {
		_, isLine := parts[len(parts)-2].(*Line)
		if isLine && parts[len(parts)-1] == BreakParent {
			parts = parts[:len(parts)-2]
		} else {
			break
		}
	}
	if len(parts) > 0 {
		parts[len(parts)-1] = stripTrailingHardlineFromDoc(parts[len(parts)-1])
	}
	return parts
}

func stripTrailingHardlineFromDoc(d Doc) Doc {
	switch v := d.(type) {
	case *Indent:
		return &Indent{Contents: stripTrailingHardlineFromDoc(v.Contents)}
	case *IndentIfBreak:
		c := *v
		c.Contents = stripTrailingHardlineFromDoc(v.Contents)
		return &c
	case *Group:
		c := *v
		c.Contents = stripTrailingHardlineFromDoc(v.Contents)
		return &c
	case *LineSuffix:
		return &LineSuffix{Contents: stripTrailingHardlineFromDoc(v.Contents)}
	case *Label:
		c := *v
		c.Contents = stripTrailingHardlineFromDoc(v.Contents)
		return &c
	case *IfBreak:
		c := *v
		c.BreakContents = stripTrailingHardlineFromDoc(v.BreakContents)
		c.FlatContents = stripTrailingHardlineFromDoc(v.FlatContents)
		return &c
	case *Fill:
		return &Fill{Parts: stripTrailingHardlineFromParts(v.Parts)}
	case []Doc:
		return stripTrailingHardlineFromParts(v)
	case string:
		return strings.TrimRight(v, "\r\n")
	}
	return d
}

// StripTrailingHardline is stripTrailingHardline.
func StripTrailingHardline(d Doc) Doc { return stripTrailingHardlineFromDoc(CleanDoc(d)) }

// ReplaceEndOfLine is replaceEndOfLine(doc, replacement): every "\n" in a string becomes
// replacement (literalline by default: pass nil).
func ReplaceEndOfLine(d Doc, replacement Doc) Doc {
	if replacement == nil {
		replacement = Literalline
	}
	return MapDoc(d, func(x Doc) Doc {
		if s, ok := x.(string); ok {
			if !strings.Contains(s, "\n") {
				return s
			}
			parts := strings.Split(s, "\n")
			docs := make([]Doc, len(parts))
			for i, p := range parts {
				docs[i] = p
			}
			return Join(replacement, docs)
		}
		return x
	})
}

// IsEmptyDoc is isEmptyDoc: cleanDoc(doc) === "".
func IsEmptyDoc(d Doc) bool {
	empty := true
	TraverseDoc(d, func(x Doc) bool {
		switch v := x.(type) {
		case string:
			if v == "" {
				return true
			}
			empty = false
			return false
		case *Line:
			empty = false
			return false
		case singleton:
			if v == trimKind || v == lineSuffixBoundaryKind || v == breakParentKind {
				empty = false
				return false
			}
		}
		return true
	}, nil, false)
	return empty
}

// InheritLabel is inheritLabel.
func InheritLabel(d Doc, fn func(Doc) Doc) Doc {
	if l, ok := d.(*Label); ok {
		return &Label{Label: l.Label, Contents: fn(l.Contents)}
	}
	return fn(d)
}

// LabelOf returns d's label, or "".
func LabelOf(d Doc) string {
	if l, ok := d.(*Label); ok {
		return l.Label
	}
	return ""
}
