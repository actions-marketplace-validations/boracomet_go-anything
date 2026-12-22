package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/personaldata"
)

// tok is one word of a shell line, or an operator (`|`, `<`, `>`, `;`, `&` and their runs).
type tok struct {
	text string
	op   bool
}

// shellTokens splits a line the way a POSIX shell does for words, quotes and operators. It
// gives up (false) on command substitution, which only a shell can run.
func shellTokens(line string) ([]tok, bool) {
	var toks []tok
	var cur strings.Builder
	inTok := false
	rs := []rune(line)
	flush := func() {
		if inTok {
			toks = append(toks, tok{text: cur.String()})
			cur.Reset()
			inTok = false
		}
	}
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == ' ' || c == '\t':
			flush()
		case c == '\'':
			inTok = true
			for {
				i++
				if i >= len(rs) {
					return nil, false
				}
				if rs[i] == '\'' {
					break
				}
				cur.WriteRune(rs[i])
			}
		case c == '"':
			inTok = true
			for {
				i++
				if i >= len(rs) {
					return nil, false
				}
				x := rs[i]
				if x == '"' {
					break
				}
				switch {
				case x == '\\':
					i++
					if i >= len(rs) {
						return nil, false
					}
					if strings.ContainsRune("\"\\$`", rs[i]) {
						cur.WriteRune(rs[i])
					} else {
						cur.WriteRune('\\')
						cur.WriteRune(rs[i])
					}
				case x == '`':
					return nil, false
				case x == '$' && i+1 < len(rs) && rs[i+1] == '(':
					return nil, false
				default:
					cur.WriteRune(x)
				}
			}
		case c == '\\':
			inTok = true
			if i+1 < len(rs) {
				i++
				cur.WriteRune(rs[i])
			}
		case strings.ContainsRune("|<>;&", c):
			flush()
			opText := string(c)
			for i+1 < len(rs) && strings.ContainsRune("|<>&", rs[i+1]) {
				i++
				opText += string(rs[i])
			}
			toks = append(toks, tok{text: opText, op: true})
		case c == '#' && !inTok:
			flush()
			return toks, true
		case c == '`':
			return nil, false
		case c == '$' && i+1 < len(rs) && rs[i+1] == '(':
			return nil, false
		default:
			inTok = true
			cur.WriteRune(c)
		}
	}
	flush()
	return toks, true
}

// ShellSplit splits a command line into words, shell-style quoting, no shell operators.
func ShellSplit(line string) ([]string, error) {
	toks, ok := shellTokens(line)
	if !ok {
		return nil, fmt.Errorf("cannot split `%s`", line)
	}
	var words []string
	for _, t := range toks {
		if t.op {
			return nil, fmt.Errorf("`%s` uses the shell operator `%s`: put the pipeline in a script and give its path", line, t.text)
		}
		words = append(words, t.text)
	}
	return words, nil
}

