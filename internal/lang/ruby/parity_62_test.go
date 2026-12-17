package ruby

import (
	"github.com/boracomet/go-anything/internal/lang"
	"reflect"
	"strings"
	"testing"
)

// Upstream 5.2.0..6.2.0 Ruby effects fixes: #2204, #2158, #1970, #1969, #1568, #1546, #1519, #1380.
func TestParity62RubyEnvironmentAndClockReads(t *testing.T) {
	for _, body := range []string{"ARGV.size + x", "$PROGRAM_NAME + x", "$0 + x", "File.realpath(x)", "Pathname.pwd.to_s + x",
		"Pathname.getwd.to_s + x", "Process.ppid + x", "Process.euid + x", "Process.gid + x", "Process.egid + x",
		"Process.groups.size + x", "Dir.getwd + x", "File.expand_path(x)", "File.absolute_path(x)", "$$ + x"} {
		if r := reason([]string{"x"}, "def self.f(x)\n  "+body+"\nend"); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, body := range []string{"DateTime.now", "::DateTime.now", "Time.current", "Process.clock_gettime(Process::CLOCK_MONOTONIC)",
		"rand 1..6", "rand < 0.5", "rand * 10", "rand", "Kernel.rand(6)"} {
		if r := reason(nil, "def self.f\n  "+body+"\nend\n"); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, body := range []string{"Time.current_offset", "DateTime.now?", "Foo::DateTime.now", "MyTime.current", "brand", "rand_seed",
		"x.rand", "Foo.rand 6", "rand: 1", ":rand", "SecureRandomHelper.go", "ARGVS", "Dir.getwdx"} {
		if r := reason(nil, "def self.f\n  "+body+"\nend\n"); strings.Contains(r, "clock") || strings.Contains(r, "environment") {
			t.Errorf("%s should not be a read: %q", body, r)
		}
	}
	// Longer names are not prints or environment reads; a `=begin` block is not code.
	for _, body := range []string{"STDOUT_PATH + x", "$stdout_orig + x", "SecureRandomHelper.go(x)", "x\n=begin\nENV['A'] Time.now puts 1 $stderr\n=end"} {
		if r := reason([]string{"x"}, "def self.f(x)\n  "+body+"\nend"); r != "" {
			t.Errorf("%s: %q", body, r)
		}
	}
}

func TestParity62RubyScanSkipsBlockCommentsAndReadsBareRand(t *testing.T) {
	src := "module M\n=begin\nENV['A']\nTime.now\n=end\n  def self.f\n    rand 1..6\n  end\nend\n"
	facts := scanFile(src)
	n := 0
	for _, lines := range facts.Risks {
		n += len(lines)
	}
	if n != 1 {
		t.Errorf("want only the bare rand on line 7: %+v", facts.Risks)
	}
}

// #1380 constant defaults stay in Ruby; #699 a comment in the parameter list is no parameter; #1568
// printf/putc/p print, a local `p` does not; numeric literals with `_` or a radix prefix.
func TestParity62RubyDefaultsCommentsAndPrinters(t *testing.T) {
	src := "module M\n  SEP = '-'\n" +
		"  def self.a(x, sep = SEP)\n    x + sep\n  end\n" +
		"  def self.b(x, o = Core::SEP)\n    x\n  end\n" +
		"  def self.lit(x, s = 'A-B', n = 1_000, h = 0xff, f = 1_000.5)\n    x\n  end\n" +
		"  def self.c(x, # why\n            y = 1)\n    x\n  end\n" +
		"  def self.pr(x)\n    printf('%d', x)\n  end\n" +
		"  def self.pc(x)\n    putc 65\n  end\n" +
		"  def self.pp1(x)\n    p x\n  end\n" +
		"  def self.local(x)\n    p = 1\n    x + p\n  end\nend\n"
	got := map[string]lang.Fn{}
	for _, f := range FileExports("m.rb", []byte(src)) {
		got[f.Name] = f
	}
	for _, n := range []string{"a", "b"} {
		if !strings.Contains(got[n].Blocker, "default that names") {
			t.Errorf("%s: %q", n, got[n].Blocker)
		}
	}
	for _, n := range []string{"lit", "c", "pr", "pc", "pp1", "local"} {
		if got[n].Blocker != "" {
			t.Errorf("%s: %q", n, got[n].Blocker)
		}
	}
	if len(got["c"].Params) != 2 {
		t.Errorf("comment read as a parameter: %+v", got["c"].Params)
	}
	for n, want := range map[string]bool{"pr": true, "pc": true, "pp1": true, "local": false} {
		if got[n].Prints != want {
			t.Errorf("%s prints=%v", n, got[n].Prints)
		}
	}
	if ty := got["lit"].Params[3].TSType; ty != "int" {
		t.Errorf("0xff: %q", ty)
	}
}

func TestParityRuntimeGroupsMultilineGemCallsAndParenthesizedVisibility(t *testing.T) {
	deps, dev := gemNames("group :production do\ngem(\n 'rack'\n)\nend\ngroup :test do\ngem(\n 'rspec'\n)\nend")
	if !reflect.DeepEqual(deps, []string{"rack"}) || !reflect.DeepEqual(dev, []string{"rspec"}) {
		t.Errorf("deps %v dev %v", deps, dev)
	}
	deps, dev = gemNames("group :default do\n gem 'a'\nend\ngroup 'production' do\n gem 'b'\nend\ngroup :development, :production do\n gem 'c'\nend")
	if !reflect.DeepEqual(deps, []string{"a", "b"}) || !reflect.DeepEqual(dev, []string{"c"}) {
		t.Errorf("deps %v dev %v", deps, dev)
	}
	for _, src := range []string{
		"module Demo\nextend self\nprivate()\ndef hidden(v); v; end\npublic()\ndef visible(v); v; end\nend",
		"class Demo\n  class << self\n    def visible(v); v; end\n    private()\n    def hidden(v); v; end\n  end\nend",
	} {
		f := FileExports("m.rb", []byte(src))
		if len(f) != 1 || !strings.Contains(f[0].Name, "visible") {
			t.Errorf("%q: %+v", src, f)
		}
	}
}

func TestParityYardBooleanPairsAreOneBoolean(t *testing.T) {
	for in, want := range map[string]string{"true, false": "boolean", "TrueClass, FalseClass": "boolean", "String, nil": "string | undefined", "Integer, nil": "int | undefined"} {
		if got := yardToTS(in); got != want {
			t.Errorf("yardToTS(%q) = %q, want %q", in, got, want)
		}
	}
}
