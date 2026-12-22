// Package enabletest builds the fixtures the switching tests share: an original in a scratch
// repository, bridged with the language plugin, recorded by running it, ported by hand and built into a
// shared library the original's callers load. Nothing in it is a fake.
package enabletest

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"

	_ "github.com/boracomet/go-anything/internal/languages"
)

// The fixtures are real: an original in a scratch repository, bridged with the language plugin,
// recorded by running the original, ported by hand, and built into a shared library the
// original's callers load. Each language is built once per test run and copied for every test.
//
// The port is correct for `Match` and `Mutate` (and `Loud`), and answers differently from the
// original on purpose for `Side` (it says "go" where the original says "original") and for
// `Refuse` (it raises only below -5), so a test can tell which side answered and plant a
// mismatch without a fake.
//
// The Python integers outside int64 that `record` tries are refused by both sides.

const pyOriginal = `def rem(x: int) -> int:
    if not -(2**63) <= x < 2**63:
        raise OverflowError("x must fit in 64 bits")
    return x % 1000


def side() -> str:
    return "original"


def grow(items: list[int]) -> int:
    items.append(1)
    return len(items)


def loud(s: str) -> str:
    print("loud", s)
    return s


def refuse(x: int) -> int:
    if not -(2**63) <= x < 2**63:
        raise OverflowError("x must fit in 64 bits")
    if x < 0:
        raise ValueError("negative")
    return x
`

const pyPort = `package port

import (
	"errors"
	"strings"
)

func Rem(x int64) (int64, error) {
	return ((x % 1000) + 1000) % 1000, nil
}

// Side answers "go" where the original answers "original": a planted difference.
func Side() (string, error) {
	return "go", nil
}

func Grow(items *[]int64) (int64, error) {
	*items = append(*items, 1)
	return int64(len(*items)), nil
}

// Loud prints like the original, except for "x": a planted difference only a call shows.
func Loud(s string, stdout *strings.Builder) (string, error) {
	if s == "x" {
		stdout.WriteString("quiet\n")
		return s, nil
	}
	stdout.WriteString("loud " + s + "\n")
	return s, nil
}

// Refuse raises where the original does only below -5: a planted difference.
func Refuse(x int64) (int64, error) {
	if x < -5 {
		return 0, errors.New("ValueError: negative")
	}
	return x, nil
}
`

const tsOriginal = `export function double(x: number): number {
  return x * 2
}

export function side(): string {
  return "original"
}

export function bump(list: number[]): number {
  list.push(1)
  return list.length
}

export function loud(s: string): string {
  console.log("loud", s)
  return s
}

export function refuse(x: number): number {
  if (x < 0) {
    throw new RangeError("negative")
  }
  return x
}
`

const tsPort = `package port

import (
	"errors"
	"strings"
)

func Double(x float64) (float64, error) {
	return x * 2, nil
}

// Side answers "go" where the original answers "original": a planted difference.
func Side() (string, error) {
	return "go", nil
}

func Bump(list *[]float64) (float64, error) {
	*list = append(*list, 1)
	return float64(len(*list)), nil
}

// Loud prints like the original, except for "x": a planted difference only a call shows.
func Loud(s string, stdout *strings.Builder) (string, error) {
	if s == "x" {
		stdout.WriteString("quiet\n")
		return s, nil
	}
	stdout.WriteString("loud " + s + "\n")
	return s, nil
}

// Refuse throws where the original does only below -5: a planted difference.
func Refuse(x float64) (float64, error) {
	if x < -5 {
		return 0, errors.New("RangeError: negative")
	}
	return x, nil
}
`

// Unit is one scratch repository with a built port module.
type Unit struct {
	t      *testing.T
	Lang   core.Lang
	Repo   string // the original's repository
	Module string // the port module's folder
	File   string // the original's one source file
	// Match and Mutate are the functions the port gets right; Side and Refuse are the planted ones.
	Match, Mutate string
}

func (u *Unit) Read() string {
	u.t.Helper()
	data, err := os.ReadFile(u.File)
	if err != nil {
		u.t.Fatal(err)
	}
	return string(data)
}

func (u *Unit) Write(text string) {
	u.t.Helper()
	if err := os.WriteFile(u.File, []byte(text), 0o644); err != nil {
		u.t.Fatal(err)
	}
}

var (
	templates   = map[core.Lang]string{}
	templateErr = map[core.Lang]error{}
	templateMu  sync.Mutex
	templateDir string
)

func Need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	for _, tool := range tools {
		if tool != "node" {
			continue
		}
		out, err := exec.Command("node", "-p", "process.getBuiltinModule && process.features.typescript ? 'yes' : 'no'").Output()
		if err != nil || strings.TrimSpace(string(out)) != "yes" {
			t.Skip("this Node has no process.getBuiltinModule or no TypeScript type stripping, which the switched-on block and the TS callers need")
		}
	}
}

