package app

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// lines are the lines of text, each as it is: a `\r` stays, and a lone "\n" is one empty line.
// Whether the text ends with a newline is for the caller to compare.
func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

type opKind int

const (
	opEqual opKind = iota
	opDelete
	opInsert
)

// op is one step of a line diff: Equal(i, j), Delete(i) or Insert(j).
type op struct {
	kind opKind
	i, j int
}

// diffOps is the longest-common-subsequence diff of a and b, with their common head and tail
// taken off first; past 4,000,000 cells it gives up and deletes a, inserts b.
func diffOps[A, B any](a []A, b []B, eq func(A, B) bool) []op {
	head := 0
	for head < len(a) && head < len(b) && eq(a[head], b[head]) {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && eq(a[len(a)-1-tail], b[len(b)-1-tail]) {
		tail++
	}
	am, bm := a[head:len(a)-tail], b[head:len(b)-tail]
	ops := make([]op, 0, len(a)+len(b))
	for i := 0; i < head; i++ {
		ops = append(ops, op{opEqual, i, i})
	}
	n, m := len(am), len(bm)
	if n*m <= 4_000_000 {
		lcs := make([][]uint32, n+1)
		for i := range lcs {
			lcs[i] = make([]uint32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if eq(am[i], bm[j]) {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && eq(am[i], bm[j]):
				ops = append(ops, op{opEqual, head + i, head + j})
				i++
				j++
			case i < n && (j == m || lcs[i+1][j] >= lcs[i][j+1]):
				ops = append(ops, op{opDelete, head + i, 0})
				i++
			default:
				ops = append(ops, op{opInsert, 0, head + j})
				j++
			}
		}
	} else {
		for i := 0; i < n; i++ {
			ops = append(ops, op{opDelete, head + i, 0})
		}
		for j := 0; j < m; j++ {
			ops = append(ops, op{opInsert, 0, head + j})
		}
	}
	for k := 0; k < tail; k++ {
		ops = append(ops, op{opEqual, len(a) - tail + k, len(b) - tail + k})
	}
	return ops
}

// lineMatches is trycmd's line match: `[..]` stands for any text within the line.
func lineMatches(expected, actual string) bool {
	if !strings.Contains(expected, "[..]") {
		return expected == actual
	}
	parts := strings.Split(expected, "[..]")
	first, last := parts[0], parts[len(parts)-1]
	rest, ok := strings.CutPrefix(actual, first)
	if !ok {
		return false
	}
	if len(rest) < len(last) || !strings.HasSuffix(rest, last) {
		return false
	}
	rest = rest[:len(rest)-len(last)]
	for _, mid := range parts[1 : len(parts)-1] {
		i := strings.Index(rest, mid)
		if i < 0 {
			return false
		}
		rest = rest[i+len(mid):]
	}
	return true
}

// lineMatchesWithin is a line match, or for a line without wildcards its numbers within the
// tolerance.
func lineMatchesWithin(expected, actual string, tol *float64) bool {
	return lineMatches(expected, actual) || (tol != nil && !strings.Contains(expected, "[..]") && lineClose(expected, actual, *tol))
}

// lineWildcard is the expected line that stands for any number of lines (trycmd's `...`).
const lineWildcard = "..."

// hasLineWildcard reports expected text holding a `...` line.
func hasLineWildcard(text string) bool {
	for _, l := range lines(text) {
		if l == lineWildcard {
			return true
		}
	}
	return false
}

// hasWildcardText reports text `app record` would read as a wildcard: `[..]` or a `...` line.
func hasWildcardText(text string) bool {
	if strings.Contains(text, "[..]") {
		return true
	}
	for _, l := range strings.Split(text, "\n") {
		if l == lineWildcard {
			return true
		}
	}
	return false
}

// textMatches is trycmd's matching: `[..]` is any text within a line, a `...` line any number
// of lines. The final newline is part of the output.
func textMatches(expected, actual string, tol *float64) bool {
	if strings.HasSuffix(expected, "\n") != strings.HasSuffix(actual, "\n") {
		return false
	}
	e, a := lines(expected), lines(actual)
	m := len(a)
	next := make([]bool, m+1)
	next[m] = true
	for k := len(e) - 1; k >= 0; k-- {
		line := e[k]
		cur := make([]bool, m+1)
		for j := m; j >= 0; j-- {
			if line == lineWildcard {
				cur[j] = next[j] || (j < m && cur[j+1])
			} else {
				cur[j] = j < m && lineMatchesWithin(line, a[j], tol) && next[j+1]
			}
		}
		next = cur
	}
	return next[0]
}

// renderDiff is a unified-style line diff with three lines of context, `⋮` for what is left out.
func renderDiff(expected, actual string, tol *float64) string {
	e, a := lines(expected), lines(actual)
	ops := diffOps(e, a, func(x, y string) bool { return lineMatchesWithin(x, y, tol) })
	changed := make([]bool, len(ops))
	for k, o := range ops {
		changed[k] = o.kind != opEqual
	}
	near := func(k int) bool {
		lo, hi := max(k-3, 0), min(k+4, len(ops))
		for _, c := range changed[lo:hi] {
			if c {
				return true
			}
		}
		return false
	}
	var b strings.Builder
	skipped := false
	for k, o := range ops {
		switch {
		case o.kind == opEqual && near(k):
			skipped = false
			fmt.Fprintf(&b, "  %s\n", a[o.j])
		case o.kind == opEqual:
			if !skipped {
				b.WriteString("  ⋮\n")
				skipped = true
			}
		case o.kind == opDelete:
			skipped = false
			fmt.Fprintf(&b, "- %s\n", e[o.i])
		default:
			skipped = false
			fmt.Fprintf(&b, "+ %s\n", a[o.j])
		}
	}
	trail := func(s string) bool { return strings.HasSuffix(s, "\n") || s == "" }
	if b.Len() == 0 || trail(expected) != trail(actual) {
		fmt.Fprintf(&b, "(trailing newline: expected %v, got %v)\n", trail(expected), trail(actual))
	}
	return b.String()
}

// tokens splits a line into runs of letters and digits and single other characters.
func tokens(line string) []string {
	var out []string
	start := -1
	for i, r := range line {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsNumber(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out = append(out, line[start:i])
			start = -1
		}
		out = append(out, line[i:i+utf8.RuneLen(r)])
	}
	if start >= 0 {
		out = append(out, line[start:])
	}
	return out
}

func alphanumeric(s string) bool {
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsNumber(r)) {
			return false
		}
	}
	return true
}

