package swift

import (
	"fmt"
	"strings"
)

// The reference's lang/effects.rs for Swift: why an export cannot be checked by its return value
// (it prints), or by running it on any machine (it reads the environment, or the clock and
// randomness with nothing to vary).
var (
	prints      = []string{"print(", "debugPrint(", "dump(", "NSLog(", "fputs("}
	environment = []string{"ProcessInfo", "FileManager.default.currentDirectoryPath"}
	clockRandom = []string{"Date()", "Date.now", ".random", "UUID()", "randomElement(", "shuffled("}
)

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
		case b[i] == '"':
			long := strings.HasPrefix(string(rest), `"""`)
			open := 1
			if long {
				open = 3
			}
			end, kept := stringEnd(b, i+open, long)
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
				end += 3
			} else if !long && end < len(b) && b[end] == '"' {
				end++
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
func stringEnd(b []byte, from int, long bool) (int, [][2]int) {
	var kept [][2]int
	j := from
	for j < len(b) {
		switch {
		case b[j] == '\\' && j+1 < len(b) && b[j+1] == '(':
			e := interpolationEnd(b, j+2)
			kept = append(kept, [2]int{j + 2, max(e-1, j+2)})
			j = e
			continue
		case long && strings.HasPrefix(string(b[j:]), `"""`):
			return j, kept
		case !long && (b[j] == '"' || b[j] == '\n'):
			return j, kept
		case b[j] == '\\':
			j++
		}
		j++
	}
	return len(b), kept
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
			e, _ := stringEnd(b, k+open, long)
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
	code = blank(code)
	if what := find(code, environment); what != "" {
		return fmt.Sprintf("reads the environment (`%s`): the recording would hold this machine's value", what)
	}
	if len(params) == 0 {
		if what := find(code, clockRandom); what != "" {
			return fmt.Sprintf("takes nothing and reads the clock or randomness (`%s`): one recorded case is one moment", what)
		}
	}
	if what := find(code, prints); what != "" {
		return fmt.Sprintf("prints (`%s`): the recording only compares return values, not output", what)
	}
	return ""
}
