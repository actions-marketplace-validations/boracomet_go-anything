// Package newapp is `new` and `spec` (rust-anything's `spec.rs`): an app started in Go spec
// first. There is no original to record, so the user's approved examples in spec/cases are the
// ground truth: `new` makes the Go module and its spec, `spec approve` is the user's step, and
// `spec check` builds the app, runs every case against it and says whether it is done.
package newapp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/state"
)

// The spec's files, relative to the app's folder.
const (
	Cases    = app.SpecCasesDir
	Spec     = "spec/SPEC.md"
	Rules    = "spec/RULES.md"
	Approved = "spec/approved.json"
	// WorkDir holds what spec check builds and its history (rust-anything's `target/`).
	WorkDir = ".go-anything"
	history = WorkDir + "/spec-history.jsonl"
)

var caseFiles = []string{"toml", "stdin", "stdout", "stderr", "removed", "effects"}

func absolute(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	return abs, nil
}

func ensureNewApp(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return "", fmt.Errorf("no folder %s", dir)
	}
	if !app.IsNewApp(abs) {
		return "", fmt.Errorf("%s has no %s/%s: start the app with `%s new`", abs, Cases, app.ConfigFile, core.Name)
	}
	return abs, nil
}

// NewOutcome is what `new` made.
type NewOutcome struct {
	Dir   string   `json:"dir"`
	Name  string   `json:"name"`
	Files []string `json:"files"`
}

var nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

func checkName(name string) (string, error) {
	if !nameRe.MatchString(name) {
		return "", fmt.Errorf("`%s` is not a module name: use letters, digits, `-` and `_`, starting with a letter (pass --name)", name)
	}
	if slices.Contains([]string{"all", "cmd", "std", "tool", "work", "main", "test", "builtin"}, strings.ToLower(name)) {
		return "", fmt.Errorf("`%s` is a name the go command reserves (a package pattern or the standard library's): pick another (pass --name)", name)
	}
	return name, nil
}

// New starts an app in an empty or missing folder: a Go module whose main fails every case
// until the app is written, and spec/ with SPEC.md, RULES.md and an example case.
func New(dir, name string) (*NewOutcome, error) {
	if st, err := os.Stat(dir); err == nil {
		if !st.IsDir() {
			return nil, fmt.Errorf("%s is a file", dir)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", dir, err)
		}
		if len(entries) > 0 {
			return nil, fmt.Errorf("%s has files; `%s new` only starts an app in an empty or new folder", dir, core.Name)
		}
	}
	given := name != ""
	if !given {
		name = filepath.Base(filepath.Clean(dir))
	}
	raw := name
	name, err := checkName(name)
	if err != nil {
		if given {
			// The user passed --name: do not tell them to pass it (upstream #1612).
			msg := strings.TrimSuffix(err.Error(), " (pass --name)")
			return nil, errors.New(strings.Replace(msg, "`"+raw+"`", "`--name "+raw+"`", 1))
		}
		return nil, err
	}
	config, err := json.MarshalIndent(app.NewConfig(name), "", "  ")
	if err != nil {
		return nil, err
	}
	files := [][2]string{
		{"go.mod", fmt.Sprintf("module %s\n\ngo 1.25\n", name)},
		{"main.go", fmt.Sprintf("package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tfmt.Fprintln(os.Stderr, %q)\n\tos.Exit(1)\n}\n", name+": not written yet, see spec/SPEC.md")},
		{".gitignore", "/" + WorkDir + "/\n/" + name + "\n"},
		{Spec, specTemplate(name)},
		{Rules, "# Rules\n\nBehavior the app must keep, learned from corrections. Add one with `" + core.Name + " rules --add`.\n\n"},
		{Cases + "/" + app.ConfigFile, string(config) + "\n"},
		{Cases + "/hello.toml", fmt.Sprintf("bin.name = %q\nargs = [\"world\"]\nstatus.code = 0\nfs.sandbox = true\n", name)},
		{Cases + "/hello.stdout", "Hello, world!\n"},
	}
	out := &NewOutcome{Dir: dir, Name: name, Files: []string{}}
	for _, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(f[0]))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(f[1]), 0o644); err != nil {
			return nil, fmt.Errorf("writing %s: %w", path, err)
		}
		out.Files = append(out.Files, f[0])
	}
	return out, nil
}

func specTemplate(name string) string {
	return "# " + name + "\n\n" +
		"What " + name + " does, in a few sentences: who runs it, what goes in, what comes out.\n\n" +
		"## Inputs\n\nArguments, standard input and files it reads.\n\n" +
		"## Outputs\n\nWhat it prints, the files it writes and its exit codes.\n\n" +
		"## Errors\n\nWhat it does with bad input: the message, where it goes and the exit code.\n\n" +
		"## Out of scope\n\nWhat it does not do.\n\n" +
		"## Open questions\n\n" +
		"One line per question the spec does not answer yet, as `- [ ] the question`. Once the user " +
		"answers, write it as `- [x] the question: the answer`. `" + core.Name + " spec check` does not " +
		"call the app done while a question is open.\n"
}

type approval struct {
	Hash string `json:"hash"`
	At   string `json:"at"`
}

type approvals struct {
	Schema string              `json:"schema"`
	Cases  map[string]approval `json:"cases"`
}

