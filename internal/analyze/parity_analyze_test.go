package analyze

// The Go counterparts of the `#[cfg(test)]` tests of rust-anything's src/analyze.rs and
// src/whole_app.rs that reach unexported functions. Each test is named after the one it ports.

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

func parityFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, text := range files {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func analyzerFor(t *testing.T, l core.Lang) lang.Analyzer {
	t.Helper()
	for _, a := range analyzers() {
		if a.Lang() == l {
			return a
		}
	}
	t.Fatalf("no %s analyzer registered", l)
	return nil
}

// Only components inside `root` count: a project under a folder called `docs` is found by
// `--lang python`, so it has to be counted.
func TestParityARootBelowASkippedNameIsStillCounted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	parityFiles(t, dir, map[string]string{"a.py": "x = 1\n"})
	got := otherLanguageSources(dir, analyzerFor(t, core.LangTS))
	if want := []otherCount{{"Python", 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the root's own name does not count: %v", got)
	}
}

// Python discovery skips `venv`, so counting `venv/lib/a.py` would tell a reader to pick
// Python, which then finds no source files at all.
func TestParityAVirtualEnvironmentIsNotCountedAsPythonSources(t *testing.T) {
	dir := t.TempDir()
	parityFiles(t, dir, map[string]string{"venv/lib/a.py": "x = 1\n"})
	if got := otherLanguageSources(dir, analyzerFor(t, core.LangTS)); len(got) != 0 {
		t.Errorf("a virtual environment is not a source folder: %v", got)
	}
}

// The walk yields directories as well as files, so `src/example.py/` used to count as a file.
func TestParityADirectoryNamedLikeASourceFileIsNotCounted(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "example.py"), 0o755); err != nil {
		t.Fatal(err)
	}
	parityFiles(t, dir, map[string]string{"real.py": "def f():\n    return 1\n"})
	got := otherLanguageSources(dir, analyzerFor(t, core.LangTS))
	if want := []otherCount{{"Python", 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the directory is not a file: %v", got)
	}
}

// A Python project that carries a `package.json` for its tooling was analysed as TS/JS and
// answered "No unit to port was found" with no reason at all.
func TestParityAFolderOfAnotherLanguageSaysSo(t *testing.T) {
	dir := t.TempDir()
	parityFiles(t, dir, map[string]string{
		"package.json": `{"name":"m","type":"module"}`,
		"src/a.ts":     "export const f = (n: number) => n + 1\n",
		"src/b.py":     "def g(n):\n    return n + 1\n",
	})
	got := otherLanguageSources(dir, analyzerFor(t, core.LangTS))
	if want := []otherCount{{"Python", 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the .py file is counted, the .ts one is not: %v", got)
	}
}

// whole_app.rs `a_composer_bin_may_be_a_string_or_an_array`.
func TestParityAComposerBinMayBeAStringOrAnArray(t *testing.T) {
	entries := func(bin string) [][3]string {
		dir := t.TempDir()
		parityFiles(t, dir, map[string]string{"composer.json": `{"name":"acme/demo","bin":` + bin + `}`})
		var out [][3]string
		for _, e := range manifestEntries(dir, core.LangPHP) {
			name := ""
			if e.Name != nil {
				name = *e.Name
			}
			out = append(out, [3]string{e.Kind, e.Path, name})
		}
		return out
	}
	one := entries(`"bin/demo"`)
	if want := [][3]string{{"cli", "bin/demo", "demo"}}; !reflect.DeepEqual(one, want) {
		t.Errorf("a string: %v", one)
	}
	if got := entries(`["bin/demo"]`); !reflect.DeepEqual(got, one) {
		t.Errorf("an array of one: %v", got)
	}
	if got := entries(`["./bin/a","bin/b"]`); len(got) != 2 || got[0][1] != "bin/a" {
		t.Errorf("an array of two: %v", got)
	}
	if got := entries("null"); len(got) != 0 {
		t.Errorf("null: %v", got)
	}
}

// whole_app.rs `a_csproj_output_type_is_read_without_case_and_without_comments`. The C# plugin
// is not here yet; the entry points are read from the project file alone.
func TestParityACsprojOutputTypeIsReadWithoutCaseAndWithoutComments(t *testing.T) {
	kinds := func(project string) []string {
		dir := t.TempDir()
		parityFiles(t, dir, map[string]string{"Tool/Tool.csproj": project})
		var out []string
		for _, e := range manifestEntries(dir, core.LangCSharp) {
			out = append(out, e.Kind)
		}
		return out
	}
	project := func(body string) string {
		return `<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup>` + body + `</PropertyGroup></Project>`
	}
	for _, body := range []string{"<OutputType>Exe</OutputType>", "<OutputType>exe</OutputType>", "<OutputType> EXE </OutputType>"} {
		if got := kinds(project(body)); !reflect.DeepEqual(got, []string{"cli"}) {
			t.Errorf("%s: %v", body, got)
		}
	}
	// Only in a comment: a library.
	for _, p := range []string{
		project("<!-- <OutputType>Exe</OutputType> -->"),
		project("<OutputType>Library</OutputType>"),
		// The web SDK named only in a comment is not a server either.
		`<Project Sdk="Microsoft.NET.Sdk"><!-- Microsoft.NET.Sdk.Web --></Project>`,
	} {
		if got := kinds(p); len(got) != 0 {
			t.Errorf("%s: %v", p, got)
		}
	}
	if got := kinds(`<Project Sdk="Microsoft.NET.Sdk.Web"></Project>`); !reflect.DeepEqual(got, []string{"server"}) {
		t.Errorf("web SDK: %v", got)
	}
}

// whole_app.rs `manifests_declare_dependencies_in_every_language`, the TS/JS and Python cases
// (Ruby: internal/cli TestParityManifestsDeclareDependenciesInRuby; Go, Java and Kotlin have no
// plugin here).
func TestParityManifestsDeclareDependenciesInEveryLanguage(t *testing.T) {
	for _, c := range []struct {
		lang  core.Lang
		files map[string]string
		want  []string
	}{
		{core.LangTS, map[string]string{"package.json": `{"dependencies":{"express":"^4"},"devDependencies":{"vitest":"1"}}`}, []string{"express"}},
		{core.LangPython, map[string]string{
			"pyproject.toml":   "[project]\nname = \"x\"\ndependencies = [\"Requests>=2\", \"PyYAML\"]\n",
			"requirements.txt": "# pinned\nclick==8.1\n-r other.txt\n",
		}, []string{"click", "pyyaml", "requests"}},
	} {
		dir := t.TempDir()
		parityFiles(t, dir, c.files)
		ws, err := analyzerFor(t, c.lang).Discover(dir)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for d := range declared(ws) {
			got = append(got, d)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.lang, got, c.want)
		}
	}
}

// 5.2.0 (#1206, #1229): `analyze --lang` for a language the folder lacks says so once and ends with
// the fix, with the `--lang` value of the language it found; the mixed-folder warning, whose advice
// was to pass `--lang`, is not repeated.
func TestParity62PostAWrongLangEndsWithTheFix(t *testing.T) {
	dir := t.TempDir()
	parityFiles(t, dir, map[string]string{"a.py": "def f(x):\n    return x\n"})
	_, err := Run(dir, Options{Lang: core.LangTS})
	if err == nil {
		t.Fatal("no error")
	}
	msg := err.Error()
	if !strings.HasSuffix(msg, "Drop --lang, or pass --lang python") || strings.Count(msg, "--lang") != 2 {
		t.Errorf("%q", msg)
	}
}
