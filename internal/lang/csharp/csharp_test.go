package csharp

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func TestTupleElementsKeepTheirTypes(t *testing.T) {
	var sh Shapes
	for _, ok := range []string{"((int, int), string)", "(int Count, int Width)", "(int, int, int, int, int, int, int)"} {
		if got, err := sh.ToTS(ok); err != nil || got != "unknown" {
			t.Errorf("%s: %q, %v", ok, got, err)
		}
	}
	if got, _ := sh.ToTS("List<(int, string)>"); got != "unknown[]" {
		t.Errorf("list of tuples: %q", got)
	}
	if got, _ := sh.ToTS("Dictionary<string, (int, int)>"); got != "Record<string, unknown>" {
		t.Errorf("map of tuples: %q", got)
	}
	for bad, want := range map[string]string{
		"(Dictionary<int, string>, int)":           "keys are strings",
		"(decimal, int)":                           "decimal",
		"(int, int, int, int, int, int, int, int)": "8 elements",
	} {
		if _, err := sh.ToTS(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", bad, err, want)
		}
	}
}

func TestEveryOverloadOfANameIsBlocked(t *testing.T) {
	src := "namespace Acme;\npublic static class Nums\n{\npublic static int Add(int a, int b) { return a + b; }\n" +
		"public static double Add(double a, double b) { return a + b; }\npublic static int One() { return 1; }\n}\n"
	fns, _ := Read("src/Nums.cs", []byte(src), nil)
	var got []bool
	for _, f := range fns {
		got = append(got, f.Blocker != "")
	}
	if !reflect.DeepEqual(got, []bool{true, true, false}) || fns[0].Blocker != lang.Overloaded {
		t.Errorf("%+v", fns)
	}
}

func TestMethodsOfTwoClassesAreNotOverloads(t *testing.T) {
	src := "namespace Acme;\npublic static class Json { public static int Parse(string s) { return 1; } }\n" +
		"public static class Xml { public static int Parse(string s) { return 2; } }\n"
	fns, decls := Read("src/Parsers.cs", []byte(src), nil)
	if len(fns) != 2 || fns[0].Blocker != "" || fns[1].Blocker != "" {
		t.Fatalf("%+v", fns)
	}
	if decls[1].Prototype() != "Acme.Xml.Parse(string s)" {
		t.Errorf("prototype %q", decls[1].Prototype())
	}
}

func TestMapsTypes(t *testing.T) {
	var sh Shapes
	for in, want := range map[string]string{
		"List<string>":                  "string[]",
		"Dictionary<string, List<int>>": "Record<string, int[]>",
		"double[]":                      "number[]",
		"int?":                          "int | undefined",
		"long":                          "int",
		"bool":                          "boolean",
	} {
		if got, err := sh.ToTS(in); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"decimal", "Task<int>", "Point", "ulong", "char", "object", "Func<int, int>"} {
		if _, err := sh.ToTS(bad); err == nil {
			t.Errorf("%s crosses", bad)
		}
	}
}

func TestFindsPublicStaticMethodsInNamespaces(t *testing.T) {
	src := "using System.Collections.Generic;\nnamespace Acme.Text;\npublic static class Slug {\n" +
		"public static string Slugify(string text, int max = 10) => text;\n" +
		"public static List<string> Words(string text) { return new(); }\n" +
		"public static T Id<T>(T x) => x;\n" +
		"public static void Swap(ref int a, ref int b) {}\n" +
		"static int Hidden() => 1;\n" +
		"public int Instance() => 1;\n}\n" +
		"internal static class Private { public static int No() => 1; }\n"
	fns, decls := Read("src/Text/Slug.cs", []byte(src), nil)
	var names []string
	for _, f := range fns {
		names = append(names, f.Name)
	}
	if !reflect.DeepEqual(names, []string{"Slugify", "Words", "Id", "Swap"}) {
		t.Fatalf("names %v", names)
	}
	if fns[0].Params[1].TSType != "int" || !fns[0].Params[1].Optional || fns[0].Params[1].Default != "10" {
		t.Errorf("max %+v", fns[0].Params[1])
	}
	if decls[0].Prototype() != "Acme.Text.Slug.Slugify(string text, int max)" {
		t.Errorf("prototype %q", decls[0].Prototype())
	}
	if fns[1].Returns != "string[]" || fns[2].Blocker == "" || !strings.Contains(fns[3].Blocker, "reference") {
		t.Errorf("%+v", fns)
	}
	block := "namespace Acme { namespace Text { public class A { public static bool B() => true; } } }"
	_, decls = Read("A.cs", []byte(block), nil)
	if decls[0].Prototype() != "Acme.Text.A.B()" {
		t.Errorf("nested namespace: %q", decls[0].Prototype())
	}
}

