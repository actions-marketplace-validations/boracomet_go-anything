package harness_test

import (
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
)

// The Ruby (magnus), PHP (FFI) and stub tests of rust-anything's tests/native.rs, and the Rust
// counterparts of its Go-source stub tests (Go is the target here; Rust is the source language
// whose panics a Go stub must not pass for).

// native.rs: unported_stubs_never_match_a_ruby_runtime_error.
func TestParityNativeUnportedStubsNeverMatchARubyRuntimeError(t *testing.T) {
	need(t, "ruby", "go")
	root := pnatProject(t, "stubs-ruby", map[string]string{
		"shout.gemspec": "",
		"lib/shout.rb":  "module Shout\n  def self.shout(s)\n    raise \"empty\" if s.empty?\n    s + \"!\"\n  end\nend\n",
	})
	pnatStubsFail(t, root, "lib/shout.rb", "shout-ruby-go")
}

// pnatRustProject is a cargo package with no dependencies whose lib.rs declares mod name.
func pnatRustProject(t *testing.T, name, mod, src string) string {
	t.Helper()
	need(t, "cargo", "rustc", "go")
	// The tests' own cargo home and target folder: never the user's.
	cargo := t.TempDir()
	t.Setenv("CARGO_HOME", filepath.Join(cargo, "home"))
	t.Setenv("CARGO_TARGET_DIR", filepath.Join(cargo, "target"))
	return pnatProject(t, name, map[string]string{
		"Cargo.toml":         "[package]\nname = \"" + name + "\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\n",
		"src/lib.rs":         "pub mod " + mod + ";\n",
		"src/" + mod + ".rs": src,
	})
}

// native.rs: unported_stubs_never_match_a_go_panic, with Rust as the source language: a Go stub's
// panic must not match a recorded Rust panic.
func TestParityNativeUnportedStubsNeverMatchARustPanic(t *testing.T) {
	root := pnatRustProject(t, "shout", "shout",
		"pub fn shout(s: String) -> String {\n    if s.is_empty() {\n        panic!(\"empty\");\n    }\n    s + \"!\"\n}\n")
	pnatStubsFail(t, root, "src/shout.rs", "shout-rust-go")
}

// native.rs: unported_stubs_never_match_a_go_panic_on_the_json_path: a u64 parameter, which
// crosses as JSON rather than a typed entry point, with Rust as the source language.
func TestParityNativeUnportedStubsNeverMatchARustPanicOnTheJSONPath(t *testing.T) {
	root := pnatRustProject(t, "bang", "bang",
		"pub fn bang(n: u64) -> String {\n    if n == 0 {\n        panic!(\"zero\");\n    }\n    \"!\".to_string()\n}\n")
	pnatStubsFail(t, root, "src/bang.rs", "bang-go")
}

// native.rs: magnus_extension_changes_the_callers_arguments_and_prints_through_the_caller.
func TestParityNativeRubyChangesTheCallersArgumentsAndPrints(t *testing.T) {
	need(t, "ruby", "go")
	root := pnatProject(t, "magnus-effects", map[string]string{"fx.rb": "module Fx\n" +
		"  # @param xs [Array<Integer>]\n  # @return [nil]\n  def self.sort_in_place(xs)\n    xs.sort!\n    nil\n  end\n\n" +
		"  # @param s [String]\n  # @return [Integer]\n  def self.mark(s)\n    s << \"!\"\n    s.length\n  end\n\n" +
		"  # @param s [String]\n  # @return [Integer]\n  def self.say(s)\n    puts s\n    s.length\n  end\nend\n"})
	dir := pnatBridge(t, root, "fx.rb", bridge.Options{})
	if rec := pnatRecord(t, dir, 30, ""); rec.Cases == 0 {
		t.Fatalf("%+v", rec)
	}
	stubs := pnatPort(t, dir)
	pnatFill(t, dir, map[string]string{
		"sort_in_place": "slices.Sort(*xs)\n\treturn nil",
		"mark":          "*s += \"!\"\n\treturn int64(utf8.RuneCountInString(*s)), nil",
		"say":           "stdout.WriteString(s + \"\\n\")\n\treturn int64(utf8.RuneCountInString(s)), nil",
	}, "slices", "unicode/utf8")
	pnatAllMatch(t, pnatBuildDiff(t, dir))
	writePort(t, dir, stubs)
	pnatFill(t, dir, map[string]string{
		"sort_in_place": "_ = xs\n\treturn nil",
		"mark":          "return int64(utf8.RuneCountInString(*s)) + 1, nil",
		"say":           "_ = stdout\n\treturn int64(utf8.RuneCountInString(s)), nil",
	}, "unicode/utf8")
	if got := pnatFailing(pnatBuildDiff(t, dir)); len(got) != 3 || got[0] != "mark" || got[1] != "say" || got[2] != "sort_in_place" {
		t.Fatalf("a no-op port failed %v, want [mark say sort_in_place]", got)
	}
}

// native.rs: php_ffi_library_changes_the_callers_reference_and_prints_through_the_caller.
func TestParityNativePHPChangesTheCallersReferenceAndPrints(t *testing.T) {
	need(t, "php", "go")
	root := pnatProject(t, "php-effects", map[string]string{"fx.php": "<?php\n\n/**\n * @param int[] $xs\n */\n" +
		"function sort_in_place(array &$xs): void\n{\n    sort($xs);\n}\n\n" +
		"function say(string $s): int\n{\n    echo $s, \"\\n\";\n    return strlen($s);\n}\n"})
	pnatEffects(t, root, "fx.php", []string{"say", "sort_in_place"},
		"slices.Sort(*xs)\n\treturn nil", "stdout.WriteString(s + \"\\n\")\n\treturn int64(len(s)), nil", "slices")
}
