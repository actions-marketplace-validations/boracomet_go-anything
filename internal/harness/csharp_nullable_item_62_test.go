package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/csharp"
)

// Upstream 5.2.0 (#1733): a left-out item inside a `List<int?>` reads as null, so the generated
// lists that hold one are recorded instead of skipped.
func TestParity62CSharpRecordsANullItemInsideAList(t *testing.T) {
	needDotnet(t)
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"Lists.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\"><PropertyGroup><TargetFramework>net8.0</TargetFramework><OutputType>Library</OutputType><Nullable>enable</Nullable></PropertyGroup></Project>\n",
		"src/Lists.cs": "using System.Collections.Generic;\nnamespace Acme.Lists\n{\n    public static class Lists\n    {\n        public static int CountNulls(List<int?> xs)\n        {\n            int n = 0;\n            foreach (var x in xs) { if (x == null) n++; }\n            return n;\n        }\n    }\n}\n",
	}
	for rel, text := range files {
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/Lists.cs", Lang: core.LangCSharp})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 80}); err != nil {
		t.Fatal(err)
	}
	cases, err := core.ReadCases(out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	withNull := 0
	for _, c := range cases {
		if len(c.Args) == 1 && c.OK != nil && c.OK.String() != "0" {
			withNull++
		}
	}
	if withNull == 0 {
		t.Errorf("no recorded list held a null item (%d cases)", len(cases))
	}
}
