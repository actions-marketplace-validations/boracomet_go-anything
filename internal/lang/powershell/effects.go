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
	prints      = []string{"write-host", "write-error", "write-warning", "write-verbose", "write-information", "write-debug", "out-host", "out-file", "[console]::", "[system.console]::"}
	environment = []string{"$env:", "[environment]::", "[system.environment]::", "get-location", "$pwd", "$home", "$pshome", "$pid",
		"$psscriptroot", "$pscommandpath", "$psculture", "$psuiculture", "get-culture", "get-uiculture", "get-timezone",
		"resolve-path", "convert-path", "[io.path]::getfullpath(", "[system.io.path]::getfullpath(",
		"[io.path]::gettemppath(", "[system.io.path]::gettemppath(",
		"[io.path]::gettempfilename(", "[system.io.path]::gettempfilename(",
		"[io.path]::getrandomfilename(", "[system.io.path]::getrandomfilename(", "new-temporaryfile"}
	// Only these static members of `[datetime]` read the clock; `IsLeapYear` and `DaysInMonth`
	// compute from their arguments, and so does `Parse` when the string has a date. `Parse` of a
	// time-only string (`'09:00'`) reads today's date: see timeOnly.
	clockRandom = []string{"get-date", "get-random", "new-guid", "[datetime]::now", "[datetime]::utcnow",
		"[datetime]::today", "[system.datetime]::now", "[system.datetime]::utcnow", "[system.datetime]::today",
		"[datetimeoffset]::now", "[datetimeoffset]::utcnow", "[system.datetimeoffset]::now", "[system.datetimeoffset]::utcnow",
		"[guid]::newguid(", "[system.guid]::newguid(", "[random]::new()", "[system.random]::new()",
		"new-object random", "new-object system.random",
		"[diagnostics.stopwatch]::gettimestamp(", "[system.diagnostics.stopwatch]::gettimestamp(",
		"[diagnostics.stopwatch]::startnew(", "[system.diagnostics.stopwatch]::startnew("}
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
				if c == '"' && b[j] == '`' && j+1 < len(b) {
					j += 2 // an escaped `$` is text
					continue
				}
				// `"$env:HOME/x"` and `"$PSScriptRoot"` read the variable: it stays visible.
				if c == '"' && b[j] == '$' && j+1 < len(b) && (isIdent(rune(b[j+1])) || b[j+1] == '{') {
					end := j + 1
					if b[end] == '{' {
						for end < len(b) && b[end] != '}' && b[end] != '\n' {
							end++
						}
						end = min(end+1, len(b))
					} else {
						for end < len(b) && (isIdent(rune(b[end])) || (b[end] == ':' && end+1 < len(b) && isIdent(rune(b[end+1])))) {
							end++
						}
					}
					kept = append(kept, [2]int{j, end})
					j = end
					continue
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

// findAll are the positions of needle in hay that do not continue a longer name before them, nor,
// for a needle that ends in a name (`[datetime]::now`), after them (`[datetime]::nowish`).
func findAll(hay, needle string) []int {
	var out []int
	first, _ := utf8.DecodeRuneInString(needle)
	last, _ := utf8.DecodeLastRuneInString(needle)
	// A name that ends in a letter must end the name in the code: `Get-DateFormat` is not
	// `Get-Date`, `$PidFile` is not `$PID` (upstream #1856, #1926, #1204).
	member := isIdent(last)
	for from := 0; ; {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return out
		}
		at := from + i
		before, _ := utf8.DecodeLastRuneInString(hay[:at])
		continues := at > 0 && ((isIdent(first) && isIdent(before)) || before == '.')
		next, _ := utf8.DecodeRuneInString(hay[at+len(needle):])
		longer := member && at+len(needle) < len(hay) && isIdent(next)
		if (!continues || strings.HasPrefix(needle, "$")) && !longer {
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
	raw := code
	code = blank(code)
	if why := mutatedParam(params, code); why != "" {
		return why + ": the recording only compares return values, not the arguments after the call"
	}
	lower := asciiLower(code)
	hay := squeezeStaticMembers(lower)
	if what := first(hay, environment); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if what := first(hay, sharedState); what != "" {
		return fmt.Sprintf("uses state outside its arguments (`%s`): a port would own a second copy", what)
	}
	if len(params) == 0 {
		what := first(hay, clockRandom)
		if what == "" {
			what = timeOnly(raw, lower)
		}
		if what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	if what := first(lower, prints); what != "" {
		return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", what)
	}
	return ""
}

// scanEffectRisks adds the environment, shared-state and clock risks by line (the reference's
// `scan_risks`), so a function that reads the machine is not "ready" with no risk listed.
func scanEffectRisks(source string, facts *lang.FileFacts) {
	code := asciiLower(blank(source))
	rawLines := strings.Split(source, "\n")
	lists := []struct {
		needles []string
		risk    risks.Risk
	}{{environment, risks.SharedState}, {sharedState, risks.SharedState}, {clockRandom, risks.ClockAndRandom}}
	for n, line := range strings.Split(code, "\n") {
		hay := squeezeStaticMembers(line)
		time := n < len(rawLines) && timeOnly(rawLines[n], line) != ""
		for _, l := range lists {
			hit := l.risk == risks.ClockAndRandom && time
			for _, needle := range l.needles {
				hit = hit || len(findAll(hay, needle)) > 0
			}
			// The syntax scan already adds some of these calls (`Get-Date`): one call is one hit.
			seen := false
			for _, at := range facts.Risks[l.risk] {
				seen = seen || at == n+1
			}
			if hit && !seen {
				facts.AddRisk(l.risk, n+1)
			}
		}
	}
}

// asciiLower lowers ASCII letters only, so offsets into the original text stay.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// squeezeStaticMembers removes the blanks PowerShell allows between `::` and a static member
// (`[datetime]:: Now`); the lists spell it without them.
func squeezeStaticMembers(s string) string {
	var out strings.Builder
	for {
		i := strings.Index(s, "::")
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:i+2])
		s = strings.TrimLeft(s[i+2:], " \t")
	}
}

// timeOnly finds `[datetime]::Parse('09:00')`, `[datetime]::ParseExact('09:00', ...)` and a
// `[datetime]'17:30'` cast: a string with a time and no date takes today's date from the clock
// (rust-anything #1404). code is raw blanked and lowered byte for byte, so a quote seen in code
// opens the literal at the same place in raw. It returns what was found, or "".
func timeOnly(raw, code string) string {
	ws := func(s string) string { return strings.TrimLeftFunc(s, unicode.IsSpace) }
	for _, ty := range []string{"[system.datetime]", "[datetime]"} {
		for from := 0; ; {
			i := strings.Index(code[from:], ty)
			if i < 0 {
				break
			}
			i += from
			from = i + len(ty)
			spaced := ws(code[i+len(ty):])
			what, exact, rest := ty, false, spaced
			if member, ok := strings.CutPrefix(spaced, "::"); ok {
				member = ws(member)
				end := strings.IndexFunc(member, func(c rune) bool { return !isIdent(c) })
				if end < 0 {
					end = len(member)
				}
				name := member[:end]
				if name != "parse" && name != "parseexact" {
					continue
				}
				args, ok := strings.CutPrefix(ws(member[end:]), "(")
				if !ok {
					continue
				}
				what, exact, rest = ty+"::"+name, name == "parseexact", ws(args)
			}
			value, afterValue, ok := literalAt(raw, code, rest)
			if !ok {
				continue
			}
			// `NoCurrentDateDefault` fills in 0001-01-01, not today.
			if strings.Contains(what, "::") {
				depth, end := 1, len(afterValue)
				for k, c := range afterValue {
					if c == '(' {
						depth++
					} else if c == ')' {
						depth--
					}
					if depth == 0 {
						end = k
						break
					}
				}
				if strings.Contains(afterValue[:end], "nocurrentdatedefault") {
					continue
				}
			}
			isTime := isTimeOnly(value)
			if exact {
				if next, ok := strings.CutPrefix(ws(afterValue), ","); ok {
					if format, _, ok := literalAt(raw, code, ws(next)); ok {
						isTime = isTimeOnlyFormat(format)
					}
				}
			}
			if isTime {
				return what
			}
		}
	}
	return ""
}

// literalAt is the string literal that starts rest (a tail of code), read from raw at the same
// place, and the part of code after its closing quote.
func literalAt(raw, code, rest string) (string, string, bool) {
	if rest == "" || (rest[0] != '\'' && rest[0] != '"') {
		return "", "", false
	}
	open := len(code) - len(rest) + 1
	n := strings.IndexByte(code[open:], rest[0])
	if n < 0 || open+n > len(raw) {
		return "", "", false
	}
	return raw[open : open+n], code[open+n+1:], true
}

// isTimeOnly reports a date string with a time and no date: `09:00`, `17:30:15`, but not
// `2024-02-29 09:00`, `1/2/2024`, `29.02.2024`, `20240229 09:00` or `Sat, 18 Aug 2018 07:22:16 GMT`.
func isTimeOnly(text string) bool {
	for _, word := range strings.FieldsFunc(text, func(c rune) bool { return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') }) {
		w := strings.ToLower(word)
		for _, m := range []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"} {
			if strings.HasPrefix(w, m) {
				return false
			}
		}
	}
	b := strings.TrimSpace(text)
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	dateMark, anyDigit, run, compact := false, false, 0, false
	for i := 0; i < len(b); i++ {
		if digit(b[i]) {
			anyDigit = true
			run++
			compact = compact || run >= 6
		} else {
			run = 0
		}
		if i+2 < len(b) && digit(b[i]) && strings.IndexByte("-/.", b[i+1]) >= 0 && digit(b[i+2]) {
			dateMark = true
		}
	}
	// `9 AM`, `9pm`, `12 am`: an hour with a meridiem and no colon is still a time (#1456).
	meridiem := false
	for _, word := range strings.FieldsFunc(text, func(c rune) bool { return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') }) {
		if w := strings.ToLower(word); w == "am" || w == "pm" {
			meridiem = true
		}
	}
	return (strings.Contains(b, ":") || meridiem) && anyDigit && !dateMark && !compact
}

// isTimeOnlyFormat reports a .NET date format that reads a time and no date: `HH:mm`, `HHmm`,
// `h:mm tt`, `mm:ss`, or the standard `t` and `T`.
func isTimeOnlyFormat(format string) bool {
	f := strings.TrimSpace(format)
	if utf8.RuneCountInString(f) == 1 {
		return f == "t" || f == "T"
	}
	var fields strings.Builder
	for _, c := range f {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			fields.WriteRune(c)
		}
	}
	s := fields.String()
	// Any time field counts, not only the hour: `mm:ss` and `ss.fff` read a time and no date.
	return !strings.ContainsAny(s, "dMyg") && strings.ContainsAny(s, "Hhmsf")
}
