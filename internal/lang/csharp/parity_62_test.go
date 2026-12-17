package csharp

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func TestParity62CSharpEffectsVerbatimMutatorsAndRandomBoundary(t *testing.T) {
	// Verbatim string with trailing backslash must not leak out and trigger spurious effects (6.2.0).
	verbatim := `public static string Dir(string x) { var p = @"C:\"; return p + x; }`
	if r := Reason([]string{"x"}, verbatim); r != "" {
		t.Fatalf("verbatim string triggered spurious effect: %q", r)
	}
	verbatimEnv := `public static string S() { var p = @"C:\Environment.MachineName"; return p; }`
	if r := Reason(nil, verbatimEnv); r != "" {
		t.Fatalf("verbatim string contents leaked effect: %q", r)
	}

	// RandomSeed / Randomized / RandomPick must NOT match Random (#1779).
	for _, expr := range []string{"RandomSeed", "Randomized(1)", "RandomPick(2)"} {
		if r := Reason(nil, "public static int F() => "+expr+";"); r != "" {
			t.Errorf("%s falsely matched as random: %q", expr, r)
		}
	}

	// Environment, locale, clock, random calls (6.0.0 #2230, #2207, #2200, #2161; 5.3.0 #1951;
	// 5.2.0 #1780, #1648, #1632, #1560, #1670).
	for _, tc := range []struct {
		name, code, want string
	}{
		{"proc_path", "public static string F(string s) => Environment.ProcessPath + s;", "environment"},
		{"working_set", "public static long F(long x) => Environment.WorkingSet + x;", "environment"},
		{"app_domain", "public static string F(string s) => AppDomain.CurrentDomain.BaseDirectory + s;", "environment"},
		{"dns_host", "public static string F(string s) => System.Net.Dns.GetHostName() + s;", "environment"},
		{"cur_proc", "public static int F(int x) => System.Diagnostics.Process.GetCurrentProcess().Id + x;", "environment"},
		{"full_path", "public static string F(string s) => System.IO.Path.GetFullPath(s);", "environment"},
		{"tz_local", "public static string F(string s) => TimeZoneInfo.Local.Id + s;", "environment"},
		{"culture", "public static string F(string s) => System.Globalization.CultureInfo.CurrentCulture.Name + s;", "environment"},
		{"expand_env", "public static string F(string s) => Environment.ExpandEnvironmentVariables(s);", "environment"},
		{"guid_v7", "public static string F() => Guid.CreateVersion7().ToString();", "clock or randomness"},
		{"rand_file", "public static string F() => System.IO.Path.GetRandomFileName();", "clock or randomness"},
		{"temp_file", "public static string F() => Path.GetTempFileName();", "clock or randomness"},
		{"time_provider", "public static long F() => TimeProvider.System.GetTimestamp();", "clock or randomness"},
		{"parse_time_only", `public static int F() => DateTime.Parse("09:00").Hour;`, "clock or randomness"},
		{"parse_exact_time", `public static int F() => DateTime.ParseExact("0900", "HHmm", null).Hour;`, "clock or randomness"},
		{"open_stdout", "public static int F(int x) { Console.OpenStandardOutput(); return x; }", "prints"},
	} {
		params := []string{"x"}
		if strings.Contains(tc.want, "clock") {
			params = nil
		}
		if r := Reason(params, tc.code); !strings.Contains(r, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, r, tc.want)
		}
	}

	// DateTime.Parse with full date or NoCurrentDateDefault is NOT a clock read (#1560).
	for _, code := range []string{
		`public static int F() => DateTime.Parse("2024-01-02").Day;`,
		`public static int F() => DateTime.Parse("09:00", null, DateTimeStyles.NoCurrentDateDefault).Hour;`,
	} {
		if r := Reason(nil, code); r != "" {
			t.Errorf("%s should not be a clock read: %q", code, r)
		}
	}

	// Console.Out.WriteLine is captured stdout (#1632); UnionWith & spaced Sort mutate (6.2.0, #1541).
	muts, printsOut := Observed([]Param{{Name: "xs", Type: "HashSet<int>"}},
		"public static int F(HashSet<int> xs) { xs.UnionWith(xs); Console.Out.WriteLine(xs.Count); return xs.Count; }")
	if len(muts) != 1 || muts[0] != "xs" || !printsOut {
		t.Fatalf("UnionWith + Console.Out.WriteLine: muts=%v prints=%v", muts, printsOut)
	}
	muts2, _ := Observed([]Param{{Name: "xs", Type: "List<int>"}},
		"public static int F(List<int> xs) { xs.Sort (); return xs.Count; }")
	if len(muts2) != 1 || muts2[0] != "xs" {
		t.Fatalf("spaced xs.Sort () should mutate xs: muts=%v", muts2)
	}
}

