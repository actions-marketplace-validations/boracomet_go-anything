package java

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// The Java rows of rust-anything's `lang/effects.rs`: what a method does that its return value
// does not show. Java is a language whose calls `record` observes (the arguments after the call
// and what it writes to `System.out`), so changing an argument or printing to standard output
// is bridged, while standard error, the environment and a clock read by a method that takes
// nothing keep a method in Java.
var (
	printsJava  = []string{"System.out.", "System.out::", "System.err.", "System.err::", "Throwable::printStackTrace", ".printStackTrace()"}
	stdoutJava  = []string{"System.out.", "System.out::"}
	environment = []string{
		"System.getenv(", "java.lang.System.getenv(",
		"System.getProperty(", "java.lang.System.getProperty(",
		"System.getProperties(", "java.lang.System.getProperties(",
		"System.lineSeparator(", "java.lang.System.lineSeparator(",
		"Runtime.getRuntime(", "java.lang.Runtime.getRuntime(",
		"ProcessHandle.current(", "java.lang.ProcessHandle.current(",
		"InetAddress.getLocalHost(", "java.net.InetAddress.getLocalHost(",
		"File.createTempFile(", "java.io.File.createTempFile(",
		"Files.createTempFile(", "java.nio.file.Files.createTempFile(",
		"Files.createTempDirectory(", "java.nio.file.Files.createTempDirectory(",
		".toAbsolutePath(", ".toRealPath(", ".getAbsolutePath(", ".getCanonicalPath(",
		".getAbsoluteFile(", ".getCanonicalFile(",
	}
	// localeReads are read by readsEnvironment for a method; the file scan lists them with the
	// environment.
	localeReads = []string{
		"Locale.getDefault(", "java.util.Locale.getDefault(",
		"TimeZone.getDefault(", "java.util.TimeZone.getDefault(",
		"ZoneId.systemDefault(", "java.time.ZoneId.systemDefault(",
		"Charset.defaultCharset(", "java.nio.charset.Charset.defaultCharset(",
	}
	clockRandom = []string{
		"System.currentTimeMillis(", "java.lang.System.currentTimeMillis(",
		"System.nanoTime(", "java.lang.System.nanoTime(",
		".now(", "new Date(", "new java.util.Date(",
		"Clock.systemUTC(", "java.time.Clock.systemUTC(",
		"Clock.systemDefaultZone(", "java.time.Clock.systemDefaultZone(",
		"Clock.system(", "java.time.Clock.system(",
		"new Random(", "new java.util.Random(",
		"Math.random(", "java.lang.Math.random(",
		"UUID.randomUUID(", "java.util.UUID.randomUUID(",
		"Random.", "java.util.Random.",
		".shuffled(", ".random(",
		"Collections.shuffle(", "java.util.Collections.shuffle(",
		"ThreadLocalRandom.", "java.util.concurrent.ThreadLocalRandom.",
		"SecureRandom(", "java.security.SecureRandom(",
	}
	mutatorNames = map[string]bool{
		"push": true, "pop": true, "shift": true, "unshift": true, "splice": true, "sort": true, "reverse": true,
		"fill": true, "copywithin": true, "set": true, "add": true, "delete": true, "clear": true, "append": true,
		"extend": true, "insert": true, "remove": true, "discard": true, "update": true, "setdefault": true,
		"popitem": true, "popleft": true, "appendleft": true, "extendleft": true, "put": true, "putall": true,
		"putifabsent": true, "addall": true, "removeall": true, "retainall": true, "removeif": true, "offer": true,
		"poll": true, "addfirst": true, "addlast": true, "removefirst": true, "removelast": true, "addrange": true,
		"removeat": true, "removerange": true, "setlength": true, "sortby": true, "sortwith": true, "shuffle": true,
		"swap": true, "prepend": true, "delete_at": true, "delete_if": true, "keep_if": true, "store": true, "write": true,
		"merge": true, "compute": true, "computeifabsent": true, "computeifpresent": true,
		"replace": true, "replaceall": true, "pollfirst": true, "polllast": true, "offerfirst": true, "offerlast": true,
	}
	mutatingFunctions = []string{
		"Collections.sort(", "java.util.Collections.sort(",
		"Collections.reverse(", "java.util.Collections.reverse(",
		"Collections.shuffle(", "java.util.Collections.shuffle(",
		"Collections.swap(", "java.util.Collections.swap(",
		"Collections.fill(", "java.util.Collections.fill(",
		"Arrays.sort(", "java.util.Arrays.sort(",
		"Arrays.fill(", "java.util.Arrays.fill(",
		"Arrays.setAll(", "java.util.Arrays.setAll(",
	}
	// collectionTypes change under the caller; a String, a boxed number and a primitive do not.
	collectionTypes = map[string]bool{"List": true, "ArrayList": true, "LinkedList": true, "Map": true, "HashMap": true,
		"TreeMap": true, "LinkedHashMap": true, "Set": true, "HashSet": true, "TreeSet": true, "LinkedHashSet": true,
		"Collection": true, "Deque": true, "ArrayDeque": true, "Queue": true, "SortedMap": true, "SortedSet": true}
)

// Blank is Java code with comments and the insides of string and char literals blanked, so a
// doc comment that says `System.out.println(x)` is not a print. Offsets and line breaks stay.
func Blank(code string) string {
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
		rest := string(b[i:])
		switch {
		case strings.HasPrefix(rest, "//"):
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			wipe(i, i+end)
			i += end
		case strings.HasPrefix(rest, "/*"):
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				end = len(rest)
			} else {
				end += 4
			}
			wipe(i, i+end)
			i += end
		case strings.HasPrefix(rest, `"""`):
			end := strings.Index(rest[3:], `"""`)
			if end < 0 {
				end = len(rest) - 3
			}
			wipe(i+3, i+3+end)
			i += min(end+6, len(rest))
		case b[i] == '"' || b[i] == '\'':
			q := b[i]
			end := i + 1
			for end < len(b) && b[end] != q && b[end] != '\n' {
				if b[end] == '\\' {
					end++
				}
				end++
			}
			wipe(i+1, min(end, len(b)))
			i = min(end+1, len(b))
		default:
			i++
		}
	}
	return string(out)
}

