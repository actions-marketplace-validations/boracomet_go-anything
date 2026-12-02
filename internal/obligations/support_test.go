package obligations_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	_ "github.com/boracomet/go-anything/internal/obligations/python"
	_ "github.com/boracomet/go-anything/internal/obligations/ts"
)

const fixtures = "../../testdata/fixtures/obligations"

// repo writes a repository of files (path to text) in a fresh temporary folder.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, text := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// tsRepo is a TS/JS repository: a manifest and the files.
func tsRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	all := map[string]string{"package.json": `{"name": "app", "version": "1.0.0"}`}
	for k, v := range files {
		all[k] = v
	}
	return repo(t, all)
}

// pyRepo is a Python repository: a manifest and the files.
func pyRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	all := map[string]string{"pyproject.toml": "[project]\nname = \"app\"\nversion = \"0.1.0\"\n"}
	for k, v := range files {
		all[k] = v
	}
	return repo(t, all)
}

func build(t *testing.T, root string, l core.Lang) *obligations.Ledger {
	t.Helper()
	led, err := obligations.Build(root, obligations.Options{Lang: l})
	if err != nil {
		t.Fatal(err)
	}
	return led
}

// ids are the ids of a family, in ledger order.
func ids(l *obligations.Ledger, f obligations.Family) []string {
	var out []string
	for _, o := range l.Of(f) {
		out = append(out, o.ID)
	}
	return out
}

// names are the names of the exports, by file: `file#name`.
func exportIDs(l *obligations.Ledger) []string {
	var out []string
	for _, id := range ids(l, obligations.Export) {
		out = append(out, strings.TrimPrefix(id, "export:"))
	}
	return out
}

func family(l *obligations.Ledger, f obligations.Family) obligations.FamilyReport { return l.Family(f) }

// sitesOf lists the unenumerated sites of a family as `site reason`.
func sitesOf(l *obligations.Ledger, f obligations.Family) []string {
	var out []string
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, u.Site+" "+u.Reason)
		}
	}
	return out
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func anyContains(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// allOpen: every family has a site or no detector: none is called complete, enumerated or
// none-found on a repository the registry could not read.
func allOpen(t *testing.T, l *obligations.Ledger, why string) {
	t.Helper()
	for _, f := range obligations.Families {
		if !family(l, f).Completeness.IsOpen() {
			t.Errorf("%s: %s is %s, not open", why, f, family(l, f).Completeness)
		}
	}
}

// fake is a detector of the test: it declares what it is told for every file of its language.
type fake struct {
	name     string
	lang     core.Lang
	families []obligations.Family
	detect   func(f *obligations.File) obligations.Surface
}

func (d *fake) Name() string                                   { return d.name }
func (d *fake) Lang() core.Lang                                { return d.lang }
func (d *fake) Families() []obligations.Family                 { return d.families }
func (d *fake) Detect(f *obligations.File) obligations.Surface { return d.detect(f) }

// withDetector registers a stand-in for the length of the test.
func withDetector(t *testing.T, d *fake) {
	t.Helper()
	obligations.RegisterDetector(d)
	t.Cleanup(func() { obligations.UnregisterDetector(d.lang, d.name) })
}

// withoutDetectors removes every detector of a language for the length of the test and puts them
// back.
func withoutDetectors(t *testing.T, l core.Lang) {
	t.Helper()
	saved := obligations.DetectorsFor(l)
	for _, d := range saved {
		obligations.UnregisterDetector(l, d.Name())
	}
	t.Cleanup(func() {
		for _, d := range saved {
			obligations.RegisterDetector(d)
		}
	})
}

func symlink(target, link string) error { return os.Symlink(target, link) }
