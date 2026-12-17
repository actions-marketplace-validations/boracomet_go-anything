package codegen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/csharp"
)

// Upstream 5.2.0 (#1775): the C# wrapper compiles when a method that mutates or prints has a
// parameter named like one of the wrapper's own locals (`answer`, `after_xs`).
func TestCSharpWrapperLocalsDoNotCollideWithParameters(t *testing.T) {
	root := t.TempDir()
	src := "using System.Collections.Generic;\nnamespace Demo { public static class Lists {\n" +
		"    public static int Fill(List<int> answer, List<int> after_answer, int xs) { answer.Add(xs); after_answer.Add(xs); return answer.Count; }\n} }\n"
	if err := os.WriteFile(filepath.Join(root, "Lists.cs"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	fns, _ := csharp.Read("Lists.cs", []byte(src), nil)
	if len(fns) != 1 || len(fns[0].Mutates) != 2 {
		t.Fatalf("%+v", fns)
	}
	m := &core.Manifest{Unit: "Lists.cs", Language: core.LangCSharp, Kind: core.BridgeCShared, ModuleName: "lists-go",
		Exports: []core.Export{fns[0].Export}}
	m.Exports[0].File = "Lists.cs"
	text, err := CSharpWrapper(m, root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "var answer_ = ") || !strings.Contains(text, "out var after_answer_") || strings.Contains(text, "var answer = ") {
		t.Errorf("a wrapper local takes a parameter's name:\n%s", text)
	}
}
