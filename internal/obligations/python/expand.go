package python

// The environment read without `os.environ`: the variables that a shell or `os.path.expandvars`
// expand in a string, and those that standard library functions read for the application when it
// passes them nothing (`getpass.getuser`, `tempfile`, `expanduser`...). The port of rust-anything's
// `python/expand.rs`.
//
// A literal string names its variables; a computed string passed to a shell or to `expandvars` is
// a site. These are not reads: the shell's parameters (`$1`, `$?`, `$$`), the variables that the
// command assigns itself, text between single quotes, an argument list run without a shell.

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

const (
	shellNotLiteral      = "a command run by a shell is not a string literal; the environment variables it expands are not enumerated"
	shellMaybe           = "a command may be run by a shell (shell= is not a literal); the environment variables it expands are not enumerated"
	shellEnv             = "a command run by a shell is given an environment that is not a literal; which variables it expands from the environment is not known"
	expandvarsNotLiteral = "a string whose environment variables are expanded (expandvars) is not a literal; they are not enumerated"
	expanduserNotLiteral = "a path is expanded with expanduser; whether it reads the home directory variable is not known"
	setlocaleFromTheEnv  = "the locale is taken from the environment (setlocale with \"\"): LC_ALL, the category's LC_* variable and LANG"
	shellPercent         = "a command run by a shell contains %NAME%, which cmd.exe expands on Windows; it is not enumerated"
	shellIndirect        = "a command run by a shell expands a variable indirectly (${!...}); it is not enumerated"
	shellArithmetic      = "a command run by a shell uses arithmetic expansion, which reads variables by bare name; they are not enumerated"
)

var (
	tmpNames    = []string{"TMPDIR", "TEMP", "TMP"}
	gettextVars = []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"}
)

// overridden is the argument that replaces the variables read: its position and its keyword.
type overridden struct {
	index   int
	keyword string
}

type stdlibRead struct {
	function   string
	names      []string
	overridden *overridden
}

// stdlibReads are the standard library functions (Python 3.13) that read named variables when the
// given argument (position, keyword) is missing or is `None`.
var stdlibReads = []stdlibRead{
	{"getpass.getuser", []string{"LOGNAME", "USER", "LNAME", "USERNAME"}, nil},
	{"tempfile.gettempdir", tmpNames, nil},
	{"tempfile.gettempdirb", tmpNames, nil},
	{"tempfile.mkstemp", tmpNames, &overridden{2, "dir"}},
	{"tempfile.mkdtemp", tmpNames, &overridden{2, "dir"}},
	{"tempfile.mktemp", tmpNames, &overridden{2, "dir"}},
	{"tempfile.TemporaryDirectory", tmpNames, &overridden{2, "dir"}},
	{"tempfile.TemporaryFile", tmpNames, &overridden{6, "dir"}},
	{"tempfile.NamedTemporaryFile", tmpNames, &overridden{6, "dir"}},
	{"tempfile.SpooledTemporaryFile", tmpNames, &overridden{7, "dir"}},
	{"webbrowser.open", []string{"BROWSER"}, nil},
	{"webbrowser.open_new", []string{"BROWSER"}, nil},
	{"webbrowser.open_new_tab", []string{"BROWSER"}, nil},
	{"webbrowser.get", []string{"BROWSER"}, nil},
	{"shutil.get_terminal_size", []string{"COLUMNS", "LINES"}, nil},
	{"locale.getdefaultlocale", []string{"LC_ALL", "LC_CTYPE", "LANG", "LANGUAGE"}, &overridden{0, "envvars"}},
	{"gettext.find", gettextVars, &overridden{2, "languages"}},
	{"gettext.translation", gettextVars, &overridden{2, "languages"}},
	{"gettext.install", gettextVars, nil},
	{"time.tzset", []string{"TZ"}, nil},
	// `shutil.which(cmd, mode, path=None)` searches `PATH` (and reads `PATHEXT` on Windows);
	// `os.get_exec_path(env=None)` reads `PATH`. The application asks for the search path itself:
	// an obligation. A process started by its bare name (`subprocess.run(["git"])`,
	// `os.execvp`, `os.spawnlp`) also searches `PATH`, but it is the system that does it to find
	// a program, as it reads `LD_LIBRARY_PATH` or `HOME` for its own needs: the system's surface,
	// not the application's, so nothing is named.
	{"shutil.which", []string{"PATH", "PATHEXT"}, &overridden{2, "path"}},
	{"os.get_exec_path", []string{"PATH"}, &overridden{0, "env"}},
}

