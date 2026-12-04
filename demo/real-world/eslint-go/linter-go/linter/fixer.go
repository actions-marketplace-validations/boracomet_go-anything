// Ports eslint/lib/linter/source-code-fixer.js (ESLint 10.15.0).

package linter

import (
	"sort"

	"eslintgo/ast"
)

// fixResult is SourceCodeFixer.applyFixes' result.
type fixResult struct {
	fixed    bool
	messages []*Message
	output   string
}

// applyFixes is SourceCodeFixer.applyFixes(sourceText, messages, shouldFix): shouldFix nil
// means true (fix everything).
func applyFixes(sourceText string, messages []*Message, shouldFix func(*Message) bool, fixOff bool) fixResult {
	if fixOff {
		return fixResult{fixed: false, messages: messages, output: sourceText}
	}
	units := ast.UTF16(sourceText)
	var bom []uint16
	text := units
	if len(units) > 0 && units[0] == 0xFEFF {
		bom = units[:1]
		text = units[1:]
	}
	var remaining, fixes []*Message
	for _, p := range messages {
		if p.Fix != nil {
			fixes = append(fixes, p)
		} else {
			remaining = append(remaining, p)
		}
	}
	if len(fixes) == 0 {
		return fixResult{fixed: false, messages: messages, output: sourceText}
	}
	output := append([]uint16(nil), bom...)
	lastPos := -1 << 62 // -Infinity
	attemptFix := func(problem *Message) {
		start, end := problem.Fix.Range[0], problem.Fix.Range[1]
		if lastPos >= start || start > end {
			remaining = append(remaining, problem)
			return
		}
		fixText := ast.UTF16(problem.Fix.Text)
		if (start < 0 && end >= 0) || (start == 0 && len(fixText) > 0 && fixText[0] == 0xFEFF) {
			output = output[:0]
		}
		output = append(output, sliceUnits(text, max(0, lastPos), max(0, start))...)
		output = append(output, fixText...)
		lastPos = end
	}
	sort.SliceStable(fixes, func(i, j int) bool {
		a, b := fixes[i].Fix.Range, fixes[j].Fix.Range
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		return a[1] < b[1]
	})
	fixesWereApplied := false
	for _, problem := range fixes {
		if shouldFix == nil || shouldFix(problem) {
			attemptFix(problem)
			fixesWereApplied = true
		} else {
			remaining = append(remaining, problem)
		}
	}
	output = append(output, sliceUnits(text, max(0, lastPos), len(text))...)
	sortMessages(remaining)
	return fixResult{fixed: fixesWereApplied, messages: remaining, output: string(ast.WTF8(nil, output))}
}

// sliceUnits is String#slice for non-negative bounds.
func sliceUnits(s []uint16, start, end int) []uint16 {
	start = min(start, len(s))
	end = min(end, len(s))
	if start >= end {
		return nil
	}
	return s[start:end]
}