// mergeLine is two runs' versions of one line: what they share stays, what differs is `[..]`.
func mergeLine(a, b string) string {
	ta, tb := tokens(a), tokens(b)
	var out strings.Builder
	if len(ta) != len(tb) {
		// A different number of tokens: what both lines start and end with stays, only the
		// middle is noise. Nothing in common is the whole line.
		prefix := 0
		for prefix < len(ta) && prefix < len(tb) && ta[prefix] == tb[prefix] {
			prefix++
		}
		room := min(len(ta), len(tb)) - prefix
		suffix := 0
		for suffix < room && ta[len(ta)-1-suffix] == tb[len(tb)-1-suffix] {
			suffix++
		}
		return strings.Join(ta[:prefix], "") + "[..]" + strings.Join(ta[len(ta)-suffix:], "")
	}
	same := make([]bool, len(ta))
	for i := range ta {
		same[i] = ta[i] == tb[i]
	}
	for i, x := range ta {
		if same[i] {
			// A separator two random values happen to share is part of the noise; it stays when a
			// neighbour still matches, so `id=[..]` keeps its `=`.
			fixed := (i > 0 && same[i-1]) || (i+1 < len(same) && same[i+1])
			if alphanumeric(x) || fixed {
				out.WriteString(x)
			}
			continue
		}
		if !strings.HasSuffix(out.String(), "[..]") {
			out.WriteString("[..]")
		}
	}
	return out.String()
}

// mergeNoise is two runs of the original: what they agree on stays, what differs becomes a
// wildcard (`[..]` within a line, a `...` line for a different number of lines).
func mergeNoise(a, b string) string {
	if a == b {
		return a
	}
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	ops := diffOps(la, lb, func(x, y string) bool { return x == y })
	var out []string
	var dels, ins []string
	flush := func() {
		if len(dels) == 0 && len(ins) == 0 {
			return
		}
		if len(dels) == len(ins) {
			for k := range dels {
				out = append(out, mergeLine(dels[k], ins[k]))
			}
		} else if len(out) == 0 || out[len(out)-1] != lineWildcard {
			out = append(out, lineWildcard)
		}
		dels, ins = nil, nil
	}
	for _, o := range ops {
		switch o.kind {
		case opEqual:
			flush()
			out = append(out, la[o.i])
		case opDelete:
			dels = append(dels, la[o.i])
		default:
			ins = append(ins, lb[o.j])
		}
	}
	flush()
	return strings.Join(out, "\n")
}

// escapeLiteral makes the wildcard syntax of text plain, so it is compared as written: `[..]`
// and a `...` line become two-character codes after U+E000, which itself is doubled.
func escapeLiteral(text string) string {
	text = strings.ReplaceAll(text, "", "")
	text = strings.ReplaceAll(text, "[..]", "1")
	ls := strings.Split(text, "\n")
	for i, l := range ls {
		if l == lineWildcard {
			ls[i] = "2"
		}
	}
	return strings.Join(ls, "\n")
}

