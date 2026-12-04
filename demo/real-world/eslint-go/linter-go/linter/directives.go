// Ports eslint/lib/linter/apply-disable-directives.js and the directive helpers of
// lib/linter/linter.js (createDisableDirectives, getDirectiveCommentsForFlatConfig) of ESLint
// 10.15.0.

package linter

import (
	"regexp"
	"sort"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/source"
)

// parentDirective is the comment a directive came from.
type parentDirective struct {
	node    *ast.Token
	value   string
	ruleIds []string
}

// disableDirective is one directive: its type, location and rule (ruleId "" with
// allRules for null).
type disableDirective struct {
	parent        *parentDirective
	typ           string
	line, column  int
	ruleID        string
	nullRule      bool
	justification string
}

// lineDirective is one of the directives applyDirectives works on (a block directive or one
// half of a line directive).
type lineDirective struct {
	typ          string
	line, column int
	ruleID       string
	nullRule     bool
	unprocessed  *disableDirective
}

func compareLoc(aLine, aCol, bLine, bCol int) int {
	if d := aLine - bLine; d != 0 {
		return d
	}
	return aCol - bCol
}

// createDisableDirectives is createDisableDirectives.
func createDisableDirectives(d *source.Directive, ruleExists func(string) (bool, error), report *fileReport) ([]*disableDirective, error) {
	ruleIds := source.ParseListConfig(d.Value)
	parent := &parentDirective{node: d.Node, value: d.Value, ruleIds: ruleIds}
	var directives []*disableDirective
	targets := ruleIds
	if len(targets) == 0 {
		targets = []string{""}
	}
	for i, ruleID := range targets {
		null := len(ruleIds) == 0 && i == 0
		loc := d.Node.Loc
		ok := null
		if !null {
			var err error
			ok, err = ruleExists(ruleID)
			if err != nil {
				return nil, err
			}
		}
		if ok {
			p := loc.Start
			if d.Type == "disable-next-line" {
				p = loc.End
			}
			line, column := updateLocationInformation(p)
			directives = append(directives, &disableDirective{parent: parent, typ: d.Type, line: line, column: column, ruleID: ruleID, nullRule: null, justification: d.Justification})
		} else {
			l := loc
			report.addError(lintingProblem{RuleID: ruleID, Loc: &l})
		}
	}
	return directives, nil
}

// removal is a fix for an unused directive.
type removal struct {
	description string
	fix         rule.Fix
	unprocessed *disableDirective
}

func escapeRegExp(s string) string { return regexp.QuoteMeta(s) }

// createIndividualDirectivesRemoval removes the unused rules from a directive that has used
// ones.
func createIndividualDirectivesRemoval(directives []*lineDirective, parent *parentDirective, sc *source.SourceCode) []removal {
	listText := jsval.Trim(parent.value)
	listTextUnits := ast.UTF16(listText)
	listStart := indexUnits(sc.Units, listTextUnits, parent.node.Range[0])
	var out []removal
	for _, d := range directives {
		// /(?:^|\s*,\s*)(?<quote>['"]?)RULE\k<quote>(?:\s*,\s*|$)/u
		mStart, mText := matchRuleInList(listText, d.ruleID)
		if mStart < 0 {
			bailf("directive removal regex did not match")
		}
		matchStart := listStart + len(ast.UTF16(listText[:mStart]))
		matchedUnits := ast.UTF16(mText)
		matchEnd := matchStart + len(matchedUnits)
		first := strings.IndexByte(mText, ',')
		lastC := strings.LastIndexByte(mText, ',')
		var rs, re int
		if first != lastC {
			rs = matchStart + len(ast.UTF16(mText[:first]))
			re = matchStart + len(ast.UTF16(mText[:lastC]))
		} else {
			rs, re = matchStart, matchEnd
		}
		out = append(out, removal{description: "'" + d.ruleID + "'", fix: rule.Fix{Range: [2]int{rs, re}}, unprocessed: d.unprocessed})
	}
	return out
}

func isSpaceByte(s string, i int) (int, bool) {
	if i >= len(s) {
		return 0, false
	}
	r := []rune(s[i:min(len(s), i+4)])
	if len(r) == 0 {
		return 0, false
	}
	if jsval.IsJSSpace(r[0]) {
		return len(string(r[0])), true
	}
	return 0, false
}

func skipSpaces(s string, i int) int {
	for {
		n, ok := isSpaceByte(s, i)
		if !ok {
			return i
		}
		i += n
	}
}