// shells are the shells whose `-c` runs the next string.
var shells = setOf("sh", "bash", "zsh", "dash", "ksh", "ash", "mksh")

// expansionCall reads the calls that read the environment by expansion or on behalf of the
// application.
func (c *ctx) expansionCall(call *sitter.Node) {
	function := call.ChildByFieldName("function")
	if function == nil {
		return
	}
	a := readArgs(call, c.src)
	at := syntax.Line(call)
	if q := c.qualify(function); q != "" {
		c.qualifiedExpansion(q, a, at)
		return
	}
	receiver, method, ok := methodCall(call, c.src)
	if !ok {
		return
	}
	switch {
	// `loop.subprocess_shell(factory, cmd)`.
	case method == "subprocess_shell":
		c.shellCommand(a.get(1, "cmd"), a, at, "loop.subprocess_shell")
	// `Path("~/x").expanduser()`, `p.expanduser()` in a file that imports pathlib.
	case method == "expanduser" && len(a.positional) == 0 && c.imp.has("pathlib"):
		var literal *sitter.Node
		if receiver.Kind() == "call" {
			if f := receiver.ChildByFieldName("function"); f != nil {
				if q := c.qualify(f); q != "" && head(q) == "pathlib" {
					if ra := readArgs(receiver, c.src); len(ra.positional) > 0 {
						literal = ra.positional[0]
					}
				}
			}
		}
		c.expanduser(literal, []string{"HOME", "USERPROFILE"}, at, "Path.expanduser", literal == nil)
	}
}

func (c *ctx) qualifiedExpansion(q string, a args, at int) {
	switch q {
	case "os.path.expandvars", "posixpath.expandvars", "ntpath.expandvars":
		windows := strings.HasPrefix(q, "ntpath")
		n := a.get(0, "path")
		if n == nil {
			return
		}
		if text, ok := literalString(n, c.src); ok {
			detail := "expanded by " + q
			for _, name := range expandvarsNames(text, windows) {
				c.found(obligations.Env, name, at, "", detail)
			}
		} else {
			c.unresolved(obligations.Env, at, expandvarsNotLiteral)
		}
	case "os.system", "os.popen", "posix.system", "nt.system":
		cmd := a.get(0, "command")
		if cmd == nil {
			cmd = a.keyword("cmd")
		}
		c.shellCommand(cmd, a, at, q)
	case "subprocess.getoutput", "subprocess.getstatusoutput", "asyncio.create_subprocess_shell":
		c.shellCommand(a.get(0, "cmd"), a, at, q)
	case "subprocess.run", "subprocess.call", "subprocess.check_call", "subprocess.check_output", "subprocess.Popen":
		c.subprocess(a, at, q)
	case "asyncio.create_subprocess_exec":
		c.shellList(a.positional, a, at, q)
	case "os.path.expanduser", "pathlib.Path.home", "pathlib.PosixPath.home", "pathlib.WindowsPath.home":
		home := last(q) == "home"
		var path *sitter.Node
		if !home {
			path = a.get(0, "path")
		}
		c.expanduser(path, []string{"HOME", "USERPROFILE"}, at, q, !home && path == nil)
	case "posixpath.expanduser":
		c.expanduser(a.get(0, "path"), []string{"HOME"}, at, q, false)
	case "ntpath.expanduser":
		c.expanduser(a.get(0, "path"), []string{"USERPROFILE"}, at, q, false)
	case "locale.setlocale":
		if n := a.get(1, "locale"); n != nil {
			if l, ok := literalString(n, c.src); ok && l == "" {
				c.unresolved(obligations.Env, at, setlocaleFromTheEnv)
			}
		}
	default:
		c.stdlibRead(q, a, at)
	}
}

