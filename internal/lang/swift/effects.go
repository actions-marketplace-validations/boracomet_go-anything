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
		case strings.HasPrefix(string(rest), `"""`):
			end := i + 3
			for end < len(b) && !(b[end] == '"' && strings.HasPrefix(string(b[end:]), `"""`) && b[end-1] != '\\') {
				end++
			}
			end = min(end+3, len(b))
			wipe(i+3, end-3)
			i = end
		case b[i] == '"':
			end := i + 1
			for end < len(b) && b[end] != '"' && b[end] != '\n' {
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
