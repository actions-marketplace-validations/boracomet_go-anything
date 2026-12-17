package csharp

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// The reference's lang/effects.rs for C#: what a method does that `record` sees (the arguments
// after the call, standard output), and why one cannot be checked by running it (it prints
// elsewhere, reads the environment, or reads the clock with nothing to vary).
var (
	// prints are calls whose output the recording does not see, but for Console.Write, which
	// the driver captures: `Console.Error` is standard error, `Debug` and `Trace` go to listeners.
	prints         = []string{"Console.Write", "Console.Out.Write", "Console.Error", "Console.OpenStandardOutput", "Debug.Write", "Trace.Write"}
	stdoutPrinters = []string{"Console.Write", "Console.Out.Write"}
	environment    = []string{
		"Environment.GetEnvironmentVariable", "Environment.CurrentDirectory", "Environment.MachineName",
		"Environment.UserName", "Environment.GetFolderPath", "Directory.GetCurrentDirectory(",
		"Path.GetTempPath(", "Path.GetFullPath(",
		"Environment.ProcessId", "Environment.ProcessorCount", "Environment.OSVersion",
		"Environment.UserDomainName", "Environment.GetCommandLineArgs",
		"Environment.ExpandEnvironmentVariables", "Environment.CommandLine",
		"Environment.SystemDirectory", "Environment.Is64BitProcess", "Environment.GetLogicalDrives",
		"Environment.ProcessPath", "Environment.WorkingSet",
		"AppContext.BaseDirectory", "AppDomain.CurrentDomain",
		"Dns.GetHostName(", "Process.GetCurrentProcess(",
		"TimeZoneInfo.Local", "CultureInfo.CurrentCulture", "CultureInfo.CurrentUICulture",
	}
	// Explicit `Random(` / `Random.` / `RandomNumberGenerator.` so `RandomSeed` does not match (#1779).
	clockRandom = []string{
		"DateTime.Now", "DateTime.UtcNow", "DateTime.Today",
		"DateTimeOffset.Now", "DateTimeOffset.UtcNow",
		"Random(", "Random.", "RandomNumberGenerator.",
		"Guid.NewGuid", "Guid.CreateVersion7(",
		"Path.GetRandomFileName(", "Path.GetTempFileName(",
		"Environment.TickCount64", "Environment.TickCount",
		"Stopwatch.GetTimestamp(", "Stopwatch.StartNew(", "Stopwatch.GetElapsedTime(",
		"TimeProvider.System",
	}
	// systemNamespaces are the .NET namespaces a name may be written under in full.
	systemNamespaces = []string{
		"System.IO.", "System.Diagnostics.", "System.Globalization.",
		"System.Net.", "System.Security.Cryptography.", "System.",
	}
	// mutators are container methods, lower case, that change the object they are called on.
	mutators = map[string]bool{
		"push": true, "pop": true, "shift": true, "unshift": true, "splice": true, "sort": true,
		"reverse": true, "fill": true, "copywithin": true, "set": true, "add": true, "delete": true,
		"clear": true, "append": true, "extend": true, "insert": true, "remove": true, "discard": true,
		"update": true, "setdefault": true, "popitem": true, "popleft": true, "appendleft": true,
		"extendleft": true, "put": true, "putall": true, "putifabsent": true, "addall": true,
		"removeall": true, "retainall": true, "removeif": true, "offer": true, "poll": true,
		"addfirst": true, "addlast": true, "removefirst": true, "removelast": true, "addrange": true,
		"removeat": true, "removerange": true, "setlength": true, "sortby": true, "sortwith": true,
		"shuffle": true, "swap": true, "prepend": true, "delete_at": true, "delete_if": true,
		"keep_if": true, "store": true, "write": true,
		"unionwith": true, "intersectwith": true, "exceptwith": true, "symmetricexceptwith": true,
		"removewhere": true, "tryadd": true, "insertrange": true, "trimexcess": true,
		"enqueue": true, "dequeue": true,
	}
	// mutatingFunctions change the array passed first.
	mutatingFunctions = []string{"Array.Sort(", "Array.Reverse(", "Array.Fill(", "Array.Copy("}
)