func TestFlagsRisksAndUsings(t *testing.T) {
	src := "using System.Text.RegularExpressions;\nusing Newtonsoft.Json;\n" +
		"class C { async Task<int> F(string s) { lock (this) {} " +
		"var r = Regex.IsMatch(s, @\"(?<=a)b\"); decimal d = 1m; var now = DateTime.Now; " +
		"return s.Substring(1).Length / 2; } }"
	facts := Scan(src)
	var specs []string
	for _, i := range facts.Imports {
		specs = append(specs, i.Specifier)
	}
	if !reflect.DeepEqual(specs, []string{"System.Text.RegularExpressions", "Newtonsoft.Json"}) {
		t.Errorf("imports %v", specs)
	}
	for _, r := range []risks.Risk{risks.Async, risks.Concurrency, risks.RegexSyntax, risks.NumberSemantics, risks.StringOffsets, risks.DivisionSemantics, risks.ClockAndRandom} {
		if _, ok := facts.Risks[r]; !ok {
			t.Errorf("risk %v missing: %v", r, facts.Risks)
		}
	}
}

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClassifiesTestSourcesInARootProjectWithoutTestSuffixes(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Tests.csproj", "<Project><IsTestProject>true</IsTestProject></Project>")
	write(t, dir, "ValidatorCases.cs", "class ValidatorCases {}")
	write(t, dir, "src/Library.csproj", "<Project />")
	write(t, dir, "src/Library.cs", "public class Library {}")
	ws, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ws.Files[0].Kind != lang.Test || ws.Files[1].Kind != lang.Source {
		t.Errorf("%+v", ws.Files)
	}
}