// Cleanup removes the shared templates; a package that uses New calls it from TestMain after its
// tests.
func Cleanup() {
	templateMu.Lock()
	defer templateMu.Unlock()
	if templateDir != "" {
		os.RemoveAll(templateDir)
	}
	// A test that runs after a Cleanup (another file of the package calls it too) builds its
	// templates again instead of reading ones that are gone.
	templateDir = ""
	clear(templates)
	clear(templateErr)
}

func template(t *testing.T, lang core.Lang) string {
	t.Helper()
	templateMu.Lock()
	defer templateMu.Unlock()
	if dir, ok := templates[lang]; ok {
		if err := templateErr[lang]; err != nil {
			t.Fatalf("building the %s fixture: %v", lang, err)
		}
		return dir
	}
	if templateDir == "" {
		dir, err := os.MkdirTemp("", "go-anything-enable-")
		if err != nil {
			t.Fatal(err)
		}
		templateDir = dir
	}
	dir := filepath.Join(templateDir, string(lang))
	templates[lang] = dir
	err := buildTemplate(dir, lang)
	templateErr[lang] = err
	if err != nil {
		t.Fatalf("building the %s fixture: %v", lang, err)
	}
	return dir
}

func buildTemplate(repo string, lang core.Lang) error {
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	file, original, port := "util.py", pyOriginal, pyPort
	if lang == core.LangTS {
		file, original, port = "util.ts", tsOriginal, tsPort
		if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte("{\"name\":\"fx\",\"version\":\"1.0.0\",\"private\":true,\"type\":\"module\"}\n"), 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(repo, file), []byte(original), 0o644); err != nil {
		return err
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: file, Lang: lang})
	if err != nil {
		return fmt.Errorf("bridge: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out.ModuleDir, core.PortFile), []byte(port), 0o644); err != nil {
		return err
	}
	ctx := context.Background()
	if _, err := harness.Record(ctx, out.ModuleDir, harness.RecordOptions{Cases: 30}); err != nil {
		return fmt.Errorf("record: %w", err)
	}
	if _, err := build.Build(ctx, out.ModuleDir); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	return nil
}

// New copies the built fixture of a language into a scratch repository of its own.
func New(t *testing.T, lang core.Lang) *Unit {
	t.Helper()
	tool := "python3"
	if lang == core.LangTS {
		tool = "node"
	}
	Need(t, tool, "go")
	src := template(t, lang)
	repo := filepath.Join(t.TempDir(), "repo")
	if err := copyTree(src, repo); err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	u := &Unit{t: t, Lang: lang, Repo: repo, Module: filepath.Join(repo, "go", "util-go")}
	if lang == core.LangTS {
		u.File, u.Match, u.Mutate = filepath.Join(repo, "util.ts"), "double", "bump"
	} else {
		u.File, u.Match, u.Mutate = filepath.Join(repo, "util.py"), "rem", "grow"
	}
	return u
}

// copyTree copies a folder; node_modules is linked, not copied.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir() && d.Name() == "node_modules":
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(path, target); err != nil {
				return err
			}
			return fs.SkipDir
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, info.Mode().Perm()); err != nil {
			return err
		}
		// Keep the times: the copied library must stay newer than the copied port, as it was
		// built after it.
		return os.Chtimes(target, info.ModTime(), info.ModTime())
	})
}

// exec runs a command in the repository and returns what it printed; it fails the test when the
// command fails.
func (u *Unit) Exec(env []string, name string, args ...string) string {
	u.t.Helper()
	out, err := u.Try(env, name, args...)
	if err != nil {
		u.t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return out
}

func (u *Unit) Try(env []string, name string, args ...string) (string, error) {
	u.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = u.Repo
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "NODE_NO_WARNINGS=1")
	var keep []string
	for _, kv := range cmd.Env {
		if !strings.HasPrefix(kv, core.EnvMode+"=") && !strings.HasPrefix(kv, core.EnvUnitPrefix) {
			keep = append(keep, kv)
		}
	}
	cmd.Env = append(keep, env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String() + stderr.String(), err
	}
	return strings.TrimSpace(stdout.String()), nil
}

// answers runs a caller that imports the original's module and prints which side each of its
// functions is bound to ("go" or "original", read from the function itself, not from what it
// returns) and what `side()` answers.
func (u *Unit) Answers(env ...string) string {
	u.t.Helper()
	if u.Lang == core.LangPython {
		return u.Exec(env, "python3", "-c", fmt.Sprintf(
			"import util; print(%s.__module__, util.side())", "util."+u.Match))
	}
	return u.Exec(env, "node", "--input-type=module", "-e", fmt.Sprintf(
		"const u = await import('./util.ts'); console.log(u.%s.toString().includes('call(') ? 'util_go' : 'util', u.side())", u.Match))
}

// The module a function reports when it is bound to the Go port, and when it is the original's.
const (
	GoSide   = "util_go"
	OrigSide = "util"
)
