package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/swift"
)

// Upstream 6.0.0 (#1830): a Swift function that takes or returns a ContiguousArray gets a driver
// that compiles, so `record` runs on it; and `UInt64!` is the optional it is, and a parameter with
// no internal name (`_: Int`) gets one in the wrapper.
func TestParity62SwiftRecordsContiguousArrayAndUnnamedParameters(t *testing.T) {
	need(t, "swiftc")
	repo := filepath.Join(t.TempDir(), "repo")
	files := map[string]string{
		"Package.swift": "// swift-tools-version:5.9\nimport PackageDescription\nlet package = Package(name: \"Lists\", products: [.library(name: \"Lists\", targets: [\"Lists\"])], targets: [.target(name: \"Lists\")])\n",
		"Sources/Lists/Lists.swift": `public func doubled(_ xs: ContiguousArray<Int>) -> ContiguousArray<Int> {
    return ContiguousArray(xs.map { $0 * 2 })
}

public func pick(_: Int, _ value: Int) -> Int {
    return value
}

public func echo(_ n: UInt64!) -> UInt64! {
    return n
}
`,
	}
	for rel, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	unit := "Sources/Lists/Lists.swift"
	p, err := core.PluginFor(core.LangSwift)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := p.Exports(repo, unit)
	if err != nil || len(ux.Exports) != 3 {
		t.Fatalf("%v %+v", err, ux)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: unit, Lang: core.LangSwift}, ux)
	if err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	cases := `{"fn": "doubled", "args": [[1, 2, 3]]}
{"fn": "doubled", "args": [[]]}
{"fn": "pick", "args": [1, 2]}
{"fn": "echo", "args": [null]}
{"fn": "echo", "args": [18446744073709551615]}
`
	if err := os.WriteFile(inputs, []byte(cases), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases != 5 {
		t.Fatalf("recorded %d of 5 cases: %+v", rec.Cases, rec)
	}
}

// Upstream 5.2.0 (#1662, #1726): generated inputs that do not fit a UInt8, Int8, Int16 or UInt32
// parameter are not applicable (not "dropped"), and a left-out item inside an `[Int?]` reads as nil.
func TestParity62SwiftRecordsNarrowIntegersAndOptionalItems(t *testing.T) {
	need(t, "swiftc")
	repo := filepath.Join(t.TempDir(), "repo")
	files := map[string]string{
		"Package.swift": "// swift-tools-version:5.9\nimport PackageDescription\nlet package = Package(name: \"Narrow\", products: [.library(name: \"Narrow\", targets: [\"Narrow\"])], targets: [.target(name: \"Narrow\")])\n",
		"Sources/Narrow/Narrow.swift": `public func bytes(_ a: UInt8, _ b: Int8, _ c: Int16, _ d: UInt32) -> Int {
    return Int(a) + Int(b) + Int(c) + Int(d)
}

public func total(_ xs: [Int?]) -> Int {
    return xs.reduce(0) { $0 + ($1 ?? 0) }
}
`,
	}
	for rel, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	unit := "Sources/Narrow/Narrow.swift"
	p, err := core.PluginFor(core.LangSwift)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := p.Exports(repo, unit)
	if err != nil || len(ux.Exports) != 2 {
		t.Fatalf("%v %+v", err, ux)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: unit, Lang: core.LangSwift}, ux)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 60})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if rec.Cases == 0 {
		t.Fatalf("%+v", rec)
	}
}
