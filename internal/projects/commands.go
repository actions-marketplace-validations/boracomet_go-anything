package projects

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
)

const maxCommands = 10

// Suggestion is a command of the project that looks like a workload, and the file it comes from.
type Suggestion struct {
	Command []string `json:"command"`
	From    string   `json:"from"`
}

// ranked is a suggestion with its kind: benchmarks first, then tests, then what starts the app.
type ranked struct {
	rank int
	Suggestion
}

var purposes = [][]string{
	{"bench", "benches", "benchmark", "benchmarks"},
	{"test", "tests"},
	{"start"},
}

// A script whose name says that it changes something outside the project is never suggested:
// parts of a word, then whole words.
var (
	riskyParts = []string{"deploy", "publish", "releas", "migrat", "destroy", "rollback", "upload", "uninstall", "terraform", "provision"}
	riskyWords = []string{"push", "drop", "prod", "production", "reset", "clean", "delete", "remove", "wipe", "seed", "ship", "install", "truncate"}
	// riskyInText are the whole words that count in what a script runs, where `clean` or `install`
	// are ordinary.
	riskyInText = []string{"push", "drop", "truncate", "dropdb"}
)

// nameWords splits a name at punctuation and at camelCase humps, in lower case.
func nameWords(name string) []string {
	words := []string{""}
	lower := false
	for _, c := range name {
		if !unicode.IsLetter(c) && !unicode.IsNumber(c) {
			words, lower = append(words, ""), false
			continue
		}
		if unicode.IsUpper(c) && lower {
			words = append(words, "")
		}
		lower = unicode.IsLower(c) || c >= '0' && c <= '9'
		words[len(words)-1] += strings.ToLower(string(c))
	}
	out := words[:0]
	for _, w := range words {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

func risky(words, whole []string) bool {
	for _, w := range words {
		for _, r := range whole {
			if w == r {
				return true
			}
		}
		for _, part := range riskyParts {
			if strings.Contains(w, part) {
				return true
			}
		}
	}
	return false
}

func riskyName(name string) bool { return risky(nameWords(name), riskyWords) }

func riskyText(text string) bool {
	for _, word := range strings.Fields(text) {
		if !strings.HasPrefix(word, "-") && risky(nameWords(word), riskyInText) {
			return true
		}
	}
	return false
}

// purpose is the rank of what a name says a script is for, -1 when it says nothing.
func purpose(name string) int {
	words := nameWords(name)
	for rank, kind := range purposes {
		for _, w := range words {
			for _, k := range kind {
				if w == k {
					return rank
				}
			}
		}
	}
	return -1
}

// regularText reads a file of the project that is a regular file itself, not a link to one.
func regularText(file string) string {
	if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	data, _ := os.ReadFile(file)
	return string(data)
}

func exists(file string) bool {
	info, err := os.Stat(file)
	return err == nil && info.Mode().IsRegular()
}

func packageScripts(root string) []ranked {
	var manifest struct {
		Scripts map[string]any `json:"scripts"`
	}
	text := strings.TrimPrefix(regularText(filepath.Join(root, "package.json")), "\ufeff")
	if json.Unmarshal([]byte(text), &manifest) != nil {
		return nil
	}
	runner := "npm"
	for _, lock := range [][2]string{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"}} {
		if exists(filepath.Join(root, lock[0])) {
			runner = lock[1]
			break
		}
	}
	names := make([]string, 0, len(manifest.Scripts))
	for name := range manifest.Scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []ranked
	for _, name := range names {
		text, isText := manifest.Scripts[name].(string)
		rank := purpose(name)
		if rank < 0 || !isText || strings.HasPrefix(name, "-") || riskyName(name) ||
			strings.Contains(text, "no test specified") || isHook(name, manifest.Scripts) {
			continue
		}
		// npm runs the hooks of a script with it.
		harmless := true
		for _, script := range []string{name, "pre" + name, "post" + name} {
			body, _ := manifest.Scripts[script].(string)
			harmless = harmless && !riskyText(body)
		}
		if harmless {
			out = append(out, ranked{rank, Suggestion{[]string{runner, "run", name}, "package.json"}})
		}
	}
	return out
}

// isHook is whether the script runs before or after another one of the same package.
func isHook(name string, scripts map[string]any) bool {
	for _, when := range []string{"pre", "post"} {
		if rest, ok := strings.CutPrefix(name, when); ok && scripts[rest] != nil {
			return true
		}
	}
	return false
}

// programs run a benchmark file by its extension.
var programs = map[core.Lang]map[string]string{
	core.LangPython: {".py": "python3"},
	core.LangRuby:   {".rb": "ruby"},
	core.LangTS:     {".js": "node", ".mjs": "node", ".cjs": "node"},
}

func sourceCommands(root string, lang core.Lang, files []string) []ranked {
	var out []ranked
	for _, file := range files {
		dir, name := path.Split(file)
		program, ok := programs[lang][path.Ext(name)]
		if !ok || strings.HasPrefix(file, "-") || riskyName(file) {
			continue
		}
		stem := strings.TrimSuffix(name, path.Ext(name))
		here := dir == "" || purpose(dir) == 0
		if here && !strings.Contains(stem, "test") && purpose(stem) == 0 {
			out = append(out, ranked{0, Suggestion{[]string{program, file}, file}})
		}
	}
	if lang != core.LangPython {
		return out
	}
	for _, config := range []string{"pyproject.toml", "pytest.ini", "setup.cfg", "tox.ini"} {
		text := regularText(filepath.Join(root, config))
		if strings.Contains(text, "[tool.pytest") || strings.Contains(text, "[pytest]") || strings.Contains(text, "[tool:pytest]") {
			return append(out, ranked{1, Suggestion{[]string{"python3", "-m", "pytest"}, config}})
		}
	}
	return out
}

// suggestions are the commands found in the project's files that look like a workload and do not
// look like they change something outside it, benchmarks first.
func suggestions(root string, lang core.Lang, files []string) []Suggestion {
	var found []ranked
	if lang == core.LangTS {
		found = packageScripts(root)
	}
	found = append(found, sourceCommands(root, lang, files)...)
	sort.SliceStable(found, func(i, j int) bool { return found[i].rank < found[j].rank })
	out := []Suggestion{}
	for i, s := range found {
		if i == maxCommands {
			break
		}
		out = append(out, s.Suggestion)
	}
	return out
}
