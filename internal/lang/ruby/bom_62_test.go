package ruby

import "testing"

// A UTF-8 byte order mark at the start of a source file must not hide its first line (upstream #1165).
func TestParity62RubySourceWithBOM(t *testing.T) {
	src := "\xEF\xBB\xBFmodule M\n  def self.f(x)\n    x + 1\n  end\nend\n"
	fns := FileExports("m.rb", []byte(src))
	if len(fns) != 1 || fns[0].Name != "f" || fns[0].Blocker != "" {
		t.Fatalf("%+v", fns)
	}
}
