// Ports eslint/lib/cli-engine/formatters/json.js, formatters/stylish.js and
// lib/shared/text-table.js (ESLint 10.15.0), with Node's util.styleText and
// util.stripVTControlCharacters as stylish calls them.

package cli

import (
	"regexp"
	"strconv"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/linter"
)

// LintResult is a LintResult as the formatters see it.
type LintResult struct {
	FilePath            string
	Messages            []*linter.Message
	SuppressedMessages  []*linter.Message
	ErrorCount          int
	FatalErrorCount     int
	WarningCount        int
	FixableErrorCount   int
	FixableWarningCount int
	// Output is set when fixes were made; Source when there are problems and no output.
	Output     *string
	Source     *string
	Deprecated []any // usedDeprecatedRules
}

// JSValue is the result as JSON.stringify sees it.
func (r *LintResult) JSValue() any {
	o := jsval.NewObject()
	o.Set("filePath", r.FilePath)
	msgs := make([]any, len(r.Messages))
	for i, m := range r.Messages {
		msgs[i] = m.JSValue()
	}
	o.Set("messages", msgs)
	sup := make([]any, len(r.SuppressedMessages))
	for i, m := range r.SuppressedMessages {
		sup[i] = m.JSValue()
	}
	o.Set("suppressedMessages", sup)
	o.Set("errorCount", float64(r.ErrorCount))
	o.Set("fatalErrorCount", float64(r.FatalErrorCount))
	o.Set("warningCount", float64(r.WarningCount))
	o.Set("fixableErrorCount", float64(r.FixableErrorCount))
	o.Set("fixableWarningCount", float64(r.FixableWarningCount))
	if r.Output != nil {
		o.Set("output", *r.Output)
	}
	if r.Source != nil {
		o.Set("source", *r.Source)
	}
	dep := r.Deprecated
	if dep == nil {
		dep = []any{}
	}
	o.Set("usedDeprecatedRules", dep)
	return o
}

// formatJSON is formatters/json.js.
func formatJSON(results []*LintResult) string {
	list := make([]any, len(results))
	for i, r := range results {
		list[i] = r.JSValue()
	}
	return jsval.MustStringify(list)
}

// style is one of util.inspect.colors as util.styleText writes it.
type style struct {
	open, close string
	keepClose   bool // dim and bold share their close code 22
}

var styles = map[string]style{
	"underline": {"\x1b[4m", "\x1b[24m", false},
	"red":       {"\x1b[31m", "\x1b[39m", false},
	"yellow":    {"\x1b[33m", "\x1b[39m", false},
	"dim":       {"\x1b[2m", "\x1b[22m", true},
	"bold":      {"\x1b[1m", "\x1b[22m", true},
	"reset":     {"\x1b[0m", "\x1b[0m", false},
}

// styleText is util.styleText(format, text, {validateStream: false}): a close code inside
// the text is replaced by the open code (close and open for dim and bold), except at the
// very end of the text.
func styleText(format, text string) string {
	st := styles[format]
	replacement := st.open
	if st.keepClose {
		replacement = st.close + st.open
	}
	var b strings.Builder
	b.WriteString(st.open)
	last := 0
	for {
		idx := strings.Index(text[last:], st.close)
		if idx < 0 {
			break
		}
		idx += last
		after := idx + len(st.close)
		if after >= len(text) {
			break
		}
		b.WriteString(text[last:idx])
		b.WriteString(replacement)
		last = after
	}
	b.WriteString(text[last:])
	b.WriteString(st.close)
	return b.String()
}

// ansi is Node 26's pattern behind util.stripVTControlCharacters.
var ansi = regexp.MustCompile(`(?:\x1b\](?s:.)*?(?:\x07|\x1b\\|\x{9c}))|[\x1b\x{9b}][\[\]()#;?]*(?:\d{1,4}(?:[;:]\d{0,4})*)?[\dA-PR-TZcf-nq-uy=><~]`)

// stringLength is stylish's: the UTF-16 length without VT control sequences.
func stringLength(s string) int {
	if strings.Contains(s, "\x1b") || strings.Contains(s, "\u009b") {
		s = ansi.ReplaceAllString(s, "")
	}
	return len(ast.UTF16(s))
}

func pluralize(word string, count int) string {
	if count == 1 {
		return word
	}
	return word + "s"
}