// ShellQuote quotes a word for a shell when it needs it.
func ShellQuote(word string) string {
	plain := word != ""
	for _, r := range word {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127 && isAlnum(r) || strings.ContainsRune("-_./=:,+@%", r)) {
			plain = false
		}
	}
	if plain {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func isAlnum(r rune) bool { return alphanumeric(string(r)) }

// notAppNames are the programs a command runs an app with, never the app's own name.
var notAppNames = []string{"node", "nodejs", "python", "python3", "py", "ruby", "java", "go", "deno", "bun", "tsx",
	"ts-node", "sh", "bash", "zsh", "cargo", "npx", "npm", "pnpm", "yarn", "uv", "poetry",
	"bundle", "run", "exec", "env", "sudo", "php", "dotnet"}

// stem is a word's file name without its extension, lower-cased.
func stem(word string) string {
	base := filepath.Base(filepath.FromSlash(word))
	if word == "" || base == "." || base == string(filepath.Separator) {
		return ""
	}
	if ext := filepath.Ext(base); ext != "" && ext != base {
		base = strings.TrimSuffix(base, ext)
	}
	return strings.ToLower(base)
}

// appNames are the names the app is invoked by, most specific first: the explicit one, the
// command's words, package.json `bin`, pyproject scripts, and `cmd/`, `bin/`, `exe/`.
func appNames(repo string, run []string, explicit string) []string {
	var names []string
	add := func(name string) {
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		name = strings.ToLower(name)
		if name != "" && !slices.Contains(notAppNames, name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if explicit != "" {
		add(explicit)
	}
	for _, word := range run {
		if strings.HasPrefix(word, "-") {
			continue
		}
		if st, err := os.Stat(filepath.Join(repo, word)); err == nil && st.IsDir() {
			continue
		}
		if st, err := os.Stat(word); err == nil && st.IsDir() {
			continue
		}
		add(stem(word))
	}
	if data, err := os.ReadFile(filepath.Join(repo, "package.json")); err == nil {
		var pkg map[string]json.RawMessage
		if json.Unmarshal(trimBOM(data), &pkg) == nil {
			var bin string
			var bins map[string]any
			if json.Unmarshal(pkg["bin"], &bin) == nil && bin != "" {
				var name string
				json.Unmarshal(pkg["name"], &name)
				add(name)
			} else if json.Unmarshal(pkg["bin"], &bins) == nil {
				keys := make([]string, 0, len(bins))
				for k := range bins {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					add(k)
				}
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(repo, "pyproject.toml")); err == nil {
		var doc map[string]any
		if toml.Unmarshal(data, &doc) == nil {
			for _, path := range [][]string{{"project", "scripts"}, {"tool", "poetry", "scripts"}} {
				var cur any = doc
				for _, k := range path {
					m, _ := cur.(map[string]any)
					cur = m[k]
				}
				if scripts, ok := cur.(map[string]any); ok {
					keys := make([]string, 0, len(scripts))
					for k := range scripts {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						add(k)
					}
				}
			}
		}
	}
	for _, d := range []struct {
		dir      string
		dirsOnly bool
	}{{"cmd", true}, {"bin", false}, {"exe", false}} {
		entries, err := os.ReadDir(filepath.Join(repo, d.dir))
		if err != nil {
			continue
		}
		var found []string
		for _, e := range entries {
			if e.IsDir() == d.dirsOnly {
				found = append(found, stem(e.Name()))
			}
		}
		sort.Strings(found)
		for _, n := range found {
			add(n)
		}
	}
	return names
}

func trimBOM(b []byte) []byte {
	return []byte(strings.TrimPrefix(string(b), "\uFEFF"))
}

func readInputFile(candidates ...string) ([]byte, bool) {
	for _, p := range candidates {
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() || st.Size() > maxInputFile {
			continue
		}
		data, err := os.ReadFile(p)
		if err == nil {
			return data, true
		}
	}
	return nil, false
}

// parseExample reads one documented command line as a case of the app: `tool args`, with
// `VAR=value` before it, `echo ... |`, `printf ... |`, `cat file |` or `< file` as stdin, and
// the files its arguments name, read from the repository or the document's folder.
func parseExample(line string, names []string, repo, docDir string) (*Case, bool) {
	toks, ok := shellTokens(line)
	if !ok {
		return nil, false
	}
	var ops []int
	for i, t := range toks {
		if t.op {
			ops = append(ops, i)
		}
	}
	words := func(ts []tok) []string {
		out := make([]string, len(ts))
		for i, t := range ts {
			out[i] = t.text
		}
		return out
	}
	lookup := func(arg string) ([]byte, bool) {
		if !safeRelative(arg) {
			return nil, false
		}
		return readInputFile(filepath.Join(repo, arg), filepath.Join(docDir, arg))
	}
	var main []string
	var stdin []byte
	hasStdin := false
	switch {
	case len(ops) == 0:
		main = words(toks)
	case len(ops) == 1 && toks[ops[0]].text == "|":
		feed := words(toks[:ops[0]])
		if len(feed) == 0 {
			return nil, false
		}
		switch {
		case feed[0] == "echo":
			newline := len(feed) < 2 || feed[1] != "-n"
			var text []string
			for _, w := range feed[1:] {
				if w != "-n" && w != "-e" {
					text = append(text, w)
				}
			}
			s := strings.Join(text, " ")
			if newline {
				s += "\n"
			}
			stdin = []byte(s)
		case feed[0] == "printf" && len(feed) == 2:
			stdin = []byte(strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(feed[1]))
		case feed[0] == "cat" && len(feed) == 2:
			data, ok := lookup(feed[1])
			if !ok {
				return nil, false
			}
			stdin = data
		default:
			return nil, false
		}
		hasStdin = true
		main = words(toks[ops[0]+1:])
	case len(ops) == 1 && toks[ops[0]].text == "<" && ops[0]+2 == len(toks):
		data, ok := lookup(toks[ops[0]+1].text)
		if !ok {
			return nil, false
		}
		main, stdin, hasStdin = words(toks[:ops[0]]), data, true
	default:
		return nil, false
	}
	env := map[string]string{}
	rest := main
	for len(rest) > 0 {
		k, v, ok := strings.Cut(rest[0], "=")
		if !ok || k == "" || strings.IndexFunc(k, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
		}) >= 0 {
			break
		}
		env[k] = v
		rest = rest[1:]
	}
	if len(rest) == 0 || !slices.Contains(names, stem(rest[0])) {
		return nil, false
	}
	c := newCase(append([]string{}, rest[1:]...))
	c.Env = env
	if hasStdin {
		c.Stdin = stdin
	}
	for _, arg := range rest[1:] {
		if data, ok := lookup(arg); ok {
			c.Files[filepath.ToSlash(arg)] = data
		}
	}
	return c, true
}

// findExamples are the documented examples of the app named one of names.
func findExamples(repo string, names []string) []*Case {
	if len(names) == 0 {
		return nil
	}
	var out []*Case
	scanExamples(repo, func(line, docDir string) {
		if c, ok := parseExample(line, names, repo, docDir); ok {
			out = append(out, c)
		}
	})
	return out
}

// scanExamples hands parse every shell line of the repository's Markdown code blocks (lines
// after `$ `, and every line of a `sh`/`bash`/`shell`/`zsh` block) and `.sh` files, with the
// folder of the file it came from; lines continued with a trailing `\` are joined.
func scanExamples(repo string, parse func(line, docDir string)) {
	skip := map[string]bool{"node_modules": true, "target": true, "vendor": true, ".git": true}
	goDir := filepath.Join(repo, "go")
	var files []string
	filepath.WalkDir(repo, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(repo, path)
		depth := len(strings.Split(filepath.ToSlash(rel), "/"))
		if d.IsDir() {
			if path != repo && (skip[d.Name()] || path == goDir || depth > 4) {
				return filepath.SkipDir
			}
			return nil
		}
		if depth > 4 || !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".md" || ext == ".markdown" || ext == ".sh" {
			files = append(files, path)
		}
		return nil
	})
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		ext := strings.ToLower(filepath.Ext(path))
		markdown := ext == ".md" || ext == ".markdown"
		docDir := filepath.Dir(path)
		fence := ""
		inFence := false
		pending := ""
		for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			line := strings.TrimSpace(raw)
			var candidate string
			if markdown {
				if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
					pending = ""
					if inFence {
						inFence = false
					} else {
						inFence = true
						f := strings.Fields(strings.TrimLeft(line, "`~"))
						fence = ""
						if len(f) > 0 {
							fence = strings.ToLower(f[0])
						}
					}
					continue
				}
				if !inFence {
					continue
				}
				if pending != "" {
					candidate = raw
				} else {
					start := strings.TrimLeft(raw, " \t")
					if rest, ok := strings.CutPrefix(start, "$ "); ok {
						candidate = rest
					} else if fence == "sh" || fence == "bash" || fence == "shell" || fence == "zsh" {
						candidate = start
					} else {
						continue
					}
				}
			} else if pending != "" {
				candidate = raw
			} else {
				start := strings.TrimLeft(raw, " \t")
				candidate = strings.TrimPrefix(start, "$ ")
			}
			if !endsInComment(candidate) {
				if head, ok := continued(candidate); ok {
					pending += head
					continue
				}
			}
			pending += candidate
			command := pending
			pending = ""
			parse(command, docDir)
		}
	}
}

