package frontdoor

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
)

// Flag is an option the recorded cases used.
type Flag struct {
	Long       string `json:"long,omitempty"`
	Short      string `json:"short,omitempty"`
	TakesValue bool   `json:"takes_value"`
}

// recordedCase is a CLI case as the front door reads it: its argv and whether the original
// ran it successfully.
type recordedCase struct {
	args []string
	ok   bool
}

// recordedArgs reads the argv and exit of every CLI case, in name order.
func recordedArgs(repo string) ([]recordedCase, error) {
	dir := app.Dir(repo)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("no cases in %s: run `%s app record` first", dir, core.Name)
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".toml") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []recordedCase
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := toml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", path, err)
		}
		var args []string
		switch a := doc["args"].(type) {
		case []any:
			for _, item := range a {
				args = append(args, fmt.Sprint(item))
			}
		case string:
			if args, err = app.ShellSplit(a); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
		ok := true
		switch s := doc["status"].(type) {
		case nil:
		case string:
			ok = s == "success"
		case map[string]any:
			code, isInt := s["code"].(int64)
			ok = isInt && code == 0
		}
		out = append(out, recordedCase{args, ok})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no cases in %s: run `%s app record` first", dir, core.Name)
	}
	return out, nil
}

// inferCLI finds the commands (first arguments of cases the original ran successfully, or the
// explicit list) and the flags seen with each; the key "" holds the root's flags. A successful
// case whose first argument is neither a word nor a flag (`foo.bar[0]`, `./x.json`) shows that
// the first argument may be free text: then no word is taken for a command, and a note says so.
func inferCLI(cases []recordedCase, explicit []string) ([]string, map[string]map[string]*Flag, string) {
	note := ""
	commands := map[string]bool{}
	if len(explicit) > 0 {
		for _, c := range explicit {
			commands[c] = true
		}
	} else {
		free := ""
		words := map[string]bool{}
		for _, c := range cases {
			if !c.ok || len(c.args) == 0 {
				continue
			}
			first := c.args[0]
			if isWord(first) {
				words[first] = true
			} else if free == "" && !strings.HasPrefix(first, "-") {
				free = first
			}
		}
		if free != "" {
			if len(words) > 0 {
				listed := sortedSet(words)
				quoted := make([]string, len(listed))
				flags := make([]string, len(listed))
				for i, w := range listed {
					quoted[i] = "`" + w + "`"
					flags[i] = "--command " + w
				}
				if len(listed) == 1 {
					note = fmt.Sprintf("`%s` is a free first argument, so %s is not treated as a command; pass `%s` if it is.", free, quoted[0], flags[0])
				} else {
					note = fmt.Sprintf("`%s` is a free first argument, so %s are not treated as commands; pass `%s` if they are.", free, strings.Join(quoted, ", "), strings.Join(flags, " "))
				}
			}
		} else {
			commands = words
		}
	}
	flags := map[string]map[string]*Flag{}
	for _, c := range cases {
		if !c.ok {
			continue
		}
		key, rest := "", c.args
		if len(c.args) > 0 && commands[c.args[0]] {
			key, rest = c.args[0], c.args[1:]
		}
		entry := flags[key]
		if entry == nil {
			entry = map[string]*Flag{}
			flags[key] = entry
		}
		for _, arg := range rest {
			if arg == "--" {
				break
			}
			if long, ok := strings.CutPrefix(arg, "--"); ok {
				name, _, hasValue := strings.Cut(long, "=")
				if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
					continue
				}
				f := entry[name]
				if f == nil {
					f = &Flag{}
					entry[name] = f
				}
				f.Long = name
				f.TakesValue = f.TakesValue || hasValue
			} else if short, ok := strings.CutPrefix(arg, "-"); ok && len(short) == 1 && (short[0] >= 'a' && short[0] <= 'z' || short[0] >= 'A' && short[0] <= 'Z') {
				id := "short-" + short
				if entry[id] == nil {
					entry[id] = &Flag{}
				}
				entry[id].Short = short
			}
		}
	}
	return sortedSet(commands), flags, note
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func flagLines(flags map[string]*Flag, indent string) string {
	var b strings.Builder
	for _, id := range sortedKeys(flags) {
		f := flags[id]
		fmt.Fprintf(&b, "%s{ID: %q, Long: %q, Short: %q, Value: %v},\n", indent, id, f.Long, f.Short, f.TakesValue)
	}
	return b.String()
}

