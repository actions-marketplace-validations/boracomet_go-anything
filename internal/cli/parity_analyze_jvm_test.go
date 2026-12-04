package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/csharp"
	"github.com/boracomet/go-anything/internal/risks"
)

// Ports of the C#, Kotlin and Java tests of rust-anything's tests/analyze.rs. The fixtures are
// the reference's tests/fixtures/csharp, csharp-comments and kotlin, copied under
// testdata/fixtures; java-pom and java-guava are written here.

func pjvmFixture(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", "testdata", "fixtures"}, parts...)...)
}

func TestParityCSharpUnitsResolveNamespacesAndMapNugetPackages(t *testing.T) {
	r := parityRun(t, pjvmFixture("csharp", "textkit"), analyze.Options{WholeApp: true})
	if r.Language != core.LangCSharp || r.Summary.TestFiles != 1 {
		t.Fatalf("language %s, %d test files", r.Language, r.Summary.TestFiles)
	}
	text, util := parityUnit(t, r, byID("src/Text/")), parityUnit(t, r, byID("src/Util/"))
	if !slices.Equal(text.InternalDeps, []string{"src/Util/"}) || util.Wave != 0 || text.Wave != 1 {
		t.Errorf("Text depends on %v, waves %d and %d", text.InternalDeps, util.Wave, text.Wave)
	}
	if text.Bridge != analyze.BridgeCShared || !hasRisk(text, risks.RegexSyntax) {
		t.Errorf("Text: bridge %s, risks %+v", text.Bridge, text.Risks)
	}
	if !slices.Equal(util.ExternalDeps, []string{"Newtonsoft.Json"}) {
		t.Errorf("Util imports %v", util.ExternalDeps)
	}
	i := slices.IndexFunc(r.Dependencies, func(d analyze.DependencyReport) bool { return d.Name == "Newtonsoft.Json" })
	if i < 0 || r.Dependencies[i].Go == nil || *r.Dependencies[i].Go != "encoding/json" {
		t.Errorf("Newtonsoft.Json: %+v", r.Dependencies)
	}
	if parityDep(r.WholeApp, "xunit") != nil {
		t.Errorf("a test package is a runtime dependency: %+v", r.WholeApp.Dependencies)
	}
}

func TestParityKotlinUnitsExportJvmStaticsAndMapGradlePackages(t *testing.T) {
	r := parityRun(t, pjvmFixture("kotlin"), analyze.Options{WholeApp: true})
	if r.Language != core.LangKotlin {
		t.Fatalf("language %s", r.Language)
	}
	gson := parityDep(r.WholeApp, "com.google.code.gson:gson")
	if gson == nil || !gson.Declared || gson.Fit != "good" {
		t.Errorf("gson: %+v", gson)
	}
	if parityDep(r.WholeApp, "com.example:legacy") != nil {
		t.Errorf("a commented-out dependency is declared: %+v", r.WholeApp.Dependencies)
	}
}

func TestParityACommentedOutMavenDependencyIsNotDeclared(t *testing.T) {
	root := parityTree(t, map[string]string{
		"pom.xml": `<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>com.example</groupId>
  <artifactId>app</artifactId>
  <version>0.1.0</version>
  <dependencies>
    <dependency>
      <groupId>com.google.guava</groupId>
      <artifactId>guava</artifactId>
      <version>33.0.0-jre</version>
    </dependency>
    <!-- <dependency><groupId>com.example</groupId><artifactId>legacy</artifactId></dependency> -->
    <!--
    <dependency>
      <groupId>com.example</groupId>
      <artifactId>older</artifactId>
    </dependency>
    -->
    <dependency>
      <groupId>junit</groupId>
      <artifactId>junit</artifactId>
      <scope>test</scope>
    </dependency>
  </dependencies>
</project>
`,
		"src/main/java/com/example/App.java": "package com.example;\n\npublic class App {\n    public static int one() { return 1; }\n}\n",
	})
	r := parityRun(t, root, analyze.Options{WholeApp: true, Lang: core.LangJava})
	if d := parityDep(r.WholeApp, "com.google.guava:guava"); d == nil || !d.Declared {
		t.Errorf("a live dependency is not declared: %+v", r.WholeApp.Dependencies)
	}
	for _, d := range r.WholeApp.Dependencies {
		if d.Declared && (d.Name == "com.example:legacy" || d.Name == "com.example:older" || strings.Contains(d.Name, "junit")) {
			t.Errorf("%s is commented out or test-scoped, yet declared", d.Name)
		}
	}
}