// endsInComment reports a shell line that ends inside a comment.
func endsInComment(line string) bool {
	single, double, escaped, wordStart := false, false, false, true
	for _, c := range line {
		if escaped {
			escaped = false
			wordStart = false
			continue
		}
		switch {
		case c == '\\' && !single:
			escaped = true
		case c == '\'' && !double:
			single = !single
		case c == '"' && !single:
			double = !double
		case c == '#' && wordStart && !single && !double:
			return true
		}
		wordStart = (c == ' ' || c == '\t') && !single && !double
	}
	return false
}

// continued is the line without its trailing `\` when the shell joins it with the next line.
func continued(line string) (string, bool) {
	head, ok := strings.CutSuffix(line, "\\")
	if !ok {
		return "", false
	}
	escaped := (len(head)-len(strings.TrimRight(head, "\\")))%2 == 1
	return head, !escaped
}

// Input is one line of an `--inputs` file.
type Input struct {
	Name   *string           `json:"name"`
	Args   []string          `json:"args"`
	Stdin  *string           `json:"stdin"`
	Env    map[string]string `json:"env"`
	Files  map[string]string `json:"files"`
	Remove []string          `json:"remove"`
}

type namedCase struct {
	name string // the name the line gives, "" for none
	c    *Case
}

// readInputs reads `--inputs`: one {"name", "args", "stdin", "env", "files", "remove"} per line.
func readInputs(path string) ([]namedCase, error) {
	inputs, _, err := readCheckedInputs(path)
	return inputs, err
}

