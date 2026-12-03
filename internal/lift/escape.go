package lift

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// interpreters are programs that run other programs or interpret the original's language.
var interpreters = []string{
	"node", "nodejs", "python", "python3", "py", "ruby", "java", "php", "dotnet", "deno", "bun",
	"tsx", "ts-node", "sh", "bash", "zsh", "dash", "cmd", "powershell", "pwsh", "env", "npx", "npm",
	"perl",
}

// embeddedRuntimes are Go modules that embed an interpreter or a VM, or run other processes
// (rust-anything's crates: pyo3, rquickjs, deno_core, mlua, wasmtime, duct, ...): a lifted app
// built on one answers from the original's language, not from Go.
var embeddedRuntimes = []string{
	"github.com/dop251/goja",
	"github.com/robertkrimen/otto",
	"github.com/yuin/gopher-lua",
	"github.com/Shopify/go-lua",
	"github.com/traefik/yaegi",
	"github.com/d5/tengo",
	"github.com/mattn/anko",
	"rogchap.com/v8go",
	"github.com/tommie/v8go",
	"github.com/buke/quickjs-go",
	"modernc.org/quickjs",
	"github.com/sbinet/go-python",
	"github.com/DataDog/go-python3",
	"github.com/go-python/gpython",
	"github.com/bytecodealliance/wasmtime-go",
	"github.com/wasmerio/wasmer-go",
	"github.com/tetratelabs/wazero",
	"github.com/bitfield/script",
	"github.com/go-cmd/cmd",
}

func isEmbeddedRuntime(module string) bool {
	for _, r := range embeddedRuntimes {
		if module == r || strings.HasPrefix(module, r+"/") {
			return true
		}
	}
	return false
}

// escapeScan is what the scan of a lifted app looks for: the recorded command's words and the
// repository folder name the original; everything else is generic.
type escapeScan struct {
	repo string
	// entryWords are the recorded command's words that name a file (`tcli.py`, `dist/cli.js`).
	entryWords []string
	// entryStems are the program names those words give (`tcli`).
	entryStems []string
}

func newEscapeScan(repo string, run []string) *escapeScan {
	s := &escapeScan{repo: repo}
	for _, w := range run {
		if strings.HasPrefix(w, "-") {
			continue
		}
		if strings.ContainsAny(w, "./") {
			if _, err := os.Stat(filepath.Join(repo, w)); err == nil {
				s.entryWords = append(s.entryWords, w)
			}
		}
		base := filepath.Base(w)
		s.entryStems = append(s.entryStems, strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base))))
	}
	return s
}

// requires are the modules a go.mod requires.
func requires(gomod string) []string {
	var out []string
	block := false
	for _, line := range strings.Split(gomod, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case block && line == ")":
			block = false
		case block:
			if f := strings.Fields(line); len(f) > 0 {
				out = append(out, f[0])
			}
		case line == "require (":
			block = true
		case strings.HasPrefix(line, "require "):
			if f := strings.Fields(line); len(f) > 1 {
				out = append(out, f[1])
			}
		}
	}
	return out
}

// goFiles are the Go files of dir that build into the binary: no tests, no testdata or vendor.
func goFiles(dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && (d.Name() == "testdata" || d.Name() == "vendor" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// importNames are the names a file uses for the packages that start processes: path -> name
// ("." for a dot import). A file that does not parse is read with the default names.
func importNames(path, src string) map[string]string {
	names := map[string]string{}
	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.ImportsOnly)
	if err != nil {
		return names
	}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		names[p] = name
	}
	return names
}

func calls(name string, funcs string) string {
	if name == "." {
		return `(?:^|[^\w.])(?:` + funcs + `)\(`
	}
	return `\b` + regexp.QuoteMeta(name) + `\.(?:` + funcs + `)\b`
}

// The program of a spawn, when it is a string literal.
var literal = regexp.MustCompile("(?:Command|StartProcess|Exec|ForkExec|system|popen)\\(\\s*[\"`]([^\"`]*)[\"`]|CommandContext\\([^,]*,\\s*[\"`]([^\"`]*)[\"`]")

