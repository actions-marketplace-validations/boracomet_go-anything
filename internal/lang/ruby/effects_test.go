package ruby

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

// rust-anything src/lang/effects.rs: Ruby's wider environment list (#1417), shuffles and random
// picks (#1276), `Time.new` as a clock read only with no arguments (#1366), and `Kernel::` and
// `Random::` as the global functions.
func TestRubyEnvironmentClockAndTimeNewWithoutArguments(t *testing.T) {
	for _, body := range []string{"ENV.fetch('HOME') + x", "File.join(Dir.tmpdir, x)", "Socket.gethostname + x", "Process.pid.to_s + x"} {
		if r := reason([]string{"x"}, "def self.f(x)\n  "+body+"\nend"); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, body := range []string{"Kernel::rand(6)", "Random::rand(6)", "rand (6)", "SUITS.shuffle", "SUITS.sample", "Time.new.year",
		"Time.new().year", "Time.new", "Time.new - 60", "Time.new(in: '+09:00').hour", "Time.now if true"} {
		if r := reason(nil, "def self.f\n  "+body+"\nend\n"); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, body := range []string{"Time.new(2000, 1, 1)", "Time.new 2000, 1, 1", "Time.new(\n    2000, 1, 1)", "Time.new -60",
		"SUITS.sample_rate", "SUITS.samples", "Calendar::rand(6)", "MyTime.now"} {
		if r := reason(nil, "def self.f\n  "+body+"\nend\n"); r != "" {
			t.Errorf("%s: %q", body, r)
		}
	}
	// With an argument, the answer varies with the input.
	if r := reason([]string{"n"}, "def self.f(n)\n  rand(n)\nend\n"); r != "" {
		t.Errorf("with an argument: %q", r)
	}
	cases := []struct {
		code string
		risk risks.Risk
	}{
		{"module Deck\n  SUITS = %w[hearts spades].freeze\n  def self.shuffled_suits\n    SUITS.shuffle\n  end\nend\n", risks.ClockAndRandom},
		{"module Deck\n  SUITS = %w[hearts spades].freeze\n  def self.any_suit\n    SUITS.sample\n  end\nend\n", risks.ClockAndRandom},
		{"module M\n  def self.f\n    Time.new - 60\n  end\nend\n", risks.ClockAndRandom},
		{"module M\n  def self.f\n    Dir.tmpdir\n  end\nend\n", risks.SharedState},
	}
	for _, c := range cases {
		if facts := (Plugin{}).Scan("x.rb", c.code); len(facts.Risks[c.risk]) == 0 {
			t.Errorf("%s: %v", c.code, facts.Risks)
		}
	}
	if facts := (Plugin{}).Scan("x.rb", "module M\n  def self.f\n    Time.new(2000, 1, 1)\n  end\nend\n"); len(facts.Risks[risks.ClockAndRandom]) != 0 {
		t.Errorf("a fixed date: %v", facts.Risks)
	}
}

func TestRubyFixedDatesShuffleBangAndSampleRate(t *testing.T) {
	for _, code := range []string{
		"module A\n  def self.y2k_weekday\n    Time.new(2000, 1, 1).wday\n  end\nend\n",
		"module A\n  def self.weekday(y, m, d)\n    Time.new(y, m, d).wday\n  end\nend\n",
		"module A\n  def self.y2k\n    Time.new 2000, 1, 1\n  end\nend\n",
		"module A\n  def self.y2k\n    Time.new (2000)\n  end\nend\n",
	} {
		if facts := (Plugin{}).Scan("x.rb", code); len(facts.Risks[risks.ClockAndRandom]) != 0 {
			t.Errorf("%s: %v", code, facts.Risks)
		}
	}
	if facts := (Plugin{}).Scan("x.rb", "module A\n  def self.f\n    SUITS.dup.shuffle!\n  end\nend\n"); len(facts.Risks[risks.ClockAndRandom]) == 0 {
		t.Errorf("shuffle!: %v", facts.Risks)
	}
	if r := reason(nil, "def self.rate\n  Audio.sample_rate\nend\n"); r != "" {
		t.Errorf("sample_rate: %q", r)
	}
}
