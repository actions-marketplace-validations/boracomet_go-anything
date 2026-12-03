package risks

import (
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The reference's `finds_regex_use`, the languages beyond TS/JS and Python (those are
// TestFindsRegexUse). Its Go line becomes Rust, the source language that takes Go's place.
func TestParityFindsRegexUseInEveryLanguage(t *testing.T) {
	for _, c := range []struct {
		lang   core.Lang
		source string
	}{
		{core.LangRust, "use regex::Regex;\nlet re = Regex::new(\"a+\");"},
		{core.LangRuby, "s =~ /a/"},
		{core.LangJava, "Pattern.compile(\"a+\")"},
		{core.LangC, "#include <regex.h>"},
	} {
		if !UsesRegex(c.lang, c.source) {
			t.Errorf("%s: %q not seen as a regex use", c.lang, c.source)
		}
	}
}