// matchRuleInList runs the removal regex on the list: the match's start and text.
func matchRuleInList(list, ruleID string) (int, string) {
	for start := 0; start <= len(list); start++ {
		// alternative 1: ^ (only at 0); alternative 2: \s*,\s*
		var afterPrefix []int
		if start == 0 {
			afterPrefix = append(afterPrefix, 0)
		}
		j := skipSpaces(list, start)
		if j < len(list) && list[j] == ',' {
			afterPrefix = append(afterPrefix, skipSpaces(list, j+1))
		}
		for _, p := range afterPrefix {
			for _, quote := range []string{"'", "\"", ""} {
				if quote != "" && !strings.HasPrefix(list[p:], quote) {
					continue
				}
				q := p + len(quote)
				if !strings.HasPrefix(list[q:], ruleID) {
					continue
				}
				e := q + len(ruleID)
				if !strings.HasPrefix(list[e:], quote) {
					continue
				}
				e += len(quote)
				// (?:\s*,\s*|$)
				k := skipSpaces(list, e)
				if k < len(list) && list[k] == ',' {
					end := skipSpaces(list, k+1)
					return start, list[start:end]
				}
				if e == len(list) {
					return start, list[start:e]
				}
			}
		}
		if start < len(list) && list[start] >= 0x80 {
			for start+1 < len(list) && list[start+1]&0xC0 == 0x80 {
				start++
			}
		}
	}
	return -1, ""
}

