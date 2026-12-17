package appreport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func copyRepoFixture(t *testing.T) string {
	t.Helper()
	src := "../../testdata/fixtures/gate/repo"
	dst := t.TempDir()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestAppReportListsMissingEvidenceNeverAsPassAndLeaksNoRawInputs(t *testing.T) {
	repo := copyRepoFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")

	// Plant a secret input in cases.jsonl and known-diffs.jsonl: neither JSON nor HTML may include it.
	casesPath := filepath.Join(mod, core.CasesFile)
	origCases, _ := os.ReadFile(casesPath)
	secretCase := `{"fn":"shout","args":["TOP-SECRET-INPUT-98765"],"ok":"TOP-SECRET-INPUT-98765!"}` + "\n"
	if err := os.WriteFile(casesPath, append(origCases, []byte(secretCase)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, core.KnownDiffsFile),
		[]byte(`{"fn":"shout","args":["SECRET-KNOWN-DIFF-TOKEN"],"actual":{"ok":"x"},"reason":"SECRET-REASON-XYZ"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := Build(repo)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Schema != Schema || len(rep.Units) != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	u := rep.Units[0]
	// No gate has been run yet: MUST be "missing", NEVER "passed"!
	if u.GateStatus != "missing" || rep.Summary.GatesMissing != 1 || rep.Summary.GatesPassed != 0 {
		t.Fatalf("missing gate must never be a pass: unit=%+v summary=%+v", u, rep.Summary)
	}
	if u.AcceptedDiffs != 1 {
		t.Fatalf("expected 1 accepted diff, got %d", u.AcceptedDiffs)
	}
	if len(u.MissingEvidence) == 0 || len(rep.NoEvidence) == 0 {
		t.Fatalf("expected missing evidence items, got unit=%v all=%v", u.MissingEvidence, rep.NoEvidence)
	}
	if len(rep.Rollback) == 0 {
		t.Fatal("expected rollback steps")
	}

	htmlOut, err := RenderHTML(rep)
	if err != nil {
		t.Fatal(err)
	}
	jsonBytes, _ := json.Marshal(rep)

	// No external assets, light/dark + print CSS present.
	for _, forbidden := range []string{"http://", "https://", "<script", "<link ", "TOP-SECRET-INPUT-98765", "SECRET-KNOWN-DIFF-TOKEN", "SECRET-REASON-XYZ"} {
		if strings.Contains(htmlOut, forbidden) {
			t.Errorf("HTML contains forbidden token %q", forbidden)
		}
		if strings.Contains(string(jsonBytes), forbidden) && !strings.HasPrefix(forbidden, "<") && !strings.HasPrefix(forbidden, "http") {
			t.Errorf("JSON leaked raw input %q", forbidden)
		}
	}
	for _, want := range []string{
		"@media (prefers-color-scheme: dark)",
		"@media print",
		"Ported Units",
		"Unmet Obligations",
		"What Has No Evidence",
		"Rollback Steps",
		"GO_ANYTHING_MODE=old",
		"missing",
	} {
		if !strings.Contains(htmlOut, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
}

func TestAppReportEscapesUntrustedStringsInHTML(t *testing.T) {
	rep := &Report{
		Schema:      Schema,
		GeneratedAt: "2026-12-17T00:00:00Z",
		Repo:        `<script>alert("xss")</script>`,
		Units: []UnitReport{
			{
				Unit:            `evil<img src=x onerror=alert(1)>.py`,
				Module:          `go/evil`,
				Language:        "python",
				RecordingStatus: "stale",
				ChangedUpstream: `<b>changed</b>`,
				GateStatus:      "missing",
				MutateStatus:    "missing",
			},
		},
		Obligations: ObligationsReport{
			Status:         "open",
			UncoveredCount: 1,
			UncoveredIDs:   []string{`export:<svg/onload=alert(1)>`},
		},
		NoEvidence: []string{`unit <i>missing</i>`},
		Rollback:   []RollbackStep{{Scope: `<b>s</b>`, Action: "disable", Command: `go-anything disable <x>`}},
	}
	htmlOut, err := RenderHTML(rep)
	if err != nil {
		t.Fatal(err)
	}
	for _, unescaped := range []string{`<script>alert`, `<img src=x`, `<svg/onload`, `<b>changed</b>`} {
		if strings.Contains(htmlOut, unescaped) {
			t.Fatalf("HTML failed to escape %q:\n%s", unescaped, htmlOut)
		}
	}
	if !strings.Contains(htmlOut, `&lt;script&gt;alert`) {
		t.Fatal("expected escaped repo title")
	}
}
