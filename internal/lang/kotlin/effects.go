package kotlin

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/lang"
)

// Effects of an export that `record` cannot see: it compares return values only, so a function
// that changes its argument in place, prints, or returns nothing is "matched" by a port that
// does nothing. The reference keeps one text-based rule for every language (`lang/effects.rs`);
// this file is its Kotlin part. Kotlin is a language whose calls' effects `record` observes: a
// top-level function that changes a collection argument or prints to standard output is bridged,
// and the driver keeps the arguments after the call and what was printed.

// mutators are the mutating methods of containers, lower case (the reference's MUTATORS).
var mutators = setOf("push", "pop", "shift", "unshift", "splice", "sort", "reverse", "fill",
	"copywithin", "set", "add", "delete", "clear", "append", "extend", "insert", "remove",
	"discard", "update", "setdefault", "popitem", "popleft", "appendleft", "extendleft", "put",
	"putall", "putifabsent", "addall", "removeall", "retainall", "removeif", "offer", "poll",
	"addfirst", "addlast", "removefirst", "removelast", "addrange", "removeat", "removerange",
	"setlength", "sortby", "sortwith", "shuffle", "swap", "prepend", "delete_at", "delete_if",
	"keep_if", "store", "write",
	"merge", "compute", "computeifabsent", "computeifpresent", "replace", "replaceall",
	"pollfirst", "polllast", "offerfirst", "offerlast")

// printCalls print; stdoutPrinters are the ones whose text goes to standard output, which the
// driver swaps (`println` and `print` write to `System.out`).
var (
	printCalls     = []string{"println(", "print(", "System.out.", "System.out::", "System.err.", "System.err::", "Throwable::printStackTrace", ".printStackTrace()"}
	stdoutPrinters = []string{"println(", "print(", "System.out.", "System.out::"}
)

// environmentReads would hold this machine's value in a recording.
// The default locale, time zone and charset change case folding, formatting and dates.
var environmentReads = []string{
	"System.getenv(", "java.lang.System.getenv(",
	"System.getProperty(", "java.lang.System.getProperty(",
	"System.getProperties(", "java.lang.System.getProperties(",
	"System.lineSeparator(", "java.lang.System.lineSeparator(",
	"Runtime.getRuntime(", "java.lang.Runtime.getRuntime(",
	"ProcessHandle.current(", "java.lang.ProcessHandle.current(",
	"InetAddress.getLocalHost(", "java.net.InetAddress.getLocalHost(",
	"Locale.getDefault(", "java.util.Locale.getDefault(",
	"TimeZone.getDefault(", "java.util.TimeZone.getDefault(",
	"ZoneId.systemDefault(", "java.time.ZoneId.systemDefault(",
	"Charset.defaultCharset(", "java.nio.charset.Charset.defaultCharset(",
	"File.createTempFile(", "java.io.File.createTempFile(",
	"Files.createTempFile(", "java.nio.file.Files.createTempFile(",
	"Files.createTempDirectory(", "java.nio.file.Files.createTempDirectory(",
	"kotlin.io.path.createTempFile(", "createTempFile(", "createTempDir(", "createTempDirectory(",
	".toAbsolutePath(", ".toRealPath(", ".getAbsolutePath(", ".getCanonicalPath(",
	".getAbsoluteFile(", ".getCanonicalFile(",
	".absolutePath", ".canonicalPath", ".absoluteFile", ".canonicalFile",
	".absolutePathString(", ".absolute(",
}

