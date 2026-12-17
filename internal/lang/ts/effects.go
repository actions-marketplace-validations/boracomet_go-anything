package ts

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Effects of an export that `record` cannot see: it compares return values only, so a function
// that changes its argument in place, prints, or returns nothing is "matched" by a port that
// does nothing. The reference keeps one text-based rule for every language (`lang/effects.rs`);
// this file is its TS/JS half. The checks read the function's text with comments and string
// contents blanked.

// mutators are the mutating methods of containers, lower case. A method of this name called on
// a parameter changes the caller's object.
var mutators = set("push", "pop", "shift", "unshift", "splice", "sort", "reverse", "fill",
	"copywithin", "set", "add", "delete", "clear", "append", "extend", "insert", "remove",
	"discard", "update", "setdefault", "popitem", "popleft", "appendleft", "extendleft", "put",
	"putall", "putifabsent", "addall", "removeall", "retainall", "removeif", "offer", "poll",
	"addfirst", "addlast", "removefirst", "removelast", "addrange", "removeat", "removerange",
	"setlength", "sortby", "sortwith", "shuffle", "swap", "prepend", "delete_at", "delete_if",
	"keep_if", "store", "write")

// printCalls are print calls: output the recording does not capture.
var printCalls = []string{
	"console.log(", "console.error(", "console.warn(", "console.info(",
	"console.debug(", "console.table(", "console.dir(", "console.dirxml(",
	"console.count(", "console.group(", "console.groupCollapsed(",
	"console.timeEnd(", "console.timeLog(", "console.trace(", "console.assert(",
	"process.stdout.write(", "process.stderr.write(",
}

// stdoutPrinters are the calls whose text goes to standard output, which `record` captures.
// Anything else that prints (standard error, stateful counters/timers) keeps the function in the original.
var stdoutPrinters = []string{
	"console.log(", "console.info(", "console.debug(", "console.dir(", "console.dirxml(",
	"process.stdout.write(",
}

// environmentReads are reads of the environment, working directory, process or machine: the
// recording would hold this machine's value.
var environmentReads = []string{
	"process.env", "process.argv", "process.argv0", "process.execPath", "process.execArgv",
	"process.cwd(", "process.pid", "process.ppid",
	"process.getuid(", "process.geteuid(", "process.getgid(", "process.getegid(", "process.getgroups(",
	"os.homedir(", "os.hostname(", "os.tmpdir(", "os.userInfo(", "os.cpus(",
	"os.availableParallelism(", "os.freemem(", "os.totalmem(", "os.loadavg(", "os.uptime(",
	"os.networkInterfaces(",
	"path.resolve(", "path.posix.resolve(", "path.win32.resolve(",
}

// clockAndRandom are clock and random calls: a function that takes nothing and reads one gives
// a different answer each call, and the single recorded case is one moment.
var clockAndRandom = []string{
	"Date.now(", "new Date(", "Date(", "Math.random(", "performance.now(", "process.uptime(",
	"crypto.randomUUID(", "crypto.getRandomValues(", "crypto.randomBytes(", "process.hrtime(",
	"process.hrtime.bigint(", "crypto.randomInt(", "crypto.randomFillSync(", "crypto.randomFill(",
}

// spaceBeforeParen is a name followed by blanks and an opening parenthesis: `Date.now ()` is the
// call `Date.now()`.
var spaceBeforeParen = regexp.MustCompile(`([\p{L}\p{N}_$])[ \t]+\(`)

func isIdentRune(c rune) bool {
	return c == '_' || c == '$' || unicode.IsLetter(c) || unicode.IsDigit(c)
}

func isIdentByteStart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return s != "" && isIdentRune(r)
}

