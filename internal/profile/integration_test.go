package profile

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// These tests run the real workloads of testdata/fixtures/profile under the real node and
// python3. Each has a clearly hot function (`crunch`), a hot leaf called in a loop (`score`),
// a function that only waits (`wait_for`, `waitFor`) and a short script (`quick`).

func need(t *testing.T, bin string) {
	t.Helper()
	if _, err := exec.LookPath(bin); err != nil {
		t.Skipf("%s is not installed", bin)
	}
}

// fixture copies a fixture into a temporary folder: running Python leaves __pycache__ behind.
func fixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "profile", name)
	dst := tmp(t)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func firstReal(r *Report) *Hot {
	for i := range r.Hot {
		if !isTopLevel(r.Hot[i].Name, r.Hot[i].Line) {
			return &r.Hot[i]
		}
	}
	return nil
}

func checkWorkload(t *testing.T, r *Report, crunch, score, wait string) {
	t.Helper()
	if first := firstReal(r); first == nil || first.Name != crunch {
		t.Fatalf("the hot function should come first, got %+v", r.Hot)
	}
	c := hotNamed(t, r, crunch)
	if !strings.HasPrefix(c.Advice, "Hot and exported by") || c.Unit == nil || !c.Portable || !c.Exported {
		t.Errorf("%s: %+v", crunch, c)
	}
	s := hotNamed(t, r, score)
	if s.Batch == nil || *s.Batch != score+":text" || !strings.Contains(s.Advice, "Batch it") {
		t.Errorf("the leaf in a loop should be advised as a batch: batch=%v advice=%s", s.Batch, s.Advice)
	}
	w := hotNamed(t, r, wait)
	if !w.MostlyWaits() || strings.Contains(w.Advice, "port it") || strings.Contains(w.Advice, "Batch it") {
		t.Errorf("the waiter must not be advised for porting: %+v", w)
	}
	md := r.Markdown()
	toPort := strings.SplitN(md, "## What to port", 2)[1]
	if !strings.Contains(toPort, "**`"+wait+"`**") || !strings.Contains(md, "porting does not shorten a wait") {
		t.Errorf("the waiter is named as waiting:\n%s", md)
	}
}

func checkShort(t *testing.T, r *Report) {
	t.Helper()
	if float64(r.TotalMs) >= ShortRunMs {
		t.Skipf("the short run took %.0f ms on this machine", float64(r.TotalMs))
	}
	if md := r.Markdown(); !strings.Contains(md, "How far to trust this") || !strings.Contains(md, "The run took") {
		t.Errorf("a short run is warned about:\n%s", md)
	}
	for _, h := range r.Hot {
		if strings.Contains(h.Advice, "Hot and exported by") {
			t.Errorf("a short run is not advice to port: %s", h.Advice)
		}
	}
}

func TestProfilePythonWorkload(t *testing.T) {
	need(t, "python3")
	root := fixture(t, "python")
	r, err := Profile(context.Background(), root, []string{"python3", "bench.py"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Language != core.LangPython || r.Schema != Schema {
		t.Fatalf("%s %s", r.Language, r.Schema)
	}
	checkWorkload(t, r, "crunch", "score", "wait_for")
	if s := hotNamed(t, r, "score"); s.Calls == nil || *s.Calls < 100000 || s.NsPerCall == nil {
		t.Errorf("cProfile counts calls: %+v", s.Calls)
	}
	if !strings.Contains(r.Markdown(), "cProfile") {
		t.Error("the cProfile note")
	}
}

func TestProfilePythonShortRun(t *testing.T) {
	need(t, "python3")
	r, err := Profile(context.Background(), fixture(t, "python"), []string{"python3", "quick.py"}, core.LangPython)
	if err != nil {
		t.Fatal(err)
	}
	checkShort(t, r)
}

func TestProfileNodeWorkload(t *testing.T) {
	need(t, "node")
	root := fixture(t, "ts")
	r, err := Profile(context.Background(), root, []string{"node", "bench.mjs"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Language != core.LangTS {
		t.Fatal(r.Language)
	}
	checkWorkload(t, r, "crunch", "score", "waitFor")
	if len(r.ChildProcesses) == 0 || r.ChildProcesses[0].Command == nil || *r.ChildProcesses[0].Command != "sleep" {
		t.Errorf("child processes: %+v", r.ChildProcesses)
	}
	if !strings.Contains(r.Markdown(), "## Child processes") {
		t.Error("child processes section")
	}
}

func TestProfileNodeShortRun(t *testing.T) {
	need(t, "node")
	r, err := Profile(context.Background(), fixture(t, "ts"), []string{"node", "quick.mjs"}, core.LangTS)
	if err != nil {
		t.Fatal(err)
	}
	checkShort(t, r)
}

func TestProfileJSONParses(t *testing.T) {
	need(t, "node")
	r, err := Profile(context.Background(), fixture(t, "ts"), []string{"node", "quick.mjs"}, "")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Schema string `json:"schema"`
		Hot    []Hot  `json:"hot"`
	}
	if err := jsonUnmarshal(mustJSON(t, r), &v); err != nil || v.Schema != Schema {
		t.Fatalf("%v %s", err, v.Schema)
	}
}

func TestAFailingWorkloadIsSaid(t *testing.T) {
	need(t, "python3")
	root := tmp(t)
	write(t, root, "pyproject.toml", "[project]\nname = \"x\"\n")
	write(t, root, "bad.py", "raise RuntimeError(\"boom\")\n")
	_, err := Profile(context.Background(), root, []string{"python3", "bad.py"}, core.LangPython)
	if err == nil || !strings.Contains(err.Error(), "the workload failed") {
		t.Fatalf("got %v", err)
	}
}

func TestNodeWritesProfileToATempPathWithSpaces(t *testing.T) {
	need(t, "node")
	root := tmp(t)
	work := filepath.Join(tmp(t), "profile with spaces")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, total, err := runNode(context.Background(), root, []string{"node", "-e", "console.log('workload')"}, work)
	if err != nil || total <= 0 {
		t.Fatalf("%v %v", total, err)
	}
}