func loadApprovals(dir string) (*approvals, error) {
	path := filepath.Join(dir, filepath.FromSlash(Approved))
	a := &approvals{Cases: map[string]approval{}}
	data, err := os.ReadFile(path)
	if err != nil {
		return a, nil
	}
	if err := json.Unmarshal(data, a); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if a.Cases == nil {
		a.Cases = map[string]approval{}
	}
	return a, nil
}

func filesIn(dir string, out *[]string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() {
			filesIn(p, out)
		} else {
			*out = append(*out, p)
		}
	}
}

// caseHash is what an approval is of: the settings and every file of the case, its `.in/` and
// `.out/` folders and the folder its `fs.base` names.
func caseHash(cases, name string) string {
	h := sha256.New()
	config, _ := os.ReadFile(filepath.Join(cases, app.ConfigFile))
	h.Write(config)
	var files []string
	for _, ext := range caseFiles {
		p := filepath.Join(cases, name+"."+ext)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			files = append(files, p)
		}
	}
	for _, side := range []string{"in", "out"} {
		filesIn(filepath.Join(cases, name+"."+side), &files)
	}
	if data, err := os.ReadFile(filepath.Join(cases, name+".toml")); err == nil {
		var doc map[string]any
		if toml.Unmarshal(data, &doc) == nil {
			if fs, ok := doc["fs"].(map[string]any); ok {
				if base, ok := fs["base"].(string); ok {
					var inputs []string
					filesIn(filepath.Join(cases, filepath.FromSlash(base)), &inputs)
					for _, f := range inputs {
						if !slices.Contains(files, f) {
							files = append(files, f)
						}
					}
				}
			}
		}
	}
	for _, f := range files {
		rel, err := filepath.Rel(cases, f)
		if err != nil {
			rel = f
		}
		h.Write([]byte{0})
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		data, _ := os.ReadFile(f)
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Shown is an approved case as the user saw it.
type Shown struct {
	Name   string   `json:"name"`
	Args   []string `json:"args"`
	Stdout *string  `json:"stdout,omitempty"`
}

// ApproveOutcome is what `spec approve` did.
type ApproveOutcome struct {
	Schema    string   `json:"schema"`
	File      string   `json:"file"`
	Approved  []Shown  `json:"approved"`
	Unchanged []string `json:"unchanged"`
	Forgotten []string `json:"forgotten"`
}

func pick(names, wanted []string) ([]string, error) {
	if len(wanted) == 0 {
		return names, nil
	}
	for _, w := range wanted {
		if !slices.Contains(names, w) {
			return nil, fmt.Errorf("no case named %s; the cases are: %s", w, strings.Join(names, ", "))
		}
	}
	return wanted, nil
}

// Approve is the user's step: it records the cases (all, or those named) as approved, by hash.
// It is not an MCP tool, so the approval stays with the user.
func Approve(dir string, cases []string) (*ApproveOutcome, error) {
	dir, err := ensureNewApp(dir)
	if err != nil {
		return nil, err
	}
	casesDir := filepath.Join(dir, filepath.FromSlash(Cases))
	previews, err := app.CasePreviews(casesDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, p := range previews {
		names = append(names, p.Name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no cases in %s to approve", Cases)
	}
	picked, err := pick(names, cases)
	if err != nil {
		return nil, err
	}
	a, err := loadApprovals(dir)
	if err != nil {
		return nil, err
	}
	a.Schema = state.Schema("spec-approved")
	out := &ApproveOutcome{Schema: state.Schema("spec-approve"), File: filepath.Join(dir, filepath.FromSlash(Approved)), Approved: []Shown{}, Unchanged: []string{}, Forgotten: []string{}}
	if len(cases) == 0 {
		for _, k := range sortedKeys(a.Cases) {
			if !slices.Contains(names, k) {
				delete(a.Cases, k)
				out.Forgotten = append(out.Forgotten, k)
			}
		}
	}
	at := state.Now()
	for _, p := range previews {
		if !slices.Contains(picked, p.Name) {
			continue
		}
		hash := caseHash(casesDir, p.Name)
		if prev, ok := a.Cases[p.Name]; ok && prev.Hash == hash {
			out.Unchanged = append(out.Unchanged, p.Name)
			continue
		}
		a.Cases[p.Name] = approval{Hash: hash, At: at}
		s := Shown{Name: p.Name, Args: p.Args}
		if p.Stdout != nil {
			text := strings.ToValidUTF8(string(p.Stdout), "�")
			s.Stdout = &text
		}
		out.Approved = append(out.Approved, s)
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(out.File, append(data, '\n'), 0o644); err != nil {
		return nil, fmt.Errorf("writing %s: %w", out.File, err)
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ApproveText is `spec approve`'s report.
func ApproveText(o *ApproveOutcome) string {
	var b strings.Builder
	for _, s := range o.Approved {
		fmt.Fprintf(&b, "Approved %s: %s\n", s.Name, strings.Join(s.Args, " "))
		if s.Stdout != nil {
			lines := strings.Split(strings.TrimSuffix(*s.Stdout, "\n"), "\n")
			for i, l := range lines {
				if i == 3 {
					break
				}
				fmt.Fprintf(&b, "    %s\n", l)
			}
		}
	}
	if len(o.Unchanged) > 0 {
		fmt.Fprintf(&b, "Already approved: %s\n", strings.Join(o.Unchanged, ", "))
	}
	if len(o.Forgotten) > 0 {
		fmt.Fprintf(&b, "No longer in the spec: %s\n", strings.Join(o.Forgotten, ", "))
	}
	fmt.Fprintf(&b, "Saved in %s\n", o.File)
	return b.String()
}
