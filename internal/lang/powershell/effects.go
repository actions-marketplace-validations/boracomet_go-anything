package powershell

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// The reference's lang/effects.rs for PowerShell: why an export cannot be checked by its return
// value (it prints, or changes an argument in place), or by running it on any machine (it reads
// the environment, module state, or the clock and randomness with nothing to vary). PowerShell
// names are case-insensitive, so the code is searched lower-cased.
var (
	prints      = []string{"write-host", "write-error", "write-warning", "write-verbose", "write-information", "write-debug", "out-host", "out-file", "[console]::"}
	environment = []string{"$env:", "[environment]::", "get-location", "$pwd", "$home"}
	clockRandom = []string{"get-date", "get-random", "new-guid", "[datetime]::"}
	sharedState = []string{"$script:", "$global:"}
)

// mutators are methods of containers that change the object they are called on, lower case.
var mutators = map[string]bool{}

func init() {
	for _, m := range strings.Fields("push pop shift unshift splice sort reverse fill copywithin set add delete clear append extend insert remove discard update setdefault popitem popleft appendleft extendleft put putall putifabsent addall removeall retainall removeif offer poll addfirst addlast removefirst removelast addrange removeat removerange setlength sortby sortwith shuffle swap prepend delete_at delete_if keep_if store write") {
		mutators[m] = true
	}
}

// blank is code with comments (`#` and `<# ... #>`) and the text of string literals blanked, so
// a comment that says `Write-Host` is not a print. Code inside `$( ... )` of a double-quoted
// string runs, so it stays. Offsets and line breaks stay.
func blank(code string) string {
	b := []byte(code)
	out := append([]byte(nil), b...)
	wipe := func(from, to int) {
		for i := from; i < to && i < len(out); i++ {
			switch {
			case out[i] == '\n':
			case out[i] < 0x80:
				out[i] = ' '
			default:
				out[i] = '?'
			}
		}
	}
	for i := 0; i < len(b); {
		c := b[i]
		rest := code[i:]
		switch {
		case strings.HasPrefix(rest, "<#"):
			end := len(b)
			if p := strings.Index(code[i+2:], "#>"); p >= 0 {
				end = i + 2 + p + 2
			}
			wipe(i, end)
			i = end
		case c == '#':
			end := len(b)
			if p := strings.IndexByte(rest, '\n'); p >= 0 {
				end = i + p
			}
			wipe(i, end)
			i = end
		case c == '"' || c == '\'' || c == '`':
			j := i + 1
			var kept [][2]int
			for j < len(b) {
				if c == '"' && strings.HasPrefix(code[j:], "$(") {
					if end, ok := interpolationEnd(b, j); ok {
						kept = append(kept, [2]int{j, end})
						j = end
						continue
					}
				}
				if b[j] == '\n' && c != '`' {
					break
				}
				if b[j] == c {
					break
				}
				j++
			}
			end := min(j, len(b))
			from := i + 1
			for _, k := range kept {
				wipe(from, k[0])
				from = k[1]
			}
			wipe(from, end)
			i = min(end+1, len(b))
		default:
			i++
		}
	}
	return string(out)
}

// interpolationEnd is the byte after the `)` closing the `$(` at `at`.
func interpolationEnd(b []byte, at int) (int, bool) {
	depth := 1
	for k := at + 2; k < len(b); k++ {
		switch b[k] {
		case '"', '\'':
			q := b[k]
			k++
			for k < len(b) && b[k] != q && b[k] != '\n' {
				k++
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return k + 1, true
			}
		}
	}
	return 0, false
}

func isIdent(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '$' }

// findAll are the positions of needle in hay that do not continue a longer name before them.
func findAll(hay, needle string) []int {
	var out []int
	first, _ := utf8.DecodeRuneInString(needle)
	for from := 0; ; {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return out
		}
		at := from + i
		before, _ := utf8.DecodeLastRuneInString(hay[:at])
		continues := at > 0 && ((isIdent(first) && isIdent(before)) || before == '.')
		if !continues || strings.HasPrefix(needle, "$") {
			out = append(out, at)
		}
		from = at + len(needle)
	}
}

func assigns(after string) bool {
	a := strings.TrimLeft(after, " \t")
	if a == "" {
		return false
	}
	first := a[0]
	second := byte(0)
	if len(a) > 1 {
		second = a[1]
	}
	switch first {
	case '=':
		return second != '=' && second != '>' && second != '~'
	case '+', '-':
		return second == '=' || second == first
	case '*', '/', '%', '|', '&', '^':
		return second == '='
	case '<', '>':
		return strings.HasPrefix(a, "<<=") || strings.HasPrefix(a, ">>=")
	}
	return false
}