// clockAndRandom give a different answer each call: one recorded case is one moment.
// Qualified standard JVM/Kotlin packages are listed explicitly so `com.acme.Random` or
// `com.acme.Collections.shuffle(xs)` is not mistaken for a standard helper.
var clockAndRandom = []string{
	"System.currentTimeMillis(", "java.lang.System.currentTimeMillis(",
	"System.nanoTime(", "java.lang.System.nanoTime(",
	".now(", "new Date(", "new java.util.Date(", "Date(",
	"Clock.systemUTC(", "java.time.Clock.systemUTC(",
	"Clock.systemDefaultZone(", "java.time.Clock.systemDefaultZone(",
	"Clock.system(", "java.time.Clock.system(",
	"measureTimeMillis", "measureNanoTime", "TimeSource.Monotonic.markNow(",
	"new Random(", "java.util.Random(", "kotlin.random.Random.",
	"Math.random(", "java.lang.Math.random(",
	"UUID.randomUUID(", "java.util.UUID.randomUUID(",
	"Random.", ".shuffled(", ".random(",
	"Collections.shuffle(", "java.util.Collections.shuffle(",
	"ThreadLocalRandom.", "java.util.concurrent.ThreadLocalRandom.",
	"SecureRandom(", "java.security.SecureRandom(",
}

// clockAlwaysKept are clock calls that keep a Kotlin function in Kotlin even when it takes
// parameters (#1592), matching Java's clock check.
var clockAlwaysKept = []string{
	"System.currentTimeMillis(", "java.lang.System.currentTimeMillis(",
	"System.nanoTime(", "java.lang.System.nanoTime(",
	"Instant.now(", "java.time.Instant.now(",
	"LocalDate.now(", "java.time.LocalDate.now(",
	"LocalTime.now(", "java.time.LocalTime.now(",
	"LocalDateTime.now(", "java.time.LocalDateTime.now(",
	"ZonedDateTime.now(", "java.time.ZonedDateTime.now(",
	"OffsetDateTime.now(", "java.time.OffsetDateTime.now(",
	"OffsetTime.now(", "java.time.OffsetTime.now(",
	"Year.now(", "java.time.Year.now(",
	"YearMonth.now(", "java.time.YearMonth.now(",
	"MonthDay.now(", "java.time.MonthDay.now(",
	"Clock.systemUTC(", "java.time.Clock.systemUTC(",
	"Clock.systemDefaultZone(", "java.time.Clock.systemDefaultZone(",
	"Clock.system(", "java.time.Clock.system(",
	"measureTimeMillis", "measureNanoTime", "TimeSource.Monotonic.markNow(",
}

// mutatingFunctions change their first argument: `Collections.sort(xs)`.
var mutatingFunctions = []string{
	"Collections.sort(", "java.util.Collections.sort(",
	"Collections.reverse(", "java.util.Collections.reverse(",
	"Collections.shuffle(", "java.util.Collections.shuffle(",
	"Arrays.sort(", "java.util.Arrays.sort(",
}

func setOf(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func isIdentRune(c rune) bool { return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c) }

func isIdentStart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return s != "" && isIdentRune(r)
}

// blank returns code with comments and the insides of string and character literals blanked, so a
// KDoc that says `println(x)` is not a print. Code inside a string template (`"${System.getenv("X")}"`)
// runs, so it stays. Offsets and line breaks stay.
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
		rest := b[i:]
		switch {
		case len(rest) > 1 && rest[0] == '/' && rest[1] == '/':
			end := i
			for end < len(b) && b[end] != '\n' {
				end++
			}
			wipe(i, end)
			i = end
		case len(rest) > 1 && rest[0] == '/' && rest[1] == '*':
			// Kotlin block comments nest (`/* outer /* inner */ still comment */`).
			depth := 1
			j := i + 2
			for j < len(b) && depth > 0 {
				if j+1 < len(b) && b[j] == '/' && b[j+1] == '*' {
					depth++
					j += 2
				} else if j+1 < len(b) && b[j] == '*' && b[j+1] == '/' {
					depth--
					j += 2
				} else {
					j++
				}
			}
			wipe(i, j)
			i = j
		case rest[0] == '"' || rest[0] == '\'':
			c := rest[0]
			long := c == '"' && len(rest) > 2 && rest[1] == '"' && rest[2] == '"'
			quoteLen := 1
			if long {
				quoteLen = 3
			}
			j := i + quoteLen
			var kept [][2]int
			for j < len(b) {
				if c == '"' && b[j] == '$' && j+1 < len(b) && b[j+1] == '{' {
					if end, ok := templateEnd(b, j+2); ok {
						kept = append(kept, [2]int{j, end})
						j = end
						continue
					}
				}
				if long {
					if strings.HasPrefix(string(b[j:]), `"""`) {
						break
					}
				} else if b[j] == '\n' || b[j] == c {
					break
				}
				if b[j] == '\\' && !long {
					j++
				}
				j++
			}
			end := min(j, len(b))
			from := i + quoteLen
			for _, k := range kept {
				wipe(from, k[0])
				from = k[1]
			}
			wipe(from, end)
			i = min(end+quoteLen, len(b))
		default:
			i++
		}
	}
	return string(out)
}

