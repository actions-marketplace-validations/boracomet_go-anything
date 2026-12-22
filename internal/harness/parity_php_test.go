package harness

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/php"
)

// The `#[cfg(test)]` tests of rust-anything's src/harness_php.rs (`project_types`, here
// phpProjectTypes), and codegen_php.rs's diff_counts_a_case_whose_function_is_gone_as_missing,
// which runs the driver.

func phpWriteTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// phpTypesManifest is a manifest of src/Text.php: ported when ported is set, else of nothing.
func phpTypesManifest(ported bool) *core.Manifest {
	m := &core.Manifest{Unit: "src/Text.php", Language: core.LangPHP, ModuleName: "text-tools"}
	if ported {
		m.Exports = []core.Export{{Name: "f", File: "src/Text.php", Line: 2}}
	}
	return m
}

func phpKeys(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestParityNamesAreLowerCasedAndThePortedFileIsLeftOut(t *testing.T) {
	root := t.TempDir()
	phpWriteTree(t, root, map[string]string{
		"src/Text.php":   "<?php\nclass TextTools {}\n",
		"src/Shapes.php": "<?php\ninterface Drawable {}\ntrait HasArea {}\nclass Circle {}\n",
	})
	got, err := phpProjectTypes(root, phpTypesManifest(true))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(phpKeys(got), []string{"circle", "drawable", "hasarea"}) {
		t.Fatalf("%v", got)
	}
	for _, path := range got {
		if path != filepath.Join(root, "src", "Shapes.php") {
			t.Errorf("%s", path)
		}
	}
}

func TestParityNothingPortedKeepsEveryFile(t *testing.T) {
	root := t.TempDir()
	phpWriteTree(t, root, map[string]string{"src/Text.php": "<?php\nclass TextTools {}\n", "src/Shapes.php": "<?php\nclass Circle {}\n"})
	got, err := phpProjectTypes(root, phpTypesManifest(false))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["texttools"] != filepath.Join(root, "src", "Text.php") || got["circle"] != filepath.Join(root, "src", "Shapes.php") {
		t.Fatalf("%v", got)
	}
}

func TestParityNamespacedNamesAreKeptWholeAndLowerCased(t *testing.T) {
	root := t.TempDir()
	phpWriteTree(t, root, map[string]string{"src/Text.php": "<?php\nnamespace App\\Util;\nclass TextTools {}\n"})
	got, err := phpProjectTypes(root, phpTypesManifest(false))
	if err != nil {
		t.Fatal(err)
	}
	if key := `app\util\texttools`; !reflect.DeepEqual(phpKeys(got), []string{key}) || got[key] != filepath.Join(root, "src", "Text.php") {
		t.Fatalf("%v", got)
	}
}

func TestParityTheFirstFileWinsWhenTwoDeclareTheSameName(t *testing.T) {
	root := t.TempDir()
	phpWriteTree(t, root, map[string]string{"src/B.php": "<?php\nclass Shared {}\n", "src/A.php": "<?php\nclass SHARED {}\n"})
	got, err := phpProjectTypes(root, phpTypesManifest(false))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["shared"] != filepath.Join(root, "src", "A.php") {
		t.Fatalf("%v", got)
	}
}

func TestParityTestFilesAndNonPHPFilesAreSkipped(t *testing.T) {
	root := t.TempDir()
	phpWriteTree(t, root, map[string]string{
		"src/Text.php":            "<?php\nclass TextTools {}\n",
		"tests/TextToolsTest.php": "<?php\nclass TextToolsTest {}\n",
		"notes.txt":               "class NotPhp {}\n",
	})
	got, err := phpProjectTypes(root, phpTypesManifest(false))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(phpKeys(got), []string{"texttools"}) {
		t.Fatalf("%v", got)
	}
}

func TestParityAnEmptyProjectHasNoTypes(t *testing.T) {
	got, err := phpProjectTypes(t.TempDir(), phpTypesManifest(false))
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
}

// diff_counts_a_case_whose_function_is_gone_as_missing (codegen_php.rs): the driver answers
// "missing" for a recorded function the wrapper no longer has, and diff counts it as failed and
// names it. As in the reference, the wrapper is the original unit itself, so no Go library is
// built (an empty file stands in for it).
func TestParityDiffCountsACaseWhoseFunctionIsGoneAsMissing(t *testing.T) {
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php is not installed")
	}
	root := t.TempDir()
	unit := "<?php\nfunction twice($x) { return $x * 2; }\n"
	phpWriteTree(t, root, map[string]string{"unit.php": unit})
	fns, _ := php.Read("unit.php", []byte(unit))
	m := &core.Manifest{Root: "..", Unit: "unit.php", Language: core.LangPHP, ModuleName: "unit-go", Exports: []core.Export{fns[0].Export}}
	dir := filepath.Join(root, "unit-go")
	phpWriteTree(t, dir, map[string]string{
		codegen.PHPWrapperPath(m):                      unit,
		core.CasesFile:                                 "{\"fn\":\"twice\",\"args\":[2],\"ok\":4}\n{\"fn\":\"gone\",\"args\":[1],\"ok\":1}\n",
		filepath.Join(build.Dir, build.LibraryFile(m)): "",
	})
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if err := build.Record(dir); err != nil {
		t.Fatal(err)
	}
	d, err := Diff(context.Background(), dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Total != 2 || d.Passed != 1 || d.Failed != 1 || !reflect.DeepEqual(d.Missing, []string{"gone"}) {
		t.Fatalf("%+v", d)
	}
}

// A recorded "undefined" argument for a required nullable parameter is passed as null, not
// dropped (upstream #1729): dropping it shifted the later arguments or raised ArgumentCountError.
func TestParity62PHPRequiredNullableParameterGetsNull(t *testing.T) {
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php is not installed")
	}
	root := t.TempDir()
	unit := "<?php\nfunction pick(?int $a, int $b) { return $a === null ? 'none' . $b : 'some' . $a; }\nfunction tail(int $a, ?int $b) { return $b === null ? 'none' : 'some'; }\n"
	phpWriteTree(t, root, map[string]string{"unit.php": unit})
	fns, _ := php.Read("unit.php", []byte(unit))
	m := &core.Manifest{Root: "..", Unit: "unit.php", Language: core.LangPHP, ModuleName: "unit-go"}
	for _, f := range fns {
		m.Exports = append(m.Exports, f.Export)
	}
	dir := filepath.Join(root, "unit-go")
	phpWriteTree(t, dir, map[string]string{
		codegen.PHPWrapperPath(m): unit,
		core.CasesFile: "{\"fn\":\"pick\",\"args\":[{\"$undefined\":true},7],\"ok\":\"none7\"}\n" +
			"{\"fn\":\"tail\",\"args\":[1,{\"$undefined\":true}],\"ok\":\"none\"}\n",
		filepath.Join(build.Dir, build.LibraryFile(m)): "",
	})
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if err := build.Record(dir); err != nil {
		t.Fatal(err)
	}
	d, err := Diff(context.Background(), dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Total != 2 || d.Passed != 2 {
		t.Fatalf("%+v", d)
	}
}
