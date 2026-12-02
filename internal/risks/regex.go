package risks

import (
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// RegexTraps are strings where regex engines disagree most: `\w`, `\d`, `\s` and `\b` on
// non-ASCII, case-insensitive matching (Turkish i, Kelvin sign, long s, final sigma), joiners,
// line separators and combining marks.
var RegexTraps = [12]string{
	"Iı İi",
	"K K k",
	"ſ s S",
	"x‍y 👨‍👩‍👧",
	"a b c　d",
	"١٢٣ ٤٥",
	"𝟘𝟙 ²³",
	"snake_case foo-bar o'neil",
	"ǅungla Ǆ",
	"one\r\ntwo three\u0085four",
	"café café",
	"ΣΑΣ σας ς",
}

var jsRegexLiteral = regexp.MustCompile(`(?:^|[=(,:!&|?{;]|return)\s*/[^/*\s\n][^/\n]*/[dgimsuyv]*`)

// UsesRegex reports whether source text uses regular expressions, so its string inputs get
// RegexTraps.
func UsesRegex(lang core.Lang, source string) bool {
	has := func(needles ...string) bool {
		for _, n := range needles {
			if strings.Contains(source, n) {
				return true
			}
		}
		return false
	}
	switch lang {
	case core.LangTS:
		return has("RegExp(") || jsRegexLiteral.MatchString(source)
	case core.LangPython:
		return has("import re\n", "import re ", "from re import", "import regex", "re.compile(")
	case core.LangRuby:
		return has("=~", "Regexp", "%r{", ".match(", ".scan(/", ".gsub(/", ".sub(/", ".split(/", ".match?(")
	case core.LangJava:
		return has("java.util.regex", "Pattern.compile", ".replaceAll(", ".matches(", ".split(")
	case core.LangKotlin:
		return has("kotlin.text.Regex", "Regex(", ".toRegex(")
	case core.LangC:
		return has("<regex.h>", "pcre", "regcomp(")
	case core.LangPHP:
		return has("preg_", "mb_ereg")
	case core.LangCSharp:
		return has("Regex", "RegularExpressions")
	case core.LangPowerShell:
		lower := strings.ToLower(source)
		for _, n := range []string{"-match", "-replace", "-split", "[regex]", "select-string"} {
			if strings.Contains(lower, n) {
				return true
			}
		}
		return false
	case core.LangSwift:
		return has("NSRegularExpression", "Regex", "#/", "try /")
	case core.LangRust:
		return has("regex::", "Regex::new")
	}
	return false
}

// CompiledBy says what compiles a Python function to machine code, from one of its decorators
// (`@njit`, `@numba.jit(cache=True)`, `@cython.cfunc`, `@jax.jit`). Empty when none does.
func CompiledBy(decorator string) string {
	d := strings.TrimPrefix(strings.TrimSpace(decorator), "@")
	name := strings.TrimSpace(strings.SplitN(d, "(", 2)[0])
	if strings.HasPrefix(name, "cython.") {
		return "Cython"
	}
	module, last := "", name
	if i := strings.LastIndex(name, "."); i >= 0 {
		module, last = name[:i], name[i+1:]
	}
	if module == "jax" || strings.HasPrefix(module, "jax.") {
		if last == "jit" {
			return "JAX"
		}
		return ""
	}
	switch module {
	case "", "numba", "nb", "cuda", "numba.cuda":
	default:
		return ""
	}
	switch last {
	case "jit", "njit", "vectorize", "guvectorize", "cfunc", "stencil", "generated_jit":
		return "numba"
	}
	return ""
}

// CompiledFn is a Python function a decorator compiles.
type CompiledFn struct {
	Name     string
	Line     int // of the `def`
	Compiler string
}

// PythonCompiled finds the Python functions a decorator compiles, from the text alone.
func PythonCompiled(source string) []CompiledFn {
	var out []CompiledFn
	pending := ""
	depth := 0
	for i, line := range strings.Split(source, "\n") {
		t := strings.TrimLeft(line, " \t")
		if depth > 0 {
			depth += parenBalance(t)
			continue
		}
		switch {
		case strings.HasPrefix(t, "@"):
			if pending == "" {
				pending = CompiledBy(t[1:])
			}
			depth = max(parenBalance(t), 0)
		case strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "async def "):
			if pending != "" {
				def := strings.TrimPrefix(strings.TrimPrefix(t, "async "), "def ")
				if j := strings.IndexAny(def, "(:"); j >= 0 {
					def = def[:j]
				}
				out = append(out, CompiledFn{strings.TrimSpace(def), i + 1, pending})
				pending = ""
			}
		case t != "" && !strings.HasPrefix(t, "#"):
			pending = ""
		}
	}
	return out
}

func parenBalance(line string) int {
	n := 0
	for _, c := range line {
		switch c {
		case '(':
			n++
		case ')':
			n--
		}
	}
	return n
}

// RegexFoldsDifferently reports whether a JS regex matches case-insensitively where Go's `(?i)`
// folds more: without the `u` or `v` flag JS never folds `ſ` to `s` or the Kelvin sign to `k`,
// and Go's regexp always does (it uses simple Unicode folding).
func RegexFoldsDifferently(pattern, flags string) bool {
	if !strings.Contains(flags, "i") || strings.Contains(flags, "u") || strings.Contains(flags, "v") {
		return false
	}
	escaped := false
	for _, c := range pattern {
		letter := !escaped && (c == 's' || c == 'S' || c == 'k' || c == 'K')
		if letter {
			return true
		}
		escaped = !escaped && c == '\\'
	}
	return false
}

// RegexClassesDifferJS reports whether a JS regex uses a class whose meaning differs between JS
// and Go's `regexp`. `\d`, `\w` and `\b` are ASCII in both and agree; `\s` covers more spaces in
// JS (U+FEFF, U+00A0 and the Unicode Zs) than Go's ASCII-only `[\t\n\f\r ]`.
func RegexClassesDifferJS(pattern string) bool {
	return hasEscape(pattern, "sS")
}

// RegexClassesDifferUnicode reports whether a pattern of a language whose classes are Unicode by
// default (Python 3 `str`, Ruby, Java with UNICODE_CHARACTER_CLASS, .NET) uses one that Go's
// ASCII-only `\d`, `\w`, `\s` and `\b` match differently.
func RegexClassesDifferUnicode(pattern string) bool {
	return hasEscape(pattern, "dDwWsSbB")
}

func hasEscape(pattern, letters string) bool {
	rs := []rune(pattern)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '\\' || i+1 >= len(rs) {
			continue
		}
		i++
		if strings.ContainsRune(letters, rs[i]) {
			return true
		}
	}
	return false
}

// RegexNeedsFancy reports whether a regex uses features RE2 (Go's `regexp`) does not support:
// lookaround, backreferences, `\k<name>` and the sticky `y` flag.
func RegexNeedsFancy(pattern, flags string) bool {
	if strings.Contains(flags, "y") {
		return true
	}
	for _, needle := range []string{"(?=", "(?!", "(?<=", "(?<!", "\\k<"} {
		if strings.Contains(pattern, needle) {
			return true
		}
	}
	inClass := false
	b := []byte(pattern)
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '\\':
			if !inClass && i+1 < len(b) && b[i+1] >= '1' && b[i+1] <= '9' {
				return true
			}
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		}
	}
	return false
}
