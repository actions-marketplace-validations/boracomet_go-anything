package profile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// A Ruby workload under the tracer: the module function it spends its time in is the hot one,
// with its file and line, and the note says the run was traced.
func TestRubyWorkloadIsTraced(t *testing.T) {
	if _, err := exec.LookPath("ruby"); err != nil || testing.Short() {
		t.Skip("needs ruby")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "work.rb"), []byte("module Work\n  module_function\n\n  def busy(n)\n    (1..n).reduce(0) { |s, i| s + i * i }\n  end\nend\n"), 0o644)
	os.WriteFile(filepath.Join(root, "bench.rb"), []byte("require_relative \"work\"\n2_000.times { Work.busy(2_000) }\n"), 0o644)
	r, err := Profile(context.Background(), root, []string{"ruby", "bench.rb"}, core.LangRuby)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Hot) == 0 || r.Hot[0].Name != "busy" || r.Hot[0].File != "work.rb" || r.Hot[0].Line != 4 {
		t.Fatalf("%+v", r.Hot)
	}
	notes := r.Notes()
	traced := false
	for _, n := range notes {
		traced = traced || n == (rubyProfiler{}).Note()
	}
	if !traced {
		t.Errorf("notes %q", notes)
	}
}
