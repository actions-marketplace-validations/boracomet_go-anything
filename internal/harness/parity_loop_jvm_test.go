package harness_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// Java and C# tests of rust-anything's tests/loop.rs that the end-to-end tests of
// java_test.go, kotlin_test.go and csharp_e2e_test.go do not already cover.

// loop.rs: java_record_reads_classpath_for_classes_outside_the_tree: a unit that imports a
// class compiled outside the repository cannot be recorded until CLASSPATH names it, and the
// error says so.
func TestParityLoopJavaRecordReadsClasspathForClassesOutsideTheTree(t *testing.T) {
	need(t, "javac", "java", "go")
	tmp := t.TempDir()
	repo, deps := filepath.Join(tmp, "repo"), filepath.Join(tmp, "deps")
	for path, text := range map[string]string{
		filepath.Join(deps, "dep", "Fill.java"): "package dep;\n\npublic final class Fill {\n    public static String left(String s, int n) {\n" +
			"        StringBuilder b = new StringBuilder();\n        for (int i = s.length(); i < n; i++) b.append('.');\n" +
			"        return b.append(s).toString();\n    }\n}\n",
		filepath.Join(repo, "src/main/java/com/example/pad/Pads.java"): "package com.example.pad;\n\nimport dep.Fill;\n\npublic final class Pads {\n" +
			"    public static String pad(String s, int n) {\n        return Fill.left(s, n);\n    }\n}\n",
	} {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	javac := exec.Command("javac", "-d", "classes", "dep/Fill.java")
	javac.Dir = deps
	if out, err := javac.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/main/java/com/example/pad/", Out: filepath.Join(tmp, "pad-go"), Name: "pad-go"})
	if err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(tmp, "inputs.jsonl")
	os.WriteFile(inputs, []byte("{\"fn\": \"pad\", \"args\": [\"ab\", 4]}\n"), 0o644)
	t.Setenv("CLASSPATH", "")
	_, err = harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Inputs: inputs})
	if err == nil || !strings.Contains(err.Error(), "Set CLASSPATH") {
		t.Fatalf("record without CLASSPATH: %v", err)
	}
	t.Setenv("CLASSPATH", filepath.Join(deps, "classes"))
	if _, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Inputs: inputs}); err != nil {
		t.Fatalf("record with CLASSPATH: %v", err)
	}
	cases, _ := os.ReadFile(filepath.Join(out.ModuleDir, core.CasesFile))
	if !strings.Contains(string(cases), `"..ab"`) {
		t.Fatalf("no call returned \"..ab\":\n%s", cases)
	}
}

// loop.rs: csharp_value_tuples_bridge_record_and_diff: a value tuple crosses as a JSON array of
// its values (not {"Item1": ...}), both ways, and an array of the wrong length or an object is not
// made into one.
func TestParityLoopCSharpValueTuplesBridgeRecordAndDiff(t *testing.T) {
	need(t, "dotnet", "go")
	root := pnatProject(t, "csharp-tuple", map[string]string{
		"tuple.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\"></Project>\n",
		"Tuple.cs": "public static class Measure\n{\n" +
			"    public static (int Count, int Width) Sizes(string s) { return (s.Length, s.Length * 2); }\n" +
			"    public static double Area((double W, double H) box) { return box.W * box.H; }\n" +
			"    public static (int, string) Pair(int n) { return (n, \"n\" + n); }\n}\n",
	})
	dir := pnatBridge(t, root, "Tuple.cs", bridge.Options{Name: "tuple-go"})
	inputs := filepath.Join(root, "inputs.jsonl")
	os.WriteFile(inputs, []byte("{\"fn\":\"Area\",\"args\":[[2.5, 4]]}\n{\"fn\":\"Area\",\"args\":[[0, 0]]}\n"+
		"{\"fn\":\"Area\",\"args\":[[3]]}\n{\"fn\":\"Area\",\"args\":[[1, 2, 3]]}\n{\"fn\":\"Area\",\"args\":[{\"W\":1,\"H\":2}]}\n"+
		"{\"fn\":\"Pair\",\"args\":[7]}\n{\"fn\":\"Sizes\",\"args\":[\"hi\"]}\n"), 0o644)
	if rec := pnatRecord(t, dir, 40, inputs); rec.Cases <= 20 {
		t.Fatalf("%+v", rec)
	}
	data, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	cases := string(data)
	has := func(fn string, parts ...string) bool {
		for _, l := range strings.Split(cases, "\n") {
			if !strings.HasPrefix(l, "{\"fn\":\""+fn+"\"") {
				continue
			}
			all := true
			for _, p := range parts {
				all = all && strings.Contains(l, p)
			}
			if all {
				return true
			}
		}
		return false
	}
	if !has("Area", `"args":[[2.5,4]]`, `"ok":10`) {
		t.Errorf("no Area([2.5, 4]) = 10:\n%s", cases)
	}
	for _, args := range []string{`[[3]]`, `[[1,2,3]]`, `[{"W":1,"H":2}]`} {
		if has("Area", `"args":`+args, `"ok":`) {
			t.Errorf("%s was made into a tuple:\n%s", args, cases)
		}
	}
	if !has("Sizes", `"ok":[`) || !has("Pair", `"ok":[`) || strings.Contains(cases, "Item1") {
		t.Errorf("a tuple did not record as the array of its values:\n%s", cases)
	}
	writePort(t, dir, `package port

import (
	"errors"
	"strconv"
	"unicode/utf16"

	"tuple_go/goany"
)

func Sizes(s string) (goany.Value, error) {
	n := int64(len(utf16.Encode([]rune(s))))
	return goany.Array(goany.Int(n), goany.Int(n*2)), nil
}

func Area(box goany.Value) (float64, error) {
	items := box.Items()
	if len(items) != 2 {
		return 0, errors.New("not a tuple")
	}
	w, _ := items[0].AsFloat()
	h, _ := items[1].AsFloat()
	return w * h, nil
}

func Pair(n int64) (goany.Value, error) {
	return goany.Array(goany.Int(n), goany.Str("n"+strconv.FormatInt(n, 10))), nil
}
`)
	pnatAllMatch(t, pnatBuildDiff(t, dir))
}