// templateEnd is the byte after the `}` that closes a `${` whose code starts at from.
func templateEnd(b []byte, from int) (int, bool) {
	depth := 1
	for k := from; k < len(b); k++ {
		switch b[k] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return k + 1, true
			}
		}
	}
	return 0, false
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
		before, _ := utf8.DecodeLastRuneInString(hay[:i])
		first, _ := utf8.DecodeRuneInString(needle)
		last, _ := utf8.DecodeLastRuneInString(needle)
		continues := i > 0 && ((isIdentRune(first) && isIdentRune(before)) || (before == '.' && first != '.'))
		if !continues && isIdentRune(last) {
			if after, size := utf8.DecodeRuneInString(hay[i+len(needle):]); size > 0 && isIdentRune(after) {
				continues = true
			}
		}
		if !continues {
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
	second := byte(0)
	if len(a) > 1 {
		second = a[1]
	}
	switch a[0] {
	case '=':
		return second != '='
	case '+', '-':
		return second == '=' || second == a[0]
	case '*', '/', '%':
		return second == '='
	}
	return false
}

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

// mutatedParam finds the parameter whose object `code` (already blanked) changes in place: the
// reason, or "".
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
			if isIdentStart(after) {
				continue
			}
			member, ok := strings.CutPrefix(after, ".")
			if !ok {
				member, ok = strings.CutPrefix(after, "?.")
			}
			switch {
			case ok:
				end := identEnd(member)
				method, tail := member[:end], member[end:]
				if strings.HasPrefix(tail, "(") || strings.HasPrefix(strings.TrimLeft(tail, " "), "{") {
					if mutators[strings.ToLower(method)] || (strings.HasPrefix(method, "set") && len(method) > 3 && method[3] >= 'A' && method[3] <= 'Z') {
						return found("." + method + "()")
					}
				} else if assigns(tail) {
					return found("assigns `" + method + "`")
				}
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
			case strings.HasPrefix(strings.TrimLeft(after, " "), "+=") || strings.HasPrefix(strings.TrimLeft(after, " "), "-="):
				// `xs += 1` on a MutableList adds to the caller's list.
				return found("`" + strings.TrimLeft(after, " ")[:2] + "`")
			}
		}
	}
	for _, f := range mutatingFunctions {
		for _, at := range findAll(code, f) {
			first := strings.TrimLeft(code[at+len(f):], " ")
			first = first[:identEnd(first)]
			for _, p := range params {
				if p != "" && p == first {
					return fmt.Sprintf("mutates its argument `%s` in place (%s)", p, strings.TrimSuffix(f, "("))
				}
			}
		}
	}
	return ""
}

// observed is what a top-level function does that the recording sees: the parameters (of the
// collection and array types, which change under the caller) it changes in place, and whether it
// prints to standard output.
func observed(params []string, code string) (mutates []string, prints bool) {
	code = lang.JoinCallParens(blank(code))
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

// functionReason is why a top-level function cannot be checked by its return value and its
// observed effects: it reads the environment, takes nothing and reads the clock or randomness,
// or prints to standard error. "" when none of these shows in its text.
func functionReason(params []string, code string) string {
	code = lang.JoinCallParens(blank(code))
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
	} else if what := find(clockAlwaysKept); what != "" {
		return fmt.Sprintf("reads the clock (`%s`)", what)
	}
	for _, p := range printCalls {
		if contains(stdoutPrinters, p) {
			continue
		}
		if hasAny(code, p) {
			return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", strings.TrimRight(p, "( ."))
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
