package harness_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// copyCSharpFixture copies testdata/fixtures/csharp/<name> into a temporary repository.
func copyCSharpFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "csharp", name)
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

// csharpPortWith is the Go port of src/Geometry.cs with its placeholders filled.
func csharpPortWith(changes map[string]string) string {
	fill := map[string]string{
		"OVERFLOW":   "(n > 0 && sum < total) || (n < 0 && sum > total)",
		"MEAN_ERROR": "System.InvalidOperationException",
		"CLAMP":      "",
		"INDEX":      "i",
	}
	for k, v := range changes {
		fill[k] = v
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "csharp", "units.port.go.tmpl"))
	if err != nil {
		panic(err)
	}
	src := string(data)
	for k, v := range fill {
		src = strings.ReplaceAll(src, "{{"+k+"}}", v)
	}
	return src
}

func needDotnet(t *testing.T) {
	t.Helper()
	need(t, "dotnet", "go")
	if err := exec.Command("dotnet", "--version").Run(); err != nil {
		t.Skipf("dotnet does not run: %v", err)
	}
}

// The loop on a C# project with the real .NET SDK: bridge (records and plain classes cross as
// objects, generic, decimal and ref methods stay), record (the original's own nested exception
// class), build, and diff of a correct port through the P/Invoke wrapper; then wrong ports, each
// refused where it is wrong.
func TestCSharpPortedMatchesAndWrongPortsFail(t *testing.T) {
	needDotnet(t)
	repo := copyCSharpFixture(t, "units")
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/Geometry.cs", Lang: core.LangCSharp})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	kept := map[string]string{}
	for _, k := range out.Manifest.Kept {
		kept[k.Name] = k.Reason
	}
	for name, want := range map[string]string{"Identity": "generic", "Price": "decimal", "TryHalf": "by reference"} {
		if !strings.Contains(kept[name], want) {
			t.Errorf("%s kept for %q, want %q", name, kept[name], want)
		}
	}
	if len(out.Manifest.Exports) != 9 {
		t.Fatalf("exports %+v", out.Manifest.Exports)
	}
	wrapper, err := os.ReadFile(filepath.Join(dir, "cs", "GeometryGo.cs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"namespace Acme.Geo.Go", "public static int Clamp(int value, int lo = 0, int hi = 100) =>",
		"public static Point Midpoint(Point a, Point b) =>", "DllImport(Library", "GoAnythingCall"} {
		if !strings.Contains(string(wrapper), want) {
			t.Errorf("the wrapper lacks %q", want)
		}
	}
	messages := true
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 60, Messages: &messages})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases < 9*60 {
		t.Fatalf("recorded %+v", rec)
	}
	data, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	for _, want := range []string{
		`"error":"not a digit","error_type":"Acme.Geo.Geometry+ParseException"`,
		`{"fn":"FirstIndex","args":["İstanbul","sta"],"ok":1,"post":true}`,
		`"error_type":"System.NullReferenceException"`,
		`"error":"lo is above hi","error_type":"System.ArgumentException"`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the recording lacks %s", want)
		}
	}

	writePort(t, dir, csharpPortWith(nil))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	t.Run("bench times the original and the port", func(t *testing.T) {
		rows, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 9 {
			t.Fatalf("%d rows: %+v", len(rows), rows)
		}
		for _, r := range rows {
			if r.OriginalNs <= 0 || r.GoNs <= 0 || r.Cases == 0 {
				t.Errorf("row %+v", r)
			}
		}
	})
	t.Run("wraps where C# checks the overflow", func(t *testing.T) {
		plant(t, dir, csharpPortWith(map[string]string{"OVERFLOW": "false"}), "Total", "return vs throw", "type")
	})
	t.Run("wrong error class", func(t *testing.T) {
		plant(t, dir, csharpPortWith(map[string]string{"MEAN_ERROR": "System.ArgumentException"}), "Mean", "throw", "error class")
	})
	t.Run("off by one", func(t *testing.T) {
		plant(t, dir, csharpPortWith(map[string]string{"CLAMP": " + 1"}), "Clamp", "return", "value")
	})
	t.Run("counts bytes, not UTF-16 units", func(t *testing.T) {
		plant(t, dir, csharpPortWith(map[string]string{"INDEX": "len(string(utf16.Decode(t[:i])))"}), "FirstIndex", "return", "value")
	})
	t.Run("another message", func(t *testing.T) {
		src := strings.Replace(csharpPortWith(nil), "lo is above hi", "lo above hi", 1)
		plant(t, dir, src, "Clamp", "throw", "value|error message")
	})
	t.Run("an unported function panics", func(t *testing.T) {
		src := strings.Replace(csharpPortWith(nil), `return 0, errors.New("Acme.Geo.Geometry+ParseException: not a digit")`, `panic("go-anything: not ported: Digit")`, 1)
		writePort(t, dir, src)
		mustBuild(t, dir)
		if d := diff(t, dir); d.Failed == 0 {
			t.Fatal("diff passed a port that panics")
		}
	})
}

const csharpFxPort = `package port

import (
	"slices"
	"strings"
	"unicode/utf16"
)

func SortInPlace(xs *[]int64) error {
	{{SORT}}
	return nil
}

func Say(s string, stdout *strings.Builder) (int64, error) {
	{{SAY}}
	return int64(len(utf16.Encode([]rune(s)))), nil
}
`

// A method that changes the caller's list and one that prints are bridged: the wrapper writes
// the list back and prints through Console, and a port that does neither is refused
// (rust-anything's csharp_pinvoke_library_changes_the_callers_list_and_prints_through_the_caller).
func TestCSharpEffectsCrossTheBridge(t *testing.T) {
	needDotnet(t)
	repo := copyCSharpFixture(t, "effects")
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "Fx.cs", Lang: core.LangCSharp})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"fn": "SortInPlace", "args": [[3, 1, 2]]}
{"fn": "Say", "args": ["héllo"]}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 20, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	for _, want := range []string{`{"fn":"SortInPlace","args":[[3,1,2]],"ok":null,"post":true,"args_after":[[1,2,3]]}`, `"stdout":"héllo\n"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the recording lacks %s", want)
		}
	}
	port := func(sort, say string) string {
		return strings.NewReplacer("{{SORT}}", sort, "{{SAY}}", say).Replace(csharpFxPort)
	}
	writePort(t, dir, port("slices.Sort(*xs)", `stdout.WriteString(s + "\n")`))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	writePort(t, dir, port("_ = slices.Sort[[]int64]", "_ = stdout"))
	mustBuild(t, dir)
	d := diff(t, dir)
	failing := map[string]bool{}
	for _, m := range d.Mismatches {
		failing[m.Fn] = true
	}
	if !failing["SortInPlace"] || !failing["Say"] {
		t.Fatalf("a port that neither sorts nor prints: %s", describe(d))
	}
}
