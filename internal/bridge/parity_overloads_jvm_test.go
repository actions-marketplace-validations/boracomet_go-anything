package bridge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

// Ports of the Java, C# and Kotlin rows of rust-anything's tests/overloads.rs: one name with
// several signatures stays in the original, the rest of the unit is bridged.

func pbrWantSplit(t *testing.T, exports, kept []string, err error, wantExports, wantKept []string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(exports, wantExports) || !slices.Equal(kept, wantKept) {
		t.Errorf("bridged %v, kept %v; want %v and %v", exports, kept, wantExports, wantKept)
	}
}

func TestParityAJavaOverloadStaysInJavaAndTheRestIsBridged(t *testing.T) {
	root := pbrFolder(t, map[string]string{"Pad.java": "package com.example;\npublic final class Pad {\n" +
		"public static String pad(String s, int n) { return String.format(\"%-\" + n + \"s\", s); }\n" +
		"public static String pad(String s) { return pad(s, 8); }\n" +
		"public static int twice(int n) { return n * 2; }\n}\n"})
	exports, kept, err := pbrBridgeOne(root, core.LangJava, "Pad.java")
	pbrWantSplit(t, exports, kept, err, []string{"twice"}, []string{"pad: " + lang.Overloaded})
}

func TestParityACSharpOverloadStaysInCSharpAndTheRestIsBridged(t *testing.T) {
	root := pbrFolder(t, map[string]string{"Pad.cs": "namespace Acme;\npublic static class Pad\n{\n" +
		"public static string Fill(string s, int n) { return s.PadRight(n); }\n" +
		"public static string Fill(string s) { return Fill(s, 8); }\n" +
		"public static int Twice(int n) { return n * 2; }\n}\n"})
	exports, kept, err := pbrBridgeOne(root, core.LangCSharp, "Pad.cs")
	pbrWantSplit(t, exports, kept, err, []string{"Twice"}, []string{"Fill: " + lang.Overloaded})
}

func TestParityAKotlinOverloadStaysInKotlinAndTheRestIsBridged(t *testing.T) {
	root := pbrFolder(t, map[string]string{"Pad.kt": "package demo\n\nfun pad(s: String, n: Int): String = s.padEnd(n)\n\n" +
		"fun pad(s: String): String = pad(s, 8)\n\nfun twice(n: Int): Int = n * 2\n"})
	exports, kept, err := pbrBridgeOne(root, core.LangKotlin, "Pad.kt")
	pbrWantSplit(t, exports, kept, err, []string{"twice"}, []string{"pad: " + lang.Overloaded})
}

func TestParityAnOverloadKeptWithKeepIsStillOneName(t *testing.T) {
	root := pbrFolder(t, map[string]string{"Pad.java": "package com.example;\npublic final class Pad {\n" +
		"public static String pad(String s, int n) { return s; }\n" +
		"public static String pad(String s) { return s; }\n" +
		"public static int twice(int n) { return n * 2; }\n}\n"})
	exports, kept, err := pbrBridgeOne(root, core.LangJava, "Pad.java", "pad")
	pbrWantSplit(t, exports, kept, err, []string{"twice"}, []string{"pad: kept on request"})
}

func TestParityAnOverloadSetNeverAbsorbsAnotherKeptFunctionWhateverTheOrder(t *testing.T) {
	xml := "public static class Xml { public static int Parse(object o) { return 1; } }\n"
	json := "public static class Json {\npublic static int Parse(string s) { return 1; }\npublic static int Parse(string s, int n) { return n; }\n}\n"
	for _, source := range []string{"namespace Acme;\n" + xml + json, "namespace Acme;\n" + json + xml} {
		root := pbrFolder(t, map[string]string{"Parsers.cs": source})
		_, _, err := pbrBridgeOne(root, core.LangCSharp, "Parsers.cs")
		if err == nil || !strings.Contains(err.Error(), "`Parse` is defined twice") {
			t.Errorf("%v", err)
		}
	}
}