func isIdent(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// indexes are the offsets of needle in hay where it starts a word (not `xs` inside `maxs`,
// and not `com.acme.Random` matching `Random.`).
func indexes(hay, needle string) []int {
	var out []int
	for from := 0; ; {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return out
		}
		at := from + i
		from = at + 1
		if at > 0 && isIdent(needle[0]) && (isIdent(hay[at-1]) || hay[at-1] == '.') {
			continue
		}
		if end := at + len(needle); end < len(hay) && isIdent(needle[len(needle)-1]) && isIdent(hay[end]) {
			continue
		}
		out = append(out, at)
	}
}

func assigns(after string) bool {
	a := strings.TrimLeft(after, " \t")
	if a == "" {
		return false
	}
	var second byte
	if len(a) > 1 {
		second = a[1]
	}
	switch a[0] {
	case '=':
		return second != '=' && second != '>' && second != '~'
	case '+', '-':
		return second == '=' || second == a[0]
	case '*', '/', '%', '|', '&', '^':
		return second == '='
	case '<', '>':
		return strings.HasPrefix(a, "<<=") || strings.HasPrefix(a, ">>=")
	}
	return false
}

// mutatedParam is why the (blanked) code changes parameter p in place, or "".
func mutatedParam(p, code string) string {
	found := func(what string) string { return fmt.Sprintf("mutates its argument `%s` in place (%s)", p, what) }
	for _, at := range indexes(code, p) {
		after := code[at+len(p):]
		if after != "" && isIdent(after[0]) {
			continue
		}
		if m, ok := strings.CutPrefix(after, "."); ok {
			end := 0
			for end < len(m) && isIdent(m[end]) {
				end++
			}
			method, tail := m[:end], m[end:]
			if strings.HasPrefix(tail, "(") {
				lower := strings.ToLower(method)
				if mutatorNames[lower] || (strings.HasPrefix(lower, "set") && len(method) > 3) {
					return found("." + method + "()")
				}
			} else if assigns(tail) {
				return found("assigns `" + method + "`")
			}
			continue
		}
		if strings.HasPrefix(after, "[") {
			depth, i := 0, 0
			for ; i < len(after); i++ {
				if after[i] == '[' {
					depth++
				} else if after[i] == ']' {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			if i < len(after) && assigns(after[i+1:]) {
				return found("assigns an element")
			}
		}
	}
	for _, f := range mutatingFunctions {
		for _, at := range indexes(code, f) {
			args := strings.TrimLeft(code[at+len(f):], " \t\n")
			end := 0
			for end < len(args) && isIdent(args[end]) {
				end++
			}
			if args[:end] == p {
				return found(strings.TrimSuffix(f, "("))
			}
		}
	}
	return ""
}

func findAny(hay string, needles []string) string {
	for _, n := range needles {
		if len(indexes(hay, n)) > 0 {
			return strings.TrimRight(n, "( .")
		}
	}
	return ""
}

// reason is why a method with these parameters and this code cannot be checked by its
// recording (rust-anything's `function_reason` for Java), or "".
func reason(params []string, code string) string {
	code = lang.JoinCallParens(Blank(code))
	if what := findAny(code, environment); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if len(params) == 0 {
		if what := findAny(code, clockRandom); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	isStdout := func(p string) bool {
		for _, s := range stdoutJava {
			if p == s {
				return true
			}
		}
		return false
	}
	for _, p := range printsJava {
		if isStdout(p) {
			continue // standard output is what `record` captures
		}
		if len(indexes(code, p)) > 0 {
			return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", strings.TrimRight(p, "( ."))
		}
	}
	return ""
}

// observed is what the recording sees a method do: the parameters (of a collection or array
// type) it changes in place, and whether it writes to standard output.
func observed(params, nativeTypes []string, code string) (mutates []string, prints bool) {
	code = lang.JoinCallParens(Blank(code))
	for i, p := range params {
		t := nativeTypes[i]
		head, _, _ := strings.Cut(t, "<")
		head = strings.TrimSpace(head)
		if strings.HasPrefix(head, "java.util.") {
			head = head[len("java.util."):]
		}
		if !strings.HasSuffix(t, "[]") && !collectionTypes[head] {
			continue
		}
		if mutatedParam(p, code) != "" {
			mutates = append(mutates, p)
		}
	}
	for _, s := range stdoutJava {
		if len(indexes(code, s)) > 0 {
			prints = true
			break
		}
	}
	return mutates, prints
}

// scanEffects adds the environment, locale, clock and randomness risks by the names Java reads
// them with, once per line (rust-anything's `effects::scan_risks`).
func scanEffects(source string, facts *lang.FileFacts) {
	for n, line := range strings.Split(lang.JoinCallParens(Blank(source)), "\n") {
		for _, list := range []struct {
			needles []string
			risk    risks.Risk
		}{{environment, risks.SharedState}, {localeReads, risks.SharedState}, {clockRandom, risks.ClockAndRandom}} {
			if findAny(line, list.needles) == "" {
				continue
			}
			seen := false
			for _, at := range facts.Risks[list.risk] {
				seen = seen || at == n+1
			}
			if !seen {
				facts.AddRisk(list.risk, n+1)
			}
		}
	}
}
