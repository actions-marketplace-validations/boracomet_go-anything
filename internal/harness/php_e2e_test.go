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

// copyPHPFixture copies testdata/fixtures/php into a temporary repository.
func copyPHPFixture(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "php")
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

// phpPort is a correct port of src/numbers.php. A placeholder is replaced to plant a wrong one.
const phpPort = `package port

import (
	"errors"
)

func Clamp(value int64, lo int64, hi int64) (int64, error) {
	if lo > hi {
		return 0, errors.New("InvalidArgumentException: lo is above hi")
	}
	if value < hi {
		hi = value
	}
	if lo > hi {
		hi = lo
	}
	return hi{{CLAMP}}, nil
}

func Mean(xs []float64) (float64, error) {
	if len(xs) == 0 {
		return 0, errors.New("DomainException: mean of nothing")
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs)), nil
}

func Ratio(a float64, b float64) (float64, error) {
	if b == 0 {
		return 0, errors.New("{{DIVZERO}}: Division by zero")
	}
	return a / b, nil
}

func Digit(text string) (int64, error) {
	if len(text) == 1 && text[0] >= '0' && text[0] <= '9' {
		return int64(text[0] - '0'), nil
	}
	return 0, errors.New("Acme\\Numbers\\ParseException: not a digit")
}
`

func phpPortWith(changes map[string]string) string {
	fill := map[string]string{"CLAMP": "", "DIVZERO": "DivisionByZeroError"}
	for k, v := range changes {
		fill[k] = v
	}
	src := phpPort
	for k, v := range fill {
		src = strings.ReplaceAll(src, "{{"+k+"}}", v)
	}
	return src
}

const phpInputs = `{"fn": "clamp", "args": [5, 0, 10]}
{"fn": "clamp", "args": [-5, 0, 10]}
{"fn": "clamp", "args": [50, 0, 10]}
{"fn": "clamp", "args": [5, 10, 0]}
{"fn": "mean", "args": [[1, 2, 3.5]]}
{"fn": "mean", "args": [[]]}
{"fn": "ratio", "args": [1, 4]}
{"fn": "ratio", "args": [6, 3]}
{"fn": "ratio", "args": [1, 0]}
{"fn": "digit", "args": ["7"]}
{"fn": "digit", "args": ["x"]}
{"fn": "digit", "args": ["12"]}
`

func TestPHPPortedMatchesAndWrongPortsFail(t *testing.T) {
	need(t, "php", "go")
	if out, err := exec.Command("php", "-m").Output(); err != nil || !strings.Contains(strings.ToLower(string(out)), "ffi") {
		t.Skip("this php has no FFI extension")
	}
	repo := copyPHPFixture(t)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/numbers.php", Lang: core.LangPHP})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	names := map[string]bool{}
	for _, e := range out.Manifest.Exports {
		names[e.Name] = true
	}
	for _, want := range []string{"clamp", "mean", "ratio", "digit"} {
		if !names[want] {
			t.Fatalf("exports %v lack %s", names, want)
		}
	}
	wrapper, err := os.ReadFile(filepath.Join(dir, "php", "numbers_go.php"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"namespace Acme\\Numbers {", "function clamp(int $value, int $lo = 0, int $hi = 10)", "GoAnythingCall"} {
		if !strings.Contains(string(wrapper), want) {
			t.Errorf("the wrapper lacks %q:\n%s", want, wrapper)
		}
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(phpInputs), 0o644); err != nil {
		t.Fatal(err)
	}
	messages := true
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 60, Inputs: inputs, Messages: &messages})
	if err != nil {
		t.Fatal(err)
	}
	if rec.FromFile != 12 || rec.Cases < 4*60 {
		t.Fatalf("recorded %+v", rec)
	}
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	var threw bool
	for _, c := range cases {
		threw = threw || c.Error != nil && c.ErrorClass() == "Acme\\Numbers\\ParseException"
	}
	if !threw {
		t.Fatal("the original's own exception class was not recorded")
	}

	writePort(t, dir, phpPortWith(nil))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	t.Run("bench times the original and the port", func(t *testing.T) {
		rows, err := harness.Bench(context.Background(), dir, core.BenchOptions{MinMs: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 4 {
			t.Fatalf("%d rows: %+v", len(rows), rows)
		}
		for _, r := range rows {
			if r.OriginalNs <= 0 || r.GoNs <= 0 || r.Cases == 0 {
				t.Errorf("row %+v", r)
			}
		}
	})
	t.Run("wrong error class", func(t *testing.T) {
		plant(t, dir, phpPortWith(map[string]string{"DIVZERO": "ArithmeticError"}), "ratio", "throw", "error class")
	})
	t.Run("off by one", func(t *testing.T) {
		plant(t, dir, phpPortWith(map[string]string{"CLAMP": " + 1"}), "clamp", "return", "value")
	})
	t.Run("an unported function panics", func(t *testing.T) {
		src := strings.Replace(phpPortWith(nil), "\treturn 0, errors.New(\"Acme\\\\Numbers\\\\ParseException: not a digit\")", "\tpanic(\"go-anything: not ported: digit\")", 1)
		writePort(t, dir, src)
		mustBuild(t, dir)
		d := diff(t, dir)
		if d.Failed == 0 {
			t.Fatal("diff passed a port that panics")
		}
	})
}

// A `final` class of public static methods, alone in its file, is replaced by a wrapper class.
const phpClassPort = `package port

import (
	"errors"
	"strings"
)

func Repeat(s string, n int64, sep string) (string, error) {
	if n < 0 || n > 1000 {
		return "", errors.New("InvalidArgumentException: n must be between 0 and 1000{{WRONG}}")
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = s
	}
	return strings.Join(parts, sep), nil
}

func Shout(s string) (string, error) {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b) + "!", nil
}
`

func TestPHPFinalClassOfStaticMethods(t *testing.T) {
	need(t, "php", "go")
	if out, err := exec.Command("php", "-m").Output(); err != nil || !strings.Contains(strings.ToLower(string(out)), "ffi") {
		t.Skip("this php has no FFI extension")
	}
	repo := copyPHPFixture(t)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/Words.php", Lang: core.LangPHP})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	if len(out.Manifest.Exports) != 2 || len(out.Manifest.Kept) != 0 {
		t.Fatalf("exports %+v kept %+v", out.Manifest.Exports, out.Manifest.Kept)
	}
	wrapper, err := os.ReadFile(filepath.Join(dir, "php", "words_go.php"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"namespace Acme\\Text {", "final class Words", "public static function repeat(string $s, int $n, string $sep = '')"} {
		if !strings.Contains(string(wrapper), want) {
			t.Errorf("the wrapper lacks %q:\n%s", want, wrapper)
		}
	}
	messages := true
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 60, Messages: &messages}); err != nil {
		t.Fatal(err)
	}
	writePort(t, dir, strings.ReplaceAll(phpClassPort, "{{WRONG}}", ""))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))
	t.Run("a wrong message is refused", func(t *testing.T) {
		writePort(t, dir, strings.ReplaceAll(phpClassPort, "{{WRONG}}", "!"))
		mustBuild(t, dir)
		d := diff(t, dir)
		if d.Failed == 0 {
			t.Fatal("diff passed a port whose error message differs, after record --messages")
		}
	})
}