// readCheckedInputs is readInputs, with what in the file looks like personal data. The file is read
// once: it can be a pipe.
func readCheckedInputs(path string) ([]namedCase, *personaldata.Found, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", path, err)
	}
	inputs, err := parseInputs(path, data)
	return inputs, personaldata.CheckInputs(data), err
}

func parseInputs(path string, data []byte) ([]namedCase, error) {
	var out []namedCase
	for n, line := range strings.Split(string(trimBOM(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var in Input
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			return nil, fmt.Errorf(`%s:%d: expected {"name": ..., "args": [...], "stdin": ..., "env": {...}, "files": {path: text}, "remove": [paths]}; "remove" deletes paths from the --fresh copy before the case runs: %w`, path, n+1, err)
		}
		c := newCase(in.Args)
		if c.Args == nil {
			c.Args = []string{}
		}
		if in.Stdin != nil {
			c.Stdin = []byte(*in.Stdin)
		}
		for k, v := range in.Env {
			c.Env[k] = v
		}
		for file, content := range in.Files {
			if !safeRelative(file) {
				return nil, fmt.Errorf("%s:%d: file `%s` must be a relative path inside the sandbox", path, n+1, file)
			}
			c.Files[filepath.ToSlash(file)] = []byte(content)
		}
		for _, file := range in.Remove {
			if !safeRelative(file) {
				return nil, fmt.Errorf("%s:%d: removed `%s` must be a relative path inside the sandbox", path, n+1, file)
			}
			c.Remove = append(c.Remove, filepath.ToSlash(file))
		}
		name := ""
		if in.Name != nil {
			name = *in.Name
		}
		out = append(out, namedCase{name, c})
	}
	return out, nil
}
