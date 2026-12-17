package python

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Effects of an export that `record` cannot see: it compares return values only, so a function
// that changes its argument in place, prints, or returns nothing is "matched" by a port that does
// nothing. This is the Python half of rust-anything's `lang/effects.rs`, judged from the text of
// the function (comments and string contents are blanked first).

// mutators are mutating methods of containers, lower case. A method of this name called on a
// parameter changes the caller's object.
var mutators = stringSet(setOf(
	"push", "pop", "shift", "unshift", "splice", "sort", "reverse", "fill", "copywithin", "set",
	"add", "delete", "clear", "append", "extend", "insert", "remove", "discard", "update",
	"setdefault", "popitem", "popleft", "appendleft", "extendleft", "put", "putall",
	"putifabsent", "addall", "removeall", "retainall", "removeif", "offer", "poll", "addfirst",
	"addlast", "removefirst", "removelast", "addrange", "removeat", "removerange", "setlength",
	"sortby", "sortwith", "shuffle", "swap", "prepend", "delete_at", "delete_if", "keep_if",
	"store", "write",
))

// printCalls are print calls: output the recording does not capture.
var printCalls = []string{"print(", "sys.stdout.write(", "sys.stderr.write("}

// stdoutPrinters are the calls whose text goes to standard output, which `record` captures.
// Anything else that prints (standard error, a file object) is not seen and keeps the function
// in Python.
var stdoutPrinters = []string{"print(", "sys.stdout.write("}

// environmentReads are reads of the environment, working directory, locale, platform or process:
// the recording would hold this machine's value.
var environmentReads = []string{
	"os.environ", "os.getenv(", "environ[", "environ.get(", "getenv(",
	"sys.argv", "sys.orig_argv", "sys.executable",
	"os.getcwd(", "os.getcwdb(",
	"Path.home(", "Path.cwd(",
	"expanduser(", "os.path.expanduser(", "os.path.expandvars(",
	"os.path.abspath(", "os.path.realpath(",
	"os.getpid(", "os.getppid(", "getpass.getuser(", "tempfile.gettempdir(",
	"socket.gethostname(", "os.getlogin(", "os.getuid(", "os.geteuid(",
	"os.getgid(", "os.getegid(", "os.getgroups(",
	"os.cpu_count(", "multiprocessing.cpu_count(",
	"platform.node(", "os.uname(", "platform.uname(",
	"locale.getlocale(", "locale.getpreferredencoding(", "locale.getencoding(",
	"locale.getdefaultlocale(", "locale.localeconv(", "locale.nl_langinfo(",
	"time.tzname", "time.timezone", "time.altzone", "time.daylight",
	"shutil.get_terminal_size(", "os.get_terminal_size(", "shutil.disk_usage(",
	"os.getloadavg(", "os.times(", "shutil.which(",
	"platform.system(", "platform.machine(", "platform.processor(",
	"platform.release(", "platform.version(", "platform.platform(",
	"platform.architecture(", "platform.python_version(",
	"platform.python_version_tuple(", "platform.python_implementation(",
	"platform.libc_ver(", "platform.mac_ver(", "platform.win32_ver(",
	"platform.freedesktop_os_release(",
}

// clockAndRandomCalls: a function that takes nothing and reads one gives a different answer
// each call, and the single recorded case is one moment.
var clockAndRandomCalls = []string{
	"time.time(", "time.time_ns(", "time.monotonic(", "time.monotonic_ns(",
	"time.perf_counter(", "time.perf_counter_ns(",
	"time.process_time(", "time.process_time_ns(",
	"time.thread_time(", "time.thread_time_ns(",
	"time.clock_gettime(", "time.clock_gettime_ns(",
	"os.urandom(",
	"datetime.now(", "datetime.utcnow(", "date.today(", "datetime.today(",
	"datetime.datetime.now(", "datetime.datetime.utcnow(", "datetime.datetime.today(", "datetime.date.today(",
	"time.localtime(", "time.gmtime(", "time.strftime(", "time.ctime(", "time.asctime(",
	"random.", "uuid.uuid", "secrets.",
	"tempfile.mkstemp(", "tempfile.mkdtemp(",
}

