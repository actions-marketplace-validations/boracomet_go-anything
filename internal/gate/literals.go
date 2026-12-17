package gate

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
)

// RecordedLiteralMarker excuses a value the original takes from a library:
// `// recorded-literal: <reason>` on the line of the literal. At most literalsFail-1 values may
// be excused this way: a marker is an exception, not a way to a table.
const RecordedLiteralMarker = "recorded-literal:"

// stringLit is a string literal of the port: where it is and what it says (unquoted).
type stringLit struct {
	file  *goFile
	line  int
	value string
}

type numberLit struct {
	file  *goFile
	line  int
	value string // normalised: no `_`, hex/octal/binary read as decimal, a leading `-` kept
}

// scanLiterals collects the string and number literals of a file, with the runs of adjacent
// string literals that spell one string together (`"a" + "b"`, `[]string{"a", "b"}`, the
// arguments of `strings.Join`).
func scanLiterals(f *goFile) (strs []stringLit, nums []numberLit, joined []stringLit) {
	if f.AST == nil {
		return
	}
	negated := map[*ast.BasicLit]bool{}
	ast.Inspect(f.AST, func(n ast.Node) bool {
		if u, ok := n.(*ast.UnaryExpr); ok && u.Op == token.SUB {
			if lit, ok := u.X.(*ast.BasicLit); ok && (lit.Kind == token.INT || lit.Kind == token.FLOAT) {
				negated[lit] = true
				if v, ok := normaliseNumber(lit); ok {
					nums = append(nums, numberLit{f, f.line(lit.Pos()), "-" + v})
				}
			}
		}
		return true
	})
	addRun := func(exprs []ast.Expr) {
		var run []stringLit
		flush := func() {
			// Windows of up to six literals: a table of thousands never costs more than six
			// joins each.
			for from := range run {
				for _, sep := range []string{"", " "} {
					acc := run[from].value
					for to := from + 1; to < len(run) && to <= from+5; to++ {
						acc += sep + run[to].value
						joined = append(joined, stringLit{f, run[from].line, acc})
					}
				}
			}
			run = nil
		}
		for _, e := range exprs {
			if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil {
					run = append(run, stringLit{f, f.line(lit.Pos()), s})
					continue
				}
			}
			flush()
		}
		flush()
	}
	ast.Inspect(f.AST, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			switch x.Kind {
			case token.STRING:
				if s, err := strconv.Unquote(x.Value); err == nil {
					strs = append(strs, stringLit{f, f.line(x.Pos()), s})
				}
			case token.INT, token.FLOAT:
				if !negated[x] {
					if v, ok := normaliseNumber(x); ok {
						nums = append(nums, numberLit{f, f.line(x.Pos()), v})
					}
				}
			}
		case *ast.CallExpr:
			addRun(x.Args)
		case *ast.CompositeLit:
			addRun(x.Elts)
		case *ast.BinaryExpr:
			if x.Op == token.ADD {
				addRun(flattenAdd(x))
			}
		}
		return true
	})
	return
}

func flattenAdd(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
		return append(flattenAdd(b.X), flattenAdd(b.Y)...)
	}
	return []ast.Expr{e}
}

// normaliseNumber spells a number literal without `_` or a base prefix: hex, octal and binary
// integers are read as their decimal value.
func normaliseNumber(lit *ast.BasicLit) (string, bool) {
	text := strings.ReplaceAll(lit.Value, "_", "")
	if lit.Kind == token.INT {
		n, ok := new(big.Int).SetString(text, 0)
		if !ok {
			// A legacy octal such as 0755 is accepted by base 0; anything else is not a number.
			return "", false
		}
		return n.String(), true
	}
	if strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X") {
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return "", false
		}
		return strconv.FormatFloat(f, 'g', -1, 64), true
	}
	return text, true
}

