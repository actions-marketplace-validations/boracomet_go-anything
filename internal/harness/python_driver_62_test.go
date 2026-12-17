package harness

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func TestParity62PythonDriverMutationsSurrogatesAndNestedSet(t *testing.T) {
	if _, err := exec.LookPath(python()); err != nil {
		t.Skip("python not installed")
	}
	dir := t.TempDir()
	mod := filepath.Join(dir, "m.py")
	src := strings.Join([]string{
		"def reorder(d):",
		"    k = next(iter(d))",
		"    v = d.pop(k)",
		"    d[k] = v",
		"    return len(d)",
		"",
		"def flip_bool(xs):",
		"    xs[0] = True",
		"    return len(xs)",
		"",
		"def nested_set_size(s):",
		"    return sum(len(x) for x in s)",
		"",
		"def print_surrogate(x):",
		"    print('hi ' + chr(0xdfff))",
		"    return x",
		"",
		"def raise_surrogate(x):",
		"    raise ValueError('bad ' + chr(0xdfff))",
	}, "\n") + "\n"
	if err := os.WriteFile(mod, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	portDir := filepath.Join(dir, "go", "m-go")
	if err := os.MkdirAll(portDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{
		Language: core.LangPython,
		Root:     "../..",
		Exports: []core.Export{
			{Name: "reorder", File: "m.py"},
			{Name: "flip_bool", File: "m.py"},
			{Name: "nested_set_size", File: "m.py"},
			{Name: "print_surrogate", File: "m.py"},
			{Name: "raise_surrogate", File: "m.py"},
		},
	}
	mustJSON := func(s string) jsonv.Value {
		v, err := jsonv.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	inputs := []recording.Input{
		{Fn: "reorder", Args: []jsonv.Value{mustJSON(`{"a":1,"b":2}`)}},
		{Fn: "flip_bool", Args: []jsonv.Value{mustJSON(`[1]`)}},
		{Fn: "nested_set_size", Args: []jsonv.Value{mustJSON(`{"$set":[{"$set":[1,2]}]}`)}},
		{Fn: "print_surrogate", Args: []jsonv.Value{mustJSON(`1`)}},
		{Fn: "raise_surrogate", Args: []jsonv.Value{mustJSON(`1`)}},
	}
	outs, err := runSide(context.Background(), portDir, m, original, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := outs[0].Result.Get("args_after"); !ok {
		t.Fatalf("dict insertion order mutation missed: %s", outs[0].Result.String())
	}
	if _, ok := outs[1].Result.Get("args_after"); !ok {
		t.Fatalf("int-vs-bool mutation missed: %s", outs[1].Result.String())
	}
	if okVal, ok := outs[2].Result.Get("ok"); !ok || okVal.String() != "2" {
		t.Fatalf("nested set failed: %+v", outs[2])
	}
	if stdout, ok := outs[3].Result.Get("stdout"); !ok || !strings.Contains(stdout.Str(), "\ufffd") {
		t.Fatalf("lone surrogate stdout not converted to U+FFFD: %+v", outs[3])
	}
	if errVal, ok := outs[4].Result.Get("error"); !ok || !strings.Contains(errVal.Str(), "\ufffd") {
		t.Fatalf("lone surrogate error not converted to U+FFFD: %+v", outs[4])
	}
	_ = json.Valid
}
