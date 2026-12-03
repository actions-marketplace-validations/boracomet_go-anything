package effects

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// scripts are the extensions of the files withRepoScripts points at the repository.
var scripts = []string{"py", "sh", "bash", "js", "mjs", "cjs", "ts", "rb", "php", "pl", "ps1", "bat", "cmd", "sql"}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// environ is this process's environment without the variables in drop.
func environ(drop map[string]bool) []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			out = append(out, kv)
		}
	}
	return out
}

// withRepoScripts: the command runs where the case runs, so a script it names by a relative
// path (`reset.py`, `"my scripts/reset.py"`, `< schema.sql`) is pointed at the repository's copy.
// Other words, such as `app.db`, the target of an output redirect (`> snapshot.sql`), a
// here-string and the body of a here-document stay as written. Everything else is kept as written.
func withRepoScripts(cmd, repo string) string {
	var out strings.Builder
	kept, skipNext := 0, false
	for _, w := range shellWords(cmd, runtime.GOOS != "windows") {
		if w.op {
			// The word after `>`, `>>` or `2>` is an output, after `<<` a here-document's
			// delimiter, after `<<<` a here-string: none is a file to read.
			skipNext = strings.Contains(w.text, ">") || strings.HasPrefix(w.text, "<<")
			continue
		}
		if skipNext {
			skipNext = false
			continue
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(w.text), "."))
		inRepo := filepath.Join(repo, w.text)
		if slices.Contains(scripts, ext) && !filepath.IsAbs(w.text) {
			if st, err := os.Stat(inRepo); err == nil && st.Mode().IsRegular() {
				out.WriteString(cmd[kept:w.start])
				out.WriteString(quoted(inRepo))
				kept = w.end
			}
		}
	}
	out.WriteString(cmd[kept:])
	return out.String()
}

func quoted(path string) string {
	if runtime.GOOS == "windows" {
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// shellWord is a word of a shell command: where it sits in the command, its text without
// quotes, and whether it is a redirect operator (`<`, `>`, `>>`, `<<`, `<<-`, `<<<`).
type shellWord struct {
	start, end int
	text       string
	op         bool
}

type heredoc struct {
	delimiter string
	tabs      bool
}

// shellWords splits a command into words as sh (unix) or cmd reads it: whitespace, `;`, `&`
// and `|` separate words outside quotes, an unquoted `<` or `>` starts a redirect operator of its
// own, and quotes group without being part of the text. The body of a here-document gives no
// words. cmd quotes with `"` and escapes with `^`; sh also quotes with `'`, escapes with a
// backslash, and skips a comment (`#` at the start of a word) to the end of the line.
func shellWords(cmd string, unix bool) []shellWord {
	var words []shellWord
	var word *shellWord
	var heredocs []heredoc
	quote := rune(0)
	blocks := 0
	escape := '^'
	if unix {
		escape = '\\'
	}
	finish := func() {
		w := word
		word = nil
		if w == nil || w.end <= w.start {
			return
		}
		if n := len(words); n > 0 && words[n-1].op && !w.op && (words[n-1].text == "<<" || words[n-1].text == "<<-") {
			heredocs = append(heredocs, heredoc{w.text, words[n-1].text == "<<-"})
		}
		words = append(words, *w)
	}
	i := 0
	for i < len(cmd) {
		c, size := utf8.DecodeRuneInString(cmd[i:])
		if quote == 0 && c == escape {
			rest := cmd[i+size:]
			if strings.HasPrefix(rest, "\r\n") {
				i += size + 2
				continue
			}
			if strings.HasPrefix(rest, "\n") {
				i += size + 1
				continue
			}
		}
		inOp := word != nil && word.op
		redirect := quote == 0 && (c == '<' || c == '>')
		opens := !unix && quote == 0 && c == '(' && word == nil
		closes := !unix && quote == 0 && c == ')' && blocks > 0
		separator := quote == 0 && (unicode.IsSpace(c) || c == ';' || c == '&' || c == '|' ||
			(unix && (c == '(' || c == ')')) || opens || closes)
		if opens {
			blocks++
		} else if closes {
			blocks--
		}
		opGoesOn := redirect || (c == '-' && word != nil && word.text == "<<")
		if separator || (redirect && !inOp) || (inOp && !opGoesOn) {
			finish()
		}
		if unix && c == '#' && quote == 0 && word == nil {
			if n := strings.IndexByte(cmd[i:], '\n'); n >= 0 {
				i += n
			} else {
				i = len(cmd)
			}
			continue
		}
		if separator {
			i += size
			if c == '\n' && len(heredocs) > 0 {
				i = pastHeredocs(cmd, i, heredocs)
				heredocs = nil
			}
			continue
		}
		if word == nil {
			word = &shellWord{start: i, end: i, op: redirect}
		}
		w := word
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote == '"' && c == '\\' && unix:
			next, nsize := utf8.DecodeRuneInString(cmd[i+size:])
			if nsize > 0 && strings.ContainsRune("$`\"\\\n", next) {
				if next != '\n' {
					w.text += string(next)
				}
				i += size + nsize
				w.end = i
				continue
			}
			w.text += `\`
		case quote != 0:
			w.text += string(c)
		case c == '"':
			quote = '"'
		case c == '\'' && unix:
			quote = '\''
		case c == escape:
			if next, nsize := utf8.DecodeRuneInString(cmd[i+size:]); nsize > 0 {
				w.text += string(next)
				i += size + nsize
				w.end = i
				continue
			}
		default:
			w.text += string(c)
		}
		i += size
		w.end = i
	}
	finish()
	return words
}

// pastHeredocs skips the bodies of the pending here-documents, which start at from, through
// each closing delimiter line, and returns where the command goes on.
func pastHeredocs(cmd string, from int, heredocs []heredoc) int {
	for _, h := range heredocs {
		for from < len(cmd) {
			end := len(cmd)
			if n := strings.IndexByte(cmd[from:], '\n'); n >= 0 {
				end = from + n
			}
			line := strings.TrimRight(cmd[from:end], "\r")
			if h.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			from = min(end+1, len(cmd))
			if line == h.delimiter {
				break
			}
		}
	}
	return from
}
