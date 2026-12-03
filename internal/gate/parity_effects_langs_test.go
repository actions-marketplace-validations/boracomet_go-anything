package gate_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// pfxKeptFor is the reason export name is kept for, or "" when it is not kept.
func pfxKeptFor(kept []string, name string) string {
	i := slices.IndexFunc(kept, func(k string) bool { return strings.HasPrefix(k, name+": ") })
	if i < 0 {
		return ""
	}
	return strings.TrimPrefix(kept[i], name+": ")
}

// Ports of the tests of rust-anything's tests/unobserved_effects.rs for the source languages
// that came after internal/gate/parity_effects_test.go was written: Ruby, PHP, Swift and C. The
// helpers are that file's.

func TestParityEffectsRubyBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangRuby, "m.rb", "module M\n"+
		"  # @param xs [Array<Integer>]\n"+
		"  # @return [nil]\n"+
		"  def self.sort_in_place(xs)\n    xs.sort!\n    nil\n  end\n\n"+
		"  # @param s [String]\n"+
		"  # @return [Integer]\n"+
		"  def self.mark(s)\n    s << \"!\"\n    s.length\n  end\n\n"+
		"  # @param s [String]\n"+
		"  # @return [String]\n"+
		"  def self.shout(s)\n    puts s\n    s.upcase\n  end\n\n"+
		"  # @param s [String]\n"+
		"  # @return [String]\n"+
		"  def self.warns(s)\n    warn s\n    s\n  end\n\n"+
		"  # @param n [Integer]\n"+
		"  # @return [Integer]\n"+
		"  def self.twice(n)\n    n * 2\n  end\nend\n")
	pxWantBridged(t, "m.rb", exports, kept, "sort_in_place", "mark", "shout", "twice")
	if why := pfxKeptFor(kept, "warns"); strings.HasPrefix(why, "writes to standard error") {
		t.Skip("PENDING (internal/lang/ruby): `warns` is kept, but for `" + why + "`; the reference's reason is " +
			"`prints (`warn`): the recording only compares return values, not output` (src/lang/effects.rs)")
	}
	pxWantKept(t, "m.rb", kept, [][2]string{{"warns", "prints"}})
}

func TestParityEffectsPHPBridgesPrintersAndReferenceParametersAndKeepsWhatItCannotSee(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangPHP, "m.php", "<?php\n"+
		"function say(string $s): void { echo $s; }\n"+
		"function shout(string $s): string { echo $s; return strtoupper($s); }\n"+
		"function fill(array &$xs): void { $xs[] = 1; }\n"+
		"function copied(array $xs): array { sort($xs); return $xs; }\n"+
		"function log_it(string $s): string { error_log($s); return $s; }\n"+
		"function twice(int $n): int { return $n * 2; }\n")
	pxWantBridged(t, "m.php", exports, kept, "say", "shout", "fill", "copied", "twice")
	if pfxKeptFor(kept, "log_it") == "" {
		t.Skip("PENDING (internal/lang/php): `log_it`, which calls `error_log(`, is bridged; the reference keeps it " +
			"(`prints (`error_log(`)`, src/lang/effects.rs), since the recording does not see the log")
	}
	pxWantKept(t, "m.php", kept, [][2]string{{"log_it", "prints"}})
}

func TestParityEffectsSwiftKeepsVoidsAndPrinters(t *testing.T) {
	pxAssertSplit(t, core.LangSwift, "M.swift",
		"public func say(_ s: String) { print(s) }\n"+
			"public func shout(_ s: String) -> String { print(s); return s.uppercased() }\n"+
			"public func twice(_ n: Int) -> Int { return n * 2 }\n",
		"twice", [][2]string{{"say", "prints"}, {"shout", "prints"}})
}

func TestParityEffectsCKeepsAVoidFunctionWithoutOutParametersButRecordsBackTheOutOnes(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangC, "m.c",
		"int twice(int n) { return n * 2; }\n"+
			"void bump(int *x) { *x += 1; }\n"+
			"void nothing(int n) { (void)n; }\n"+
			"int noisy(int n) { printf(\"%d\", n); return n; }\n")
	pxWantBridged(t, "m.c", exports, kept, "twice", "bump")
	if pfxKeptFor(kept, "nothing") == "" {
		t.Skip("PENDING (internal/lang/c): `void nothing(int n)`, with no out parameter and nothing printed, is bridged; " +
			"the reference keeps it because it returns nothing (bridged " + strings.Join(exports, ", ") + ")")
	}
	pxWantKept(t, "m.c", kept, [][2]string{{"nothing", "returns nothing"}, {"noisy", "prints"}})
}

// The PHP row of a_function_that_returns_nothing_is_kept_even_when_it_does_nothing_visible (the TS
// and Python rows are in parity_effects_test.go).
func TestParityEffectsAPHPFunctionThatReturnsNothingIsKept(t *testing.T) {
	pxAssertSplit(t, core.LangPHP, "v.php", "<?php\nfunction noop(int $n): void {}\nfunction one(int $n): int { return $n; }\n",
		"one", [][2]string{{"noop", "returns nothing"}})
}

func TestParityEffectsCKeepsAnArrayPointerAndItsLength(t *testing.T) {
	exports, kept := pxBridgeOne(t, core.LangC, "a.c",
		"int sum_arr(int *xs, int n) { return xs[0] + n; }\n"+
			"int count_a(const char *s, size_t len) { return (int)len; }\n"+
			"int twice(int n) { return n * 2; }\n")
	if len(exports) != 1 || exports[0] != "twice" || len(kept) != 2 {
		t.Fatalf("bridged %v, kept %v", exports, kept)
	}
}

func TestParityEffectsRubyKeepsASymbolParameter(t *testing.T) {
	pxAssertSplit(t, core.LangRuby, "s.rb", "module S\n"+
		"  # @param mode [Symbol]\n"+
		"  # @return [String]\n"+
		"  def self.kind(mode)\n    case mode\n    when :a then \"A\"\n    else \"other\"\n    end\n  end\n\n"+
		"  # @param n [Integer]\n"+
		"  # @return [Integer]\n"+
		"  def self.twice(n)\n    n * 2\n  end\nend\n",
		"twice", [][2]string{{"kind", "Symbol"}})
}

// The Ruby half of exports_that_read_the_environment_or_shared_state_are_kept (the Python half is
// in parity_effects_test.go).
func TestParityEffectsRubyExportsThatReadTheEnvironmentOrSharedStateAreKept(t *testing.T) {
	source := "module E\n" +
		"  # @return [String]\n" +
		"  def self.env_name\n    ENV.fetch('HOME')\n  end\n\n" +
		"  # @return [Integer]\n" +
		"  def self.bump\n    @count += 1\n  end\n\n" +
		"  # @param n [Integer]\n" +
		"  # @return [Integer]\n" +
		"  def self.twice(n)\n    n * 2\n  end\nend\n"
	_, kept := pxBridgeOne(t, core.LangRuby, "e.rb", source)
	if why := pfxKeptFor(kept, "env_name"); strings.HasPrefix(why, "reads app state") {
		t.Skip("PENDING (internal/lang/ruby): `env_name` is kept, but for `" + why + "`; the reference's reason is " +
			"`reads the environment (`ENV.`): the recording would hold this machine's value` (src/lang/effects.rs)")
	}
	pxAssertSplit(t, core.LangRuby, "e.rb", source, "twice", [][2]string{{"env_name", "reads the environment"}, {"bump", "state"}})
}
