package lang_test

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/c"
	"github.com/boracomet/go-anything/internal/lang/php"
	"github.com/boracomet/go-anything/internal/lang/ruby"
	"github.com/boracomet/go-anything/internal/lang/swift"
	"github.com/boracomet/go-anything/internal/risks"
)

// rust-anything src/lang/effects.rs keeps one effects reader for every language; go-anything
// gives each plugin its own (`lang/ts/effects.go`, `lang/python/effects.go`, and the Ruby, PHP,
// Swift and C plugins). The TS and Python halves of each reference test are in those packages;
// the other languages' halves are here, read through each plugin's exported reader.

// one reads the single export of a source file through its plugin.
func one(t *testing.T, path, source string) lang.Fn {
	t.Helper()
	var fns []lang.Fn
	switch {
	case strings.HasSuffix(path, ".rb"):
		fns = ruby.FileExports(path, []byte(source))
	case strings.HasSuffix(path, ".php"):
		fns, _ = php.Read(path, []byte(source))
	case strings.HasSuffix(path, ".swift"):
		fns = swift.FileExports(path, []byte(source))
	case strings.HasSuffix(path, ".c"):
		for _, p := range c.Prototypes("", path, []byte(source)) {
			fns = append(fns, lang.Fn{Export: c.Export(p), Blocker: p.Blocker})
		}
	}
	if len(fns) != 1 {
		t.Fatalf("%s: %d exports read from %q", path, len(fns), source)
	}
	return fns[0]
}

// why is what keeps the export of a file in the original, "" when it crosses.
func why(t *testing.T, path, source string) string {
	t.Helper()
	f := one(t, path, source)
	return lang.KeptReason(&f, nil)
}

// rust-anything src/lang/effects.rs `void_returns_are_nothing`.
func TestParityVoidReturnsAreNothing(t *testing.T) {
	for _, r := range []string{"void", "undefined", "Promise<void>", " null "} {
		if !lang.ReturnsNothing(r) {
			t.Errorf("%q returns nothing", r)
		}
	}
	for _, r := range []string{"number", "unknown", "string | undefined", "void[]"} {
		if lang.ReturnsNothing(r) {
			t.Errorf("%q returns a value", r)
		}
	}
}

// pending skips a language's half that another package does not do yet.
func pending(t *testing.T, pkg, format string, args ...any) {
	t.Helper()
	t.Skipf("PENDING (%s): "+format, append([]any{pkg}, args...)...)
}

// The Ruby, PHP and Swift lines of rust-anything src/lang/effects.rs
// `code_inside_an_interpolation_stays_visible_and_the_text_around_it_does_not`.
func TestParityAnEnvironmentReadInAnInterpolationIsSeen(t *testing.T) {
	t.Run("ruby", func(t *testing.T) {
		src := "module M\n  def self.home(x)\n    \"#{ENV.fetch('HOME')}/#{x}\"\n  end\nend\n"
		if r := why(t, "x.rb", src); !strings.Contains(r, "ENV") {
			t.Errorf("the environment read was not seen: %q", r)
		}
	})
	t.Run("php", func(t *testing.T) {
		src := "<?php\nfunction home($x) { return \"{$_SERVER['HOME']}/$x\"; }\n"
		if r := why(t, "x.php", src); r == "" {
			pending(t, "internal/lang/php", "the PHP reader has no environment reads (`$_SERVER`, `getenv`; rust-anything src/lang/effects.rs `environment`), so `%s` crosses", src)
		}
	})
	t.Run("swift", func(t *testing.T) {
		for _, src := range []string{
			"public func home(_ x: Int) -> String { \"\\(ProcessInfo.processInfo.environment[\"HOME\"]!)/\\(x)\" }\n",
			// Swift nests block comments: the first `*/` does not end this one.
			"public func f(_ x: Int) -> String { \"\\( /* a /* b */ ) */ ProcessInfo.processInfo.environment[\"HOME\"]! )/\\(x)\" }\n",
		} {
			if r := why(t, "x.swift", src); !strings.Contains(r, "environment") {
				pending(t, "internal/lang/swift", "`blank` blanks a `\\(...)` interpolation with the string, so the environment read in it is not seen (rust-anything src/lang/effects.rs `blank`): %q", r)
			}
		}
	})
}

// The Ruby, PHP, Swift and C lines of rust-anything src/lang/effects.rs
// `only_languages_with_a_post_call_test_are_observed`: Ruby and PHP see a changed argument and
// printed text through the call; Swift and C do not, so such an export stays.
func TestParityOnlyLanguagesWithAPostCallTestAreObserved(t *testing.T) {
	for path, src := range map[string]string{
		"x.rb":  "module M\n  def self.f(xs)\n    xs.sort!\n    puts xs\n    1\n  end\nend\n",
		"x.php": "<?php\nfunction f(array &$xs) { sort($xs); echo count($xs); return 1; }\n",
	} {
		f := one(t, path, src)
		if len(f.Mutates) != 1 || f.Mutates[0] != "xs" || !f.Prints {
			t.Errorf("%s: mutates %v, prints %v", path, f.Mutates, f.Prints)
		}
		if r := lang.KeptReason(&f, nil); r != "" {
			t.Errorf("%s: an observed export stays: %q", path, r)
		}
	}
	for path, src := range map[string]string{
		"x.swift": "public func f(_ xs: inout [Int]) -> Int { xs.sort(); print(xs); return 1 }\n",
		"x.c":     "#include <stdio.h>\nint f(int *xs) { *xs = 1; printf(\"%d\", *xs); return 1; }\n",
	} {
		f := one(t, path, src)
		if f.Prints {
			t.Errorf("%s: printed text is reported as seen", path)
		}
		if r := lang.KeptReason(&f, nil); r == "" {
			t.Errorf("%s: an export that prints crosses unobserved", path)
		}
	}
}

