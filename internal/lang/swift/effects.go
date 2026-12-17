package swift

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// The reference's lang/effects.rs for Swift: why an export cannot be checked by its return value
// (it prints), or by running it on any machine (it reads the environment, or the clock and
// randomness with nothing to vary).
var (
	prints = []string{"print(", "debugPrint(", "dump(", "NSLog(", "fputs(",
		"FileHandle.standardOutput", "FileHandle.standardError"}
	environment = []string{"ProcessInfo", "FileManager.default.currentDirectoryPath",
		// In full: a name after `.` is not matched, so `homeDirectoryForCurrentUser` alone never is.
		"FileManager.default.homeDirectoryForCurrentUser", "FileManager.default.temporaryDirectory",
		"NSHomeDirectory(", "NSTemporaryDirectory(", "NSUserName(", "NSFullUserName(", "getenv(",
		"CommandLine.arguments", "CommandLine.argc", "getpid(", "getppid(", "getuid(", "geteuid(", "gethostname(",
		"TimeZone.current", "Locale.current", "Calendar.current", "TimeZone.autoupdatingCurrent",
		"Locale.autoupdatingCurrent", "Calendar.autoupdatingCurrent"}
	clockRandom = []string{"Date()", "Date.now", ".random", "UUID()", ".randomElement(", ".shuffled(",
		"arc4random(", "arc4random_uniform(", "arc4random_buf(", "drand48(", "CFAbsoluteTimeGetCurrent(",
		"DispatchTime.now(", "mach_absolute_time(", "CACurrentMediaTime(", "NSDate()", "NSUUID()",
		"erand48(", "lrand48(", "nrand48(", "mrand48(", "jrand48(", "Date(timeIntervalSinceNow:",
		"Date.timeIntervalSinceReferenceDate", "ContinuousClock.now", "ContinuousClock().now",
		"SuspendingClock.now", "SuspendingClock().now", "time(nil)"}
)

func isIdent(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' }

// findName reports whether needle is in hay where it does not continue a longer name: not after
// a letter or a `.` (`MyDate()`, `x.getenv(`), and, for a member such as `.random`, not followed
// by more of a name (`.randomized`).
func findName(hay, needle string) bool {
	first, _ := utf8.DecodeRuneInString(needle)
	last, _ := utf8.DecodeLastRuneInString(needle)
	member := first == '.' && isIdent(last)
	for from := 0; ; {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return false
		}
		at := from + i
		before, _ := utf8.DecodeLastRuneInString(hay[:at])
		continues := at > 0 && ((isIdent(first) && isIdent(before)) || (first != '.' && before == '.'))
		after, _ := utf8.DecodeRuneInString(hay[at+len(needle):])
		longer := member && at+len(needle) < len(hay) && isIdent(after)
		if !continues && !longer {
			return true
		}
		from = at + len(needle)
	}
}

func findNamed(hay string, needles []string) string {
	for _, n := range needles {
		if findName(hay, n) {
			return strings.TrimRight(n, "( .")
		}
	}
	return ""
}

// scanEffects adds the environment and clock risks the text lists find to a file's facts, once
// per line: the syntax scan already adds some of these calls (`Date()`).
func scanEffects(source string, facts *lang.FileFacts) {
	for n, line := range strings.Split(lang.JoinCallParens(blank(source)), "\n") {
		for _, l := range []struct {
			needles []string
			risk    risks.Risk
		}{{environment, risks.SharedState}, {clockRandom, risks.ClockAndRandom}} {
			if findNamed(line, l.needles) == "" {
				continue
			}
			seen := false
			for _, at := range facts.Risks[l.risk] {
				seen = seen || at == n+1
			}
			if !seen {
				facts.AddRisk(l.risk, n+1)
			}
		}
	}
}