// pythonClockRead reports whether a resolved dotted callee reads the clock or randomness.
func pythonClockRead(name string) bool {
	if name == "" {
		return false
	}
	for _, n := range clockAndRandomCalls {
		switch {
		case strings.HasSuffix(n, "("):
			if name == strings.TrimSuffix(n, "(") {
				return true
			}
		case strings.HasSuffix(n, "."):
			if strings.HasPrefix(name, n) {
				return true
			}
		case n == "uuid.uuid":
			if strings.HasPrefix(name, n) {
				return true
			}
		}
	}
	return false
}

// pythonEnvCall reports whether a resolved dotted callee reads the environment or machine state.
func pythonEnvCall(name string) bool {
	if name == "" {
		return false
	}
	if name == "pathlib.Path.home" || name == "pathlib.Path.cwd" {
		return true
	}
	for _, n := range environmentReads {
		if strings.HasSuffix(n, "(") && name == strings.TrimSuffix(n, "(") {
			return true
		}
	}
	return false
}

// requiresImport reports whether a machine/clock read needs a real resolved module binding
// rather than a raw text hit (for example `datetime.time()` after `import datetime` is a type,
// whereas after `import time as datetime` it is `time.time()`).
func requiresImport(name string) bool {
	if pythonClockRead(name) {
		return true
	}
	switch name {
	case "time.tzname", "time.timezone", "time.altzone", "time.daylight",
		"locale.getlocale", "locale.getpreferredencoding", "locale.getencoding",
		"locale.getdefaultlocale", "locale.localeconv", "locale.nl_langinfo",
		"shutil.get_terminal_size", "os.get_terminal_size", "shutil.disk_usage",
		"os.getloadavg", "os.times", "shutil.which",
		"platform.system", "platform.machine", "platform.processor",
		"platform.release", "platform.version", "platform.platform",
		"platform.architecture", "platform.python_version",
		"platform.python_version_tuple", "platform.python_implementation",
		"platform.libc_ver", "platform.mac_ver", "platform.win32_ver",
		"platform.freedesktop_os_release",
		"pathlib.Path.home", "pathlib.Path.cwd":
		return true
	}
	return false
}

// spaceBeforeParen is a name followed by blanks and an opening parenthesis: `time.time ()` is the
// call `time.time()`.
var spaceBeforeParen = regexp.MustCompile(`([\p{L}\p{N}_])[ \t]+\(`)

// sharedStateWords is module-level state read or written from inside an export.
var sharedStateWords = []string{"global "}