func TestResolvesRecordsAndPlainClasses(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "A.cs", "namespace A;\n"+
		"public record Point(double X, double Y);\n"+
		"public class Box { public string Label { get; set; } = \"\"; public int[] Sizes { get; init; } }\n"+
		"public class Made { public Made(int n) {} public int N { get; set; } }\n"+
		"public class Kid : Box { public int Age { get; set; } }\n"+
		"public class Holder { public decimal Amount { get; set; } }\n")
	ws, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	sh := ProjectShapes(dir, ws)
	if got, _ := sh.ToTS("Point"); got != "{ X: number; Y: number }" {
		t.Errorf("Point: %q", got)
	}
	if got, _ := sh.ToTS("List<Box>"); got != "({ Label: string; Sizes: int[] })[]" {
		t.Errorf("List<Box>: %q", got)
	}
	for name, want := range map[string]string{"Made": "not a plain record", "Kid": "not a plain record", "Holder": "`Holder.Amount` uses `decimal`"} {
		if _, err := sh.ToTS(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestReadsPackageReferences(t *testing.T) {
	proj := `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup>
            <PackageReference Include="Newtonsoft.Json" Version="13.0.3" />
            <PackageReference Include="Microsoft.SourceLink.GitHub" Version="8.0.0" />
            <PackageReference Include="StyleCop.Analyzers" Version="1.2.0" />
            <PackageReference Include="coverlet.collector" Version="6.0.0" />
            <PackageReference Include="SomeGenerator" Version="1.0.0" PrivateAssets="all" />
            <PackageReference Include="AnotherGen" Version="1.0.0" PrivateAssets='ALL' />
            <PackageReference Include="Serilog" Version="4.0.0" />
            <!-- <PackageReference Include="Commented" Version="1.0.0" /> -->
            <PackageReference Include="PolySharp" Version="1.14.1">
              <PrivateAssets> All </PrivateAssets>
            </PackageReference>
            <PackageReference Include="PartialPrivate" Version="1.0.0" PrivateAssets="analyzers" />
            </ItemGroup></Project>`
	if got := PackageReferences(proj); !reflect.DeepEqual(got, []string{"Newtonsoft.Json", "Serilog", "PartialPrivate"}) {
		t.Errorf("%v", got)
	}
	test := `<Project><ItemGroup><PackageReference Include="xunit.runner.visualstudio" Version="2.8.0" PrivateAssets="all" /></ItemGroup></Project>`
	if !IsTestProject(test) || len(PackageReferences(test)) != 0 {
		t.Error("a runner with PrivateAssets=all still makes a test project")
	}
}

func TestEffectsAreObservedOrKept(t *testing.T) {
	src := "using System;\nusing System.Collections.Generic;\nnamespace Acme\n{\n    public static class Fx\n    {\n" +
		"        public static void SortInPlace(List<int> xs) { xs.Sort(); }\n" +
		"        public static int Say(string s) { Console.WriteLine(s); return s.Length; }\n" +
		"        public static string Trim(string s) { return s.Remove(0, 1); }\n" +
		"        public static void Warn(string s) { Console.Error.WriteLine(s); }\n" +
		"        public static string Home() => Environment.GetEnvironmentVariable(\"HOME\");\n" +
		"        public static long Now() => DateTime.Now.Ticks;\n" +
		"        public static void Nothing(int x) { var y = x; }\n" +
		"        public static string Doc(string s) { /* Console.WriteLine(s) */ return $\"{s}\"; }\n" +
		"    }\n}\n"
	fns, _ := Read("Fx.cs", []byte(src), nil)
	by := map[string]lang.Fn{}
	for _, f := range fns {
		by[f.Name] = f
	}
	if f := by["SortInPlace"]; !reflect.DeepEqual(f.Mutates, []string{"xs"}) || f.Blocker != "" {
		t.Errorf("SortInPlace %+v", f)
	}
	if f := by["Say"]; !f.Prints || f.Blocker != "" {
		t.Errorf("Say %+v", f)
	}
	if f := by["Trim"]; len(f.Mutates) != 0 {
		t.Errorf("a string is not changed in place: %+v", f)
	}
	if f := by["Doc"]; f.Prints {
		t.Errorf("a comment printed: %+v", f)
	}
	for name, want := range map[string]string{"Warn": "prints (`Console.Error`)", "Home": "reads the environment", "Now": "reads the clock"} {
		if !strings.Contains(by[name].Blocker, want) {
			t.Errorf("%s: %q", name, by[name].Blocker)
		}
	}
	plan := lang.NewPlanner([]string{"Fx.cs"})
	plan.AddFile(fns, nil, nil, false)
	out := plan.Finish(true, nil)
	kept := map[string]string{}
	for _, k := range out.Kept {
		kept[k.Name] = k.Reason
	}
	if kept["Nothing"] != lang.ReturnsNothingReason || kept["SortInPlace"] != "" {
		t.Errorf("kept %v", kept)
	}
}

func TestExportsOfTheFixture(t *testing.T) {
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "csharp", "units")
	out, err := (Plugin{}).Exports(root, "src/Geometry.cs")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range out.Exports {
		got[e.Name] = e.Returns
	}
	kept := map[string]string{}
	for _, k := range out.Kept {
		kept[k.Name] = k.Reason
	}
	if got["Distance"] != "number" || got["Midpoint"] != "{ X: number; Y: number }" || got["FirstIndex"] != "int | undefined" {
		t.Errorf("exports %v", got)
	}
	for name, want := range map[string]string{"Identity": "generic", "Price": "decimal", "TryHalf": "by reference"} {
		if !strings.Contains(kept[name], want) {
			t.Errorf("%s kept for %q", name, kept[name])
		}
	}
}

func TestDetectAndResolve(t *testing.T) {
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "csharp", "textkit")
	if (Plugin{}).Detect(root) < 1_000_000 {
		t.Error("a folder with a .csproj is not C#")
	}
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	ix := lang.NewIndex(ws)
	r := (Plugin{}).Resolve("src/Text/Slug.cs", "Acme.Textkit.Util", ix)
	if r.Kind != lang.ToFile || ws.Files[r.File].Path != "src/Util/Ascii.cs" {
		t.Errorf("Acme.Textkit.Util: %+v", r)
	}
	if r := (Plugin{}).Resolve("src/Text/Slug.cs", "System.Text", ix); r.Kind != lang.ToPlatform {
		t.Errorf("System.Text: %+v", r)
	}
	if r := (Plugin{}).Resolve("src/Util/Ascii.cs", "Newtonsoft.Json", ix); r.Kind != lang.ToExternal || r.Name != "Newtonsoft.Json" {
		t.Errorf("Newtonsoft.Json: %+v", r)
	}
}