// unescapeLiteral gives escapeLiteral's text back, for a message.
func unescapeLiteral(text string) string {
	var b strings.Builder
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '' {
			b.WriteRune(rs[i])
			continue
		}
		if i+1 == len(rs) {
			b.WriteRune(rs[i])
			continue
		}
		i++
		switch rs[i] {
		case '1':
			b.WriteString("[..]")
		case '2':
			b.WriteString(lineWildcard)
		default:
			b.WriteRune(rs[i])
		}
	}
	return b.String()
}

// canMatchBeyondItsText reports a line that can match a line it is not equal to.
func canMatchBeyondItsText(line string, tol *float64) bool {
	return strings.Contains(line, "[..]") || (tol != nil && strings.ContainsAny(line, "0123456789"))
}

// linesMatchInAnyOrder pairs every expected line with a distinct actual line: identical lines
// first, then a search that gives a line up when another line needs it.
func linesMatchInAnyOrder(expected, actual []string, tol *float64) bool {
	if len(expected) != len(actual) {
		return false
	}
	se, sa := append([]string(nil), expected...), append([]string(nil), actual...)
	sort.Strings(se)
	sort.Strings(sa)
	if strings.Join(se, "\n") == strings.Join(sa, "\n") && len(se) == len(sa) {
		equal := true
		for i := range se {
			equal = equal && se[i] == sa[i]
		}
		if equal {
			return true
		}
	}
	any := false
	for _, l := range expected {
		any = any || canMatchBeyondItsText(l, tol)
	}
	if !any {
		return false
	}
	spare := map[string]int{}
	for _, l := range actual {
		spare[l]++
	}
	var restE []string
	for _, l := range expected {
		if spare[l] > 0 {
			spare[l]--
		} else {
			restE = append(restE, l)
		}
	}
	var restA []string
	for _, l := range sa {
		if spare[l] > 0 {
			restA = append(restA, l)
			spare[l]--
		}
	}
	holder := make([]int, len(restA))
	for i := range holder {
		holder[i] = -1
	}
	var take func(want int, tried []bool) bool
	take = func(want int, tried []bool) bool {
		for i := range restA {
			if tried[i] || !lineMatchesWithin(restE[want], restA[i], tol) {
				continue
			}
			tried[i] = true
			if holder[i] < 0 || take(holder[i], tried) {
				holder[i] = want
				return true
			}
		}
		return false
	}
	for want := range restE {
		if !take(want, make([]bool, len(restA))) {
			return false
		}
	}
	return true
}

// splitNumbers splits a line into number tokens and the text between them.
func splitNumbers(line string) (numbers, text []string) {
	b := line
	i, last := 0, 0
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	isAlpha := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
	for i < len(b) {
		starts := isDigit(b[i]) || (b[i] == '-' && i+1 < len(b) && isDigit(b[i+1]) && (i == 0 || !(isAlpha(b[i-1]) || isDigit(b[i-1]))))
		if !starts || (i > 0 && (isAlpha(b[i-1]) || b[i-1] == '_')) {
			i++
			continue
		}
		start := i
		i++
		for i < len(b) && isDigit(b[i]) {
			i++
		}
		if i+1 < len(b) && b[i] == '.' && isDigit(b[i+1]) {
			i++
			for i < len(b) && isDigit(b[i]) {
				i++
			}
		}
		if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
			j := i + 1
			if j < len(b) && (b[j] == '+' || b[j] == '-') {
				j++
			}
			if j < len(b) && isDigit(b[j]) {
				for j < len(b) && isDigit(b[j]) {
					j++
				}
				i = j
			}
		}
		text = append(text, line[last:start])
		numbers = append(numbers, line[start:i])
		last = i
	}
	text = append(text, line[last:])
	return numbers, text
}

func near(e, a, tol float64) bool {
	return math.Abs(e-a) <= tol*math.Max(math.Max(math.Abs(e), math.Abs(a)), 1)
}

// lineClose is one line of output: the same text around the numbers, and each pair of numbers
// equal, or floats within the tolerance (rust-anything's `tolerance::line_close`).
func lineClose(expected, actual string, tol float64) bool {
	en, et := splitNumbers(expected)
	an, at := splitNumbers(actual)
	if len(et) != len(at) || len(en) != len(an) {
		return false
	}
	for i := range et {
		if et[i] != at[i] {
			return false
		}
	}
	for i := range en {
		e, a := en[i], an[i]
		if e == a {
			continue
		}
		if !strings.ContainsAny(e, ".eE") && !strings.ContainsAny(a, ".eE") {
			return false
		}
		x, err1 := strconv.ParseFloat(e, 64)
		y, err2 := strconv.ParseFloat(a, 64)
		if err1 != nil || err2 != nil || x == y || !near(x, y, tol) {
			return false
		}
	}
	return true
}
