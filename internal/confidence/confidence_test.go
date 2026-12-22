package confidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mutate"
	"github.com/boracomet/go-anything/internal/state"
)

func copyGateFixture(t *testing.T) (repoDir, modDir string) {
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
	return dst, filepath.Join(dst, "go", "textkit-go")
}

func writeJSONFile(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestConfidenceSummarizesSavedEvidenceAndProgressesNextSteps(t *testing.T) {
	_, mod := copyGateFixture(t)
	curPort := state.PortVersion(mod)

	// 1. Fresh recording, no saved diff/gate/mutate -> next is diff.
	rep, err := Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Recording.Status != "fresh" || rep.Gate.Status != StatusAbsent || rep.Mutate.Status != StatusAbsent {
		t.Fatalf("unexpected initial state: rec=%s gate=%s mut=%s", rep.Recording.Status, rep.Gate.Status, rep.Mutate.Status)
	}
	if rep.Next.Code != "diff" {
		t.Fatalf("expected next=diff, got %+v", rep.Next)
	}
	// Verify no invented score appears in text or JSON.
	raw, _ := json.Marshal(rep)
	if strings.Contains(strings.ToLower(string(raw)), "score") || strings.Contains(strings.ToLower(Text(rep)), "score") {
		t.Fatalf("confidence must not invent a score:\n%s", Text(rep))
	}

	// 2. Save current passing diff -> next is gate.
	writeJSONFile(t, filepath.Join(mod, state.LastDiff), map[string]any{
		"schema": state.Schema("diff"),
		"at":     state.Now(),
		"port":   curPort,
		"total":  rep.Recording.Cases,
		"passed": rep.Recording.Cases,
		"failed": 0,
	})
	rep, err = Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Diff.Status != StatusCurrent || rep.Next.Code != "gate" {
		t.Fatalf("expected diff=current next=gate, got diff=%s next=%+v", rep.Diff.Status, rep.Next)
	}

	// 3. Save current passing gate -> next is mutate.
	writeJSONFile(t, filepath.Join(mod, state.LastGate), map[string]any{
		"schema": state.Schema("gate"),
		"at":     state.Now(),
		"port":   curPort,
		"passed": true,
		"failed": []string{},
		"checks": []map[string]any{
			{"name": "side effects", "passed": true, "warning": true, "detail": "f.py:1 `open` changes a file"}, // no failure
			{"name": "held-out", "passed": true},
		},
	})
	rep, err = Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Gate.Status != StatusCurrent || rep.Next.Code != "mutate" {
		t.Fatalf("expected gate=current next=mutate, got gate=%s next=%+v", rep.Gate.Status, rep.Next)
	}

	// 4. Save mutate with a surviving mutant -> next is review-mutants (review_required=true, argv=nil).
	writeJSONFile(t, filepath.Join(mod, state.LastMutate), mutate.Report{
		Schema:   state.Schema("mutate"),
		At:       state.Now(),
		Port:     curPort,
		Module:   "textkit-go",
		Cases:    rep.Recording.Cases,
		Tested:   4,
		Killed:   3,
		Survived: 1,
		Passed:   false,
	})
	rep, err = Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Mutate.Status != StatusCurrent || rep.Next.Code != "review-mutants" || !rep.Next.ReviewRequired || len(rep.Next.Argv) != 0 {
		t.Fatalf("expected review-mutants with review_required=true, got %+v", rep.Next)
	}

	// 5. Save clean mutate -> next is shadow (since shadow/ is absent and not enabled).
	writeJSONFile(t, filepath.Join(mod, state.LastMutate), mutate.Report{
		Schema: state.Schema("mutate"),
		At:     state.Now(),
		Port:   curPort,
		Module: "textkit-go",
		Cases:  rep.Recording.Cases,
		Tested: 4,
		Killed: 4,
		Passed: true,
	})
	rep, err = Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Shadow.Status != "absent" || rep.Next.Code != "shadow" {
		t.Fatalf("expected shadow=absent next=shadow, got shadow=%+v next=%+v", rep.Shadow, rep.Next)
	}

	// 6. Add shadow file -> next is enable (with review_required=true).
	if err := os.MkdirAll(filepath.Join(mod, "shadow"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "shadow", "textkit_shadow.py"), []byte("# shadow\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err = Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Shadow.Status != "present" || rep.Next.Code != "enable" || !rep.Next.ReviewRequired {
		t.Fatalf("expected shadow=present next=enable, got shadow=%+v next=%+v", rep.Shadow, rep.Next)
	}

	// 7. Plant a change to port.go -> saved gate/diff/mutate MUST become stale (catches stale-evidence bug).
	portPath := filepath.Join(mod, core.PortFile)
	orig, _ := os.ReadFile(portPath)
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(portPath, append(orig, []byte("\n// changed\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(portPath, future, future)
	rep, err = Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Diff.Status != StatusStale || rep.Gate.Status != StatusStale || rep.Mutate.Status != StatusStale {
		t.Fatalf("expected all saved evidence stale after edit, got diff=%s gate=%s mutate=%s",
			rep.Diff.Status, rep.Gate.Status, rep.Mutate.Status)
	}
	if rep.Next.Code != "diff" {
		t.Fatalf("expected next=diff after port edit, got %+v", rep.Next)
	}
}

func TestNextOnRepoFindsPendingPortAndAnalyzeOnEmptyRepo(t *testing.T) {
	// Empty repo -> analyze.
	empty := t.TempDir()
	step, err := Next(empty)
	if err != nil {
		t.Fatal(err)
	}
	if step.Code != "analyze" || len(step.Argv) == 0 {
		t.Fatalf("expected analyze for empty repo, got %+v", step)
	}

	// Repo with fixture port -> picks the port's next step (diff).
	repo, _ := copyGateFixture(t)
	step, err = Next(repo)
	if err != nil {
		t.Fatal(err)
	}
	if step.Code != "diff" || step.Target != "go/textkit-go" {
		t.Fatalf("expected diff for go/textkit-go, got %+v", step)
	}
}

func TestConfidenceDetectsStaleRecordingWhenOriginalChanges(t *testing.T) {
	repo, mod := copyGateFixture(t)
	origPy := filepath.Join(repo, "textkit.py")
	orig, _ := os.ReadFile(origPy)
	if err := os.WriteFile(origPy, append(orig, []byte("\n# upstream change\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Inspect(mod)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Recording.Status != "stale" || rep.Next.Code != "re-record" {
		t.Fatalf("expected stale recording -> re-record, got rec=%s next=%+v", rep.Recording.Status, rep.Next)
	}
}