// stdlibRead is a function of stdlibReads: its variables, unless the argument that replaces them
// is given.
func (c *ctx) stdlibRead(q string, a args, at int) {
	var entry *stdlibRead
	for i := range stdlibReads {
		if stdlibReads[i].function == q {
			entry = &stdlibReads[i]
			break
		}
	}
	if entry == nil {
		return
	}
	if o := entry.overridden; o != nil {
		if n := a.get(o.index, o.keyword); n != nil && c.text(n) != "None" {
			return
		}
	}
	// `which("/usr/bin/git")`: a path with a folder is tried as it is.
	if q == "shutil.which" {
		if n := a.get(0, "cmd"); n != nil {
			if s, ok := literalString(n, c.src); ok && strings.ContainsAny(s, "/\\") {
				return
			}
		}
	}
	c.recognise(obligations.Env, head(q))
	for _, name := range entry.names {
		detail := "read by " + q
		if name == "PATHEXT" {
			detail = "read by " + q + " on Windows"
		}
		c.found(obligations.Env, name, at, "", detail)
	}
}

// expanduser: `expanduser("~/x")` reads the home directory variable; a literal path that does not
// start with `~` reads nothing; `~user` goes through the account database.
func (c *ctx) expanduser(path *sitter.Node, names []string, at int, what string, unknown bool) {
	tilde := true
	switch {
	case path == nil && unknown:
		c.unresolved(obligations.Env, at, expanduserNotLiteral)
		return
	case path == nil:
	default:
		text, ok := literalString(path, c.src)
		if !ok {
			c.unresolved(obligations.Env, at, expanduserNotLiteral)
			return
		}
		tilde = text == "~" || strings.HasPrefix(text, "~/") || strings.HasPrefix(text, "~\\")
	}
	if !tilde {
		return
	}
	detail := "read by " + what
	for _, name := range names {
		d := detail
		if name == "USERPROFILE" && len(names) > 1 {
			d = detail + " on Windows"
		}
		c.found(obligations.Env, name, at, "", d)
	}
}

// subprocess: `subprocess.run(...)`: with `shell=True`, the command goes through the shell;
// without it, a list `["sh", "-c", "..."]` goes through it too.
func (c *ctx) subprocess(a args, at int, what string) {
	command := a.get(0, "args")
	shell := a.keyword("shell")
	switch {
	case shell != nil && c.text(shell) == "True":
		c.shellCommand(command, a, at, what)
	case shell == nil || c.text(shell) == "False" || c.text(shell) == "0" || c.text(shell) == "None":
		if command != nil && (command.Kind() == "list" || command.Kind() == "tuple") {
			var items []*sitter.Node
			for _, n := range syntax.NamedChildren(command) {
				if n.Kind() != "comment" {
					items = append(items, n)
				}
			}
			c.shellList(items, a, at, what)
		}
	default:
		// Computed `shell=`: the string may go through a shell.
		expands := false
		var text string
		ok := false
		if command != nil {
			text, ok = literalString(command, c.src)
		}
		switch {
		case ok:
			scan := shellNames(text)
			expands = len(scan.names) > 0 || scan.opaque != ""
		case command != nil:
			expands = command.Kind() != "list" && command.Kind() != "tuple"
		}
		if expands {
			c.unresolved(obligations.Env, at, shellMaybe)
		}
	}
}

// shellList: `["sh", "-c", "cmd"]` (or `create_subprocess_exec("bash", "-c", "cmd")`): the string
// after `-c` goes through the shell. Any other list starts a program without a shell.
func (c *ctx) shellList(items []*sitter.Node, a args, at int, what string) {
	if len(items) == 0 {
		return
	}
	program, ok := literalString(items[0], c.src)
	if !ok {
		return
	}
	base := program
	if i := strings.LastIndex(program, "/"); i >= 0 {
		base = program[i+1:]
	}
	if !shells[base] {
		return
	}
	for i := 1; i < len(items); i++ {
		option, ok := literalString(items[i], c.src)
		if !ok {
			continue
		}
		if strings.HasPrefix(option, "-") && !strings.HasPrefix(option, "--") && strings.Contains(option, "c") && i+1 < len(items) {
			c.shellCommand(items[i+1], a, at, what)
			return
		}
	}
}