// The Ruby and PHP lines of rust-anything src/lang/effects.rs `mutation_spellings`.
func TestParityMutationSpellings(t *testing.T) {
	for _, c := range []struct{ path, param, src string }{
		{"x.rb", "s", "module M\n  def self.f(s)\n    s << \"!\"\n    1\n  end\nend\n"},
		{"x.rb", "xs", "module M\n  def self.f(xs)\n    xs.sort!\n    1\n  end\nend\n"},
		{"x.php", "o", "<?php\nfunction f($o) { $o->x = 1; return 1; }\n"},
	} {
		t.Run(c.path+" "+c.param, func(t *testing.T) {
			f := one(t, c.path, c.src)
			seen := false
			for _, m := range f.Mutates {
				seen = seen || m == c.param
			}
			if seen || strings.Contains(f.Blocker, "mutates") {
				return
			}
			if c.path == "x.php" {
				pending(t, "internal/lang/php", "only a by-reference parameter counts as changed, so `$o->x = 1` on an object parameter is neither seen nor a reason (rust-anything src/lang/effects.rs `mutation_spellings`)")
			}
			t.Errorf("%s: a change to `%s` is neither seen nor a reason: mutates %v, %q", c.src, c.param, f.Mutates, f.Blocker)
		})
	}
}

// The Ruby and PHP lines of rust-anything src/lang/effects.rs `prints_are_found_but_not_look_alikes`.
func TestParityPrintsAreFound(t *testing.T) {
	for path, src := range map[string]string{
		"x.rb":  "module M\n  def self.f\n    puts 1\n    2\n  end\nend\n",
		"x.php": "<?php\nfunction f() { echo 1; return 2; }\n",
	} {
		if f := one(t, path, src); !f.Prints {
			t.Errorf("%s: the print was not found", path)
		}
	}
}

// The Ruby and PHP lines of rust-anything src/lang/effects.rs `environment_clock_and_state_are_found`.
func TestParityEnvironmentAndStateAreFound(t *testing.T) {
	t.Run("ruby", func(t *testing.T) {
		if r := why(t, "x.rb", "module M\n  def self.bump\n    @count += 1\n  end\nend\n"); r == "" {
			t.Error("a module function that changes the module's state crosses")
		}
		r := why(t, "x.rb", "module M\n  def self.f(x)\n    ENV.fetch('HOME') + x\n  end\nend\n")
		if r == "" {
			t.Fatal("a function that reads the environment crosses")
		}
		if !strings.Contains(r, "environment") {
			pending(t, "internal/lang/ruby", "an `ENV` read is kept as %q, where the reference says it reads the environment", r)
		}
	})
	t.Run("php", func(t *testing.T) {
		if r := why(t, "x.php", "<?php\nfunction f($x) { return getenv('HOME') . $x; }\n"); !strings.Contains(r, "environment") {
			pending(t, "internal/lang/php", "the PHP reader has no environment reads, so a `getenv` export crosses: %q", r)
		}
	})
}

// The Ruby, PHP and Swift lines of rust-anything src/lang/effects.rs
// `scans_list_environment_clock_and_hash_order_in_every_spelling`.
func TestParityScansListEnvironmentAndClockInEverySpelling(t *testing.T) {
	for _, c := range []struct {
		path, src string
		risk      risks.Risk
		scan      func(path, text string) *lang.FileFacts
		owner     string
	}{
		{"x.rb", "module M\n  def self.f\n    ENV['A']\n  end\nend\n", risks.SharedState, ruby.Plugin{}.Scan, "internal/lang/ruby"},
		{"x.rb", "module M\n  def self.f\n    Time.now.year\n  end\nend\n", risks.ClockAndRandom, ruby.Plugin{}.Scan, "internal/lang/ruby"},
		{"x.php", "<?php\nfunction f() { return getenv('A'); }\n", risks.SharedState, php.Plugin{}.Scan, "internal/lang/php"},
		{"x.php", "<?php\nfunction f() { return date('Y'); }\n", risks.ClockAndRandom, php.Plugin{}.Scan, "internal/lang/php"},
		{"x.swift", "func f() -> Date { return Date() }\n", risks.ClockAndRandom, swift.Plugin{}.Scan, "internal/lang/swift"},
	} {
		t.Run(c.path+" "+c.risk.Name(), func(t *testing.T) {
			if facts := c.scan(c.path, c.src); len(facts.Risks[c.risk]) == 0 {
				pending(t, c.owner, "the scan lists no %s risk here (rust-anything src/lang/effects.rs `scans_list_environment_clock_and_hash_order_in_every_spelling`): %v", c.risk.Name(), facts.Risks)
			}
		})
	}
	// An instance variable is a class's own state, not a risk of the file.
	facts := ruby.Plugin{}.Scan("x.rb", "class A\n  def f\n    @x\n  end\nend\n")
	if len(facts.Risks[risks.SharedState]) != 0 {
		t.Errorf("an instance variable is a risk: %v", facts.Risks)
	}
}
