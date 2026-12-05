package rust

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// Reading the machine, the clock and randomness, by the names Rust reads them with. rust-anything
// has no Rust source language; these follow its lists for Go (`effects::environment` and
// `effects::clock_and_random`): the standard library's calls and those of the crates most code
// uses for them. `env!` and `option_env!` are read when the crate is built, so they are not here.
var (
	environmentReads = []string{"env::var(", "env::var_os(", "env::vars(", "env::vars_os(", "env::current_dir(",
		"env::temp_dir(", "env::home_dir(", "env::current_exe(", "env::args(", "env::args_os(", "process::id(",
		"hostname::get(", "dirs::home_dir(", "dirs::config_dir(", "dirs::cache_dir(", "home::home_dir(",
		"num_cpus::get(", "available_parallelism("}
	clockAndRandom = []string{"SystemTime::now(", "Instant::now(", "Utc::now(", "Local::now(", "OffsetDateTime::now_utc(",
		"OffsetDateTime::now_local(", "rand::random(", "rand::random::<", "thread_rng(", "rand::rng(", "OsRng",
		"Uuid::new_v4(", "Uuid::now_v7(", "getrandom::fill(", "getrandom::getrandom(", "fastrand::", "RandomState::new("}
)

func isIdent(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' }

// blank is Rust code with `//` and `/* */` comments and the insides of string literals blanked,
// so a doc comment that says `Instant::now()` reads nothing. Line breaks stay.
func blank(code string) string {
	b := []byte(code)
	out := append([]byte(nil), b...)
	wipe := func(from, to int) {
		for i := from; i < to && i < len(out); i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for i := 0; i < len(b); {
		rest := code[i:]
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
		case b[i] == '"':
			// A raw string (`r#"..."#`) has no escapes and ends at its own number of `#`.
			hashes, raw := 0, false
			for k := i - 1; k >= 0 && b[k] == '#'; k-- {
				hashes++
			}
			if k := i - hashes - 1; k >= 0 && b[k] == 'r' {
				raw = true
			}
			closing := "\"" + strings.Repeat("#", hashes)
			j := i + 1
			for j < len(b) {
				if raw {
					if strings.HasPrefix(code[j:], closing) {
						break
					}
				} else if b[j] == '\\' {
					j++
				} else if b[j] == '"' {
					break
				}
				j++
			}
			wipe(i+1, j)
			i = min(j+1, len(b))
		default:
			i++
		}
	}
	return string(out)
}

// found reports needle in code where it does not continue a longer name before it (`myenv::var(`);
// a path before it (`std::env::var(`) is the same call.
func found(code, needle string) bool {
	first, _ := utf8.DecodeRuneInString(needle)
	for from := 0; ; {
		i := strings.Index(code[from:], needle)
		if i < 0 {
			return false
		}
		at := from + i
		before, _ := utf8.DecodeLastRuneInString(code[:at])
		if at == 0 || !isIdent(first) || !(isIdent(before) || before == '.') {
			return true
		}
		from = at + len(needle)
	}
}

func firstFound(code string, needles []string) string {
	for _, n := range needles {
		if found(code, n) {
			return strings.TrimRight(n, "(:<")
		}
	}
	return ""
}

// effectReason is why a function with this many parameters and this body cannot be checked by its
// recording: it reads the environment, or takes nothing and reads the clock or randomness.
func effectReason(params int, body string) string {
	code := lang.JoinCallParens(blank(body))
	if what := firstFound(code, environmentReads); what != "" {
		return "reads the environment (`" + what + "`): the recording would hold this machine's value"
	}
	if params == 0 {
		if what := firstFound(code, clockAndRandom); what != "" {
			return "takes nothing and reads the clock or randomness (`" + what + "`): one recorded case is one moment"
		}
	}
	return ""
}

// scanEffects adds the environment and clock risks to a file's facts, once per line.
func scanEffects(source string, facts *lang.FileFacts) {
	for n, line := range strings.Split(lang.JoinCallParens(blank(source)), "\n") {
		if firstFound(line, environmentReads) != "" {
			facts.AddRisk(risks.SharedState, n+1)
		}
		if firstFound(line, clockAndRandom) != "" {
			facts.AddRisk(risks.ClockAndRandom, n+1)
		}
	}
}