// afterBrackets is the part of s after a balanced `[ ... ]` that starts at s[0].
func afterBrackets(s string) (string, bool) {
	depth := 0
	for i, c := range s {
		switch c {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return s[i+1:], true
			}
		}
	}
	return "", false
}

func identEnd(s string) int {
	for i, c := range s {
		if !isIdent(c) {
			return i
		}
	}
	return len(s)
}

// mutatedParam is why code changes the object of one of params in place, or "".
func mutatedParam(params []string, code string) string {
	hay := strings.ToLower(code)
	for _, p := range params {
		if p == "" {
			continue
		}
		needle := "$" + strings.ToLower(strings.TrimPrefix(p, "$"))
		found := func(what string) string { return fmt.Sprintf("mutates its argument `%s` in place (%s)", p, what) }
		for _, at := range findAll(hay, needle) {
			after := hay[at+len(needle):]
			if r, _ := utf8.DecodeRuneInString(after); after != "" && isIdent(r) {
				continue
			}
			member, isMember := "", false
			for _, sep := range []string{".", "->", "?."} {
				if m, ok := strings.CutPrefix(after, sep); ok {
					member, isMember = m, true
					break
				}
			}
			if isMember {
				end := identEnd(member)
				method, tail := member[:end], member[end:]
				if strings.HasPrefix(tail, "(") || strings.HasPrefix(tail, "!") {
					if mutators[method] || (strings.HasPrefix(method, "set") && len(method) > 3) {
						return found("." + method + "()")
					}
				} else if assigns(tail) {
					return found("assigns `" + method + "`")
				}
				rest := tail
				for {
					r, ok := strings.CutPrefix(rest, ".")
					if !ok {
						break
					}
					rest = r[identEnd(r):]
				}
				if len(rest) != len(tail) && assigns(rest) {
					return found("assigns a field")
				}
				if strings.HasPrefix(rest, "[") {
					if r, ok := afterBrackets(rest); ok && assigns(r) {
						return found("assigns an element")
					}
				}
			} else if strings.HasPrefix(after, "[") {
				if r, ok := afterBrackets(after); ok && assigns(r) {
					return found("assigns an element")
				}
			}
		}
		for _, pat := range []string{"del " + needle, "delete " + needle} {
			for _, at := range findAll(hay, pat) {
				if r, _ := utf8.DecodeRuneInString(hay[at+len(pat):]); at+len(pat) >= len(hay) || !isIdent(r) {
					return found("deletes from it")
				}
			}
		}
	}
	return ""
}

func first(hay string, needles []string) string {
	for _, n := range needles {
		if len(findAll(hay, n)) > 0 {
			return strings.TrimRight(n, "( .")
		}
	}
	return ""
}

// reason is why an export with these parameters and this text cannot be checked by its return
// value; "" when it has none as far as a text scan can tell. PowerShell is not a language whose
// calls' effects `record` observes, so changing an argument and printing both keep it.
func reason(params []string, code string) string {
	code = blank(code)
	if why := mutatedParam(params, code); why != "" {
		return why + ": the recording only compares return values, not the arguments after the call"
	}
	hay := strings.ToLower(code)
	if what := first(hay, environment); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if what := first(hay, sharedState); what != "" {
		return fmt.Sprintf("uses state outside its arguments (`%s`): a port would own a second copy", what)
	}
	if len(params) == 0 {
		if what := first(hay, clockRandom); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	if what := first(hay, prints); what != "" {
		return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", what)
	}
	return ""
}

// scanEffectRisks adds the environment, shared-state and clock risks by line (the reference's
// `scan_risks`), so a function that reads the machine is not "ready" with no risk listed.
func scanEffectRisks(source string, facts *lang.FileFacts) {
	code := strings.ToLower(blank(source))
	lists := []struct {
		needles []string
		risk    risks.Risk
	}{{environment, risks.SharedState}, {sharedState, risks.SharedState}, {clockRandom, risks.ClockAndRandom}}
	for n, line := range strings.Split(code, "\n") {
		for _, l := range lists {
			for _, needle := range l.needles {
				if len(findAll(line, needle)) > 0 {
					facts.AddRisk(l.risk, n+1)
					break
				}
			}
		}
	}
}