// cliGo is `cli/cli.go`: the commands and flags the recorded cases used, and a parser that
// accepts nothing else, so whatever it refuses runs the original.
func cliGo(name string, commands []string, flags map[string]map[string]*Flag) string {
	var b strings.Builder
	b.WriteString(`// Package cli routes argv to a command. Generated by ` + "`" + core.Name + " app front-door`" + ` from the
// recorded cases; yours to change. Anything Parse does not accept runs the original, so it never
// has to match every way the original accepts its arguments.
package cli

import "strings"

`)
	fmt.Fprintf(&b, "// Root is the command units.Dispatch gets when argv names no subcommand.\nconst Root = %q\n\n", name)
	b.WriteString(`// Flag is an option the recorded cases used.
type Flag struct {
	ID    string
	Long  string
	Short string
	Value bool
}

// Matches is what argv held: each flag's values by id (an empty string for each use of a flag
// that takes no value), then the arguments from the first one that is not a known flag on.
type Matches struct {
	Flags map[string][]string
	Args  []string
}

// Count is how many times a flag was given.
func (m *Matches) Count(id string) int { return len(m.Flags[id]) }

// Values are the values a flag was given, in order.
func (m *Matches) Values(id string) []string { return m.Flags[id] }

var rootFlags = []Flag{
`)
	b.WriteString(flagLines(flags[""], "\t"))
	b.WriteString("}\n\n// commands are the subcommands, with their flags.\nvar commands = map[string][]Flag{\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "\t%q: {\n%s\t},\n", c, flagLines(flags[c], "\t\t"))
	}
	b.WriteString(`}

// Parse finds the command argv (without the program name) names, Root when it names none; false
// when argv is not one the front door routes.
func Parse(argv []string) (string, *Matches, bool) {
	if len(argv) > 0 {
		if flags, ok := commands[argv[0]]; ok {
			m, ok := parse(argv[1:], flags)
			return argv[0], m, ok
		}
	}
	m, ok := parse(argv, rootFlags)
	return Root, m, ok
}

func parse(argv []string, flags []Flag) (*Matches, bool) {
	m := &Matches{Flags: map[string][]string{}, Args: []string{}}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			m.Args = append(m.Args, argv[i+1:]...)
			return m, true
		}
		if long, ok := strings.CutPrefix(arg, "--"); ok {
			name, value, hasValue := strings.Cut(long, "=")
			f := find(flags, func(f Flag) bool { return f.Long == name })
			switch {
			case f == nil:
				return nil, false
			case f.Value && hasValue:
				m.Flags[f.ID] = append(m.Flags[f.ID], value)
			case f.Value:
				if i+1 >= len(argv) {
					return nil, false
				}
				i++
				m.Flags[f.ID] = append(m.Flags[f.ID], argv[i])
			case hasValue:
				return nil, false
			default:
				m.Flags[f.ID] = append(m.Flags[f.ID], "")
			}
			continue
		}
		if len(arg) == 2 && arg[0] == '-' && (arg[1] >= 'a' && arg[1] <= 'z' || arg[1] >= 'A' && arg[1] <= 'Z') {
			f := find(flags, func(f Flag) bool { return f.Short == arg[1:] })
			if f == nil {
				return nil, false
			}
			m.Flags[f.ID] = append(m.Flags[f.ID], "")
			continue
		}
		m.Args = append(m.Args, argv[i:]...)
		return m, true
	}
	return m, true
}

func find(flags []Flag, match func(Flag) bool) *Flag {
	for i := range flags {
		if match(flags[i]) {
			return &flags[i]
		}
	}
	return nil
}
`)
	return b.String()
}

