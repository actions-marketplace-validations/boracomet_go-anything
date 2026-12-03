package codegen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func swiftRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	src := `public func add(_ a: Int, to b: Int = 2) throws -> Int { a + b }
func log(_ s: String) { print(s) }
public func parse(_ text: String, max limit: Int = 100) throws -> Int { 0 }
`
	if err := os.WriteFile(filepath.Join(root, "Geo.swift"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func swiftManifest() *core.Manifest {
	return &core.Manifest{
		Unit: "Geo.swift", Language: core.LangSwift, Kind: core.BridgeCShared, ModuleName: "geo-go",
		Exports: []core.Export{{Name: "add", File: "Geo.swift"}, {Name: "log", File: "Geo.swift"}, {Name: "parse", File: "Geo.swift"}},
	}
}

// The reference's `the_wrapper_keeps_labels_defaults_and_throws`.
func TestTheSwiftWrapperKeepsLabelsDefaultsAndThrows(t *testing.T) {
	m := swiftManifest()
	files, err := WrapperFiles(m, swiftRoot(t), true)
	if err != nil {
		t.Fatal(err)
	}
	if SwiftWrapperPath(m) != "swift/GeoGo.swift" || SwiftNativeModule(m) != "GeoGoNative" || SwiftErrorType(m) != "GeoGoError" {
		t.Errorf("names %s %s %s", SwiftWrapperPath(m), SwiftNativeModule(m), SwiftErrorType(m))
	}
	wrapper := string(files["swift/GeoGo.swift"])
	for _, want := range []string{
		"import GeoGoNative\n",
		"public func add(_ a: Int, to b: Int = 2) throws -> Int {\n    let answer = try gaCall(\"add\", [a.gaJSON, b.gaJSON]).get()\n    return gaTrap { try gaDecode(answer) }\n}",
		"func log(_ s: String) {\n    _ = gaTrap { try gaCall(\"log\", [s.gaJSON]).get() }\n}",
		"public func parse(_ text: String, max limit: Int = 100) throws -> Int {",
		"public struct GeoGoError: Error, CustomStringConvertible",
	} {
		if !strings.Contains(wrapper, want) {
			t.Errorf("the wrapper lacks %q", want)
		}
	}
	if strings.Contains(wrapper, "public func log") {
		t.Error("a function that is not public became public")
	}
	modulemap := string(files["swift/GeoGoNative/module.modulemap"])
	if !strings.Contains(modulemap, "module GeoGoNative {") || !strings.Contains(modulemap, `link "geo_go"`) || !strings.Contains(modulemap, `header "go_anything.h"`) {
		t.Errorf("module map:\n%s", modulemap)
	}
	header := string(files["swift/GeoGoNative/go_anything.h"])
	if !strings.Contains(header, "char *GoAnythingCall(const char *request, size_t len, size_t *out_len);") || !strings.Contains(header, "void GoAnythingFree(char *answer);") {
		t.Errorf("header:\n%s", header)
	}
}

func TestTheSwiftDriverDecodesCallsAndNamesTheErrorOfThePort(t *testing.T) {
	m := swiftManifest()
	root := swiftRoot(t)
	original, err := SwiftDriverSource(m, root, false)
	if err != nil {
		t.Fatal(err)
	}
	port, err := SwiftDriverSource(m, root, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"let p0: Int, p1: Int", "return .ok(try add(p0, to: p1).gaJSON)", "log(p0); return .ok(.null)",
		`let p0: String, p1: Int`, "parse(p0, max: p1)", "FileHandle(fileDescriptor: 3)", `{\"start\":\(index)}`, "GO_ANYTHING_PROGRESS",
	} {
		if !strings.Contains(original, want) {
			t.Errorf("the driver lacks %q", want)
		}
	}
	if strings.Contains(original, "GeoGoError") || !strings.Contains(port, "as? GeoGoError") {
		t.Error("only the driver built with the wrapper reads the port's error type")
	}
}

// Issue #1045 of the reference: without these, a unit taking UInt64 would get a wrapper that does
// not compile.
func TestTheSwiftCodecCarriesUnsignedIntegersAndImportsFoundation(t *testing.T) {
	codec := swiftCodec()
	for _, want := range []string{
		"case uint(UInt64)", "if let u = UInt64(text) { return .uint(u) }", "case .uint(let u): out += String(u)",
		"extension UInt64: GACodable", "extension UInt: GACodable", "case .uint(let u): self = Double(u)",
		"extension Int8: GACodable", "if let n = Int(text) { return .int(n) }",
	} {
		if !strings.Contains(codec, want) {
			t.Errorf("the codec lacks %q", want)
		}
	}
	if strings.Count(codec, "case uint(UInt64)") != 1 {
		t.Error("a duplicate enum case does not compile")
	}
	if strings.Index(codec, "import Foundation") > strings.Index(codec, "fileprivate indirect enum GAJSON") || !strings.Contains(codec, "import Foundation") {
		t.Error("`String.range(of:)` is Foundation's: the import comes before the first declaration")
	}
	if strings.Contains(codec, "__INTS__") {
		t.Error("the placeholder was not filled")
	}
}

func TestAFunctionThatIsGoneFromTheOriginalSaysSo(t *testing.T) {
	m := swiftManifest()
	m.Exports = append(m.Exports, core.Export{Name: "removed", File: "Geo.swift"})
	if _, err := WrapperFiles(m, swiftRoot(t), true); err == nil || !strings.Contains(err.Error(), "`removed` is no longer a top-level function of Geo.swift") {
		t.Errorf("%v", err)
	}
}