func lastRune(s string) (rune, bool) {
	if s == "" {
		return 0, false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r, true
}

// blank returns code with comments and the insides of string literals blanked, so a docstring
// that says `console.log(x)` is not a print. Offsets and line breaks stay.
func blank(code string) string {
	b := []byte(code)
	out := append([]byte(nil), b...)
	blankRange := func(from, to int) {
		for i := from; i < to && i < len(out); i++ {
			switch {
			case out[i] != '\n' && out[i] < 0x80:
				out[i] = ' '
			case out[i] >= 0x80:
				out[i] = '?'
			}
		}
	}
	i := 0
	for i < len(b) {
		c := b[i]
		rest := b[i:]
		switch {
		case c == '/' && len(rest) > 1 && rest[1] == '/':
			end := len(b)
			if p := strings.IndexByte(code[i:], '\n'); p >= 0 {
				end = i + p
			}
			blankRange(i, end)
			i = end
		case c == '/' && len(rest) > 1 && rest[1] == '*':
			end := len(b)
			if p := strings.Index(code[i+2:], "*/"); p >= 0 {
				end = i + 2 + p + 2
			}
			blankRange(i, end)
			i = end
		case c == '/' && regexCanStart(out[:i]) && regexEnd(b, i) >= 0:
			end := regexEnd(b, i)
			blankRange(i+1, end-1)
			i = end
		case c == '"' || c == '\'' || c == '`':
			j := i + 1
			var kept [][2]int
			for j < len(b) {
				if end := interpolationEnd(c, b, j); end >= 0 {
					kept = append(kept, [2]int{j, end})
					j = end
					continue
				}
				if b[j] == '\n' && c != '`' {
					// An unterminated quote (an apostrophe in a comment-like text): stop at the line.
					break
				} else if b[j] == c {
					break
				}
				if b[j] == '\\' {
					j++
				}
				j++
			}
			end := min(j, len(b))
			from := i + 1
			for _, k := range kept {
				blankRange(from, k[0])
				from = k[1]
			}
			blankRange(from, end)
			i = min(end+1, len(b))
		default:
			i++
		}
	}
	return string(out)
}

// regexCanStart reports whether a `/` after `before` (already blanked) starts a JS regular
// expression literal rather than a division.
func regexCanStart(before []byte) bool {
	text := strings.TrimRight(string(before), " \t\r\n")
	if text == "" {
		return true
	}
	last := text[len(text)-1]
	isWord := func(c byte) bool {
		return c == '_' || c == '$' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	}
	if isWord(last) {
		start := len(text)
		for start > 0 && isWord(text[start-1]) {
			start--
		}
		switch text[start:] {
		case "return", "typeof", "instanceof", "in", "of", "new", "delete", "void", "throw", "case", "do", "else", "yield", "await":
			return true
		}
		return false
	}
	if strings.HasSuffix(text, "++") || strings.HasSuffix(text, "--") {
		return false
	}
	if last == '!' && len(text) > 1 {
		p := text[len(text)-2]
		if isWord(p) || p == ')' || p == ']' {
			return false
		}
	}
	return strings.IndexByte("(,=:[!&|?{};+-*%<>~^", last) >= 0
}

// regexEnd is the byte after the closing `/` of the regular expression literal opened at
// `open`, or -1 when the line ends first.
func regexEnd(b []byte, open int) int {
	j := open + 1
	class := false
	for j < len(b) {
		switch b[j] {
		case '\n':
			return -1
		case '\\':
			j++
		case '[':
			class = true
		case ']':
			class = false
		case '/':
			if !class {
				return j + 1
			}
		}
		j++
	}
	return -1
}

// interpolationEnd is where the interpolation that starts at `at` inside a template literal
// ends (the byte after its closing bracket), or -1 when there is none there, or when it never
// closes (the text is then left blanked).
func interpolationEnd(quote byte, b []byte, at int) int {
	if quote != '`' || at+1 >= len(b) || b[at] != '$' || b[at+1] != '{' {
		return -1
	}
	depth := 1
	k := at + 2
	for k < len(b) {
		// Comments inside the expression (`${ /* } */ process.env.HOME }`): a bracket in one
		// does not close it.
		if b[k] == '/' && k+1 < len(b) && b[k+1] == '*' {
			k += 2
			for k+1 < len(b) && !(b[k] == '*' && b[k+1] == '/') {
				k++
			}
			if k+1 >= len(b) {
				return -1
			}
			k += 2
			continue
		}
		if b[k] == '/' && k+1 < len(b) && b[k+1] == '/' {
			for k < len(b) && b[k] != '\n' {
				k++
			}
			continue
		}
		switch ch := b[k]; {
		case ch == '"' || ch == '\'':
			// A string inside the interpolation: skip it whole.
			k++
			for k < len(b) && b[k] != ch && b[k] != '\n' {
				if b[k] == '\\' {
					k++
				}
				k++
			}
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				return k + 1
			}
		}
		k++
	}
	return -1
}

