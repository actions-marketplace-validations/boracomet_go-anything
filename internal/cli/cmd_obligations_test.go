package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const obligationsFixtures = "../../testdata/fixtures/obligations"

func TestObligationsPrintsTheLedgerForAPythonAndATSRepository(t *testing.T) {
	for _, c := range []struct {
		dir, lang, export, env string
		// command is what the CLI families say: the Python fixture reads `sys.argv` directly, which
		// leaves the family unknown with that site; the TS/JS detector finds no entry point in the
		// library fixture.
		command []string
	}{
		{"python", "Python", "export      complete", "PKG", []string{"command     unknown", "sys.argv is read directly"}},
		{"ts", "TypeScript/JavaScript", "export      complete", "KIT", []string{"command     none-found", "detectors: ts-surface"}},
	} {
		t.Run(c.dir, func(t *testing.T) {
			out, err := switchRun("obligations", filepath.Join(obligationsFixtures, c.dir))
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			for _, want := range append([]string{
				"Obligations of the original (" + c.lang + ", shape library)",
				c.export,
				"env         partial",
				"error-path  partial",
				"Not enumerated:",
				"environment variable name is not a string literal",
				"families are not fully enumerated",
			}, c.command...) {
				if !strings.Contains(out, want) {
					t.Errorf("the text lacks %q:\n%s", want, out)
				}
			}

			out, err = switchRun("obligations", filepath.Join(obligationsFixtures, c.dir), "--json")
			if err != nil {
				t.Fatal(err)
			}
			var ledger struct {
				Schema      string `json:"schema"`
				Language    string `json:"language"`
				Families    []struct{ Family, Completeness string }
				Obligations []struct{ ID, Family string }
			}
			if err := json.Unmarshal([]byte(out), &ledger); err != nil {
				t.Fatalf("--json does not parse: %v\n%s", err, out)
			}
			if ledger.Schema != "go-anything/obligations@1" || len(ledger.Families) != 6 || len(ledger.Obligations) == 0 {
				t.Errorf("%+v", ledger)
			}
			if ledger.Families[0].Family != "export" || ledger.Families[0].Completeness != "complete" {
				t.Errorf("%+v", ledger.Families[0])
			}
		})
	}
}

func TestObligationsLangPicksTheLanguageAndAnUnknownOneIsRefused(t *testing.T) {
	// A repository with both: --lang says which one is read.
	root := t.TempDir()
	for p, text := range map[string]string{
		"package.json": `{"name": "both"}`, "src/a.ts": "export const fromTs = 1\n",
		"pyproject.toml": "[project]\nname = \"both\"\n", "py/b.py": "def from_py():\n    pass\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := switchRun("obligations", root, "--lang", "python", "--json")
	if err != nil || !strings.Contains(out, "from_py") || strings.Contains(out, "fromTs") {
		t.Errorf("--lang python: %v\n%s", err, out)
	}
	out, err = switchRun("obligations", root, "--lang", "ts", "--json")
	if err != nil || !strings.Contains(out, "fromTs") || strings.Contains(out, "from_py") {
		t.Errorf("--lang ts: %v\n%s", err, out)
	}
	if _, err := switchRun("obligations", root, "--lang", "cobol"); err == nil || !strings.Contains(err.Error(), "invalid value \"cobol\" for '--lang <LANG>'") {
		t.Errorf("an unknown language: %v", err)
	}
}

func TestObligationsWritesTheFileAndRefusesWriteWithJSON(t *testing.T) {
	root := t.TempDir()
	copyObligationsFixture(t, filepath.Join(obligationsFixtures, "ts"), root)
	out, err := switchRun("obligations", root, "--write")
	if err != nil || !strings.Contains(out, "Wrote ") || !strings.HasSuffix(strings.TrimSpace(out), filepath.Join("go", "OBLIGATIONS.json")) {
		t.Fatalf("--write: %v\n%s", err, out)
	}
	written, err := os.ReadFile(filepath.Join(root, "go", "OBLIGATIONS.json"))
	if err != nil {
		t.Fatal(err)
	}
	// What was written is what --json prints, byte for byte (the file is not a source file of the
	// original: the registry does not read its own output).
	printed, err := switchRun("obligations", root, "--json")
	if err != nil || printed != string(written) {
		t.Errorf("--write and --json differ (%v):\n%s\n%s", err, written, printed)
	}
	if strings.Contains(string(written), root) {
		t.Error("an absolute path in the written ledger")
	}
	if _, err := switchRun("obligations", root, "--write", "--json"); err == nil || !strings.Contains(err.Error(), "--json and --write cannot be used together") {
		t.Errorf("--write with --json: %v", err)
	}
}

func TestObligationsOnAMissingFolderIsAnError(t *testing.T) {
	_, err := switchRun("obligations", filepath.Join(t.TempDir(), "nothing"))
	if err == nil || !strings.Contains(err.Error(), "no folder") {
		t.Errorf("%v", err)
	}
}

func TestObligationsTwoRunsPrintTheSameBytes(t *testing.T) {
	a, _ := switchRun("obligations", filepath.Join(obligationsFixtures, "python"))
	b, _ := switchRun("obligations", filepath.Join(obligationsFixtures, "python"))
	if a != b || a == "" {
		t.Error("the text differs between two runs")
	}
}

func copyObligationsFixture(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