// rust-anything src/lang/effects.rs: C#'s wider environment (#1364, #1449) and clock (#1270,
// #1415) lists, names written under `System` in full (#1391), and a space before the parenthesis.
func TestTheWiderEnvironmentAndClockListsAndSystemInFull(t *testing.T) {
	for _, code := range []string{
		"public static int F(int x) => Environment.ProcessorCount * x;",
		"public static string F(string x) => Path.Combine(AppContext.BaseDirectory, x);",
		"public static int F(int x) => Environment.ProcessId + x;",
		"public static string F(string x) => Path.GetTempPath () + x;",
		"public static string F(string n) => System.Environment.GetEnvironmentVariable(\"HOME\") + n;",
		"public static string F(string n) => global::System.IO.Path.GetTempPath() + n;",
	} {
		if r := Reason([]string{"x"}, code); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", code, r)
		}
	}
	for _, code := range []string{
		"public static long Ticks() => global::System.DateTime.UtcNow.Ticks;",
		"public static long Uptime() => Environment.TickCount64;",
		"public static long Stamp() => System.Diagnostics.Stopwatch.GetTimestamp();",
		"public static long Stamp() => Stopwatch.GetTimestamp ();",
		"public static long F() => DateTimeOffset.UtcNow.ToUnixTimeSeconds();",
	} {
		if r := Reason(nil, code); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", code, r)
		}
	}
	// A member of something else that is not the `System` namespace is not the clock.
	for _, code := range []string{
		"public static long Ticks() => clock.DateTime.Now.Ticks;",
		"public static long Ticks() => MySystem.DateTime.Now.Ticks;",
	} {
		if r := Reason(nil, code); r != "" {
			t.Errorf("%s: %q", code, r)
		}
	}
	cases := []struct {
		code string
		risk risks.Risk
	}{
		{"namespace A;\npublic static class S {\n    public static long Full() => System.DateTime.Now.Ticks;\n}\n", risks.ClockAndRandom},
		{"namespace A;\npublic static class S {\n    public static string Here(string n) => System.IO.Directory.GetCurrentDirectory() + n;\n}\n", risks.SharedState},
		{"class X { static string F(string n) { return Path.Combine(Path.GetTempPath(), n); } }", risks.SharedState},
		{"class X { static long F() { return DateTimeOffset.UtcNow.ToUnixTimeSeconds(); } }", risks.ClockAndRandom},
	}
	for _, c := range cases {
		if facts := Scan(c.code); len(facts.Risks[c.risk]) == 0 {
			t.Errorf("%s: %v", c.code, facts.Risks)
		}
	}
}
