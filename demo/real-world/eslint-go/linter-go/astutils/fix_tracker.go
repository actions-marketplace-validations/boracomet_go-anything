// Ports eslint/lib/rules/utils/fix-tracker.js (ESLint 10.15.0).

package astutils

import (
	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/source"
)

// FixTracker is FixTracker: it widens a fix's range to a retained range so that other fixes
// cannot touch the code in between during the same pass.
type FixTracker struct {
	Fixer         *rule.Fixer
	SourceCode    *source.SourceCode
	RetainedRange *[2]int
}

// NewFixTracker is new FixTracker(fixer, sourceCode).
func NewFixTracker(fixer *rule.Fixer, sc *source.SourceCode) *FixTracker {
	return &FixTracker{Fixer: fixer, SourceCode: sc}
}

// RetainRange is retainRange(range).
func (t *FixTracker) RetainRange(r [2]int) *FixTracker {
	t.RetainedRange = &r
	return t
}

// RetainEnclosingFunction is retainEnclosingFunction(node): retains the closest function's
// range, or the whole program's.
func (t *FixTracker) RetainEnclosingFunction(node *ast.Node) *FixTracker {
	if functionNode := GetUpperFunction(node); functionNode != nil {
		return t.RetainRange(functionNode.Range)
	}
	return t.RetainRange(t.SourceCode.AST.Range)
}

// RetainSurroundingTokens is retainSurroundingTokens(nodeOrToken): retains from the token
// before to the token after.
func (t *FixTracker) RetainSurroundingTokens(nodeOrToken source.Ranged) *FixTracker {
	var start, end int
	if tokenBefore := t.SourceCode.GetTokenBefore(nodeOrToken); tokenBefore != nil {
		start = tokenBefore.Range[0]
	} else {
		start = nodeOrToken.Start()
	}
	if tokenAfter := t.SourceCode.GetTokenAfter(nodeOrToken); tokenAfter != nil {
		end = tokenAfter.Range[1]
	} else {
		end = nodeOrToken.End()
	}
	return t.RetainRange([2]int{start, end})
}

// ReplaceTextRange is replaceTextRange(range, text): the fix, widened to the retained range
// with its original text around the replacement.
func (t *FixTracker) ReplaceTextRange(r [2]int, text string) rule.Fix {
	actualRange := r
	if t.RetainedRange != nil {
		actualRange = [2]int{min(t.RetainedRange[0], r[0]), max(t.RetainedRange[1], r[1])}
	}
	return t.Fixer.ReplaceTextRange(actualRange,
		t.SourceCode.Slice(actualRange[0], r[0])+text+t.SourceCode.Slice(r[1], actualRange[1]))
}

// Remove is remove(nodeOrToken).
func (t *FixTracker) Remove(nodeOrToken source.Ranged) rule.Fix {
	return t.ReplaceTextRange([2]int{nodeOrToken.Start(), nodeOrToken.End()}, "")
}
