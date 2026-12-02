package harness_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// The end-to-end tests run the real loop on the fixtures in testdata/fixtures/port: bridge from
// a hand-written core.UnitExports (the language plugins are another area's), record with the
// real python3 or node, write a correct port.go, build it with `go build -buildmode=c-shared`,
// and expect diff to match every case; then plant wrong ports and expect diff to refuse each
// one where it goes wrong.

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// copyFixture copies testdata/fixtures/port/<name> into a temporary repository.
func copyFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "port", name)
	dst := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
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

func writePort(t *testing.T, moduleDir, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(moduleDir, core.PortFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustBuild(t *testing.T, moduleDir string) {
	t.Helper()
	if _, err := build.Build(context.Background(), moduleDir); err != nil {
		t.Fatalf("build: %v", err)
	}
}

func diff(t *testing.T, moduleDir string) *harness.Outcome {
	t.Helper()
	d, err := harness.Diff(context.Background(), moduleDir, core.DiffOptions{})
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	return d
}

func describe(d *harness.Outcome) string {
	var b strings.Builder
	for i, m := range d.Mismatches {
		if i == 12 {
			break
		}
		b.WriteString("\n  " + m.Fn + m.Args.String() + ": expected " + m.Expected.String() + ", got " + m.Actual.String() + "\n    " + m.At.Describe())
	}
	return b.String()
}

// expectAllMatch fails unless every case matched (known differences allowed).
func expectAllMatch(t *testing.T, d *harness.Outcome) {
	t.Helper()
	if d.Failed > 0 || d.Passed != d.Total || len(d.Problems) > 0 || len(d.StaleKnown) > 0 {
		t.Fatalf("diff: %d/%d match, %d failed, problems %v, stale %d:%s", d.Passed, d.Total, d.Failed, d.Problems, len(d.StaleKnown), describe(d))
	}
}

// expectRefused fails unless diff refused fn, every refusal of it being at channel with one of
// the kinds (`value|type`), and nothing else failed.
func expectRefused(t *testing.T, d *harness.Outcome, fn, channel, kind string) {
	t.Helper()
	if d.Failed == 0 {
		t.Fatalf("diff passed a wrong port of %s", fn)
	}
	for _, m := range d.Mismatches {
		if m.Fn != fn {
			t.Fatalf("a wrong port of %s also failed %s:%s", fn, m.Fn, describe(d))
		}
		if m.At.Channel != channel || !strings.Contains("|"+kind+"|", "|"+m.At.Kind+"|") {
			t.Fatalf("%s refused at %s (%s), want %s (%s):%s", fn, m.At.Channel, m.At.Kind, channel, kind, describe(d))
		}
	}
	if len(d.Groups) == 0 || len(d.Groups[0].ID) != 8 {
		t.Fatalf("groups: %+v", d.Groups)
	}
}

// plant writes a wrong port, builds it, and expects diff to refuse fn at channel/kind.
func plant(t *testing.T, moduleDir, src, fn, channel, kind string) {
	t.Helper()
	writePort(t, moduleDir, src)
	mustBuild(t, moduleDir)
	expectRefused(t, diff(t, moduleDir), fn, channel, kind)
}

// readFixture reads a file of testdata/fixtures/port.
func readFixture(name string) string {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "port", name))
	if err != nil {
		panic(err)
	}
	return string(data)
}

// callerView runs a caller script in the repository and compares what it prints with the
// expectation stored next to the fixtures (`<name>.caller.txt`).
func callerView(t *testing.T, repo, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	want := readFixture(strings.TrimSuffix(name, "3") + ".caller.txt")
	if string(out) != want {
		t.Fatalf("a caller of the port saw\n%s\nwant\n%s", out, want)
	}
}