func TestParityACommentedOutTestPackageDoesNotHideACSharpProject(t *testing.T) {
	root := pjvmFixture("csharp", "comments")
	text := readFile(t, filepath.Join(root, "App.csproj"))
	if csharp.IsTestProject(text) {
		t.Error("a project whose test package is commented out is a test project")
	}
	r := parityRun(t, root, analyze.Options{WholeApp: true, Lang: core.LangCSharp})
	for _, name := range []string{"Newtonsoft.Json", "Serilog"} {
		if d := parityDep(r.WholeApp, name); d == nil || !d.Declared {
			t.Errorf("%s is not declared: %+v", name, r.WholeApp.Dependencies)
		}
	}
	for _, d := range r.WholeApp.Dependencies {
		if strings.Contains(strings.ToLower(d.Name), "xunit") {
			t.Errorf("a commented-out package is declared: %s", d.Name)
		}
	}
}

func TestParityAJavaImportNamesTheLibraryTheTableKnows(t *testing.T) {
	root := parityTree(t, map[string]string{
		"pom.xml": "<project xmlns=\"http://maven.apache.org/POM/4.0.0\">\n  <modelVersion>4.0.0</modelVersion>\n  <groupId>com.example</groupId>\n" +
			"  <artifactId>guava-user</artifactId>\n  <version>0.1.0</version>\n  <dependencies>\n    <dependency>\n" +
			"      <groupId>com.google.guava</groupId>\n      <artifactId>guava</artifactId>\n      <version>33.0.0-jre</version>\n    </dependency>\n" +
			"    <dependency>\n      <groupId>org.apache.commons</groupId>\n      <artifactId>commons-lang3</artifactId>\n      <version>3.14.0</version>\n" +
			"    </dependency>\n  </dependencies>\n</project>\n",
		"src/main/java/com/example/Names.java": "package com.example;\n\nimport com.google.common.base.Strings;\nimport org.apache.commons.lang3.StringUtils;\n\n" +
			"public class Names {\n    public static String pad(String s) {\n        return Strings.padStart(StringUtils.trim(s), 8, ' ');\n    }\n}\n",
	})
	r := parityRun(t, root, analyze.Options{})
	if r.Language != core.LangJava || len(r.Units) == 0 {
		t.Fatalf("language %s, %d units", r.Language, len(r.Units))
	}
	deps := r.Units[0].ExternalDeps
	for _, library := range []string{"com.google.common", "org.apache.commons"} {
		if !slices.Contains(deps, library) {
			t.Errorf("%s: %v", library, deps)
		}
	}
	for _, prefix := range []string{"com.google", "org.apache"} {
		if slices.Contains(deps, prefix) {
			t.Errorf("a two-segment prefix is a library: %v", deps)
		}
	}
}

func TestParityAKotlinImportAndItsGradleCoordinatesAreOneDependency(t *testing.T) {
	root := parityTree(t, map[string]string{
		"build.gradle.kts":              "plugins { kotlin(\"jvm\") version \"2.0.21\" }\ndependencies { implementation(\"androidx.room:room-runtime:2.6.1\") }\n",
		"src/main/kotlin/com/acme/G.kt": "package com.acme\nimport androidx.room.RoomDatabase\nobject G { @JvmStatic fun f(): String = \"x\" }\n",
	})
	r := parityRun(t, root, analyze.Options{WholeApp: true})
	var room []analyze.Dependency
	for _, d := range r.WholeApp.Dependencies {
		if slices.ContainsFunc(d.Names, func(n string) bool { return strings.HasPrefix(n, "androidx.room") }) {
			room = append(room, d)
		}
	}
	if len(room) != 1 {
		t.Fatalf("%d room dependencies: %+v", len(room), r.WholeApp.Dependencies)
	}
	d := room[0]
	if !slices.Equal(d.Names, []string{"androidx.room", "androidx.room:room-runtime"}) || d.Name != "androidx.room:room-runtime" || !d.Declared || d.UsedBy != 1 {
		t.Errorf("%+v", d)
	}
	if plan := r.Markdown("room"); !strings.Contains(plan, "`androidx.room:room-runtime` (also `androidx.room`)") {
		t.Errorf("the plan does not name both spellings:\n%s", plan)
	}
}

// whole_app.rs: a_glob_in_a_gradle_string_does_not_open_a_comment.
func TestParityAGlobInAGradleStringDoesNotOpenAComment(t *testing.T) {
	root := parityTree(t, map[string]string{
		"build.gradle.kts": "android {\n    packaging { resources { excludes += \"META-INF/*\" } }\n}\n" +
			"dependencies {\n    implementation(\"com.google.code.gson:gson:2.11.0\")\n}\n" +
			"/* implementation(\"com.example:legacy:1.0\") */\n",
		"src/main/kotlin/A.kt": "package a\n\nobject A { @JvmStatic fun one(): Int = 1 }\n",
	})
	r := parityRun(t, root, analyze.Options{WholeApp: true, Lang: core.LangKotlin})
	var declared []string
	for _, d := range r.WholeApp.Dependencies {
		if d.Declared {
			declared = append(declared, d.Name)
		}
	}
	if !slices.Equal(declared, []string{"com.google.code.gson:gson"}) {
		t.Errorf("declared %v", declared)
	}
}

