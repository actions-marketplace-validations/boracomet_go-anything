// Ports eslint/lib/linter/source-code-traverser.js and lib/linter/source-code-visitor.js
// (ESLint 10.15.0).

package linter

import (
	"sort"

	"eslintgo/ast"
	"eslintgo/codepath"
	"eslintgo/rule"
	"eslintgo/source"
)

// visitor is SourceCodeVisitor: name -> listeners in the order they were added.
type visitor struct {
	funcs map[string][]any
	names []string
}

func newVisitor() *visitor { return &visitor{funcs: map[string][]any{}} }

func (v *visitor) add(name string, fn any) {
	if _, ok := v.funcs[name]; !ok {
		v.names = append(v.names, name)
	}
	v.funcs[name] = append(v.funcs[name], fn)
}

func (v *visitor) callNode(name string, node *ast.Node) {
	for _, fn := range v.funcs[name] {
		f, ok := fn.(func(*ast.Node))
		if !ok {
			rule.Bail("listener for %q is not func(*ast.Node)", name)
		}
		f(node)
	}
}

func (v *visitor) callEvent(step *source.Step) {
	for _, fn := range v.funcs[step.Event] {
		switch f := fn.(type) {
		case func(*codepath.CodePath, *ast.Node):
			f(step.CodePath, step.Node)
		case func(*codepath.CodePathSegment, *ast.Node):
			f(step.Segment, step.Node)
		case func(*codepath.CodePathSegment, *codepath.CodePathSegment, *ast.Node):
			f(step.Segment, step.ToSeg, step.Node)
		default:
			rule.Bail("listener for %q has the wrong type", step.Event)
		}
	}
}

// esqueryHelper is ESQueryHelper.
type esqueryHelper struct {
	enterByType map[string][]*parsedSelector
	exitByType  map[string][]*parsedSelector
	anyEnter    []*parsedSelector
	anyExit     []*parsedSelector
}

func sortSelectors(list []*parsedSelector) {
	sort.SliceStable(list, func(i, j int) bool { return list[i].compare(list[j]) < 0 })
}

func newESQueryHelper(v *visitor) *esqueryHelper {
	h := &esqueryHelper{enterByType: map[string][]*parsedSelector{}, exitByType: map[string][]*parsedSelector{}}
	for _, raw := range v.names {
		sel := parseSelector(raw)
		if sel.nodeTypes != nil {
			m := h.enterByType
			if sel.isExit {
				m = h.exitByType
			}
			for _, t := range sel.nodeTypes {
				m[t] = append(m[t], sel)
			}
			continue
		}
		if sel.isExit {
			h.anyExit = append(h.anyExit, sel)
		} else {
			h.anyEnter = append(h.anyEnter, sel)
		}
	}
	sortSelectors(h.anyEnter)
	sortSelectors(h.anyExit)
	for _, l := range h.enterByType {
		sortSelectors(l)
	}
	for _, l := range h.exitByType {
		sortSelectors(l)
	}
	return h
}

func (h *esqueryHelper) calculateSelectors(node *ast.Node, ancestry []*ast.Node, isExit bool, out []*parsedSelector) []*parsedSelector {
	byType := h.enterByType[node.Type]
	anyType := h.anyEnter
	if isExit {
		byType = h.exitByType[node.Type]
		anyType = h.anyExit
	}
	i, j := 0, 0
	for i < len(byType) || j < len(anyType) {
		hasMoreNodeType := i < len(byType)
		hasMoreAny := j < len(anyType)
		if !hasMoreNodeType || (hasMoreAny && anyType[j].compare(byType[i]) < 0) {
			sel := anyType[j]
			j++
			if sel.alwaysMatches || matches(node, sel.root, ancestry) {
				out = append(out, sel)
			}
		} else {
			sel := byType[i]
			i++
			if sel.alwaysMatches || matches(node, sel.root, ancestry) {
				out = append(out, sel)
			}
		}
	}
	return out
}

// traverseSync is SourceCodeTraverser#traverseSync.
func traverseSync(steps []source.Step, v *visitor) {
	h := newESQueryHelper(v)
	var ancestry []*ast.Node // currentAncestry: parent first
	var matched []*parsedSelector
	for i := range steps {
		step := &steps[i]
		switch step.Kind {
		case source.StepVisit:
			isExit := step.Phase != 1
			if isExit {
				ancestry = ancestry[1:]
			}
			matched = h.calculateSelectors(step.Target, ancestry, isExit, matched[:0])
			for _, sel := range matched {
				v.callNode(sel.source, step.Target)
			}
			if !isExit {
				ancestry = append([]*ast.Node{step.Target}, ancestry...)
			}
		case source.StepCall:
			v.callEvent(step)
		}
	}
}