func isIdent(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

// blank is `code` with comments and the insides of string literals blanked, so a docstring that
// says `print(x)` is not a print. Offsets and line breaks stay.
func blank(code string) string {
	b := []byte(code)
	out := append([]byte(nil), b...)
	blankRange := func(from, to int) {
		if to > len(out) {
			to = len(out)
		}
		for k := from; k < to; k++ {
			switch {
			case out[k] != '\n' && out[k] < 0x80:
				out[k] = ' '
			case out[k] >= 0x80:
				out[k] = '?'
			}
		}
	}
	i := 0
	for i < len(b) {
		c := b[i]
		rest := b[i:]
		switch {
		case c == '#':
			end := len(b)
			if p := indexByte(rest, '\n'); p >= 0 {
				end = i + p
			}
			blankRange(i, end)
			i = end
		case c == '"' || c == '\'' || c == '`':
			triple := []byte{c, c, c}
			long := hasPrefix(rest, triple) && c != '`'
			quoteLen := 1
			if long {
				quoteLen = 3
			}
			j := i + quoteLen
			// Code inside an f-string interpolation runs, so it stays visible to the checks;
			// only the literal text around it is blanked.
			var kept [][2]int
			for j < len(b) {
				if end, ok := interpolationEnd(c, b, i, j); ok {
					kept = append(kept, [2]int{j, end})
					j = end
					continue
				}
				if long {
					if hasPrefix(b[j:], triple) {
						break
					}
				} else if b[j] == '\n' && c != '`' {
					// An unterminated quote: stop at the line.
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
			from := i + quoteLen
			for _, k := range kept {
				blankRange(from, k[0])
				from = k[1]
			}
			blankRange(from, end)
			i = min(end+quoteLen, len(b))
		default:
			i++
		}
	}
	return strings.ToValidUTF8(string(out), "?")
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

func hasPrefix(b, p []byte) bool {
	return len(b) >= len(p) && string(b[:len(p)]) == string(p)
}

// interpolationEnd is where the f-string interpolation that starts at `at` inside the literal
// opened at `open` ends (the byte after its closing bracket), or ok=false when there is none or
// it never closes (the text is then left blanked).
func interpolationEnd(quote byte, b []byte, open, at int) (int, bool) {
	rest := b[at:]
	if quote != '"' && quote != '\'' {
		return 0, false
	}
	// A prefix of letters before the quote that includes an `f` (`f`, `rf`, `Fr`).
	k := open
	for k > 0 && isASCIIAlpha(b[k-1]) && open-k < 3 {
		k--
	}
	formatted := false
	for _, x := range b[k:open] {
		if x == 'f' || x == 'F' {
			formatted = true
		}
	}
	if !formatted || !hasPrefix(rest, []byte("{")) || hasPrefix(rest, []byte("{{")) {
		return 0, false
	}
	depth := 1
	for k := at + 1; k < len(b); k++ {
		switch c := b[k]; {
		case c == '"' || c == '\'':
			// A string inside the interpolation: skip it whole.
			k++
			for k < len(b) && b[k] != c && b[k] != '\n' {
				if b[k] == '\\' {
					k++
				}
				k++
			}
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return k + 1, true
			}
		case c == '\n' && quote != '`' && quote != '"':
			return 0, false
		}
	}
	return 0, false
}

func isASCIIAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// findAll lists the positions of needle in hay that do not continue a longer name before them
// (or after them for whole-word value needles): `pprint(` is not `print(`, `x.print(` is not a
// global print, and `time.timezone_offset` is not `time.timezone`.
func findAll(hay, needle string) []int {
	var out []int
	first, _ := utf8.DecodeRuneInString(needle)
	last, _ := utf8.DecodeLastRuneInString(needle)
	checkAfter := isIdent(last) && needle != "uuid.uuid"
	for from := 0; ; {
		p := strings.Index(hay[from:], needle)
		if p < 0 {
			return out
		}
		i := from + p
		from = i + 1
		before, size := utf8.DecodeLastRuneInString(hay[:i])
		continues := size > 0 && ((isIdent(first) && isIdent(before)) || before == '.')
		if !continues && checkAfter {
			if after, asize := utf8.DecodeRuneInString(hay[i+len(needle):]); asize > 0 && isIdent(after) {
				continues = true
			}
		}
		if !continues {
			out = append(out, i)
		}
	}
}

func hasHit(hay, needle string) bool { return len(findAll(hay, needle)) > 0 }

func assigns(after string) bool {
	a := strings.TrimLeft(after, " \t")
	rs := []rune(a)
	if len(rs) == 0 {
		return false
	}
	first := rs[0]
	var second rune
	if len(rs) > 1 {
		second = rs[1]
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

// mutatedParam returns why `code` changes the object of one of params in place, or "".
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
			if r, _ := utf8.DecodeRuneInString(after); r != utf8.RuneError && isIdent(r) {
				continue
			}
			// `p.method(`, `p.field =`, `p.a.b +=`
			var m string
			var isMember bool
			for _, pre := range []string{".", "->", "?."} {
				if rest, ok := strings.CutPrefix(after, pre); ok {
					m, isMember = rest, true
					break
				}
			}
			if isMember {
				end := identEnd(m)
				method, tail := m[:end], m[end:]
				if strings.HasPrefix(tail, "(") || strings.HasPrefix(tail, "!") {
					lower := strings.ToLower(method)
					if mutators.has(lower) || (strings.HasPrefix(lower, "set") && len(method) > 3) {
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
			} else if strings.HasPrefix(after, "[") {
				if r, ok := afterBrackets(after); ok && assigns(r) {
					return found("assigns an element")
				}
			}
		}
		// `del p[0]`
		for _, pat := range []string{"del " + p, "delete " + p} {
			for _, at := range findAll(code, pat) {
				if r, _ := utf8.DecodeRuneInString(code[at+len(pat):]); r == utf8.RuneError || !isIdent(r) {
					return found("deletes from it")
				}
			}
		}
	}
	return ""
}

type stringSet map[string]bool

func (s stringSet) has(k string) bool { return s[k] }

// callText is the text of the call whose name starts at `at`, up to its closing parenthesis.
func callText(code string, at int) string {
	rest := code[at:]
	depth := 0
	for i, c := range rest {
		switch c {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
			if depth == 0 {
				return rest[:i+1]
			}
		}
	}
	return rest
}

// writesElsewhere: a Python `print(x, file=f)` goes where `f` says, not to standard output.
func writesElsewhere(call string) bool {
	return strings.HasPrefix(call, "print(") && strings.Contains(call, "file=")
}

// Observed is what a function does that the recording sees: the parameters it changes in place,
// and whether it writes to standard output. Judged from the text; a miss is caught by `diff`,
// which compares the arguments after the call whatever this says.
type Observed struct {
	Mutates []string
	Prints  bool
}

func observed(params []string, code string) Observed {
	code = spaceBeforeParen.ReplaceAllString(blank(code), "$1(")
	var o Observed
	for _, p := range params {
		if p != "" && mutatedParam([]string{p}, code) != "" {
			o.Mutates = append(o.Mutates, p)
		}
	}
	for _, p := range stdoutPrinters {
		for _, at := range findAll(code, p) {
			if !writesElsewhere(callText(code, at)) {
				o.Prints = true
			}
		}
	}
	return o
}

func trimCallEnd(s string) string { return strings.TrimRight(s, "( .") }

// reasonWith says why an export with these parameters and this body cannot be checked by its
// return value: it prints, or changes an argument in place. "" when it does neither as far as a
// text scan of the body can tell. With observedCall, standard output and in-place changes are
// seen by `record` and are not reasons.
func reasonWith(params []string, code string, observedCall, deferImports bool) string {
	code = spaceBeforeParen.ReplaceAllString(blank(code), "$1(")
	if !observedCall {
		if why := mutatedParam(params, code); why != "" {
			return why + ": the recording only compares return values, not the arguments after the call"
		}
	}
	find := func(needles []string) string {
		for _, n := range needles {
			if deferImports && requiresImport(strings.TrimSuffix(n, "(")) {
				continue
			}
			if hasHit(code, n) {
				return trimCallEnd(n)
			}
		}
		return ""
	}
	if what := find(environmentReads); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if what := find(sharedStateWords); what != "" {
		return fmt.Sprintf("uses state outside its arguments (`%s`): a port would own a second copy", what)
	}
	if len(params) == 0 {
		if what := find(clockAndRandomCalls); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	for _, p := range printCalls {
		// What `record` captures is not a reason: standard output, for a top-level function.
		if observedCall && contains(stdoutPrinters, p) {
			all := true
			for _, at := range findAll(code, p) {
				if writesElsewhere(callText(code, at)) {
					all = false
				}
			}
			if all {
				continue
			}
		}
		if hasHit(code, p) {
			return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", trimCallEnd(p))
		}
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// reason is for a class method: its effects stay unseen (the calls after it show the instance,
// not the arguments).
func reason(params []string, code string) string { return reasonWith(params, code, false, false) }

// functionReason is for a top-level function: changing an argument in place and printing to
// standard output are seen by `record` and are not reasons to keep it.
func functionReason(params []string, code string) string {
	return reasonWith(params, code, true, false)
}

// hasValueReturn reports whether the text of a function body has a `return` that gives a value
// (`return x`, not a bare `return`).
func hasValueReturn(body string) bool {
	code := blank(body)
	for from := 0; ; {
		p := strings.Index(code[from:], "return")
		if p < 0 {
			return false
		}
		i := from + p
		from = i + 1
		if r, size := utf8.DecodeLastRuneInString(code[:i]); size > 0 && isIdent(r) {
			continue
		}
		after := code[i+len("return"):]
		if r, size := utf8.DecodeRuneInString(after); size > 0 && isIdent(r) {
			continue
		}
		rest := strings.TrimLeft(after, " \t")
		if !(rest == "" || strings.ContainsRune(";\n\r}", rune(rest[0]))) {
			return true
		}
	}
}