// shellCommand: a command passed to a shell: its variables, or a site.
func (c *ctx) shellCommand(command *sitter.Node, a args, at int, what string) {
	if command == nil {
		return
	}
	// `shell=True` with a list: the first item is the command, the others are the shell's `$0`,
	// `$1`...
	if command.Kind() == "list" || command.Kind() == "tuple" {
		var first *sitter.Node
		for _, n := range syntax.NamedChildren(command) {
			if n.Kind() != "comment" {
				first = n
				break
			}
		}
		if first == nil {
			return
		}
		command = first
	}
	text, ok := literalString(command, c.src)
	if !ok {
		c.unresolved(obligations.Env, at, shellNotLiteral)
		return
	}
	scan := shellNames(text)
	if scan.opaque != "" {
		c.unresolved(obligations.Env, at, scan.opaque)
	}
	if len(scan.names) == 0 {
		return
	}
	// `env=` replaces the shell's environment: its literal keys are not read from the
	// application's, and without `**os.environ` none is.
	names := scan.names
	if env := a.keyword("env"); env != nil {
		if env.Kind() != "dictionary" {
			c.unresolved(obligations.Env, at, shellEnv)
			return
		}
		splat := false
		for _, pair := range syntax.NamedChildren(env) {
			switch pair.Kind() {
			case "pair":
				if k := pair.ChildByFieldName("key"); k != nil {
					if key, ok := literalString(k, c.src); ok {
						kept := names[:0:0]
						for _, n := range names {
							if n != key {
								kept = append(kept, n)
							}
						}
						names = kept
					}
				}
			case "dictionary_splat":
				splat = true
			}
		}
		if !splat {
			return
		}
	}
	c.recognise(obligations.Env, "os")
	detail := fmt.Sprintf("expanded by the shell in %s", what)
	for _, name := range names {
		c.found(obligations.Env, name, at, "", detail)
	}
}

// shellScan is what a shell command reads from the environment.
type shellScan struct {
	// names are the variables expanded, in order, without duplicates.
	names []string
	// opaque is an expansion that cannot be named: the reason for the site.
	opaque string
}

func isAlpha(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }
func isAlnum(r rune) bool { return isAlpha(r) || (r >= '0' && r <= '9') }

// shellNames are the variables that a POSIX shell expands in `command`: `$NAME`, `${NAME}`,
// `${NAME:-x}`, `~` at the start of a word (`HOME`). Special and positional parameters, text
// between single quotes, escaped characters and the variables that the command assigns are not
// reads.
func shellNames(command string) shellScan {
	chars := []rune(command)
	assigned := assignedNames(command)
	var scan shellScan
	push := func(name string) {
		if contains(assigned, name) || contains(scan.names, name) {
			return
		}
		scan.names = append(scan.names, name)
	}
	opaque := func(reason string) {
		if scan.opaque == "" {
			scan.opaque = reason
		}
	}
	at := func(i int) (rune, bool) {
		if i < len(chars) {
			return chars[i], true
		}
		return 0, false
	}
	single, double := false, false
	for i := 0; i < len(chars); {
		ch := chars[i]
		switch {
		case ch == '\\' && !single:
			i += 2
			continue
		case ch == '\'' && !double:
			single = !single
		case ch == '"' && !single:
			double = !double
		case ch == '~' && !single && !double && wordStart(chars, i):
			next, ok := at(i + 1)
			if !ok || next == '/' || isSpace(next) || strings.ContainsRune(";|&)", next) {
				push("HOME")
			}
		case ch == '%' && !single:
			j := i + 1
			for j < len(chars) && (isAlnum(chars[j]) || chars[j] == '_') {
				j++
			}
			name := chars[i+1 : j]
			closed := j < len(chars) && chars[j] == '%'
			if closed && len(name) > 0 && (isAlpha(name[0]) || name[0] == '_') {
				opaque(shellPercent)
			}
		case ch == '$' && !single:
			next, _ := at(i + 1)
			switch {
			case next == '{':
				j := i + 2
				for j < len(chars) && chars[j] != '}' {
					j++
				}
				inner := string(chars[i+2 : j])
				body := strings.TrimPrefix(inner, "#")
				if strings.HasPrefix(body, "!") {
					opaque(shellIndirect)
				}
				if name := identifier(body); name != "" {
					push(name)
				}
				i += 2 + len([]rune(inner))
				continue
			case next == '(':
				if n2, ok := at(i + 2); ok && n2 == '(' {
					opaque(shellArithmetic)
				}
			case isAlpha(next) || next == '_':
				name := identifier(string(chars[i+1:]))
				i += 1 + len([]rune(name))
				push(name)
				continue
			}
		}
		i++
	}
	return scan
}