// The detection tests of rust-anything's src/lang/mod.rs: a Gradle build with only Kotlin
// sources is Kotlin; Java sources, or a build script alone, or Maven, stay Java.
func TestParityKotlinOrJavaProjectDetection(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		want  core.Lang
	}{
		{"kotlin_dsl_with_only_kotlin_sources_is_kotlin", map[string]string{"build.gradle.kts": "plugins { kotlin(\"jvm\") }\n",
			"src/main/kotlin/com/example/A.kt": "package com.example\n"}, core.LangKotlin},
		{"a_mixed_module_stays_java", map[string]string{"build.gradle.kts": "plugins { kotlin(\"jvm\") }\n",
			"src/main/kotlin/A.kt": "package a\n", "src/main/java/B.java": "package a;\n"}, core.LangJava},
		{"a_build_script_alone_does_not_make_a_kotlin_project", map[string]string{"build.gradle.kts": "plugins { java }\n"}, core.LangJava},
		{"maven_with_kotlin_sources_stays_java_until_overridden", map[string]string{"pom.xml": "<project/>\n",
			"src/main/kotlin/A.kt": "package a\n"}, core.LangJava},
	} {
		an, ok := analyze.Detect(parityTree(t, c.files))
		if !ok || an.Lang() != c.want {
			got := core.Lang("")
			if ok {
				got = an.Lang()
			}
			t.Errorf("%s: detected %q, want %s", c.name, got, c.want)
		}
	}
}

// tests/analyze.rs: powershell_modules_get_their_bridge_notes_and_import_order.
func TestParityPowerShellModulesGetTheirBridgeNotesAndImportOrder(t *testing.T) {
	root := parityTree(t, map[string]string{
		"Tools.psd1": "@{\n    ModuleVersion = '1.0.0'\n    RootModule = 'Tools.psm1'\n    RequiredModules = @('PSReadLine')\n}\n",
		"Tools.psm1": ". \"$PSScriptRoot/Private/Strings.ps1\"\nImport-Module Pester\n\nfunction Get-Key {\n    param([string]$Name)\n" +
			"    if ($Name -eq 'id') { return $null }\n    Format-Key $Name\n}\n\nExport-ModuleMember -Function Get-Key\n",
		"Private/Strings.ps1":   "function Format-Key {\n    param([string]$Name)\n    $Name.ToLowerInvariant() -replace '\\s+', '-'\n}\n",
		"tests/Tools.Tests.ps1": "Describe 'Get-Key' { It 'works' { Get-Key 'A' | Should -Be 'a' } }\n",
	})
	r := parityRun(t, root, analyze.Options{WholeApp: true})
	if r.Language != core.LangPowerShell || r.Summary.TestFiles != 1 {
		t.Fatalf("language %s, %d test files", r.Language, r.Summary.TestFiles)
	}
	tools, strs := parityUnit(t, r, byFile("Tools.psm1")), parityUnit(t, r, byFile("Private/Strings.ps1"))
	if tools.Bridge != analyze.BridgeCShared || tools.Wave <= strs.Wave {
		t.Errorf("Tools.psm1: bridge %s, wave %d after Strings.ps1's %d", tools.Bridge, tools.Wave, strs.Wave)
	}
	for _, risk := range []risks.Risk{risks.CaseInsensitive, risks.NullReferences} {
		if !hasRisk(tools, risk) {
			t.Errorf("Tools.psm1 lacks %v: %+v", risk, tools.Risks)
		}
	}
	if !hasRisk(strs, risks.PipelineOutput) {
		t.Errorf("Strings.ps1's implicit output is not a risk: %+v", strs.Risks)
	}
	if parityDep(r.WholeApp, "Pester") == nil {
		t.Errorf("no Pester: %+v", r.WholeApp.Dependencies)
	}
}

// src/analyze.rs: a_csharp_record_parameter_counts_as_bridgeable_as_bridge_sees_it.
func TestParityACSharpRecordParameterCountsAsBridgeableAsBridgeSeesIt(t *testing.T) {
	root := parityTree(t, map[string]string{
		"Geo/Geo.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\">\n  <PropertyGroup><TargetFramework>net8.0</TargetFramework></PropertyGroup>\n</Project>\n",
		"Geo/Shapes.cs": "namespace Geo;\n\npublic record Point(double X, double Y);\n\npublic static class Shapes\n{\n" +
			"    public static double Norm(Point p) => System.Math.Sqrt(p.X * p.X + p.Y * p.Y);\n}\n",
	})
	r := parityRun(t, root, analyze.Options{})
	geo := parityUnit(t, r, byFile("Shapes.cs"))
	if geo.Exports != 1 || geo.Bridgeable != 1 {
		t.Errorf("exports %d, bridgeable %d; want 1 and 1", geo.Exports, geo.Bridgeable)
	}
}
