package codegen

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// A wasm bridge carries main_wasip1.go (the module's exports, for GOOS=wasip1 only) beside
// main.go, an index.cjs that runs the module with Node alone, and a package.json without koffi;
// a C shared library bridge carries none of that.
func TestAWasmBridgeHasItsOwnEntryPointsAndLoader(t *testing.T) {
	m := &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "src/nums.ts", Language: core.LangTS, Kind: core.BridgeWasm, ModuleName: "nums-go",
		Exports: []core.Export{{Name: "clamp", File: "src/nums.ts", Line: 1, Returns: "number", Params: []core.Param{{Name: "n", TSType: "number"}}}}}
	files, err := GeneratedGoFiles(m)
	if err != nil {
		t.Fatal(err)
	}
	main := string(files[WasmMainFile])
	for _, want := range []string{"//go:build wasip1", "//go:wasmexport GoAnythingAlloc", "//go:wasmexport GoAnythingCall", "//go:wasmexport GoAnythingFree", `"nums_go/goany"`, "goany.Serve(in, funcs)"} {
		if !strings.Contains(main, want) {
			t.Fatalf("main_wasip1.go lacks %q:\n%s", want, main)
		}
	}
	if _, ok := files["main.go"]; !ok {
		t.Fatal("main.go is gone")
	}
	index, err := IndexCJS(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"new WebAssembly.Module(", "LIBRARY + '.wasm'", "wasi_snapshot_preview1"} {
		if !strings.Contains(string(index), want) {
			t.Fatalf("index.cjs lacks %q", want)
		}
	}
	if strings.Contains(string(index), "require('koffi')") {
		t.Fatal("a wasm index.cjs requires koffi")
	}
	if strings.Contains(string(PackageJSON(m)), "koffi") {
		t.Fatal("a wasm package.json depends on koffi")
	}
	m.Kind = core.BridgeCShared
	files, _ = GeneratedGoFiles(m)
	index, _ = IndexCJS(m)
	if _, ok := files[WasmMainFile]; ok || !strings.Contains(string(index), "require('koffi')") || strings.Contains(string(index), "WebAssembly") {
		t.Fatal("a C shared library bridge got the wasm parts")
	}
}

// The JNI names the Android library exports, mangled as the JNI specification says.
func TestJNISymbolsAreMangledAsJNISays(t *testing.T) {
	java := &core.Manifest{Language: core.LangJava, ModuleName: "textkit-go"}
	if got := JNISymbol(JNIClass(java), "call"); got != "Java_goanything_NativeTextkitGo_00024Jni_call" {
		t.Fatal(got)
	}
	kotlin := &core.Manifest{Language: core.LangKotlin, ModuleName: "text-go"}
	if got := JNISymbol(JNIClass(kotlin), "call"); got != "Java_goanything_text_1go_GAJni_call" {
		t.Fatal(got)
	}
	if JNIClass(&core.Manifest{Language: core.LangPython}) != "" {
		t.Fatal("Python has a JNI class")
	}
	if got := JNISymbol("a/b;[c", "x_y"); got != "Java_a_b_2_3c_x_1y" {
		t.Fatal(got)
	}
	glue := JNIGlue(java)
	if !strings.Contains(glue, "JNIEXPORT jbyteArray JNICALL Java_goanything_NativeTextkitGo_00024Jni_call(") || !strings.Contains(glue, `#include "_cgo_export.h"`) {
		t.Fatal(glue)
	}
}