func isSpace(r rune) bool { return strings.ContainsRune(" \t\n\r\f\v", r) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// identifier is the start of text that is a shell variable name; empty if it does not start one.
func identifier(text string) string {
	rs := []rune(text)
	if len(rs) == 0 || !(isAlpha(rs[0]) || rs[0] == '_') {
		return ""
	}
	j := 1
	for j < len(rs) && (isAlnum(rs[j]) || rs[j] == '_') {
		j++
	}
	return string(rs[:j])
}

// wordStart: the character i starts a shell word (or the value of an assignment).
func wordStart(chars []rune, i int) bool {
	return i == 0 || isSpace(chars[i-1]) || strings.ContainsRune(";|&(=", chars[i-1])
}

// assignedNames are the variables that the command assigns itself: `X=1`, `export X=1`, `for X
// in`, `read X`, `select X in`, `getopts spec X`.
func assignedNames(command string) []string {
	tokens := strings.FieldsFunc(command, func(r rune) bool { return isSpace(r) || strings.ContainsRune(";|&()", r) })
	var out []string
	for i, token := range tokens {
		if name, _, ok := strings.Cut(token, "="); ok && name != "" && identifier(name) == name {
			out = append(out, name)
		}
		switch token {
		case "for", "select":
			if i+1 < len(tokens) {
				out = append(out, identifier(tokens[i+1]))
			}
		case "read":
			for _, next := range tokens[i+1:] {
				if strings.HasPrefix(next, "-") {
					continue
				}
				name := identifier(next)
				if name == "" || name != next {
					break
				}
				out = append(out, name)
			}
		case "getopts":
			if i+2 < len(tokens) {
				out = append(out, identifier(tokens[i+2]))
			}
		}
	}
	kept := out[:0]
	for _, n := range out {
		if n != "" {
			kept = append(kept, n)
		}
	}
	return kept
}

// expandvarsNames are the variables that `os.path.expandvars` reads in `text`: `$name` and
// `${name}` (and `%name%` for `ntpath`), where the name is made of letters, digits and `_` (only
// those that start with a letter or `_` are kept: `$1` would read a variable named `1`).
func expandvarsNames(text string, windows bool) []string {
	chars := []rune(text)
	var out []string
	for i := 0; i < len(chars); i++ {
		if chars[i] != '$' && !(windows && chars[i] == '%') {
			continue
		}
		rest := chars[i+1:]
		name := ""
		switch {
		case chars[i] == '$' && len(rest) > 0 && rest[0] == '{':
			j := 1
			for j < len(rest) && rest[j] != '}' {
				j++
			}
			inner := string(rest[1:j])
			if j < len(rest) && identifier(inner) == inner {
				name = inner
			}
		case chars[i] == '$':
			name = identifier(string(rest))
		case chars[i] == '%' && windows:
			j := 0
			for j < len(rest) && rest[j] != '%' {
				j++
			}
			inner := string(rest[:j])
			if j < len(rest) && identifier(inner) == inner {
				name = inner
			}
		}
		if name != "" && !contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
