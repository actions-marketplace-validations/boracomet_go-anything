package harness_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/c"
	_ "github.com/boracomet/go-anything/internal/lang/java"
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
	if err := build.Record(dir); err != nil {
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

// A C port that loops on one recorded case is stopped at the per-case limit and the case is
// named; the case after it still runs. Run for real: bridge, record, build the Go port, diff.
func TestParity62CPortThatLoopsOnOneCaseTimesOutAndNamesIt(t *testing.T) {
	need(t, "cc", "python3", "go")
	t.Setenv(harness.EnvCaseTimeout, "2")
	repo := t.TempDir()
	rubyWrite(t, repo, map[string]string{"src/spin.c": "int spin(int x) { return x + 1; }\n"})
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/spin.c", Lang: core.LangC})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	writePort(t, dir, "package port\n\nfunc Spin(x int64) (int64, error) {\n\tif x == 1 {\n\t\tfor {\n\t\t}\n\t}\n\treturn x + 1, nil\n}\n")
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5}); err != nil {
		t.Fatal(err)
	}
	cases := `{"fn":"spin","args":[1],"ok":2}` + "\n" + `{"fn":"spin","args":[5],"ok":6}` + "\n"
	rubyWrite(t, dir, map[string]string{core.CasesFile: cases})
	mustBuild(t, dir)
	d := diff(t, dir)
	if d.Total != 2 || d.Passed != 1 || d.Failed != 1 || d.Mismatches[0].Fn != "spin" {
		t.Fatalf("%s", describe(d))
	}
	if got := d.Mismatches[0].Actual.String(); !strings.Contains(got, "timed out") {
		t.Errorf("the mismatch should say the case timed out: %s", got)
	}
}

// A Java port that loops on one recorded case is stopped at the per-case limit and the case is
// named; the case after it still runs.
func TestParity62JavaPortThatLoopsOnOneCaseTimesOutAndNamesIt(t *testing.T) {
	need(t, "javac", "java", "go")
	t.Setenv(harness.EnvCaseTimeout, "3")
	repo := t.TempDir()
	rubyWrite(t, repo, map[string]string{"src/main/java/com/example/spin/Spin.java": "package com.example.spin;\n\npublic final class Spin {\n    private Spin() {}\n\n    public static int bump(int x) {\n        return x + 1;\n    }\n}\n"})
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/main/java/com/example/spin/", Lang: core.LangJava})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5}); err != nil {
		t.Fatal(err)
	}
	writePort(t, dir, "package port\n\nfunc Bump(x int64) (int64, error) {\n\tif x == 1 {\n\t\tfor {\n\t\t}\n\t}\n\treturn x + 1, nil\n}\n")
	rubyWrite(t, dir, map[string]string{core.CasesFile: `{"fn":"bump","args":[1],"ok":2}` + "\n" + `{"fn":"bump","args":[5],"ok":6}` + "\n"})
	mustBuild(t, dir)
	d := diff(t, dir)
	if d.Total != 2 || d.Passed != 1 || d.Failed != 1 || d.Mismatches[0].Fn != "bump" {
		t.Fatalf("%s", describe(d))
	}
	if got := d.Mismatches[0].Actual.String(); !strings.Contains(got, "timed out") {
		t.Errorf("the mismatch should say the case timed out: %s", got)
	}
}

// 5.2.0 (#1661, #1796): `--node-arg` and `--resolve-from` are refused on a module that is not TS/JS,
// before the original runs, as `--module` is.
func TestParity62PostNodeFlagsAreRefusedOnAnotherLanguage(t *testing.T) {
	need(t, "ruby")
	root := t.TempDir()
	lib := "module Hang\n  def self.ok(x)\n    x + 1\n  end\nend\n"
	m := &core.Manifest{Root: "..", Unit: "lib/hang.rb", Language: core.LangRuby, ModuleName: "hang-go",
		Exports: []core.Export{{Name: "ok", File: "lib/hang.rb"}}}
	dir := filepath.Join(root, "port")
	rubyWrite(t, root, map[string]string{"lib/hang.rb": lib})
	rubyWrite(t, dir, map[string]string{
		codegen.RubyWrapperFile(m):                     lib,
		core.CasesFile:                                 `{"fn":"ok","args":[1],"ok":2}` + "\n",
		filepath.Join(build.Dir, build.LibraryFile(m)): "",
	})
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if err := build.Record(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Diff(context.Background(), dir, core.DiffOptions{NodeArgs: []string{"--no-warnings"}}); err == nil || !strings.Contains(err.Error(), "--node-arg is for TS/JS") {
		t.Errorf("--node-arg: %v", err)
	}
	ctx, err := harness.ResolveFrom(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Diff(ctx, dir, core.DiffOptions{}); err == nil || !strings.Contains(err.Error(), "--resolve-from is for TS/JS") {
		t.Errorf("--resolve-from: %v", err)
	}
	if _, err := harness.Diff(context.Background(), dir, core.DiffOptions{}); err != nil {
		t.Errorf("no flag: %v", err)
	}
}
