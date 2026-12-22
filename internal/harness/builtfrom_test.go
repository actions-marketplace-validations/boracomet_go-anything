package harness_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/builtfrom"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// Ports of rust-anything's tests/built_from.rs: a library counts as built from the port's sources
// by their content. The age check compares dates, and a file moved into place keeps its old one.

const bfGood = "if value > high {\n\t\treturn high, nil\n\t}\n\treturn value, nil"

// bfModule is a ported Python unit that builds, and its port's source.
func bfModule(t *testing.T) (dir, good string) {
	t.Helper()
	need(t, "python3", "go")
	root := pnatProject(t, "built-from", map[string]string{
		"pyproject.toml": pnatPyproject("clamp"),
		// Both sides refuse the integers outside int64 that `record` tries.
		"clamp.py": "def clamp(value: int, high: int) -> int:\n" +
			"    if not (-(2**63) <= value < 2**63 and -(2**63) <= high < 2**63):\n" +
			"        raise OverflowError(\"value and high must fit in 64 bits\")\n" +
			"    return high if value > high else value\n",
	})
	dir = pnatBridge(t, root, "clamp.py", bridge.Options{Name: "clamp-go"})
	inputs := pnatInputs(t, root, "{\"fn\":\"clamp\",\"args\":[9,5]}\n{\"fn\":\"clamp\",\"args\":[1,5]}\n")
	pnatRecord(t, dir, 20, inputs)
	pnatFill(t, dir, map[string]string{"clamp": bfGood})
	return dir, pnatPort(t, dir)
}

func bfWrong(t *testing.T, good string) string {
	t.Helper()
	wrong := strings.Replace(good, "return high, nil", "return value, nil", 1)
	if wrong == good {
		t.Fatalf("nothing planted in\n%s", good)
	}
	return wrong
}