const cliMainGo = `// The front door: Go owns the entry point and the original answers every command no unit
// answers yet. Generated by ` + "`" + core.Name + " app front-door`" + `; yours from then on.
package main

import (
	"os"

	"MODULE/cli"
	"MODULE/original"
	"MODULE/units"
)

func main() {
	original.ReportFallbacks()
	argv := os.Args[1:]
	if os.Getenv("` + ModeEnv + `") != "old" {
		if command, matches, ok := cli.Parse(argv); ok {
			if code, answered := units.Dispatch(command, matches); answered {
				os.Exit(code)
			}
		}
	}
	os.Exit(original.Run(argv))
}
`

// cliOriginalGo is `original/original.go` for a CLI.
func cliOriginalGo(run []string) string {
	return `// Package original runs the original program for every command no unit answers yet. Each
// call is one fallback: a line in the file ` + app.FallbackEnv + ` names (app replay counts
// them) and one in the journal ` + app.JournalEnv + ` names.
package original

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

` + rootGo(run) + `
// Run runs the original with the same arguments, stdin and environment, passes its output
// through and returns its exit code. Each call is one fallback.
func Run(args []string) int { return runWith(args, nil) }

// RunWithStdin is for glue that read stdin and then declines the case: it runs the original
// with input as its stdin. Each call is one fallback.
func RunWithStdin(args []string, input []byte) int { return runWith(args, input) }

func runWith(args []string, input []byte) int {
	if f := logFile(); f != nil {
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
	}
	code := runOriginal(args, input)
	recordCLI(args, input, code)
	return code
}

func runOriginal(args []string, input []byte) int {
	if len(run) == 0 {
		return 127
	}
	words := make([]string, 0, len(run)-1+len(args))
	for _, w := range run[1:] {
		words = append(words, resolve(w))
	}
	cmd := exec.Command(resolve(run[0]), append(words, args...)...)
	// The original never sees the variables the front door consumed: it could write into the
	// same files.
	cmd.Env = environ(journalEnv, fallbackLog)
	// Python on Windows writes its console's code page to a pipe unless told otherwise.
	if _, set := os.LookupEnv("PYTHONIOENCODING"); runtime.GOOS == "windows" && !set && isPython(run[0]) {
		cmd.Env = append(cmd.Env, "PYTHONIOENCODING=utf-8")
	}
	cmd.Stdin = os.Stdin
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Run()
	if cmd.ProcessState == nil {
		fmt.Fprintf(os.Stderr, "front door: cannot run the original ` + "`%s`" + `: %v\n", strings.Join(run, " "), err)
		return 127
	}
	return exitCode(cmd.ProcessState)
}

// isPython says the program is Python by its name, in any case: python, python3, py.
func isPython(program string) bool {
	stem := filepath.Base(strings.ReplaceAll(program, "\\", "/"))
	stem = strings.TrimSuffix(stem, filepath.Ext(stem))
	for _, candidate := range []string{"python", "python3", "py"} {
		if strings.EqualFold(stem, candidate) {
			return true
		}
	}
	return false
}

// exitCode is the code the original exited with, 128 + the signal that stopped it.
func exitCode(state *os.ProcessState) int {
	if ws, ok := state.Sys().(interface {
		Signaled() bool
		Signal() syscall.Signal
	}); ok && ws.Signaled() {
		return (128 + int(ws.Signal())) & 0xff
	}
	if code := state.ExitCode(); code >= 0 {
		return code & 0xff
	}
	return 1
}
`
}

