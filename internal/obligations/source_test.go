package obligations

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The behaviour of rust-anything's `rust/obligations-source.toml` (its PR #1504), as
// go/obligations-source.toml: a Python CLI with no extension in an ignored `reference/` folder of
// a Go module.

const sourceScript = `#!/usr/bin/env python3
import cmd
import os

def htmlescape(s):
    return s.replace('&', '&amp;')

class Shell(cmd.Cmd):
    def do_status(self, arg):
        if os.environ.get('SRC_DEBUG'):
            print('debug')

    def do_commit(self, arg):
        raise ValueError('nothing to commit')

if __name__ == '__main__':
    Shell().cmdloop()
`

const sourceEntry = "lang = \"python\"\nentry = [\"reference/src/src\"]\n"

func sourceRepo(t *testing.T, source string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":            "module example.com/srrc\n\ngo 1.25\n",
		"main.go":           "package main\n\nfunc main() {}\n",
		".gitignore":        "reference/\n",
		"reference/src/src": sourceScript,
	}
	if source != "" {
		files[SourceFile] = source
	}
	for rel, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func idsOf(l *Ledger, f Family) []string {
	out := []string{}
	for _, o := range l.Of(f) {
		out = append(out, o.ID)
	}
	sort.Strings(out)
	return out
}

func TestAMissingSourceFileSaysNothing(t *testing.T) {
	src, err := ReadSource(t.TempDir())
	if err != nil || !reflect.DeepEqual(src, &Source{}) {
		t.Fatalf("%+v %v", src, err)
	}
}

func TestTheSourceFileGivesTheLanguageTheEntriesAndTheDeclaredSurface(t *testing.T) {
	dir := sourceRepo(t, sourceEntry+"commands = [\"status\", \"commit\"]\nflags = [\"--verbose\", \"commit --message\"]\n")
	src, err := ReadSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := &Source{Lang: core.LangPython, Entries: []string{"reference/src/src"}, Commands: []string{"status", "commit"},
		Flags: []DeclaredFlag{{Name: "--verbose"}, {Command: "commit", Name: "--message"}}}
	if !reflect.DeepEqual(src, want) {
		t.Errorf("%+v", src)
	}
}

func TestEveryFaultOfTheSourceFileIsReportedAtOnce(t *testing.T) {
	dir := sourceRepo(t, "lang = \"cobol\"\nentry = [\"missing\", \"../outside\", \"reference/src/src\", \"reference/src/src\"]\n"+
		"commands = [\"-x\"]\nflags = [\"verbose\"]\nextra = 1\n")
	_, err := ReadSource(dir)
	if err == nil {
		t.Fatal("no error")
	}
	for _, needle := range []string{"`lang = \"cobol\"` is not a language", "entry `missing` does not exist",
		"entry `../outside` must be a path from the root", "entry `reference/src/src` is listed twice",
		"command `-x` must be one word", "flag `verbose` must be", "unknown key `extra`"} {
		if !strings.Contains(err.Error(), needle) {
			t.Errorf("%s missing from %v", needle, err)
		}
	}
}

func TestAnIgnoredExtensionlessEntryIsReadAsThePythonCLIItIs(t *testing.T) {
	l, err := Build(sourceRepo(t, sourceEntry), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Language != core.LangPython || l.Shape != "cli" {
		t.Errorf("%s %s", l.Language, l.Shape)
	}
	if got := idsOf(l, Env); !reflect.DeepEqual(got, []string{"env:SRC_DEBUG"}) {
		t.Errorf("env %v", got)
	}
	if got := idsOf(l, ErrorPath); !reflect.DeepEqual(got, []string{"error:reference/src/src#Shell.do_commit:raise ValueError('nothing to commit')"}) {
		t.Errorf("errors %v", got)
	}
	if got := idsOf(l, Export); len(got) != 0 {
		t.Errorf("an executable's functions are not exports: %v", got)
	}
}

func TestAnEntryWhoseCommandsNoDetectorSeesSaysSoInsteadOfCallingItALibrary(t *testing.T) {
	l, err := Build(sourceRepo(t, sourceEntry), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []Family{Command, Flag} {
		if c := l.Family(f).Completeness; c != Unknown {
			t.Errorf("%s: %s", f, c)
		}
		var site *Unresolved
		for i := range l.Unresolved {
			if l.Unresolved[i].Family == f {
				site = &l.Unresolved[i]
				break
			}
		}
		if site == nil || site.Site != "reference/src/src:1" || !strings.Contains(site.Reason, "was detected in this entry point") || !strings.Contains(site.Reason, SourceFile) {
			t.Errorf("%s: %+v", f, site)
		}
	}
}

func TestDeclaredCommandsAndFlagsBecomeObligationsAndCloseTheSite(t *testing.T) {
	l, err := Build(sourceRepo(t, sourceEntry+"commands = [\"status\", \"commit\"]\nflags = [\"--verbose\", \"commit --message\"]\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := idsOf(l, Command); !reflect.DeepEqual(got, []string{"command:reference/src/src#commit", "command:reference/src/src#status"}) {
		t.Errorf("commands %v", got)
	}
	if got := idsOf(l, Flag); !reflect.DeepEqual(got, []string{"flag:reference/src/src#--verbose", "flag:reference/src/src#commit/--message"}) {
		t.Errorf("flags %v", got)
	}
	for _, u := range l.Unresolved {
		if u.Family == Command || u.Family == Flag {
			t.Errorf("site left: %+v", u)
		}
	}
	r := l.Family(Command)
	if r.Completeness != Enumerated || !contains(r.Detectors, SourceFile) {
		t.Errorf("%+v", r)
	}
}

func TestAFaultySourceFileIsAnErrorNotAnEmptyLedger(t *testing.T) {
	_, err := Build(sourceRepo(t, "lang = \"python\"\nentry = [\"reference/missing\"]\n"), Options{})
	if err == nil || !strings.Contains(err.Error(), "entry `reference/missing` does not exist") {
		t.Fatalf("%v", err)
	}
}

func TestAShebangScriptWithoutASourceFileIsPythonNotATSLibrary(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "greet"), []byte("#!/usr/bin/env python3\nimport sys\n\ndef greet(name):\n    return 'hi ' + name\n\nif __name__ == '__main__':\n    print(greet(sys.argv[1]))\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := Build(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Language != core.LangPython || l.Shape != "cli" {
		t.Errorf("%s %s", l.Language, l.Shape)
	}
}