// scan gives failures and warnings for the Go sources and go.mod of dirs.
func (s *escapeScan) scan(dirs []string) (failures, warnings []string) {
	repoPath := s.repo
	for _, dir := range dirs {
		dirName := filepath.Base(dir)
		if gomod, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			for _, m := range requires(string(gomod)) {
				if isEmbeddedRuntime(m) {
					failures = append(failures, fmt.Sprintf("%s: requires `%s`, which runs an interpreter or another process: the lifted binary has to answer in Go", dirName, m))
				}
			}
		}
		for _, file := range goFiles(dir) {
			rel, _ := filepath.Rel(dir, file)
			rel = filepath.ToSlash(rel)
			data, _ := os.ReadFile(file)
			source := string(data)
			text := withoutComments(source)
			names := importNames(file, source)
			var patterns []string
			if n, ok := names["os/exec"]; ok && n != "_" {
				patterns = append(patterns, calls(n, "Command|CommandContext"))
			}
			if n, ok := names["os"]; ok && n != "_" {
				patterns = append(patterns, calls(n, "StartProcess"))
			}
			if n, ok := names["syscall"]; ok && n != "_" {
				patterns = append(patterns, calls(n, "Exec|ForkExec|StartProcess"))
			}
			if n, ok := names["golang.org/x/sys/unix"]; ok && n != "_" {
				patterns = append(patterns, calls(n, "Exec|ForkExec"))
			}
			if _, ok := names["C"]; ok {
				patterns = append(patterns, calls("C", `system|popen|exec\w*|posix_spawn\w*|fork`))
			}
			all := strings.Split(text, "\n")
			type spawn struct {
				line int
				text string
			}
			var spawns []spawn
			if len(patterns) > 0 {
				re := regexp.MustCompile(strings.Join(patterns, "|"))
				for n, line := range all {
					if re.MatchString(line) {
						// The call with the lines after it: gofmt puts a long argument on its own line.
						spawns = append(spawns, spawn{n + 1, strings.Join(all[n:min(len(all), n+3)], " ")})
					}
				}
			}
			if _, ok := names["os/exec"]; ok && len(spawns) == 0 && names["os/exec"] != "_" {
				spawns = append(spawns, spawn{1, `import "os/exec"`})
			}
			for _, sp := range spawns {
				at := fmt.Sprintf("%s/%s:%d", dirName, rel, sp.line)
				m := literal.FindStringSubmatch(sp.text)
				if m == nil {
					failures = append(failures, fmt.Sprintf("%s: spawns a process whose program is not a string literal (`%s`), so the lift cannot tell it is not the original", at, strings.TrimSpace(sp.text)))
					continue
				}
				program := m[1] + m[2]
				base := strings.ToLower(filepath.Base(program))
				base = strings.TrimSuffix(base, filepath.Ext(base))
				if slices.Contains(interpreters, base) || strings.HasPrefix(base, "python") || slices.Contains(s.entryStems, base) {
					failures = append(failures, fmt.Sprintf("%s: starts `%s`, the original's interpreter or program: a front door that shells out to the original is not Go", at, program))
				} else {
					warnings = append(warnings, fmt.Sprintf("%s: starts the process `%s`: the lifted binary needs it installed (the original hidden replay below ran it)", at, program))
				}
			}
			// The front door's fallback package, by the name this file imports it under.
			var fallback *regexp.Regexp
			fallbackName := ""
			for p, n := range names {
				if (p == "original" || strings.HasSuffix(p, "/original")) && n != "_" && n != "." {
					fallback, fallbackName = regexp.MustCompile(`\b`+regexp.QuoteMeta(n)+`\.`), n
				}
			}
			code := strings.Split(codeOnly(source), "\n")
			for n, line := range all {
				at := fmt.Sprintf("%s/%s:%d", dirName, rel, n+1)
				if fallback != nil && n < len(code) && fallback.MatchString(code[n]) {
					failures = append(failures, fmt.Sprintf("%s: still calls `%s.`: answer the case in Go", at, fallbackName))
				}
				if (repoPath != "" && strings.Contains(line, repoPath)) || strings.Contains(line, "GO_ANYTHING_REPO") {
					failures = append(failures, at+": builds a path into the repository the original lives in: the lifted binary must not read it")
				}
				for _, word := range s.entryWords {
					for _, q := range []string{`"`, "`"} {
						if strings.Contains(line, q+word+q) || strings.Contains(line, "/"+word+q) {
							failures = append(failures, fmt.Sprintf("%s: names the original's entry point `%s`", at, word))
							break
						}
					}
				}
			}
		}
	}
	return failures, warnings
}
