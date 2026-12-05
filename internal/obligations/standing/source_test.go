package standing

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// `obligations --check` and `app lift` read the language go/obligations-source.toml gives, as the
// ledger does.
func TestTheCheckReadsTheLanguageOfTheSourceFile(t *testing.T) {
	dir := t.TempDir()
	for rel, text := range map[string]string{
		"go.mod":               "module example.com/srrc\n\ngo 1.25\n",
		"main.go":              "package main\n\nfunc main() {}\n",
		".gitignore":           "reference/\n",
		"reference/src/src":    "#!/usr/bin/env python3\nimport sys\nprint(sys.argv)\n",
		obligations.SourceFile: "lang = \"python\"\nentry = [\"reference/src/src\"]\n",
	} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Language != core.LangPython {
		t.Errorf("%s", s.Language)
	}
}
