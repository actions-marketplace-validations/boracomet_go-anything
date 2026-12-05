package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/ruby"
)

// The `#[cfg(test)]` tests of rust-anything's src/codegen_ruby.rs that concern the wrapper. The
// shadow's tests are in internal/harness/parity_ruby_test.go (the shadow package imports this
// one); the tests of the Rust extension's lib.rs and rbconv.rs have no Go counterpart.

// rubyUnit writes one Ruby file under a temporary root and returns the root and a manifest of its
// module functions.
func rubyUnit(t *testing.T, rel, src string) (string, *core.Manifest) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Unit: rel, Language: core.LangRuby, ModuleName: "textkit" + core.ModuleSuffix}
	for _, f := range ruby.FileExports(rel, []byte(src)) {
		m.Exports = append(m.Exports, f.Export)
	}
	return root, m
}

// lib_rs_resolves_namespaced_ruby_exceptions: the error the port returns as "Class: message" is
// raised as that class, found through its `::` path (the reference's `resolve_exception`; here the
// wrapper's `error`, run with the real ruby).
func TestParityLibRsResolvesNamespacedRubyExceptions(t *testing.T) {
	if _, err := exec.LookPath("ruby"); err != nil {
		t.Skip("ruby is not installed")
	}
	src := "module Textkit\n  module Nums\n    class ParseError < StandardError; end\n\n    def self.digit(text)\n      text\n    end\n  end\nend\n"
	root, m := rubyUnit(t, "lib/textkit/nums.rb", src)
	w, err := RubyWrapper(m, root)
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(root, "textkit_go.rb")
	if err := os.WriteFile(wrapper, w, 0o644); err != nil {
		t.Fatal(err)
	}
	script := `require ARGV[0]
load ARGV[1]
n = ` + RubyNative(m) + `
["Textkit::Nums::ParseError: not a digit", "ArgumentError: bad", "No::Such: gone", "plain text"].each do |text|
  e = n.error(text)
  puts "#{e.class}|#{e.message}"
end
`
	out, err := exec.Command("ruby", "-e", script, filepath.Join(root, "lib/textkit/nums.rb"), wrapper).CombinedOutput()
	want := "Textkit::Nums::ParseError|not a digit\nArgumentError|bad\nRuntimeError|No::Such: gone\nRuntimeError|plain text\n"
	if err != nil || string(out) != want {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The parameter list the wrapper writes again keeps a default's parentheses (the codegen half of
// lang/ruby.rs's a_default_in_parentheses_keeps_its_parentheses).
func TestParityTheRubyWrapperKeepsADefaultInParentheses(t *testing.T) {
	src := "module Pad\n  def self.left(text, width = (4 * 2))\n    text.rjust(width)\n  end\n  " +
		"def self.right text, width = (4 * 2)\n    text.ljust(width)\n  end\n\n  " +
		"def self.slugify(text, sep = \"-\", max: nil)\n    text\n  end\nend\n"
	root, m := rubyUnit(t, "lib/pad.rb", src)
	w, err := RubyWrapper(m, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"def left(text, width = (4 * 2))", "def right(text, width = (4 * 2))", `def slugify(text, sep = "-", max: nil)`} {
		if !strings.Contains(string(w), want) {
			t.Errorf("no %q in\n%s", want, w)
		}
	}
}

// ::GoPanic is the class the Ruby wrapper raises on a Go panic and the drivers rescue, so a
// module function of an original module named GoPanic is refused instead of taking its place.
// A method named GoPanic, or a module GoPanic nested in another, does not clash.
func TestTheRubyWrapperRefusesAModuleNamedGoPanic(t *testing.T) {
	root, m := rubyUnit(t, "lib/go_panic.rb", "module GoPanic\n  def self.f(text)\n    text\n  end\nend\n")
	if _, err := RubyWrapper(m, root); err == nil || !strings.Contains(err.Error(), "GoPanic is the class the Ruby wrapper raises") {
		t.Fatal(err)
	}
	root, m = rubyUnit(t, "lib/nested.rb", "module Textkit\n  module GoPanic\n    def self.GoPanic(text)\n      text\n    end\n  end\nend\n")
	if _, err := RubyWrapper(m, root); err != nil {
		t.Fatal(err)
	}
}
