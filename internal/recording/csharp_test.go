package recording

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// The folder a `using` names is part of what a recording was made from: change a helper there
// and the recording is stale; change a file of a namespace the unit does not use and it is not.
func TestAChangedCSharpHelperMakesTheRecordingStale(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Acme.csproj", "<Project Sdk=\"Microsoft.NET.Sdk\" />\n")
	write("src/Text/Slug.cs", "using System;\nusing Acme.Util;\nnamespace Acme.Text;\npublic static class Slug { public static string S(string t) => Ascii.Fold(t); }\n")
	write("src/Util/Ascii.cs", "namespace Acme.Util;\npublic static class Ascii { public static string Fold(string t) => t; }\n")
	write("src/Other/Thing.cs", "namespace Acme.Other;\npublic static class Thing { }\n")
	moduleDir := filepath.Join(root, "go", "text-go")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "src/Text/Slug.cs", Language: core.LangCSharp, ModuleName: "text-go"}
	hash, files, ok := Fingerprint(moduleDir, m)
	if !ok || files != 2 {
		t.Fatalf("%d files hashed, want the unit and the folder of its namespace", files)
	}
	if err := SaveRecordedFrom(moduleDir, m, hash, files, RecordedFrom{}); err != nil {
		t.Fatal(err)
	}
	write("src/Other/Thing.cs", "namespace Acme.Other;\npublic static class Thing { public static int X() => 1; }\n")
	if why := Stale(moduleDir, m); why != "" {
		t.Errorf("a namespace the unit does not use made it stale: %s", why)
	}
	write("src/Util/Ascii.cs", "namespace Acme.Util;\npublic static class Ascii { public static string Fold(string t) => t + \"!\"; }\n")
	if Stale(moduleDir, m) == "" {
		t.Error("a changed helper left the recording fresh")
	}
}

func TestCSharpSourceFacts(t *testing.T) {
	src, ok := Sources.Lookup(core.LangCSharp)
	if !ok {
		t.Fatal("C# has no Source")
	}
	if !src.UsesRegex("Regex.IsMatch(s, \"a\")") || src.UsesRegex("s.Length") || src.KeywordArguments() || src.IntsForFloats() {
		t.Error("the regex, keyword and int facts of C#")
	}
	if g, ok := Grammar("src/A.cs"); !ok || g != syntax.CSharp {
		t.Errorf("Grammar = %v, %v", g, ok)
	}
	if LangOfFile("src/A.cs") != core.LangCSharp {
		t.Error("LangOfFile")
	}
}
