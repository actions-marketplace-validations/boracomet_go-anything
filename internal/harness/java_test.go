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
	_ "github.com/boracomet/go-anything/internal/lang/java"
)

// The Java fixture (testdata/fixtures/java: rust-anything's tests/fixtures/java plus
// Effects.java) through the loop with the real JDK: record, a correct Go port matches every
// case through the FFM wrapper, and planted wrong ports are refused where they go wrong.
func TestJavaEndToEnd(t *testing.T) {
	need(t, "javac", "java", "go")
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
	if err != nil || len(ux.Exports) != 13 {
		t.Fatalf("%v %+v", err, ux)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: unit, Lang: core.LangJava, Name: "textkit-go"}, ux)
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 40})
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := core.ReadCases(dir)
	var sawAfter, sawStdout, sawChecked bool
	for _, c := range cases {
		sawAfter = sawAfter || (c.Fn == "exclaimAll" && c.ArgsAfter != nil)
		sawStdout = sawStdout || (c.Fn == "shout" && c.Stdout != nil)
		sawChecked = sawChecked || (c.Fn == "hexByte" && c.ErrorType != nil && *c.ErrorType == "BadInputException")
	}
	if rec.Cases < 300 || !sawAfter || !sawStdout || !sawChecked {
		t.Fatalf("recorded %d: args_after %v, stdout %v, checked %v", rec.Cases, sawAfter, sawStdout, sawChecked)
	}
	data, err := os.ReadFile(filepath.Join(src, "go-port", "port.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	correct := strings.ReplaceAll(string(data), "{{lib}}", "textkit_go")
	writePort(t, dir, correct)
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))
	for _, c := range []struct{ name, from, to, fn, channel string }{
		{"a mutator that does not change its argument", "\t\t(*words)[i] += \"!\"\n", "\t\t_ = i\n", "exclaimAll", "arguments after the call"},
		{"a printer that does not print", "\tstdout.WriteString(up + \"\\n\")\n", "", "shout", "stdout"},
		{"the wrong exception class", `"ParseException: not a digit"`, `"IllegalStateException: not a digit"`, "digit", "throw"},
		{"Go's 64-bit int where Java wraps at 32", "\tvar h int32\n\tfor _, c := range units(text) {\n\t\th = 31*h + int32(c)", "\tvar h int64\n\tfor _, c := range units(text) {\n\t\th = 31*h + int64(c)", "hash", "return vs throw"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(correct, c.from) {
				t.Fatalf("the correct port has no %q", c.from)
			}
			writePort(t, dir, strings.Replace(correct, c.from, c.to, 1))
			mustBuild(t, dir)
			d := diff(t, dir)
			if d.Failed == 0 {
				t.Fatal("diff passed a wrong port")
			}
			for _, m := range d.Mismatches {
				if m.Fn != c.fn || !strings.Contains("|"+c.channel+"|", "|"+m.At.Channel+"|") {
					t.Fatalf("refused %s at %s, want %s at %s:%s", m.Fn, m.At.Channel, c.fn, c.channel, describe(d))
				}
			}
		})
	}
}
