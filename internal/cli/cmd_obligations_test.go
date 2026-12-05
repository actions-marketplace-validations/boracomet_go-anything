package cli

import (
	"encoding/json"
	"errors"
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

// obligationsRepo is a copy of the TS fixture, to decide things in.
func obligationsRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	copyTree(t, filepath.Join(obligationsFixtures, "ts"), repo)
	return repo
}

func TestObligationsCheckBlocksUntilAPersonDecidesAndThenAttestationsGoStale(t *testing.T) {
	repo := obligationsRepo(t)
	out, err := switchRun("obligations", repo, "--check")
	var v verdict
	if !errors.As(err, &v) || !strings.Contains(out, "block `app lift`") || !strings.Contains(out, "Obligations with no recorded case") ||
		!strings.Contains(out, "Families nobody has attested") {
		t.Fatalf("check on an undecided repository: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"--write"}, {"--evidence"}} {
		if _, err := switchRun(append([]string{"obligations", repo, "--check"}, args...)...); err == nil || !strings.Contains(err.Error(), "--check cannot be used with") {
			t.Errorf("--check with %v: %v", args, err)
		}
	}
	// `--lang` that go/obligations-source.toml does not give points there: `app lift` reads it.
	if _, err := switchRun("obligations", repo, "--check", "--lang", "ts"); err == nil ||
		!strings.Contains(err.Error(), "go/obligations-source.toml") || !strings.Contains(err.Error(), `lang = "ts"`) {
		t.Errorf("--check --lang without the source file: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go", "obligations-source.toml"), []byte("lang = \"ts\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := switchRun("obligations", repo, "--check", "--lang", "ts"); err != nil && !strings.Contains(out, "block `app lift`") {
		t.Errorf("--check --lang that matches the source file: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(repo, "go", "obligations-source.toml")); err != nil {
		t.Fatal(err)
	}

	var standing struct {
		Schema   string
		Blocking struct {
			Uncovered []struct{ ID string }
			Families  []struct{ Family string }
		}
	}
	out, _ = switchRun("obligations", repo, "--check", "--json")
	if err := json.Unmarshal([]byte(out), &standing); err != nil || standing.Schema != "go-anything/standing@1" ||
		len(standing.Blocking.Uncovered) == 0 || len(standing.Blocking.Families) == 0 {
		t.Fatalf("%v\n%s", err, out)
	}

	// A reason is required, a pattern is expanded now, and an id that does not block is refused.
	if _, err := switchRun("obligations", "waive", "export:*", "--repo", repo); err == nil {
		t.Error("waive without a reason")
	}
	if _, err := switchRun("obligations", "waive", "export:nothing#here", "--reason", "x", "--repo", repo); err == nil {
		t.Error("waive of an id that blocks nothing")
	}
	out, err = switchRun("obligations", "waive", "export:*", "--reason", "no case needed for these", "--repo", repo)
	if err != nil || !strings.Contains(out, "Waived ") || !strings.Contains(out, "go/DECISIONS.md") {
		t.Fatalf("waive: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "obligations-decisions.toml")); err != nil {
		t.Fatal(err)
	}
	// Every other family: a person signs for what the ledger cannot see.
	for _, f := range standing.Blocking.Families {
		if _, err := switchRun("obligations", "attest", f.Family, "--reason", "read by hand", "--repo", repo); err != nil {
			t.Fatalf("attest %s: %v", f.Family, err)
		}
	}
	if _, err := switchRun("obligations", "attest", "export", "--reason", "x", "--repo", repo); err == nil {
		t.Error("attest of a complete family")
	}
	out, err = switchRun("obligations", repo, "--check")
	if err != nil && !errors.As(err, &v) {
		t.Fatalf("check after the decisions: %v\n%s", err, out)
	}

	// Changing what the ledger lists makes the attestation stale: the family blocks again.
	if err := os.WriteFile(filepath.Join(repo, "src", "extra_env.ts"), []byte("export const home = process.env.EXTRA_HOME_VARIABLE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = switchRun("obligations", repo, "--check")
	if !errors.As(err, &v) || !strings.Contains(out, "so the attestation no longer holds") {
		t.Fatalf("a stale attestation: %v\n%s", err, out)
	}
}

func TestObligationsEvidenceAndFallbacksOnTheCommandLine(t *testing.T) {
	repo := obligationsRepo(t)
	out, err := switchRun("obligations", repo, "--evidence", "--json")
	if err != nil || !strings.Contains(out, `"schema": "go-anything/evidence@1"`) {
		t.Fatalf("evidence --json: %v\n%s", err, out)
	}
	out, err = switchRun("obligations", repo, "--evidence", "--write")
	if err != nil || !strings.Contains(out, "go/OBLIGATIONS.evidence.json") {
		t.Fatalf("evidence --write: %v\n%s", err, out)
	}
	for _, f := range []string{"go/OBLIGATIONS.json", "go/OBLIGATIONS.evidence.json"} {
		if _, err := os.Stat(filepath.Join(repo, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}

	// The front door does not exist yet: its state file is made by hand, as is a journal.
	if err := os.MkdirAll(filepath.Join(repo, "go", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go", "app", "go-anything.json"), []byte(`{"schema":"t","name":"t","commands":[],"kind":"cli"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "journal.jsonl")
	if err := os.WriteFile(journal, []byte("{\"v\":1,\"kind\":\"cli\",\"args\":[\"build\",\"--out\",\"d\"],\"status\":0}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = switchRun("obligations", "fallbacks", journal, "--repo", repo, "--json")
	if err != nil || !strings.Contains(out, `"schema": "go-anything/fallbacks@1"`) {
		t.Fatalf("fallbacks: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "obligations-fallbacks.jsonl")); err == nil {
		t.Fatal("fallbacks wrote without --write")
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if out, err = switchRun("obligations", "fallbacks", journal, "--repo", repo, "--write", "--inputs", inputs); err != nil {
		t.Fatalf("fallbacks --write: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "obligations-fallbacks.jsonl")); err != nil {
		t.Fatal("--write stored nothing: ", err)
	}
	if _, err := os.Stat(inputs); err != nil {
		t.Fatal("--inputs wrote nothing: ", err)
	}
	// A stored entry nothing explains blocks the lift.
	out, err = switchRun("obligations", repo, "--check")
	if !strings.Contains(out, "Fallbacks to the original that nothing explains") {
		t.Fatalf("a stored fallback does not block: %v\n%s", err, out)
	}
	if _, err := switchRun("obligations", "fallbacks", filepath.Join(t.TempDir(), "missing.jsonl"), "--repo", repo); err == nil {
		t.Error("a journal that does not exist")
	}
}