// bfOldDated puts text in place the way `mv port.go.bak port.go` does: with an older date.
func bfOldDated(t *testing.T, path, text string) {
	t.Helper()
	aside := path + ".aside"
	if err := os.WriteFile(aside, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-365 * 24 * time.Hour)
	if err := os.Chtimes(aside, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(aside, path); err != nil {
		t.Fatal(err)
	}
}

func bfDiff(t *testing.T, dir string) *harness.Outcome {
	t.Helper()
	d, err := harness.Diff(context.Background(), dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// bfRefused expects every command that replays the built library to refuse it, saying why and
// naming the one command that puts it right.
func bfRefused(t *testing.T, dir, why string) {
	t.Helper()
	ctx := context.Background()
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() error{
		"diff":     func() error { _, err := harness.Diff(ctx, dir, core.DiffOptions{}); return err },
		"held-out": func() error { _, err := harness.Replay(ctx, dir, cases[:1], core.DiffOptions{}); return err },
		"fuzz":     func() error { _, err := harness.ReplayRecorded(ctx, dir, cases[:1], core.DiffOptions{}); return err },
		"bench":    func() error { _, err := harness.Bench(ctx, dir, core.BenchOptions{MinMs: 1}); return err },
	} {
		err := run()
		if err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), "run `go-anything build "+dir+"` first") {
			t.Errorf("%s: %v, want a refusal that says %q", name, err, why)
		}
	}
}

func TestBuiltFromAWrongPortWithAnOldDateIsRefusedThenBuiltAndFails(t *testing.T) {
	dir, good := bfModule(t)
	port := filepath.Join(dir, core.PortFile)
	mustBuild(t, dir)
	expectAllMatch(t, bfDiff(t, dir))

	bfOldDated(t, port, bfWrong(t, good))
	bfRefused(t, dir, "was built from other contents than the port's sources have now")
	mustBuild(t, dir)
	if d := bfDiff(t, dir); d.Failed == 0 {
		t.Fatalf("the wrong port was not built: %d of %d match", d.Passed, d.Total)
	}

	bfOldDated(t, port, good)
	bfRefused(t, dir, "was built from other contents than the port's sources have now")
	mustBuild(t, dir)
	expectAllMatch(t, bfDiff(t, dir))
}

// A module the port replaces with a local folder is part of the library: its content counts, for a
// folder named by an absolute path too.
func TestBuiltFromALocalModuleWithAnOldDateIsBuiltToo(t *testing.T) {
	dir, good := bfModule(t)
	dep := filepath.Join(t.TempDir(), "dep")
	source := filepath.Join(dep, "offset.go")
	text := func(n string) string { return "package dep\n\nfunc Offset() int64 { return " + n + " }\n" }
	for path, s := range map[string]string{filepath.Join(dep, "go.mod"): "module example.com/dep\n\ngo 1.25\n", source: text("0")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mod := filepath.Join(dir, "go.mod")
	data, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mod, append(data, []byte("\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => "+dep+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	ported := strings.Replace(good, "return value, nil", "return value + dep.Offset(), nil", 1)
	writePort(t, dir, strings.Replace(ported, "package port\n", "package port\n\nimport \"example.com/dep\"\n", 1))
	mustBuild(t, dir)
	expectAllMatch(t, bfDiff(t, dir))
	bfOldDated(t, source, text("1"))
	bfRefused(t, dir, "was built from other contents")
	mustBuild(t, dir)
	if bfDiff(t, dir).Failed == 0 {
		t.Fatal("the changed module was not built")
	}
}

// An embedded file is compiled into the library, so its content counts, and so does a file added
// to an embedded folder.
func TestBuiltFromAnEmbeddedFileIsBoundByContentToo(t *testing.T) {
	dir, good := bfModule(t)
	table := filepath.Join(dir, core.PortDir, "tables", "offset.txt")
	if err := os.MkdirAll(filepath.Dir(table), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(table, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	ported := strings.Replace(good, "return value, nil", "text, _ := tables.ReadFile(\"tables/offset.txt\")\n\treturn value + int64(len(text)), nil", 1)
	writePort(t, dir, strings.Replace(ported, "package port\n", "package port\n\nimport \"embed\"\n\n//go:embed tables\nvar tables embed.FS\n", 1))
	mustBuild(t, dir)
	expectAllMatch(t, bfDiff(t, dir))
	bfOldDated(t, table, "x")
	bfRefused(t, dir, "was built from other contents")
	mustBuild(t, dir)
	if bfDiff(t, dir).Failed == 0 {
		t.Fatal("the changed table was not built")
	}
	bfOldDated(t, filepath.Join(filepath.Dir(table), "more.txt"), "y")
	bfRefused(t, dir, "was built from other contents")
}

// A library without a record (the previous release built it, or it was put there by hand) is
// refused with the one command that puts it right, and so is one that is not the recorded one.
func TestBuiltFromALibraryWithoutARecordOrFromElsewhereIsRefused(t *testing.T) {
	dir, _ := bfModule(t)
	mustBuild(t, dir)
	record := filepath.Join(dir, builtfrom.Host)
	kept, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	bfRefused(t, dir, "has no record of the sources it was built from")
	if err := os.WriteFile(record, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	bfRefused(t, dir, "has no record of the sources it was built from")
	mustBuild(t, dir)
	if again, err := os.ReadFile(record); err != nil || !bytes.Equal(again, kept) {
		t.Fatalf("a build of the same sources records something else: %v\n%s\n%s", err, kept, again)
	}
	expectAllMatch(t, bfDiff(t, dir))

	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	lib := build.Library(dir, m)
	data, err := os.ReadFile(lib)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib, append(data, 0), 0o755); err != nil {
		t.Fatal(err)
	}
	bfRefused(t, dir, "is not the library the last build installed")
	mustBuild(t, dir)
	expectAllMatch(t, bfDiff(t, dir))
}

// A date that changed and a test that was edited are no other library.
func TestBuiltFromDatesAndTestsDoNotCount(t *testing.T) {
	dir, _ := bfModule(t)
	mustBuild(t, dir)
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, core.PortFile), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.PortDir, "port_test.go"), []byte("package port\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expectAllMatch(t, bfDiff(t, dir))
}

// Sources that cannot be listed (go.mod does not parse) are the reason a library is not replayed,
// not a build that looks current.
func TestBuiltFromSourcesThatCannotBeListedAreNamed(t *testing.T) {
	dir, _ := bfModule(t)
	mustBuild(t, dir)
	bfOldDated(t, filepath.Join(dir, "go.mod"), "modul x\n")
	_, err := harness.Diff(context.Background(), dir, core.DiffOptions{})
	if err == nil || !strings.Contains(err.Error(), "cannot list what the library is built from") || !strings.Contains(err.Error(), "go.mod:1") {
		t.Fatalf("%v", err)
	}
}