// rootGo is what both kinds of original.go share: where the repository is, the command, the
// fallback log and how a word of the command is resolved.
func rootGo(run []string) string {
	words := make([]string, len(run))
	for i, w := range run {
		words[i] = fmt.Sprintf("%q", w)
	}
	return `// repo is the repository the original runs from, set when ` + core.Name + ` builds the front door
// (-ldflags "-X <module>/original.repo=<path>"); else three folders above this file.
var repo string

// run is the original's command, as app record saved it.
var run = []string{` + strings.Join(words, ", ") + `}

const (
	fallbackLog = "` + app.FallbackEnv + `"
	journalEnv  = "` + app.JournalEnv + `"
)

// Root is the original's repository.
func Root() string {
	if repo != "" {
		return repo
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "."
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// resolve makes a word of the command that names a file in the repository an absolute path.
func resolve(word string) string {
	if strings.HasPrefix(word, "-") {
		return word
	}
	path := filepath.Join(Root(), word)
	info, err := os.Stat(path)
	looksLikePath := strings.ContainsAny(word, "/\\") || err == nil && info.Mode().IsRegular()
	if looksLikePath && err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	return word
}

func logFile() *os.File {
	path := os.Getenv(fallbackLog)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil
	}
	return f
}

// ReportFallbacks tells app replay this build counts its fallbacks, even when it makes none.
func ReportFallbacks() {
	if f := logFile(); f != nil {
		f.Close()
	}
}

// environ is this process's environment without the named variables.
func environ(drop ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		keep := true
		for _, d := range drop {
			if name == d {
				keep = false
			}
		}
		if keep {
			out = append(out, kv)
		}
	}
	return out
}
`
}

// cliUnitsGo is `units/units.go` for a CLI: each wired command goes to its unit's glue unless
// the unit's switch sends it back.
func cliUnitsGo(module string, s *State) string {
	var b strings.Builder
	b.WriteString("// Package units hands commands to the wired units. Generated by `" + core.Name + " app wire` from\n// " + StateFile + "; it is rewritten on every wire.\npackage units\n\n")
	if len(s.Units) == 0 {
		b.WriteString("import \"" + module + "/cli\"\n\n// Dispatch runs a wired command; false when no unit answers it.\nfunc Dispatch(_ string, _ *cli.Matches) (int, bool) { return 0, false }\n")
		return b.String()
	}
	b.WriteString("import (\n\t\"os\"\n\n\t\"" + module + "/cli\"\n")
	for _, u := range s.Units {
		fmt.Fprintf(&b, "\t%q\n", module+"/units/"+ident(u.Name))
	}
	b.WriteString(")\n\n// sentToOriginal: `" + KillSwitchPrefix + "<NAME>=original` sends that unit back to the original.\n")
	b.WriteString("func sentToOriginal(unit string) bool { return os.Getenv(\"" + KillSwitchPrefix + "\"+unit) == \"original\" }\n\n")
	b.WriteString("// Dispatch runs a wired command; false when no unit answers it.\nfunc Dispatch(command string, matches *cli.Matches) (int, bool) {\n\tswitch command {\n")
	for _, u := range s.Units {
		if len(u.Commands) == 0 {
			continue
		}
		quoted := make([]string, len(u.Commands))
		for i, c := range u.Commands {
			quoted[i] = fmt.Sprintf("%q", c)
		}
		sw := strings.TrimPrefix(u.Switch, KillSwitchPrefix)
		fmt.Fprintf(&b, "\tcase %s:\n\t\tif !sentToOriginal(%q) {\n\t\t\treturn %s.Run(command, matches), true\n\t\t}\n", strings.Join(quoted, ", "), sw, ident(u.Name))
	}
	b.WriteString("\t}\n\treturn 0, false\n}\n")
	return b.String()
}

// cliGlueGo is the stub `wire` writes once in `units/<unit>/<unit>.go`.
func cliGlueGo(appModule, unitModule, pkg string) string {
	return `// Package ` + pkg + ` is the glue from the front door to ` + "`" + unitModule + "`" + `: read the arguments, call
// ` + unitModule + `/port, print what the original prints and return its exit code. A case the
// port does not cover yet goes back with original.Run(os.Args[1:]), or
// original.RunWithStdin(os.Args[1:], input) once stdin was read.
package ` + pkg + `

import (
	"fmt"

	"` + appModule + `/cli"
)

// Run answers command.
func Run(command string, matches *cli.Matches) int {
	panic(fmt.Sprintf("go-anything: glue for ` + "`%s`" + ` %q: call ` + unitModule + `/port", command, matches.Args))
}
`
}
