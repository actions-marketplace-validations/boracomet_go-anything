package mismatch_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/cli"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// mismatch.rs `redact_diff_redacts_batch_errors_and_rank_other_args`: `diff --redact` hides a
// batch's error text and a rank mismatch's other arguments, as it hides every recorded value.
// `diff` runs the batch check of a custom index (DiffOutcome.batches, harness.rs:1739). Here
// with the real bridge, harness, python3 and go on the batch fixture, whose port gets a
// ScoreIndex with a Rank that ranks nothing: its rank mismatches must come out as hashes.
// (internal/harness's TestBatchDiffValueRedactsErrorsAndRankOtherArgs redacts an error.)
func TestParityRedactDiffRedactsBatchErrorsAndRankOtherArgs(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range []string{"python3", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	dir := pmmBatchModule(t)
	root := cli.NewRoot()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"diff", dir, "--json", "--redact"})
	_ = root.Execute()
	v, err := jsonv.Parse(out.Bytes())
	if err != nil {
		t.Fatalf("diff --json --redact: %v\n%s\n%s", err, out.String(), errOut.String())
	}
	batches, ok := v.Get("batches")
	if !ok || len(batches.Items()) == 0 {
		t.Fatalf("diff --json has no batches:\n%s", out.String())
	}
	ranks := 0
	for _, b := range batches.Items() {
		if e, ok := b.Get("error"); ok && e.Kind() == jsonv.String && !strings.HasPrefix(e.Str(), "redacted (") {
			t.Errorf("a batch error is shown: %s", e)
		}
		ms, _ := b.Get("mismatches")
		for _, m := range ms.Items() {
			if kind, _ := m.Get("kind"); kind.Str() != "rank" {
				continue
			}
			ranks++
			other, _ := m.Get("other_args")
			if other.Kind() != jsonv.String || strings.Contains(other.Str(), "\"") || len(other.Str()) != 16 {
				t.Errorf("a rank mismatch shows its other arguments: %s", m)
			}
		}
	}
	if ranks == 0 {
		t.Fatalf("no rank mismatch to redact:\n%s", out.String())
	}
}

// pmmBatchModule bridges, ports, records and builds the Python batch fixture.
func pmmBatchModule(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	src := filepath.Join("..", "..", "testdata", "fixtures", "port", "batch", "python")
	if err := os.CopyFS(repo, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/match/fuzzy.py", Lang: core.LangPython, Batch: []string{"score:text"}})
	if err != nil {
		t.Fatal(err)
	}
	port, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "port", "batch.python.port.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "port", "batch.index.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	portSrc := strings.ReplaceAll(string(port), "{{LIB}}", "fuzzy_go") + strings.ReplaceAll(string(index), "{{EMPTY}}", "") +
		"\n// Rank ranks nothing: every rank check fails.\nfunc (x *ScoreIndex) Rank(query string, min float64) ([]uint32, error) { return []uint32{}, nil }\n"
	if err := os.WriteFile(filepath.Join(out.ModuleDir, core.PortFile), []byte(portSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.Refresh(out.ModuleDir); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 20}); err != nil {
		t.Fatalf("record: %v", err)
	}
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Build(context.Background(), out.ModuleDir); err != nil {
		t.Fatalf("build: %v", err)
	}
	return out.ModuleDir
}

// mismatch.rs `a_redacted_path_hides_the_keys_that_hold_data`, its `redact_diff` half: the whole
// `diff --json --redact` report (mismatches and groups, with their paths and examples) never
// shows a key that holds data. TestARedactedPathHidesTheKeysThatHoldData checks the mismatch and
// the path; this runs the real bridge, record, build and diff on a port that differs under the
// key "alice@example.com".
func TestParityARedactedDiffHidesTheKeysThatHoldData(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range []string{"python3", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	repo := t.TempDir()
	pmmWrite(t, filepath.Join(repo, "pyproject.toml"), "[project]\nname = \"bal\"\nversion = \"0.1.0\"\n")
	pmmWrite(t, filepath.Join(repo, "bal.py"), "def balances(n: int) -> dict[str, int]:\n    return {\"alice@example.com\": n, \"bob\": 1}\n")
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "bal.py"})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	pmmWrite(t, filepath.Join(dir, core.PortFile), "package port\n\nimport \"bal_go/goany\"\n\n// Balances is wrong under the first key.\nfunc Balances(n int64) (*goany.Map[int64], error) {\n\tm := goany.NewMap[int64]()\n\tm.Set(\"alice@example.com\", n+1)\n\tm.Set(\"bob\", 1)\n\treturn m, nil\n}\n")
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5}); err != nil {
		t.Fatalf("record: %v", err)
	}
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Build(context.Background(), dir); err != nil {
		t.Fatalf("build: %v", err)
	}
	for _, args := range [][]string{{"diff", dir, "--json"}, {"diff", dir, "--json", "--redact"}, {"diff", dir, "--redact"}} {
		redact := args[len(args)-1] == "--redact"
		root := cli.NewRoot()
		var stdout, stderr bytes.Buffer
		root.SetOut(&stdout)
		root.SetErr(&stderr)
		root.SetArgs(args)
		if err := root.Execute(); err == nil {
			t.Fatalf("%v: the wrong port passed\n%s", args, stdout.String())
		}
		text := stdout.String()
		if !redact {
			if !strings.Contains(text, "alice@example.com") {
				t.Errorf("%v: the difference is not under the key:\n%s", args, text)
			}
			continue
		}
		if !strings.Contains(text, `["#`) && !strings.Contains(text, `[\"#`) {
			t.Errorf("%v: no redacted key in the path:\n%s", args, text)
		}
		if strings.Contains(text, "alice") {
			t.Errorf("%v shows a key that holds data:\n%s", args, text)
		}
	}
}

func pmmWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
