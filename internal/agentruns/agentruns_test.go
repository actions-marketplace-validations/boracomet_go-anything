package agentruns

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/measuretest"
)

func TestAPortCostsAllItsTurnsUpToTheOneThatPassed(t *testing.T) {
	repo := measuretest.CopyDemo(t, "py-textkit")
	module := filepath.Join(repo, "go", "textkit-go")
	used := func(in, out int64) *Tokens { return &Tokens{Input: in, Output: out, CacheRead: 1000} }
	for _, e := range []Entry{
		{Function: "wrap", Language: "python", Agent: "claude", Round: 1, Tokens: used(1, 10)},
		{Function: "wrap", Language: "python", Agent: "claude", Round: 1, Tokens: used(2, 20)}, // a second `go`
		{Function: "wrap", Language: "python", Finished: true},
		{Function: "wrap", Language: "python", Agent: "claude", Round: 1, Tokens: used(5, 5)}, // ported again
		{Function: "wrap", Language: "python", Agent: "other", Round: 2},
		{Function: "wrap", Language: "python", Finished: true},
		{Function: "wrap", Language: "python", Agent: "claude", Round: 1, Tokens: used(9, 9)}, // never passed
	} {
		if err := Record(module, "test", e); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(repo, filepath.FromSlash(File))
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); strings.Contains(text, repo) || !strings.Contains(text, `"module_dir":"go/textkit-go"`) {
		t.Error(text)
	}
	if err := os.WriteFile(file, append(data, "{torn\nnull\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	ports, unknown, err := Finished(repo)
	if err != nil || unknown != 1 {
		t.Errorf("%d %v", unknown, err)
	}
	want := []Port{{Module: "textkit-go", Function: "wrap", Language: "python", Rounds: 2, Tokens: Tokens{Input: 3, Output: 30, CacheRead: 2000}}}
	if !reflect.DeepEqual(ports, want) {
		t.Errorf("%+v", ports)
	}
	if ports, unknown, err := Finished(t.TempDir()); len(ports) != 0 || unknown != 0 || err != nil {
		t.Errorf("a repository without a record: %v %d %v", ports, unknown, err)
	}
	if err := Record(t.TempDir(), "test", Entry{}); err == nil {
		t.Error("recorded outside a port module")
	}
}
