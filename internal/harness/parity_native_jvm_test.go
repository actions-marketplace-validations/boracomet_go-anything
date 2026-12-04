package harness_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/harness"
)

// The Java, Kotlin and C# tests of rust-anything's tests/native.rs. The reference's library is a
// JNI or P/Invoke Rust crate; go-anything's is the Go C shared library the FFM (Java, Kotlin) or
// P/Invoke (C#) wrapper loads.

const pnatPom = "<project xmlns=\"http://maven.apache.org/POM/4.0.0\">\n  <modelVersion>4.0.0</modelVersion>\n" +
	"  <groupId>com.example</groupId>\n  <artifactId>ARTIFACT</artifactId>\n  <version>0.1.0</version>\n</project>\n"

// native.rs: unported_stubs_never_match_a_java_runtime_exception.
func TestParityNativeUnportedStubsNeverMatchAJavaRuntimeException(t *testing.T) {
	need(t, "javac", "java", "go")
	root := pnatProject(t, "stubs-java", map[string]string{
		"pom.xml": strings.Replace(pnatPom, "ARTIFACT", "shout", 1),
		"src/main/java/com/example/shout/Shout.java": "package com.example.shout;\n\npublic final class Shout {\n" +
			"    public static String shout(String s) {\n        if (s.isEmpty()) {\n            throw new RuntimeException(\"empty\");\n" +
			"        }\n        return s + \"!\";\n    }\n}\n",
	})
	pnatStubsFail(t, root, "src/main/java/com/example/shout/", "shout-java-go")
}

// native.rs: java_records_with_the_bridge_crate_inside_the_project: with no --out and no --name,
// the port module goes inside the project (go/<artifact>-go) and record runs there.
func TestParityNativeJavaRecordsWithThePortModuleInsideTheProject(t *testing.T) {
	need(t, "javac", "java", "go")
	root := pnatProject(t, "java-default-out", map[string]string{
		"pom.xml": strings.Replace(pnatPom, "ARTIFACT", "smoke", 1),
		"src/main/java/com/example/smoke/TextKit.java": "package com.example.smoke;\n\npublic final class TextKit {\n" +
			"    public static int wordCount(String s) {\n        return s.isBlank() ? 0 : s.trim().split(\"\\\\s+\").length;\n    }\n}\n",
	})
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/main/java/com/example/smoke/"})
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(root, out.ModuleDir); err != nil || strings.HasPrefix(rel, "..") || filepath.Base(rel) != "smoke-go" {
		t.Fatalf("the port module is %s, not go/smoke-go inside %s", out.ModuleDir, root)
	}
	rec, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 10})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases == 0 {
		t.Fatalf("%+v", rec)
	}
}

// native.rs: jni_library_changes_the_callers_collection_and_prints_through_the_caller.
func TestParityNativeJavaChangesTheCallersCollectionAndPrints(t *testing.T) {
	need(t, "javac", "java", "go")
	root := pnatProject(t, "java-effects", map[string]string{
		"pom.xml": "<project><modelVersion>4.0.0</modelVersion><groupId>com.acme</groupId><artifactId>fx</artifactId><version>1</version></project>",
		"src/main/java/com/acme/Fx.java": "package com.acme;\n\nimport java.util.*;\n\npublic final class Fx {\n" +
			"    public static void sortInPlace(List<Integer> xs) { Collections.sort(xs); }\n" +
			"    public static int say(String s) { System.out.println(s); return s.length(); }\n}\n",
	})
	pnatEffects(t, root, "src/main/java/com/acme/Fx.java", []string{"say", "sortInPlace"},
		"slices.Sort(*xs)\n\treturn nil", "stdout.WriteString(s + \"\\n\")\n\treturn int64(len(utf16.Encode([]rune(s)))), nil", "slices", "unicode/utf16")
}

// native.rs: kotlin_jni_library_changes_the_callers_list_and_prints_through_the_caller.
func TestParityNativeKotlinChangesTheCallersListAndPrints(t *testing.T) {
	need(t, "kotlinc", "java", "go")
	root := pnatProject(t, "kotlin-effects", map[string]string{"Fx.kt": "package acme\n\nfun sortInPlace(xs: MutableList<Int>) { xs.sort() }\n\n" +
		"fun say(s: String): Int {\n    println(s)\n    return s.length\n}\n"})
	pnatEffects(t, root, "Fx.kt", []string{"say", "sortInPlace"},
		"slices.Sort(*xs)\n\treturn nil", "stdout.WriteString(s + \"\\n\")\n\treturn int64(len(utf16.Encode([]rune(s)))), nil", "slices", "unicode/utf16")
}

// native.rs: csharp_pinvoke_library_changes_the_callers_list_and_prints_through_the_caller.
func TestParityNativeCSharpChangesTheCallersListAndPrints(t *testing.T) {
	need(t, "dotnet", "go")
	root := pnatProject(t, "csharp-effects", map[string]string{"Fx.cs": "using System;\nusing System.Collections.Generic;\n\nnamespace Acme\n{\n" +
		"    public static class Fx\n    {\n        public static void SortInPlace(List<int> xs) { xs.Sort(); }\n" +
		"        public static int Say(string s) { Console.WriteLine(s); return s.Length; }\n    }\n}\n"})
	pnatEffects(t, root, "Fx.cs", []string{"Say", "SortInPlace"},
		"slices.Sort(*xs)\n\treturn nil", "stdout.WriteString(s + \"\\n\")\n\treturn int64(len(utf16.Encode([]rune(s)))), nil", "slices", "unicode/utf16")
}
