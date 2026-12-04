// Package original runs the original program for every command no unit answers yet. Each
// call is one fallback: a line in the file GO_ANYTHING_FALLBACK_LOG names (app replay counts
// them) and one in the journal GO_ANYTHING_FALLBACK_JOURNAL names.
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

// repo is the repository the original runs from, set when go-anything builds the front door
// (-ldflags "-X <module>/original.repo=<path>"); else three folders above this file.
var repo string

// run is the original's command, as app record saved it.
var run = []string{"node", "node_modules/prettier/bin/prettier.cjs"}

const (
	fallbackLog = "GO_ANYTHING_FALLBACK_LOG"
	journalEnv  = "GO_ANYTHING_FALLBACK_JOURNAL"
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
		fmt.Fprintf(os.Stderr, "front door: cannot run the original `%s`: %v\n", strings.Join(run, " "), err)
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