// findAll lists the positions of needle in hay that do not continue a longer name before them.
func findAll(hay, needle string) []int {
	var out []int
	for from := 0; ; {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return out
		}
		i += from
		from = i + 1
		before, ok := lastRune(hay[:i])
		first, _ := utf8.DecodeRuneInString(needle)
		last, _ := lastRune(needle)
		// `xconsole.log(` is not `console.log(`, `x.print(` is not a global print, and
		// `process.pidfd` is not `process.pid`.
		continues := ok && ((isIdentRune(first) && isIdentRune(before)) || before == '.')
		if !continues && isIdentRune(last) {
			if after, size := utf8.DecodeRuneInString(hay[i+len(needle):]); size > 0 && isIdentRune(after) {
				continues = true
			}
		}
		if !continues || strings.HasPrefix(needle, "$") {
			out = append(out, i)
		}
	}
}

func hasAny(hay, needle string) bool { return len(findAll(hay, needle)) > 0 }

// assigns reports whether `after` starts an assignment.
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
	for i := 0; i < len(s); i++ {
		switch s[i] {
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
	for i, r := range s {
		if !isIdentRune(r) {
			return i
		}
	}
	return len(s)
}

// mutatedParam finds the parameter whose object `code` changes in place, if any: the reason.
func mutatedParam(params []string, code string) string {
	for _, p := range params {
		if p == "" {
			continue
		}
		found := func(what string) string {
			return fmt.Sprintf("mutates its argument `%s` in place (%s)", p, what)
		}
		for _, at := range findAll(code, p) {
			after := code[at+len(p):]
			if isIdentByteStart(after) {
				continue
			}
			// `p.method(`, `p.field =`, `p.a.b +=`
			member, ok := strings.CutPrefix(after, ".")
			if !ok {
				member, ok = strings.CutPrefix(after, "?.")
			}
			switch {
			case ok:
				end := identEnd(member)
				method, tail := member[:end], member[end:]
				if strings.HasPrefix(tail, "(") || strings.HasPrefix(tail, "!") {
					lower := strings.ToLower(method)
					if mutators[lower] || (strings.HasPrefix(method, "set") && len(method) > 3 && method[3] >= 'A' && method[3] <= 'Z') {
						return found("." + method + "()")
					}
				} else if assigns(tail) {
					return found("assigns `" + method + "`")
				}
				// `p.a.b = x` and `p.a[0] = x`
				rest := tail
				for strings.HasPrefix(rest, ".") {
					r := rest[1:]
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
			case strings.HasPrefix(after, "["):
				if r, ok := afterBrackets(after); ok && assigns(r) {
					return found("assigns an element")
				}
			}
		}
		// `delete p.x`
		for _, pat := range []string{"del " + p, "delete " + p} {
			for _, at := range findAll(code, pat) {
				if !isIdentByteStart(code[at+len(pat):]) {
					return found("deletes from it")
				}
			}
		}
	}
	return ""
}

// observed is what a top-level function does that the recording sees: the parameters it
// changes in place, and whether it writes to standard output. Judged from the text; a miss is
// caught by `diff`, which compares the arguments after the call whatever this says.
func observed(params []string, code string) (mutates []string, prints bool) {
	code = spaceBeforeParen.ReplaceAllString(blank(code), "$1(")
	for _, p := range params {
		if p != "" && mutatedParam([]string{p}, code) != "" {
			mutates = append(mutates, p)
		}
	}
	for _, p := range stdoutPrinters {
		if hasAny(code, p) {
			prints = true
			break
		}
	}
	return mutates, prints
}

// reasonText says why an export with these parameters and this body cannot be checked by its
// return value: it prints, or changes an argument in place. "" when it does neither as far as
// a text scan of the body can tell (comments and string contents are ignored). This is the
// rule for a class's methods; a top-level function goes through functionReason.
func reasonText(params []string, code string) string { return reasonWith(params, code, false) }

// functionReason is reasonText for a top-level function: TS/JS observe a call's effects, so
// changing an argument in place and printing to standard output are not reasons to keep it.
func functionReason(params []string, code string) string { return reasonWith(params, code, true) }

// constructorReason is the review of a class constructor: changing an argument in place and
// printing to another stream than standard output are not seen by the recording, as for a
// method; standard output is captured by `record`, as for a function.
func constructorReason(params []string, code string) string {
	return reasonWith2(params, code, false, true)
}

func reasonWith(params []string, code string, observedLang bool) string {
	return reasonWith2(params, code, observedLang, observedLang)
}

func reasonWith2(params []string, code string, observedLang, stdoutSeen bool) string {
	code = spaceBeforeParen.ReplaceAllString(blank(code), "$1(")
	if !observedLang {
		if why := mutatedParam(params, code); why != "" {
			return why + ": the recording only compares return values, not the arguments after the call"
		}
	}
	find := func(needles []string) string {
		for _, n := range needles {
			if hasAny(code, n) {
				return strings.TrimRight(n, "( .")
			}
		}
		return ""
	}
	if what := find(environmentReads); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if len(params) == 0 {
		if what := find(clockAndRandom); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	for _, p := range printCalls {
		// What `record` captures is not a reason: standard output, for a function.
		if stdoutSeen && contains(stdoutPrinters, p) {
			continue
		}
		if hasAny(code, p) {
			return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", strings.TrimRight(p, "( ."))
		}
	}
	return ""
}

// handedTo are the methods that call the callback they are handed.
var handedTo = []string{".map(", ".forEach(", ".filter(", ".reduce(", ".some(", ".every(", ".find(",
	".findIndex(", ".flatMap(", ".sort(", ".then(", ".catch(", ".replace(", ".replaceAll("}

// calledParam finds the untyped parameter that the body calls (`plugin(1)`): a function value,
// which a Go port can neither take nor call. Judged from the text, so only a call of the bare
// name counts.
func calledParam(untyped []string, code string) string {
	code = blank(code)
	for _, name := range untyped {
		handed := false
		for _, m := range handedTo {
			for from := 0; ; {
				i := strings.Index(code[from:], m)
				if i < 0 {
					break
				}
				i += from
				from = i + 1
				arg := strings.TrimLeft(code[i+len(m):], " \t\r\n")
				if strings.HasPrefix(arg, name) && !isIdentByteStart(arg[len(name):]) {
					handed = true
				}
			}
		}
		if handed {
			return fmt.Sprintf("hands its parameter `%s` to a method that calls it: a function value cannot cross the bridge", name)
		}
		for _, at := range findAll(code, name) {
			after := code[at+len(name):]
			if strings.HasPrefix(strings.TrimLeft(after, " \t"), "(") && !isIdentByteStart(after) {
				// `function f(plugin)` is the declaration, not a call.
				lineStart := strings.LastIndexByte(code[:at], '\n') + 1
				head := strings.TrimRight(code[lineStart:at], " \t\r\n")
				if !strings.HasSuffix(head, "function") && !strings.HasSuffix(head, "function*") {
					return fmt.Sprintf("calls its parameter `%s`: a function value cannot cross the bridge", name)
				}
				break
			}
		}
	}
	return ""
}

// hasValueReturn reports whether the text of a function body has a `return` that gives a value
// (`return x`, not a bare `return;`).
func hasValueReturn(body string) bool {
	code := blank(body)
	for from := 0; ; {
		i := strings.Index(code[from:], "return")
		if i < 0 {
			return false
		}
		i += from
		from = i + 1
		if before, ok := lastRune(code[:i]); ok && isIdentRune(before) {
			continue
		}
		after := code[i+len("return"):]
		if isIdentByteStart(after) {
			continue
		}
		rest := strings.TrimLeft(after, " \t")
		if !(rest == "" || strings.IndexByte(";\n\r}", rest[0]) >= 0) {
			return true
		}
	}
}