func indexUnits(s, sub []uint16, from int) int {
	for i := max(from, 0); i+len(sub) <= len(s); i++ {
		ok := true
		for k := range sub {
			if s[i+k] != sub[k] {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}

func createDirectiveRemoval(directives []*lineDirective, node *ast.Token) removal {
	var ruleIds []string
	for _, d := range directives {
		if !d.nullRule && d.ruleID != "" {
			ruleIds = append(ruleIds, "'"+d.ruleID+"'")
		}
	}
	var desc string
	if len(ruleIds) <= 2 {
		desc = strings.Join(ruleIds, " or ")
	} else {
		desc = strings.Join(ruleIds[:len(ruleIds)-1], ", ") + ", or " + ruleIds[len(ruleIds)-1]
	}
	return removal{description: desc, fix: rule.Fix{Range: [2]int{node.Range[0], node.Range[1]}, Text: " "}, unprocessed: directives[0].unprocessed}
}

func processUnusedDirectives(all []*lineDirective, sc *source.SourceCode) []removal {
	// groupByParentDirective (Map insertion order)
	var order []*parentDirective
	groups := map[*parentDirective][]*lineDirective{}
	for _, d := range all {
		p := d.unprocessed.parent
		if _, ok := groups[p]; !ok {
			order = append(order, p)
		}
		groups[p] = append(groups[p], d)
	}
	var out []removal
	for _, p := range order {
		directives := groups[p]
		remaining := map[string]bool{}
		for _, id := range p.ruleIds {
			remaining[id] = true
		}
		for _, d := range directives {
			if !d.nullRule {
				delete(remaining, d.ruleID)
			}
		}
		if len(remaining) > 0 {
			out = append(out, createIndividualDirectivesRemoval(directives, p, sc)...)
		} else {
			out = append(out, createDirectiveRemoval(directives, p.node))
		}
	}
	return out
}

func ruleKey(id string, null bool) string {
	if null {
		return "\x00null"
	}
	return id
}

func collectUsedEnableDirectives(directives []*lineDirective) map[*lineDirective]bool {
	enabledRules := map[string]*lineDirective{}
	var enabledOrder []string
	used := map[*lineDirective]bool{}
	for index := len(directives) - 1; index >= 0; index-- {
		d := directives[index]
		if d.typ == "disable" {
			if len(enabledRules) == 0 {
				continue
			}
			if d.nullRule {
				for _, k := range enabledOrder {
					if e, ok := enabledRules[k]; ok {
						used[e] = true
					}
				}
				enabledRules = map[string]*lineDirective{}
				enabledOrder = nil
			} else if e, ok := enabledRules[d.ruleID]; ok {
				used[e] = true
			} else if e, ok := enabledRules[ruleKey("", true)]; ok {
				used[e] = true
			}
		} else if d.typ == "enable" {
			if d.nullRule {
				enabledRules = map[string]*lineDirective{ruleKey("", true): d}
				enabledOrder = []string{ruleKey("", true)}
			} else {
				if _, ok := enabledRules[d.ruleID]; !ok {
					enabledOrder = append(enabledOrder, d.ruleID)
				}
				enabledRules[d.ruleID] = d
			}
		}
	}
	return used
}

type applyOptions struct {
	sc                            *source.SourceCode
	problems                      []*Message
	directives                    []*lineDirective
	disableFixes                  bool
	reportUnusedDisableDirectives string
	rulesToIgnore                 map[string]bool
}

func applyDirectives(o applyOptions) (problems []*Message, unused []*Message) {
	if len(o.directives) == 0 {
		return append([]*Message(nil), o.problems...), nil
	}
	usedDisable := map[*lineDirective]bool{}
	for _, problem := range o.problems {
		var forProblem []*lineDirective
		next := 0
		for next < len(o.directives) && compareLoc(o.directives[next].line, o.directives[next].column, problem.Line, problem.Column) <= 0 {
			d := o.directives[next]
			next++
			if d.nullRule || (problem.RuleID != "" && d.ruleID == problem.RuleID) {
				switch d.typ {
				case "disable":
					forProblem = append(forProblem, d)
				case "enable":
					forProblem = nil
				}
			}
		}
		if len(forProblem) > 0 {
			var sup []Suppression
			for _, d := range forProblem {
				sup = append(sup, Suppression{Kind: "directive", Justification: d.unprocessed.justification})
			}
			if problem.Suppressions != nil {
				problem.Suppressions = append(append([]Suppression(nil), problem.Suppressions...), sup...)
			} else {
				problem.Suppressions = sup
				usedDisable[forProblem[len(forProblem)-1]] = true
			}
		}
		problems = append(problems, problem)
	}
	ignored := func(d *lineDirective) bool {
		return o.rulesToIgnore[ruleKey(d.ruleID, d.nullRule)]
	}
	var unusedDisable []*lineDirective
	for _, d := range o.directives {
		if d.typ == "disable" && !usedDisable[d] && !ignored(d) {
			unusedDisable = append(unusedDisable, d)
		}
	}
	var unusedEnable []*lineDirective
	enableSet := map[*lineDirective]bool{}
	for _, d := range o.directives {
		if d.unprocessed.typ == "enable" && !ignored(d) && !enableSet[d] {
			enableSet[d] = true
			unusedEnable = append(unusedEnable, d)
		}
	}
	if len(unusedEnable) > 0 {
		used := collectUsedEnableDirectives(o.directives)
		var kept []*lineDirective
		for _, d := range unusedEnable {
			if !used[d] {
				kept = append(kept, d)
			}
		}
		unusedEnable = kept
	}
	processed := append(processUnusedDirectives(unusedDisable, o.sc), processUnusedDirectives(unusedEnable, o.sc)...)
	for _, r := range processed {
		u := r.unprocessed
		var message string
		if u.typ == "enable" {
			if r.description != "" {
				message = "Unused eslint-enable directive (no matching eslint-disable directives were found for " + r.description + ")."
			} else {
				message = "Unused eslint-enable directive (no matching eslint-disable directives were found)."
			}
		} else {
			if r.description != "" {
				message = "Unused eslint-disable directive (no problems were reported from " + r.description + ")."
			} else {
				message = "Unused eslint-disable directive (no problems were reported)."
			}
		}
		loc := u.parent.node.Loc
		line, column := u.line, u.column
		if u.typ == "disable-next-line" {
			line, column = loc.Start.Line, loc.Start.Column+1
		}
		sev := 2
		if o.reportUnusedDisableDirectives == "warn" {
			sev = 1
		}
		m := &Message{Kind: KindUnusedDirective, Message: message, Line: line, Column: column, Severity: sev}
		if !o.disableFixes {
			f := r.fix
			m.Fix = &f
		}
		unused = append(unused, m)
	}
	return problems, unused
}

func sortByLoc(list []*lineDirective) {
	sort.SliceStable(list, func(i, j int) bool {
		return compareLoc(list[i].line, list[i].column, list[j].line, list[j].column) < 0
	})
}

func sortMessages(list []*Message) {
	sort.SliceStable(list, func(i, j int) bool {
		return compareLoc(list[i].Line, list[i].Column, list[j].Line, list[j].Column) < 0
	})
}

// applyDisableDirectives is the module's export.
func applyDisableDirectives(sc *source.SourceCode, directives []*disableDirective, disableFixes bool, problems []*Message, reportUnused string, rulesToIgnore map[string]bool) []*Message {
	var block, line []*lineDirective
	for _, d := range directives {
		switch d.typ {
		case "disable", "enable":
			block = append(block, &lineDirective{typ: d.typ, line: d.line, column: d.column, ruleID: d.ruleID, nullRule: d.nullRule, unprocessed: d})
		case "disable-line":
			line = append(line,
				&lineDirective{typ: "disable", line: d.line, column: 1, ruleID: d.ruleID, nullRule: d.nullRule, unprocessed: d},
				&lineDirective{typ: "enable", line: d.line + 1, column: 0, ruleID: d.ruleID, nullRule: d.nullRule, unprocessed: d})
		case "disable-next-line":
			line = append(line,
				&lineDirective{typ: "disable", line: d.line + 1, column: 1, ruleID: d.ruleID, nullRule: d.nullRule, unprocessed: d},
				&lineDirective{typ: "enable", line: d.line + 2, column: 0, ruleID: d.ruleID, nullRule: d.nullRule, unprocessed: d})
		}
	}
	sortByLoc(block)
	sortByLoc(line)
	blockProblems, blockUnused := applyDirectives(applyOptions{sc: sc, problems: problems, directives: block, disableFixes: disableFixes, reportUnusedDisableDirectives: reportUnused, rulesToIgnore: rulesToIgnore})
	lineProblems, lineUnused := applyDirectives(applyOptions{sc: sc, problems: blockProblems, directives: line, disableFixes: disableFixes, reportUnusedDisableDirectives: reportUnused, rulesToIgnore: rulesToIgnore})
	if reportUnused != "off" {
		out := append(append(lineProblems, blockUnused...), lineUnused...)
		sortMessages(out)
		return out
	}
	return lineProblems
}