func TestParity62CSharpExportsStaticStateAliasesDefaultsAndDiscovery(t *testing.T) {
	src := strings.Join([]string{
		"using Row = System.Collections.Generic.List<int>;",
		"public class Demo {",
		"    private static int counter = 0;",
		"    private const int LIMIT = 10;",
		"    public static int WithComment(/* leading */ int x) => x + 1;",
		"    public static int BuiltinDefault(int x, int max = int.MaxValue, long min = long.MinValue) => x;",
		"    public static int ClassConstDefault(int x, int max = LIMIT) => x;",
		"    public static int AliasSum(Row xs) => xs.Count;",
		"    public static int Bump(int x) { counter += x; return counter; }",
		"    public static int Shadow(int counter) => counter + 1;",
		"}",
	}, "\n") + "\n"
	fns, _ := Read("Demo.cs", []byte(src), nil)
	byName := map[string]lang.Fn{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	if byName["WithComment"].Blocker != "" {
		t.Errorf("comment in param list blocked method: %+v", byName["WithComment"])
	}
	if byName["BuiltinDefault"].Blocker != "" {
		t.Errorf("int.MaxValue / long.MinValue default should be bridged: %+v", byName["BuiltinDefault"])
	}
	if !strings.Contains(byName["ClassConstDefault"].Blocker, "LIMIT") {
		t.Errorf("class constant default should be blocked naming LIMIT: %+v", byName["ClassConstDefault"])
	}
	if byName["AliasSum"].Blocker != "" || byName["AliasSum"].Params[0].TSType != "int[]" {
		t.Errorf("using alias Row should map to int[]: %+v", byName["AliasSum"])
	}
	if !strings.Contains(byName["Bump"].Blocker, "static field `counter`") {
		t.Errorf("mutable static field should block Bump: %+v", byName["Bump"])
	}
	if byName["Shadow"].Blocker != "" {
		t.Errorf("parameter shadowing static field should not block: %+v", byName["Shadow"])
	}

	// Case-insensitive test project detection (6.1.0) & UTF-8 BOM (#1968).
	if !IsTestProject("\ufeff<Project><PropertyGroup><IsTestProject>TRUE</IsTestProject></PropertyGroup></Project>") {
		t.Error("BOM + uppercase TRUE IsTestProject should be detected")
	}
	if !IsTestProject(`<Project><ItemGroup><PackageReference Include="XUNIT" /></ItemGroup></Project>`) {
		t.Error("uppercase XUNIT test package should be detected")
	}

	// Full names + global:: + target-typed new() in Scan (#1971, #1562).
	scanSrc := strings.Join([]string{
		"public class S {",
		"    private readonly System.Collections.Generic.Dictionary<string, int> d = new();",
		"    public static bool Match(string s, string p) {",
		"        var h = new global::System.Collections.Generic.HashSet<string>();",
		"        var r = new global::System.Text.RegularExpressions.Regex(p);",
		"        return r.IsMatch(s);",
		"    }",
		"}",
	}, "\n") + "\n"
	facts := Scan(scanSrc)
	if len(facts.Risks[risks.UnorderedIteration]) < 2 {
		t.Errorf("expected both target-typed Dictionary and global::HashSet as UnorderedIteration, got %+v", facts.Risks)
	}
	if len(facts.Risks[risks.DynamicRegex]) == 0 {
		t.Errorf("expected global::Regex(p) as DynamicRegex, got %+v", facts.Risks)
	}

	// Import resolver: Acme does not claim AcmeTools, and finds .cs in project root (#1982).
	ws := &lang.Workspace{
		Packages: []lang.Package{{Name: "Acme", Dir: "src/Acme"}},
		Files: []lang.SourceFile{
			{Path: "src/Acme/Root.cs", Package: 0},
			{Path: "src/Acme/Tools/Helper.cs", Package: 0},
		},
	}
	ix := &lang.Index{
		Workspace: ws,
		Files:     map[string]int{"src/Acme/Root.cs": 0, "src/Acme/Tools/Helper.cs": 1},
	}
	if res := (Plugin{}).Resolve("src/Acme/Tools/Helper.cs", "AcmeTools", ix); res.Kind != lang.ToExternal {
		t.Errorf("AcmeTools should not resolve to Acme project, got %+v", res)
	}
	if res := (Plugin{}).Resolve("src/Acme/Tools/Helper.cs", "Acme", ix); res.Kind != lang.ToFile || res.File != 0 {
		t.Errorf("Acme should resolve to src/Acme/Root.cs, got %+v", res)
	}
}