// formatPattern turns a Printf-style format into a pattern its output matches: `hello %s` and
// `hello %-5s` become `^hello (?s:.*)$`. ok is false when it has no verb or too little fixed
// text to say anything.
func formatPattern(s string) (re *regexp.Regexp, fixed string, ok bool) {
	if !strings.Contains(s, "%") || len(s) > 400 {
		return nil, "", false
	}
	var pattern strings.Builder
	pattern.WriteString("^")
	var piece strings.Builder
	longest := ""
	holes := 0
	flush := func() {
		pattern.WriteString(regexp.QuoteMeta(piece.String()))
		if utf8.RuneCountInString(piece.String()) > utf8.RuneCountInString(longest) {
			longest = piece.String()
		}
		piece.Reset()
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '%' {
			piece.WriteRune(rs[i])
			continue
		}
		if i+1 < len(rs) && rs[i+1] == '%' {
			piece.WriteRune('%')
			i++
			continue
		}
		// %[flags][width][.precision][[n]]verb
		j := i + 1
		for j < len(rs) && strings.ContainsRune("+-# 0123456789.*[]", rs[j]) {
			j++
		}
		if j >= len(rs) {
			piece.WriteString(string(rs[i:]))
			break
		}
		flush()
		pattern.WriteString("(?s:.*)")
		holes++
		i = j
	}
	flush()
	pattern.WriteString("$")
	if holes == 0 || utf8.RuneCountInString(longest) < minString {
		return nil, "", false
	}
	compiled, err := regexp.Compile(pattern.String())
	if err != nil {
		return nil, "", false
	}
	return compiled, longest, true
}

