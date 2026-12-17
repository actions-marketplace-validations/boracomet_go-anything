package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDuplicateJSONMembersPreservedUnderKeyOrderAndLocate(t *testing.T) {
	cfg := NewConfig("dup")
	cfg.Normalize = []string{"key-order"}
	norm, err := NewNormalizers(cfg)
	if err != nil {
		t.Fatal(err)
	}

	// Valid unique-key JSON still normalizes key order.
	if diff := Compare(norm, []byte(`{"b":2,"a":1}`), []byte(`{"a":1,"b":2}`), false, false); diff != "" {
		t.Fatalf("unique-key JSON should match under key-order: %s", diff)
	}

	// Duplicate JSON members must NOT be silently collapsed under key-order.
	for _, tc := range []struct {
		name     string
		expected string
		actual   string
	}{
		{"literal duplicate", `{"a":1,"a":2}`, `{"a":2}`},
		{"escaped duplicate", `{"a":1,"\u0061":2}`, `{"a":2}`},
		{"nested duplicate", `{"x":[{"k":1,"k":2}]}`, `{"x":[{"k":2}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diff := Compare(norm, []byte(tc.expected), []byte(tc.actual), false, false)
			if diff == "" {
				t.Fatalf("expected mismatch for duplicate JSON members: expected=%s actual=%s", tc.expected, tc.actual)
			}
			at := Locate(norm, []byte(tc.expected), []byte(tc.actual), false, false)
			if at.Kind == "" || at.Kind == "same" {
				t.Fatalf("expected text mismatch location for duplicate JSON, got %+v", at)
			}
		})
	}
}

func TestReplayCaseSelectionInOutcomeAndReport(t *testing.T) {
	repo := t.TempDir()
	dir := Dir(repo)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := NewConfig("echoer")
	cfg.Run = []string{"/bin/echo"}
	cfg.Recorded = []string{"one", "two"}
	if err := cfg.Save(repo); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		tomlText := "bin.name = \"echoer\"\nargs = [\"" + name + "\"]\nstatus.code = 0\n"
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(tomlText), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".stdout"), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".stderr"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Unfiltered replay has no Selection.
	full, err := Replay(ReplayOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if full.Selection != nil || full.Passed != 2 || full.Total != 2 {
		t.Fatalf("unexpected full replay: %+v", full)
	}
	fullReport, _ := os.ReadFile(full.Report)
	if !strings.Contains(string(fullReport), "Every case matches.") {
		t.Fatalf("full report missing expected text:\n%s", fullReport)
	}

	// Filtered replay with --case includes Selection in JSON and Markdown.
	part, err := Replay(ReplayOptions{Repo: repo, Case: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if part.Selection == nil || part.Selection.Kind != "cases" || part.Selection.Selected != 1 || part.Selection.Available != 2 {
		t.Fatalf("unexpected selection: %+v", part.Selection)
	}
	if part.Passed != 1 || part.Total != 1 {
		t.Fatalf("unexpected counts: passed=%d total=%d", part.Passed, part.Total)
	}
	raw, err := json.Marshal(part)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"selection":{"kind":"cases","selected":1,"available":2}`) {
		t.Fatalf("selection missing or wrong in JSON: %s", raw)
	}
	partReport, _ := os.ReadFile(part.Report)
	if !strings.Contains(string(partReport), "Selected 1 of 2 cases (--case).") ||
		!strings.Contains(string(partReport), "All selected comparisons match.") {
		t.Fatalf("filtered report missing selection text:\n%s", partReport)
	}
}