// blank is code with comments and the insides of string literals blanked, so a doc comment that
// says `Console.WriteLine(x)` is not a print. Code inside an interpolation (`$"{F(x)}"`) runs, so
// it stays. Offsets and line breaks stay.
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
		rest := string(b[i:])
		switch {
		case strings.HasPrefix(rest, "//"):
			end := i
			for end < len(b) && b[end] != '\n' {
				end++
			}
			wipe(i, end)
			i = end
		case strings.HasPrefix(rest, "/*"):
			end := len(b)
			if j := strings.Index(code[i+2:], "*/"); j >= 0 {
				end = i + 2 + j + 2
			}
			wipe(i, end)
			i = end
		case b[i] == '"' || b[i] == '\'':
			c := b[i]
			verbatim := c == '"' && ((i >= 1 && b[i-1] == '@') ||
				(i >= 2 && b[i-1] == '$' && b[i-2] == '@'))
			formatted := c == '"' && ((i >= 1 && b[i-1] == '$') ||
				(i >= 2 && b[i-1] == '@' && b[i-2] == '$') || (i >= 2 && b[i-1] == '$' && b[i-2] == '@'))
			j := i + 1
			var kept [][2]int
			for j < len(b) {
				if formatted && b[j] == '{' && !(j+1 < len(b) && b[j+1] == '{') {
					if end, ok := interpolationEnd(b, j+1); ok {
						kept = append(kept, [2]int{j, end})
						j = end
						continue
					}
				}
				if verbatim {
					if b[j] == '"' {
						if j+1 < len(b) && b[j+1] == '"' {
							j += 2
							continue
						}
						break
					}
					j++
					continue
				}
				if b[j] == '\n' || b[j] == c {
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

// interpolationEnd is the byte after the `}` that closes the interpolation whose code starts at
// from, or false when the line ends first.
func interpolationEnd(b []byte, from int) (int, bool) {
	depth := 1
	for k := from; k < len(b); k++ {
		switch b[k] {
		case '"', '\'':
			q := b[k]
			k++
			for k < len(b) && b[k] != q && b[k] != '\n' {
				if b[k] == '\\' {
					k++
				}
				k++
			}
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return k + 1, true
			}
		case '\n':
			return 0, false
		}
	}
	return 0, false
}

func isIdent(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '$' }

// afterSystemNamespace reports whether before ends with a .NET `System` namespace written in full
// (`System.`, `System.IO.`, `System.Diagnostics.`, `global::System.`): `System.DateTime.Now` is
// `DateTime.Now`, while `clock.DateTime.Now` and `MySystem.DateTime.Now` are something else.
func afterSystemNamespace(before string) bool {
	for _, ns := range systemNamespaces {
		head, ok := strings.CutSuffix(before, ns)
		if !ok {
			continue
		}
		if strings.HasSuffix(head, "global::") {
			return true
		}
		if c, _ := utf8.DecodeLastRuneInString(head); head == "" || !(isIdent(c) || c == '.' || c == ':') {
			return true
		}
	}
	return false
}

// findAll are the positions of needle in hay that do not continue a longer name before them:
// `x.Console.Write` is not a print, `MyRandom` is not `Random`, but `System.DateTime.Now` is
// `DateTime.Now`.
func findAll(hay, needle string) []int {
	var out []int
	first, _ := utf8.DecodeRuneInString(needle)
	last, _ := utf8.DecodeLastRuneInString(needle)
	checkAfter := isIdent(last) && needle != "Console.Write" && needle != "Console.Out.Write" &&
		needle != "Debug.Write" && needle != "Trace.Write" && needle != "Console.Error" &&
		needle != "Console.OpenStandardOutput" && needle != "Environment.GetEnvironmentVariable" &&
		needle != "Environment.GetFolderPath" && needle != "Environment.GetCommandLineArgs" &&
		needle != "Environment.ExpandEnvironmentVariables" && needle != "Environment.GetLogicalDrives" &&
		needle != "Guid.NewGuid"
	for from := 0; ; {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return out
		}
		at := from + i
		before, _ := utf8.DecodeLastRuneInString(hay[:at])
		continues := at > 0 && ((isIdent(first) && isIdent(before)) || before == '.') && !afterSystemNamespace(hay[:at])
		if !continues && checkAfter {
			if after, size := utf8.DecodeRuneInString(hay[at+len(needle):]); size > 0 && isIdent(after) {
				continues = true
			}
		}
		if !continues {
			out = append(out, at)
		}
		from = at + len(needle)
	}
}

// assigns reports whether the code after a name assigns to it (`=`, `+=`, `++`), not compares.
func assigns(after string) bool {
	a := strings.TrimLeft(after, " \t")
	if a == "" {
		return false
	}
	first := a[0]
	var second byte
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

// afterBrackets is what follows the balanced `[ ... ]` that starts s.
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

// mutatedParam is how code changes the object of parameter p in place, or "".
func mutatedParam(p, code string) string {
	found := func(what string) string { return fmt.Sprintf("mutates its argument `%s` in place (%s)", p, what) }
	for _, at := range findAll(code, p) {
		after := code[at+len(p):]
		if r, _ := utf8.DecodeRuneInString(after); after != "" && isIdent(r) {
			continue
		}
		member, ok := strings.CutPrefix(after, ".")
		if !ok {
			member, ok = strings.CutPrefix(after, "?.")
		}
		switch {
		case ok:
			end := strings.IndexFunc(member, func(c rune) bool { return !isIdent(c) })
			if end < 0 {
				end = len(member)
			}
			method, tail := member[:end], member[end:]
			if strings.HasPrefix(tail, "(") {
				lower := strings.ToLower(method)
				if mutators[lower] || (strings.HasPrefix(lower, "set") && len(method) > 3) {
					return found("." + method + "()")
				}
			} else if assigns(tail) {
				return found("assigns `" + method + "`")
			}
			rest := tail
			for strings.HasPrefix(rest, ".") {
				r := rest[1:]
				e := strings.IndexFunc(r, func(c rune) bool { return !isIdent(c) })
				if e < 0 {
					e = len(r)
				}
				rest = r[e:]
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
	for _, f := range mutatingFunctions {
		for _, at := range findAll(code, f) {
			args := strings.TrimLeft(code[at+len(f):], " \t")
			end := strings.IndexFunc(args, func(c rune) bool { return !isIdent(c) })
			if end < 0 {
				end = len(args)
			}
			if args[:end] == p {
				return found(strings.TrimSuffix(f, "("))
			}
		}
	}
	return ""
}

// valueType reports whether a C# type is a value the callee cannot change for its caller: a
// string or a number, a bool, a nullable of one. Only the other parameters are read for changes.
func valueType(t string) bool {
	t = strings.TrimSuffix(strings.TrimSpace(t), "?")
	switch t {
	case "string", "String", "int", "long", "short", "byte", "sbyte", "uint", "ushort", "ulong",
		"Int32", "Int64", "Int16", "Byte", "SByte", "UInt32", "UInt16", "UInt64", "double", "float",
		"Double", "Single", "decimal", "Decimal", "bool", "Boolean", "char", "Char":
		return true
	}
	return false
}

// Observed is what a method does that the recording sees: the parameters it changes in place
// (judged from the text, collections only), and whether it writes to standard output.
func Observed(params []Param, code string) (mutates []string, printsOut bool) {
	code = lang.JoinCallParens(blank(code))
	for _, p := range params {
		if p.Name != "" && !valueType(p.Type) && mutatedParam(p.Name, code) != "" {
			mutates = append(mutates, p.Name)
		}
	}
	for _, n := range stdoutPrinters {
		if len(findAll(code, n)) > 0 {
			printsOut = true
		}
	}
	return mutates, printsOut
}

func firstFound(hay string, needles []string) string {
	for _, n := range needles {
		if len(findAll(hay, n)) > 0 {
			return strings.TrimRight(n, "( .")
		}
	}
	return ""
}

// Reason is why a method with these parameters and this body cannot be checked by running it,
// or "": C# observes what a call changes and prints to standard output, so only reading the
// environment, the clock with nothing to vary, and printing elsewhere keep it in C#.
func Reason(params []string, code string) string {
	rawCode := code
	code = lang.JoinCallParens(blank(code))
	if what := firstFound(code, environment); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if len(params) == 0 {
		if what := firstFound(code, clockRandom); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
		if what := timeOnlyDateTimeParse(rawCode); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	for _, p := range prints {
		if has(stdoutPrinters, p) {
			continue
		}
		if len(findAll(code, p)) > 0 {
			return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", strings.TrimRight(p, "( ."))
		}
	}
	return ""
}

// scanEffects adds the environment and clock risks to a file's facts, line by line.
func scanEffects(source string, facts *lang.FileFacts) {
	code := lang.JoinCallParens(blank(source))
	rawLines := strings.Split(source, "\n")
	for n, line := range strings.Split(code, "\n") {
		for _, l := range []struct {
			needles []string
			risk    risks.Risk
		}{{environment, risks.SharedState}, {clockRandom, risks.ClockAndRandom}} {
			for _, needle := range l.needles {
				if len(findAll(line, needle)) > 0 {
					facts.AddRisk(l.risk, n+1)
					break
				}
			}
		}
		if n < len(rawLines) && timeOnlyDateTimeParse(rawLines[n]) != "" {
			facts.AddRisk(risks.ClockAndRandom, n+1)
		}
	}
}

// timeOnlyDateTimeParse reports `DateTime.Parse("09:00")` / `DateTimeOffset.Parse` / `ParseExact`
// whose argument or format has a time and no date (and no `NoCurrentDateDefault`), since .NET
// fills in today's date (#1560).
func timeOnlyDateTimeParse(code string) string {
	if strings.Contains(code, "NoCurrentDateDefault") {
		return ""
	}
	joined := lang.JoinCallParens(code)
	for _, fn := range []string{"DateTime.ParseExact(", "DateTimeOffset.ParseExact(", "DateTime.Parse(", "DateTimeOffset.Parse("} {
		for _, at := range findAll(joined, fn) {
			rest := joined[at+len(fn):]
			end := callCloseIndex(rest)
			args := rest[:end]
			if strings.Contains(args, "NoCurrentDateDefault") {
				continue
			}
			lits := stringLiteralsIn(args)
			if strings.Contains(fn, "ParseExact") {
				if len(lits) >= 2 && isTimeOnlyFormat(lits[1]) {
					return strings.TrimSuffix(fn, "(")
				}
			} else if len(lits) >= 1 && isTimeOnlyString(lits[0]) {
				return strings.TrimSuffix(fn, "(")
			}
		}
	}
	return ""
}

func callCloseIndex(s string) int {
	depth := 1
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(s)
}

func stringLiteralsIn(s string) []string {
	var out []string
	for i := 0; i < len(s); i++ {
		if s[i] != '"' {
			continue
		}
		j := i + 1
		for j < len(s) && s[j] != '"' {
			if s[j] == '\\' {
				j++
			}
			j++
		}
		if j < len(s) {
			out = append(out, s[i+1:j])
			i = j
		}
	}
	return out
}

func isTimeOnlyString(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, "-/") {
		return false
	}
	hasTime := strings.Contains(v, ":") || strings.Contains(strings.ToUpper(v), "AM") || strings.Contains(strings.ToUpper(v), "PM")
	if !hasTime {
		return false
	}
	for _, r := range v {
		if unicode.IsLetter(r) && !strings.ContainsRune("AMPampTtZz", r) {
			return false
		}
	}
	return true
}

func isTimeOnlyFormat(f string) bool {
	if f == "" {
		return false
	}
	hasDate := strings.ContainsAny(f, "yMdDg")
	hasTime := strings.ContainsAny(f, "hHmsftK")
	return hasTime && !hasDate
}