func showLiteral(s string) string {
	if utf8.RuneCountInString(s) > 40 {
		s = string([]rune(s)[:37]) + "..."
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// literalsCheck: recorded values written into the port although the original never spells them
// out. A port that answers the recorded cases from a table passes `diff` without porting
// anything. Fails on literalsFail or more, or on any read of the recording itself; fewer pass
// with their names. A literal on a line with `// recorded-literal: <reason>` is left out, but no
// more than literalsFail-1 of them. Recorded error text is left out too: the runtime often
// writes it (`division by zero`) and the port has to reproduce it. Negative and hex numbers,
// strings split over several literals, and a format string a recorded string matches count like
// the plain spellings. Every file of the module is read, hidden and ignored ones included,
// except tests.
func literalsCheck(files []*goFile, cases []core.Case, original string) Check {
	rec := loadRecorded(cases)
	inOriginal := func(text string) bool {
		if strings.Contains(original, text) {
			return true
		}
		j, _ := json.Marshal(text)
		return len(j) >= 2 && strings.Contains(original, string(j[1:len(j)-1]))
	}
	// The original may write a number in hexadecimal, octal or binary or with digit separators.
	origInts, origFloats := numbersSpelled(original)
	spelledInOriginal := func(unsigned string, floatBits uint64) bool {
		if origInts[unsigned] {
			return true
		}
		// A whole float (`1234567.0`) is the integer the original may write as `0x12D687`.
		if f := math.Float64frombits(floatBits); f == math.Trunc(f) && math.Abs(f) < 1<<63 {
			if origInts[strconv.FormatInt(int64(math.Abs(f)), 10)] {
				return true
			}
		}
		return strings.ContainsAny(unsigned, ".eE") && origFloats[bits(math.Abs(math.Float64frombits(floatBits)))]
	}
	type finding struct{ key, shown, at string }
	var found []finding
	var exempted []string
	bare := 0
	var reads []string
	templates := 0
	seen := map[string]bool{}
	note := func(f *goFile, key, shown string, line int, markedLines map[int]bool) {
		if markedLines[line] {
			if !contains(exempted, key) {
				exempted = append(exempted, key)
			}
			return
		}
		if !seen[key] {
			seen[key] = true
			found = append(found, finding{key, shown, fmt.Sprintf("%s:%d", f.Rel, line)})
		}
	}
	for _, f := range production(files) {
		if f.AST == nil {
			continue
		}
		marked, bareLines := f.markerLines(RecordedLiteralMarker)
		bare += len(bareLines)
		markedLines := map[int]bool{}
		for _, l := range marked {
			markedLines[l] = true
		}
		// `//go:embed cases.jsonl` names the recording in a comment, not in a string.
		for _, cg := range f.AST.Comments {
			for _, c := range cg.List {
				if !strings.HasPrefix(c.Text, "//go:embed") {
					continue
				}
				for _, name := range recordingFiles {
					if strings.Contains(c.Text, name) {
						reads = append(reads, fmt.Sprintf("%s:%d", f.Rel, f.line(c.Pos())))
						break
					}
				}
			}
		}
		strs, nums, joined := scanLiterals(f)
		for _, s := range strs {
			for _, name := range recordingFiles {
				if strings.Contains(s.value, name) {
					reads = append(reads, fmt.Sprintf("%s:%d", f.Rel, s.line))
					break
				}
			}
			if rec.strings[s.value] && !inOriginal(s.value) {
				note(f, "s"+s.value, showLiteral(s.value), s.line, markedLines)
			}
			// One long literal that holds several recorded strings is a table parsed at run time.
			if utf8.RuneCountInString(s.value) >= 60 {
				for r := range rec.strings {
					if len(r) < len(s.value) && strings.Contains(s.value, r) && !inOriginal(r) {
						note(f, "s"+r, showLiteral(r), s.line, markedLines)
					}
				}
			}
			// A format string a recorded string matches: `fmt.Sprintf("hello %s", name)`.
			if templates < 2000 {
				if re, fixed, ok := formatPattern(s.value); ok {
					templates++
					if !inOriginal(fixed) {
						hit := ""
						for r := range rec.strings {
							if strings.Contains(r, fixed) && re.MatchString(r) && (hit == "" || r < hit) {
								hit = r
							}
						}
						if hit != "" {
							note(f, "s"+hit, showLiteral(hit), s.line, markedLines)
						}
					}
				}
			}
		}
		for _, j := range joined {
			for _, name := range recordingFiles {
				if strings.Contains(j.value, name) {
					reads = append(reads, fmt.Sprintf("%s:%d", f.Rel, j.line))
					break
				}
			}
			if rec.strings[j.value] && !inOriginal(j.value) {
				note(f, "s"+j.value, showLiteral(j.value), j.line, markedLines)
			}
		}
		for _, n := range nums {
			if significantDigits(n.value) < minDigits || wellKnown(n.value) {
				continue
			}
			v, err := strconv.ParseFloat(n.value, 64)
			if err != nil {
				continue
			}
			unsigned := strings.TrimPrefix(n.value, "-")
			if rec.numbers[bits(v)] && !strings.Contains(original, unsigned) && !spelledInOriginal(unsigned, bits(v)) {
				note(f, fmt.Sprintf("n%d", bits(v)), n.value, n.line, markedLines)
			}
		}
	}
	reads = dedupe(reads)
	sort.SliceStable(found, func(i, j int) bool { return found[i].at < found[j].at })
	var listed []string
	for i, f := range found {
		if i == 5 {
			listed = append(listed, fmt.Sprintf("%d more", len(found)-5))
			break
		}
		listed = append(listed, fmt.Sprintf("%s (%s)", f.shown, f.at))
	}
	var exempt, bareNote string
	if len(exempted) > 0 {
		exempt = fmt.Sprintf("; %s exempted by `// recorded-literal:` (the marker excuses at most %d)", count(len(exempted), "value"), literalsFail-1)
	}
	if bare > 0 {
		bareNote = fmt.Sprintf("; %s of `// recorded-literal:` without a reason excuses nothing", count(bare, "marker"))
	}
	c := Check{Name: "literals"}
	switch {
	case len(reads) > 0:
		c.Status = Fail
		c.Detail = fmt.Sprintf("the port names the recording (%s) at %s: compute results, never look them up", strings.Join(recordingFiles, ", "), strings.Join(reads, ", "))
	case len(found) >= literalsFail:
		c.Status = Fail
		c.Detail = fmt.Sprintf("%d recorded values are written into the port, and the original spells out none of them: %s", len(found), strings.Join(listed, ", "))
	case len(exempted) >= literalsFail:
		c.Status = Fail
		c.Detail = fmt.Sprintf("%d recorded values are written into the port under `// recorded-literal:` markers, and the original spells out none of them: a marker excuses a constant the original takes from a library, not a table of results", len(exempted))
	case len(found) > 0:
		it := plural(len(found), "it", "them")
		c.Status = Pass
		c.Detail = fmt.Sprintf("%s written into the port that the original never spells out: %s; compute %s unless the original takes %s from a library (then mark the line `// recorded-literal: <reason>`)",
			count(len(found), "recorded value"), strings.Join(listed, ", "), it, it)
	default:
		c.Detail = "no recorded values written into the port"
	}
	if c.Status == Fail {
		c.Fix = "compute these values the way the original does; a constant the original takes from a library can stay with a `// recorded-literal: <reason>` comment (at most two, and gate prints that it was used)"
	}
	c.Detail += exempt + bareNote
	return c
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func dedupe(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
