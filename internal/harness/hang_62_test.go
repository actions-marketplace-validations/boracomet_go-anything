package harness_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// A Ruby port that loops on one recorded case is stopped at the per-case limit and the case is
// named; the cases after it still run (upstream 6.2 Unreleased: diff stops a looping port).
func TestParity62RubyPortThatLoopsOnOneCaseTimesOutAndNamesIt(t *testing.T) {
	need(t, "ruby")
	t.Setenv(harness.EnvCaseTimeout, "1")
	root := t.TempDir()
	lib := "module Hang\n  def self.spin(x)\n    loop { x += 1 }\n  end\n  def self.ok(x)\n    x + 1\n  end\nend\n"
	m := &core.Manifest{Root: "..", Unit: "lib/hang.rb", Language: core.LangRuby, ModuleName: "hang-go",
		Exports: []core.Export{{Name: "spin", File: "lib/hang.rb"}, {Name: "ok", File: "lib/hang.rb"}}}
	dir := filepath.Join(root, "port")
	rubyWrite(t, root, map[string]string{"lib/hang.rb": lib})
	rubyWrite(t, dir, map[string]string{
		codegen.RubyWrapperFile(m):                     lib,
		core.CasesFile:                                 `{"fn":"spin","args":[1],"ok":2}` + "\n" + `{"fn":"ok","args":[1],"ok":2}` + "\n",
		filepath.Join(build.Dir, build.LibraryFile(m)): "",
	})
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	d, err := harness.Diff(context.Background(), dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Total != 2 || d.Passed != 1 || d.Failed != 1 || d.Mismatches[0].Fn != "spin" {
		t.Fatalf("%+v", d)
	}
	if got := d.Mismatches[0].Actual.String(); !strings.Contains(got, "timed out") {
		t.Errorf("the mismatch should say the case timed out: %s", got)
	}
}
