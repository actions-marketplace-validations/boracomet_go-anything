package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mutate"
)

func TestMutateRealPortEndToEnd(t *testing.T) {
	repo := copyFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")
	if _, stderr, status := run(t, "refresh", mod); status != 0 {
		t.Fatalf("refresh failed (%d): %s", status, stderr)
	}
	portPath := filepath.Join(mod, core.PortFile)
	before, err := os.ReadFile(portPath)
	if err != nil {
		t.Fatal(err)
	}

	out, stderr, status := run(t, "mutate", "--limit", "3", "--seed", "7", "--json", mod)
	if stderr != "" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}
	var rep mutate.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("bad json (%v):\n%s", err, out)
	}
	if rep.Schema != "go-anything/mutate@1" || rep.Tested != 3 || rep.Seed != 7 || rep.Cases == 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if rep.Killed == 0 {
		t.Fatalf("expected at least one killed mutation on textkit-go, got %+v", rep)
	}
	if !rep.Saved {
		t.Fatalf("expected report to be saved to .go-anything/last-mutate.json")
	}
	if (rep.Survived > 0) != (status == 1) {
		t.Fatalf("exit status %d disagrees with survived=%d", status, rep.Survived)
	}
	after, _ := os.ReadFile(portPath)
	if string(before) != string(after) {
		t.Fatal("user port.go was altered by mutate")
	}

	// Plant a bug in port.go so unchanged port fails diff: mutate must refuse to start.
	broken := strings.Replace(string(before), `return x / 2, nil`, `return x * 99, nil`, 1)
	if err := os.WriteFile(portPath, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, status = run(t, "mutate", "--limit", "2", mod)
	if status == 0 || !strings.Contains(stderr, "does not pass diff") {
		t.Fatalf("expected refusal on failing port, got status=%d stderr=%q", status, stderr)
	}
}

func TestConfidenceAndNextCLI(t *testing.T) {
	repo := copyFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")

	out, stderr, status := run(t, "confidence", mod)
	if status != 0 || stderr != "" {
		t.Fatalf("confidence failed (%d): %s", status, stderr)
	}
	for _, want := range []string{"recording: fresh", "last gate: absent", "last mutate: absent", "shadow:    absent", "Next:"} {
		if !strings.Contains(out, want) {
			t.Errorf("confidence output missing %q:\n%s", want, out)
		}
	}

	outJSON, stderr, status := run(t, "confidence", "--json", mod)
	if status != 0 || stderr != "" || !strings.Contains(outJSON, `"schema": "go-anything/confidence@1"`) {
		t.Fatalf("confidence --json failed (%d, %q):\n%s", status, stderr, outJSON)
	}

	nextOut, stderr, status := run(t, "next", "--json", repo)
	if status != 0 || stderr != "" || !strings.Contains(nextOut, `"code": "diff"`) {
		t.Fatalf("next --json repo failed (%d, %q):\n%s", status, stderr, nextOut)
	}
}

func TestAppReportCLI(t *testing.T) {
	repo := copyFixture(t)
	outHTML := filepath.Join(t.TempDir(), "evidence.html")

	_, stderr, status := run(t, "app", "report", "--out", outHTML, repo)
	if status != 0 || stderr != "" {
		t.Fatalf("app report --out failed (%d): %s", status, stderr)
	}
	data, err := os.ReadFile(outHTML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<!DOCTYPE html>") || !strings.Contains(string(data), "@media print") {
		t.Fatalf("unexpected HTML output:\n%s", string(data)[:min(len(data), 300)])
	}

	outJSON, stderr, status := run(t, "app", "report", "--json", repo)
	if status != 0 || stderr != "" || !strings.Contains(outJSON, `"schema": "go-anything/app-report@1"`) {
		t.Fatalf("app report --json failed (%d, %q):\n%s", status, stderr, outJSON)
	}
}

func TestExplainCLI(t *testing.T) {
	list, stderr, status := run(t, "explain")
	if status != 0 || stderr != "" {
		t.Fatalf("explain list failed (%d): %s", status, stderr)
	}
	for _, id := range []string{"shadowed-err", "typed-nil", "map-order", "integer-wrap", "goroutine-races", "slice-aliasing", "defer-in-loops", "bytes-vs-runes", "time-zones", "float-formatting"} {
		if !strings.Contains(list, id) {
			t.Errorf("explain list missing %q", id)
		}
	}

	detail, stderr, status := run(t, "explain", "slice-aliasing")
	if status != 0 || stderr != "" || !strings.Contains(detail, "What to test:") {
		t.Fatalf("explain slice-aliasing failed (%d, %q):\n%s", status, stderr, detail)
	}

	detailJSON, stderr, status := run(t, "explain", "--json", "typed-nil")
	if status != 0 || stderr != "" || !strings.Contains(detailJSON, `"id": "typed-nil"`) {
		t.Fatalf("explain --json typed-nil failed (%d, %q):\n%s", status, stderr, detailJSON)
	}

	if _, stderr, status := run(t, "explain", "nonexistent"); status == 0 || !strings.Contains(stderr, "unknown topic") {
		t.Fatalf("expected unknown topic error, got status=%d stderr=%q", status, stderr)
	}
}
