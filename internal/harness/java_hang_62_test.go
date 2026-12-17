package harness_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	_ "github.com/boracomet/go-anything/internal/lang/java"
)

// A Java port that loops on one recorded case is stopped at the per-case limit, the case is
// named, and the cases after it still run (upstream 6.2 Unreleased, the Java twin of the Ruby test).
func TestParity62JavaPortThatLoopsOnOneCaseTimesOutAndNamesIt(t *testing.T) {
	need(t, "javac", "java", "go")
	t.Setenv(harness.EnvCaseTimeout, "2")
	src := filepath.Join("..", "..", "testdata", "fixtures", "java")
	repo := filepath.Join(t.TempDir(), "repo")
	if err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	}); err != nil {
		t.Fatal(err)
	}
	p, err := core.PluginFor(core.LangJava)
	if err != nil {
		t.Fatal(err)
	}
	unit := "src/main/java/com/example/text/"
	ux, err := p.Exports(repo, unit)
	if err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: unit, Lang: core.LangJava, Name: "textkit-go"}, ux)
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 20}); err != nil {
		t.Fatal(err)
	}
	seven, err := jsonv.NumberLiteral("7")
	if err != nil {
		t.Fatal(err)
	}
	digit := &core.Case{Fn: "digit", Args: []jsonv.Value{jsonv.StringValue("7")}, OK: &seven}
	hang := *digit
	hang.Args = []jsonv.Value{jsonv.StringValue("hang")}
	var lines []byte
	for _, c := range []core.Case{*digit, hang, *digit} {
		lines = append(lines, c.Line()...)
		lines = append(lines, '\n')
	}
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), lines, 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(src, "go-port", "port.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	port := strings.ReplaceAll(string(data), "{{lib}}", "textkit_go")
	from := "func Digit(text string) (int64, error) {\n"
	if !strings.Contains(port, from) {
		t.Fatal("the port has no Digit")
	}
	port = strings.Replace(port, from, from+"\tif text == \"hang\" {\n\t\tfor {\n\t\t}\n\t}\n", 1)
	writePort(t, dir, port)
	mustBuild(t, dir)
	d := diff(t, dir)
	if d.Total != 3 || d.Passed != 2 || d.Failed != 1 || len(d.Mismatches) != 1 {
		t.Fatalf("%d/%d failed %d:%s", d.Passed, d.Total, d.Failed, describe(d))
	}
	m := d.Mismatches[0]
	if m.Fn != "digit" || !strings.Contains(m.Args.String(), "hang") || !strings.Contains(m.Actual.String(), "timed out") {
		t.Errorf("the looping case should be named and said to have timed out:%s", describe(d))
	}
}