// textTable is lib/shared/text-table.js with align ["", "r", "l"].
func textTable(rows [][]string) string {
	cellLengths := make([][]int, len(rows))
	var sizes []int
	for i, row := range rows {
		cellLengths[i] = make([]int, len(row))
		for ix, c := range row {
			n := stringLength(c)
			cellLengths[i][ix] = n
			if ix >= len(sizes) {
				sizes = append(sizes, n)
			} else if n > sizes[ix] {
				sizes[ix] = n
			}
		}
	}
	align := []string{"", "r", "l"}
	lines := make([]string, len(rows))
	for ri, row := range rows {
		cells := make([]string, len(row))
		for ix, c := range row {
			n := sizes[ix] - cellLengths[ri][ix]
			s := ""
			if n > 0 {
				s = strings.Repeat(" ", n)
			}
			if ix < len(align) && align[ix] == "r" {
				cells[ix] = s + c
			} else {
				cells[ix] = c + s
			}
		}
		lines[ri] = jsval.TrimEnd(strings.Join(cells, "  "))
	}
	return strings.Join(lines, "\n")
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// dimLocation is `el.replace(/(\d+)\s+(\d+)/u, (m, p1, p2) => styleText("dim", `${p1}:${p2}`))`.
func dimLocation(line string, st func(string, string) string) string {
	for i := 0; i < len(line); i++ {
		if !isDigit(line[i]) {
			continue
		}
		j := i
		for j < len(line) && isDigit(line[j]) {
			j++
		}
		k := j
		for k < len(line) {
			r := []rune(line[k:min(len(line), k+4)])
			if len(r) == 0 || !jsval.IsJSSpace(r[0]) {
				break
			}
			k += len(string(r[0]))
		}
		if k == j || k >= len(line) || !isDigit(line[k]) {
			continue
		}
		l := k
		for l < len(line) && isDigit(line[l]) {
			l++
		}
		return line[:i] + st("dim", line[i:j]+":"+line[k:l]) + line[l:]
	}
	return line
}

// formatStylish is formatters/stylish.js; color is data.color (nil: undefined, which on a
// stream that is not a terminal leaves the text plain).
func formatStylish(results []*LintResult, color *bool) string {
	st := func(_ string, text string) string { return text }
	if color != nil && *color {
		st = styleText
	}
	output := "\n"
	errorCount, warningCount, fixableErrorCount, fixableWarningCount := 0, 0, 0, 0
	summaryColor := "yellow"
	for _, result := range results {
		messages := result.Messages
		if len(messages) == 0 {
			continue
		}
		errorCount += result.ErrorCount
		warningCount += result.WarningCount
		fixableErrorCount += result.FixableErrorCount
		fixableWarningCount += result.FixableWarningCount
		output += st("underline", result.FilePath) + "\n"
		rows := make([][]string, len(messages))
		for i, m := range messages {
			var messageType string
			if m.Fatal || m.Severity == 2 {
				messageType = st("red", "error")
				summaryColor = "red"
			} else {
				messageType = st("yellow", "warning")
			}
			text := m.Message
			units := ast.UTF16(text)
			if len(units) > 1 && strings.HasSuffix(text, ".") && units[len(units)-2] != ' ' {
				text = text[:len(text)-1]
			}
			ruleID := ""
			if m.RuleID != "" {
				ruleID = st("dim", m.RuleID)
			}
			rows[i] = []string{"", strconv.Itoa(m.Line), strconv.Itoa(m.Column), messageType, text, ruleID}
		}
		tbl := strings.Split(textTable(rows), "\n")
		for i, el := range tbl {
			tbl[i] = dimLocation(el, st)
		}
		output += strings.Join(tbl, "\n") + "\n\n"
	}
	total := errorCount + warningCount
	if total > 0 {
		output += st(summaryColor, st("bold", "✖ "+strconv.Itoa(total)+pluralize(" problem", total)+" ("+
			strconv.Itoa(errorCount)+pluralize(" error", errorCount)+", "+
			strconv.Itoa(warningCount)+pluralize(" warning", warningCount)+")")) + "\n"
		if fixableErrorCount > 0 || fixableWarningCount > 0 {
			output += st(summaryColor, st("bold", "  "+strconv.Itoa(fixableErrorCount)+pluralize(" error", fixableErrorCount)+
				" and "+strconv.Itoa(fixableWarningCount)+pluralize(" warning", fixableWarningCount)+
				" potentially fixable with the `--fix` option.")) + "\n"
		}
		return st("reset", output)
	}
	return ""
}
