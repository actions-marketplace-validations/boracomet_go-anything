package recording

import "testing"

// A Ruby regex literal in any position gives string parameters the regex traps (upstream #1636):
// `\w` is ASCII in Ruby and Unicode in the port.
func TestParity62RubyUsesRegexFindsLiteralsAnywhere(t *testing.T) {
	src := rubySource{}
	for _, code := range []string{
		"def f(s)\n  s.gsub( /\\s+/, ' ')\nend\n",
		"def f(s)\n  case s\n  when /\\w+/ then 1\n  end\nend\n",
		"def f(s)\n  s[/\\d+/]\nend\n",
		"def f(s)\n  s.index(/x/)\nend\n",
	} {
		if !src.UsesRegex(code) {
			t.Errorf("regex not found in %q", code)
		}
	}
	if src.UsesRegex("def f(s)\n  s.upcase + '/a/'\nend\n") {
		t.Error("a string holding slashes is no regex")
	}
}
