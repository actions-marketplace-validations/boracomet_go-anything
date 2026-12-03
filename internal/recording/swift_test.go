package recording

import (
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func TestSwiftSource(t *testing.T) {
	src, err := Sources.For(core.LangSwift, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if exts := src.Extensions(); len(exts) != 1 || exts[0] != ".swift" {
		t.Errorf("extensions %v", exts)
	}
	if g, ok := src.Grammar("Sources/Lib/File.swift"); !ok || g != syntax.Swift {
		t.Errorf("grammar %q, %v", g, ok)
	}
	if _, ok := src.Grammar("main.py"); ok {
		t.Error("a .py file has a Swift grammar")
	}
	if LangOfFile("Sources/Lib/File.swift") != core.LangSwift {
		t.Error("a .swift file is not Swift")
	}
	if src.IntsForFloats() || src.KeywordArguments() {
		t.Error("Swift callers pass neither ints for floats nor arguments by name")
	}
	if !src.UsesRegex("let r = try NSRegularExpression(pattern: \"a\")") || !src.UsesRegex("let r = /a+/ as Regex<Substring>") || src.UsesRegex("let x = 1") {
		t.Error("regex detection")
	}
	// A module, not a file, is what Swift imports: nothing for the fingerprint to follow.
	if got := src.Imports("/repo", "Sources/A/a.swift", "import Foundation\nimport B\n"); len(got) != 0 {
		t.Errorf("imports %v", got)
	}
}