// blank is code with comments and the insides of string literals blanked, so a doc comment that
// says `print(x)` is not a print. Offsets and line breaks stay. Swift nests block comments
// (`/* a /* b */ c */`).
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
		case strings.HasPrefix(string(rest), "//"):
			end := i
			for end < len(b) && b[end] != '\n' {
				end++
			}
			wipe(i, end)
			i = end
		case strings.HasPrefix(string(rest), "/*"):
			depth, end := 1, i+2
			for end < len(b) && depth > 0 {
				switch {
				case b[end] == '/' && end+1 < len(b) && b[end+1] == '*':
					depth++
					end += 2
				case b[end] == '*' && end+1 < len(b) && b[end+1] == '/':
					depth--
					end += 2
				default:
					end++
				}
			}
			wipe(i, end)
			i = end
		case b[i] == '"' || rawStringHashes(rest) > 0:
			// A raw string (`#"..."#`, `##"""..."""##`) closes only at a quote followed by as many
			// `#` as opened it, and a backslash escapes only when they follow it.
			hashes := rawStringHashes(rest)
			quote := rest[hashes:]
			long := strings.HasPrefix(string(quote), `"""`)
			open := hashes + 1
			if long {
				open = hashes + 3
			}
			end, kept := stringEnd(b, i+open, long, hashes)
			from := i + open
			for _, k := range kept {
				wipe(from, k[0])
				// The code of a `\(...)` interpolation runs: it stays visible, its own strings
				// and comments blanked (rust-anything's effects.rs interpolation_end).
				copy(out[k[0]:k[1]], blank(code[k[0]:k[1]]))
				from = k[1]
			}
			close := end
			if long && end <= len(b)-3 {
				end += 3 + hashes
			} else if !long && end < len(b) && b[end] == '"' {
				end += 1 + hashes
			}
			wipe(from, min(close, len(b)))
			i = min(end, len(b))
		default:
			i++
		}
	}
	return string(out)
}

// stringEnd is where the string whose text starts at from ends (at its closing quote, or the
// line's end for an unterminated one-line string), and the code ranges of its `\(...)`
// interpolations.
func stringEnd(b []byte, from int, long bool, hashes int) (int, [][2]int) {
	var kept [][2]int
	hashesAt := func(k int) bool {
		if k+hashes > len(b) {
			return false
		}
		for _, h := range b[k : k+hashes] {
			if h != '#' {
				return false
			}
		}
		return true
	}
	j := from
	for j < len(b) {
		switch {
		// In a raw string `\#(` with as many `#` as opened it is an interpolation, and `\(` is text.
		case b[j] == '\\' && hashesAt(j+1) && j+1+hashes < len(b) && b[j+1+hashes] == '(':
			e := interpolationEnd(b, j+2+hashes)
			kept = append(kept, [2]int{j + 2 + hashes, max(e-1, j+2+hashes)})
			j = e
			continue
		case long && strings.HasPrefix(string(b[j:]), `"""`) && hashesAt(j+3):
			return j, kept
		case !long && b[j] == '"' && hashesAt(j+1):
			return j, kept
		case !long && b[j] == '\n':
			return j, kept
		case b[j] == '\\' && hashesAt(j+1):
			j += hashes
			j++
		}
		j++
	}
	return len(b), kept
}

// rawStringHashes is how many `#` open the raw string at the start of rest (`#"..."#`), or 0.
func rawStringHashes(rest []byte) int {
	n := 0
	for n < len(rest) && rest[n] == '#' {
		n++
	}
	if n > 0 && n < len(rest) && rest[n] == '"' {
		return n
	}
	return 0
}

// interpolationEnd is the index just past the `)` that closes an interpolation whose code starts
// at from: nested parentheses, strings and (nesting) comments inside it are skipped.
func interpolationEnd(b []byte, from int) int {
	depth := 1
	for k := from; k < len(b); {
		switch {
		case strings.HasPrefix(string(b[k:]), "/*"):
			d := 1
			k += 2
			for k < len(b) && d > 0 {
				switch {
				case strings.HasPrefix(string(b[k:]), "/*"):
					d++
					k += 2
				case strings.HasPrefix(string(b[k:]), "*/"):
					d--
					k += 2
				default:
					k++
				}
			}
		case strings.HasPrefix(string(b[k:]), "//"):
			for k < len(b) && b[k] != '\n' {
				k++
			}
		case b[k] == '"':
			long := strings.HasPrefix(string(b[k:]), `"""`)
			open := 1
			if long {
				open = 3
			}
			e, _ := stringEnd(b, k+open, long, 0)
			k = e + open
		case b[k] == '(':
			depth++
			k++
		case b[k] == ')':
			depth--
			k++
			if depth == 0 {
				return k
			}
		default:
			k++
		}
	}
	return len(b)
}

func find(hay string, needles []string) string {
	for _, n := range needles {
		if strings.Contains(hay, n) {
			return strings.TrimRight(n, "( .")
		}
	}
	return ""
}

// reason is why an export with these parameters and this body cannot be checked by its return
// value; "" when it has none as far as a text scan of the body can tell.
func reason(params []string, code string) string {
	// `Darwin.getpid()` and `Glibc.getpid()` are the global call (upstream #1960 family).
	code = strings.NewReplacer("Darwin.", "", "Glibc.", "", "Foundation.", "").Replace(lang.JoinCallParens(blank(code)))
	if what := findNamed(code, environment); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if len(params) == 0 {
		if what := findNamed(code, clockRandom); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	if what := find(code, prints); what != "" {
		return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", what)
	}
	return ""
}
