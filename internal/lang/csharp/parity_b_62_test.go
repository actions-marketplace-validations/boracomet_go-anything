package csharp

import (
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

// Upstream post-6.2: a raw string literal pattern is static, and a project file's elements are read
// with attributes on the tag, outside comments, the last IsTestProject winning.
func TestParityBCSharpRawRegexAndProjectElements(t *testing.T) {
	f := Scan(`using System.Text.RegularExpressions; class A {bool F(string s)=>Regex.IsMatch(s,"""[a-z]+""");}`)
	if f.ParseErrors != 0 || len(f.Risks[risks.DynamicRegex]) != 0 {
		t.Errorf("raw pattern should be static: %+v", f)
	}
	csproj := `<Project>
            <PropertyGroup>
                <!-- <AssemblyName Condition="true">OldName</AssemblyName> -->
                <AssemblyName Condition="'$(TargetFramework)' == 'net8.0'">MyLib</AssemblyName>
                <IsTestProject Condition="'$(IsTestProject)' == ''">true</IsTestProject>
            </PropertyGroup>
            <ItemGroup>
                <PackageReference Include="Newtonsoft.Json" Version="13.0.3" />
                <PackageReference Include="SomeTool" Version="1.0.0">
                    <PrivateAssets Condition="'$(Configuration)' == 'Release'">all</PrivateAssets>
                </PackageReference>
                <PackageReference Include="SelfClosing" Version="1.0.0">
                    <PrivateAssets />
                </PackageReference>
            </ItemGroup>
        </Project>`
	if got := element(WithoutXMLComments(csproj), "AssemblyName"); got != "MyLib" {
		t.Errorf("AssemblyName: %q", got)
	}
	if !IsTestProject(csproj) {
		t.Error("IsTestProject with a Condition attribute should be true")
	}
	if got := PackageReferences(csproj); !reflect.DeepEqual(got, []string{"Newtonsoft.Json", "SelfClosing"}) {
		t.Errorf("PackageReferences: %v", got)
	}
	if IsTestProject(`<Project><IsTestProject>true</IsTestProject><IsTestProject Condition="true">false</IsTestProject ></Project>`) {
		t.Error("the last IsTestProject (false) wins")
	}
}

func TestParityBCSharpEffectSpellings(t *testing.T) {
	for _, tc := range []struct{ name, code, want string }{
		{"dto_now", "public static long F() => DateTimeOffset.Now.ToUnixTimeSeconds();", "clock"},
		{"dto_utcnow", "public static long F() => DateTimeOffset.UtcNow.ToUnixTimeSeconds();", "clock"},
		{"sys_dt", "public static long F() => System.DateTime.Now.Ticks;", "clock"},
		{"tick", "public static long F() => Environment.TickCount64;", "clock"},
		{"tick32", "public static long F() => Environment.TickCount;", "clock"},
		{"sw_ts", "public static long F() => System.Diagnostics.Stopwatch.GetTimestamp();", "clock"},
		{"sw_start", "public static object F() => Stopwatch.StartNew();", "clock"},
		{"sw_elapsed", "public static object F(long a) => Stopwatch.GetElapsedTime(a);", "clock"},
		{"tp_local", "public static object F() => TimeProvider.System.GetLocalNow();", "clock"},
		{"tp_zone", "public static object F() => TimeProvider.System.LocalTimeZone;", "clock"},
		{"new_random", "public static int F() => new Random().Next();", "random"},
		{"sys_random", "public static int F() => new System.Random().Next();", "random"},
		{"shared", "public static int F() => Random.Shared.Next();", "random"},
		{"rng", "public static int F() => RandomNumberGenerator.GetInt32(5);", "random"},
		{"guid", "public static object F() => System.Guid.NewGuid();", "random"},
		{"rfn", "public static object F() => Path.GetRandomFileName();", "random"},
		{"tmp", "public static object F(int x) => Path.GetTempFileName();", "random"},
		{"envsys", "public static string F(string s) => System.Environment.GetEnvironmentVariable(s);", "environment"},
		{"cwd", "public static string F(string s) => System.IO.Directory.GetCurrentDirectory() + s;", "environment"},
		{"tmppath", "public static string F(string s) => global::System.IO.Path.GetTempPath() + s;", "environment"},
		{"pid", "public static int F(int x) => Environment.ProcessId + x;", "environment"},
		{"cpu", "public static int F(int x) => Environment.ProcessorCount + x;", "environment"},
		{"os", "public static object F(int x) => Environment.OSVersion;", "environment"},
		{"dom", "public static object F(int x) => Environment.UserDomainName;", "environment"},
		{"args", "public static object F(int x) => Environment.GetCommandLineArgs();", "environment"},
		{"cmd", "public static object F(int x) => Environment.CommandLine;", "environment"},
		{"sysdir", "public static object F(int x) => Environment.SystemDirectory;", "environment"},
		{"is64", "public static object F(int x) => Environment.Is64BitProcess;", "environment"},
		{"drives", "public static object F(int x) => Environment.GetLogicalDrives();", "environment"},
		{"appctx", "public static object F(int x) => AppContext.BaseDirectory;", "environment"},
		{"culture_ui", "public static object F(int x) => CultureInfo.CurrentUICulture;", "environment"},
		{"machine", "public static object F(int x) => Environment.MachineName;", "environment"},
		{"out_write", "public static int F(int x) { Console.Out.Write(x); return x; }", ""},
	} {
		params := []string{"x", "s", "a"}
		if strings.Contains(tc.want, "clock") || strings.Contains(tc.want, "random") {
			params = nil
		}
		r := Reason(params, tc.code)
		if tc.want == "" {
			if r != "" {
				t.Errorf("%s: %q", tc.name, r)
			}
			continue
		}
		if tc.want == "random" {
			tc.want = "clock or randomness"
		}
		if tc.want == "clock" {
			tc.want = "clock or randomness"
		}
		if !strings.Contains(r, tc.want) {
			t.Errorf("%s: got %q want %q", tc.name, r, tc.want)
		}
	}
}
