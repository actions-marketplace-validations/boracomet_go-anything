package swift

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func fixture() string {
	return filepath.Join("..", "..", "..", "testdata", "fixtures", "swift", "package")
}

func TestTypesMapToTheDialectOrAReason(t *testing.T) {
	for swift, want := range map[string]string{
		"String": "string", "Int": "int", "Swift.Int32": "int", "Double": "number", "Bool": "boolean",
		"Void": "void", "()": "void", "Int?": "int | undefined", "Optional<String>": "string | undefined",
		"[String]": "string[]", "Array<Int>": "int[]", "[Int?]": "(int | undefined)[]",
		"[String: Int]": "Record<string, int>", "Dictionary<String, [Double]>": "Record<string, number[]>",
		"[String: [String: Bool]]": "Record<string, Record<string, boolean>>", "UInt64": "uint", "UInt32": "int",
	} {
		if got, why := ToTS(swift); got != want || why != "" {
			t.Errorf("%s: %q, %q (want %q)", swift, got, why, want)
		}
	}
	for swift, reason := range map[string]string{
		"(Int) -> Int": "closure", "inout Int": "inout", "[Int: String]": "keys are strings",
		"Set<Int>": "order changes", "(Int, String)": "tuple", "Point": "uses the class `Point`",
		"Character": "grapheme", "Date": "Foundation type `Date`", "Any": "values of any type",
	} {
		if _, why := ToTS(swift); !strings.Contains(why, reason) {
			t.Errorf("%s: %q does not say %q", swift, why, reason)
		}
	}
}

func TestAPrototypeReadsBackWithLabelsAndDefaults(t *testing.T) {
	sig, ok := Signature("public func add(_ a: Int, to b: Int = 2, c: [String: Int]) throws -> Int")
	if !ok {
		t.Fatal("not read")
	}
	if sig.Name != "add" || !sig.Throws || sig.Rethrows || sig.Async || sig.Generic || sig.Ret != "Int" {
		t.Errorf("%+v", sig)
	}
	want := []Param{{"", "a", "Int", "", false}, {"to", "b", "Int", "2", false}, {"c", "c", "[String: Int]", "", false}}
	if !reflect.DeepEqual(sig.Params, want) {
		t.Errorf("%+v", sig.Params)
	}
	if s, _ := Signature("func f()"); s.Ret != "Void" {
		t.Errorf("%+v", s)
	}
}

const exportsSource = `import Foundation

enum ParseError: Error { case empty }

/// Doc.
public func parse(_ text: String) throws -> Int { 0 }
func shout(word w: String) -> String { w }
private func hidden() {}
fileprivate func alsoHidden() {}
func generic<T>(_ x: T) -> T { x }
func later() async -> Int { 1 }
func apply(_ f: (Int) -> Int) -> Int { f(1) }
func sum(_ xs: Int...) -> Int { 0 }
func twice(_ x: Int) -> Int { x }
func twice(_ x: Double) -> Double { x }
@objc public func legacy() -> Int { 0 }
func printer(_ x: Int) -> Int { print(x); return x }
func commented(_ x: Int) -> Int {
    // print(x) is only a comment
    let s = "print(x)"
    return x + s.count
}
struct S { func method() {} }
extension S { func more() {} }
`

func TestExportsAreTopLevelAndVisible(t *testing.T) {
	out := FileExports("Sources/Lib/Text.swift", []byte(exportsSource))
	type row struct{ name, blocker string }
	var got []row
	for _, f := range out {
		got = append(got, row{f.Name, f.Blocker})
	}
	want := []row{
		{"parse", ""}, {"shout", ""},
		{"generic", "generic: the wrapper needs concrete types"}, {"later", "is async"},
		{"apply", "takes or returns a closure"}, {"sum", "takes a variadic parameter `xs`"},
		{"twice", lang.Overloaded}, {"twice", lang.Overloaded},
		{"legacy", "is `@objc`: Objective-C callers bind it by selector"},
		{"printer", "prints (`print`): the recording only compares return values, not output"},
		{"commented", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if out[0].Params[0].TSType != "string" || out[0].Returns != "int" || out[1].Params[0].Name != "w" {
		t.Errorf("%+v %+v", out[0], out[1])
	}
}

func TestScansImportsAndSwiftRisks(t *testing.T) {
	src := "import Foundation\nimport Collections\n\nfunc f(s: String, d: [String: Int], r: Double) throws -> Int {\n    let n = s.count * 2\n    let x = d[\"a\"]!\n    if n < 0 { throw E.bad }\n    return \"\\(r)\".count + x\n}\n"
	facts := scan(src)
	var specs []string
	for _, i := range facts.Imports {
		specs = append(specs, i.Specifier)
	}
	if !reflect.DeepEqual(specs, []string{"Foundation", "Collections"}) {
		t.Errorf("imports %v", specs)
	}
	for _, r := range []risks.Risk{risks.SwiftTraps, risks.GraphemeStrings, risks.Exceptions, risks.UnorderedIteration, risks.DoubleFormatting} {
		if len(facts.Risks[r]) == 0 {
			t.Errorf("risk %v missing: %v", r, facts.Risks)
		}
	}
	if facts.ParseErrors != 0 {
		t.Error("parse errors")
	}
	if not := scan("func g(_ ok: Bool) -> Bool {\n    return !ok\n}\n"); len(not.Risks[risks.SwiftTraps]) != 0 {
		t.Errorf("a prefix ! is no trap: %v", not.Risks)
	}
	if bad := scan("func (((\n"); bad.ParseErrors != 1 {
		t.Error("a broken file has no parse error")
	}
}

func TestPackageDependenciesAreNamedFromTheManifest(t *testing.T) {
	manifest := `let package = Package(
    name: "Geo",
    dependencies: [
        .package(url: "https://github.com/apple/swift-argument-parser", from: "1.2.0"),
        .package(url: "https://github.com/apple/swift-collections.git", from: "1.0.0"),
        .package(name: "Local", path: "../Local"),
    ]
)`
	if got := PackageDependencies(manifest); !reflect.DeepEqual(got, []string{"swift-argument-parser", "swift-collections", "Local"}) {
		t.Errorf("%v", got)
	}
}

func TestTheFixtureTargetIsReadThroughThePlugin(t *testing.T) {
	p, err := core.PluginFor(core.LangSwift)
	if err != nil {
		t.Fatal(err)
	}
	if score := p.Detect(fixture()); score < 1000 {
		t.Errorf("Detect = %d", score)
	}
	ux, err := p.Exports(fixture(), "Sources/TextKit/TextKit.swift")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ux.Exports {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"addCounts", "visibleLength", "parseScore", "average", "wordCounts"}) {
		t.Errorf("exports %v", names)
	}
	if len(ux.Kept) != 1 || ux.Kept[0].Name != "applyTwice" || ux.Kept[0].Reason != "takes or returns a closure" {
		t.Errorf("kept %+v", ux.Kept)
	}
	byName := map[string]core.Export{}
	for _, e := range ux.Exports {
		byName[e.Name] = e
	}
	if e := byName["average"]; e.Returns != "number | undefined" || e.Params[0].TSType != "number[]" {
		t.Errorf("average %+v", e)
	}
	if e := byName["wordCounts"]; e.Returns != "Record<string, int>" || e.Params[1].TSType != "string[]" {
		t.Errorf("wordCounts %+v", e)
	}
}

func TestDiscoveryReadsPackagesTestsAndUIFiles(t *testing.T) {
	ws, err := discover(fixture())
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].SrcRoot != "Sources" || !reflect.DeepEqual(ws.Packages[0].Deps, []string{"swift-algorithms"}) {
		t.Errorf("%+v", ws.Packages)
	}
	kinds := map[string]lang.FileKind{}
	for _, f := range ws.Files {
		kinds[f.Path] = f.Kind
	}
	if kinds["Sources/TextKit/TextKit.swift"] != lang.Source || kinds["Tests/TextKitTests/TextKitTests.swift"] != lang.Test {
		t.Errorf("%v", kinds)
	}
	ix := lang.NewIndex(ws)
	p := Plugin{}
	if r := p.Resolve("Sources/TextKit/TextKit.swift", "Foundation", ix); r.Kind != lang.ToPlatform {
		t.Errorf("Foundation: %+v", r)
	}
	if r := p.Resolve("Tests/TextKitTests/TextKitTests.swift", "TextKit", ix); r.Kind != lang.ToFile {
		t.Errorf("TextKit: %+v", r)
	}
	if r := p.Resolve("x.swift", "Algorithms", ix); r.Kind != lang.ToExternal || r.Name != "Algorithms" {
		t.Errorf("Algorithms: %+v", r)
	}
}

// rust-anything src/lang/effects.rs and swift.rs: Swift's wider environment (#1365, #1457) and
// clock and randomness (#1421) lists, a call counted once per line (#1401), and a generic Set or
// Dictionary, or one built by a call, as hash ordered.
func TestTheWiderSwiftListsAndHashOrderedCollections(t *testing.T) {
	for _, call := range []string{"FileManager.default.temporaryDirectory.path", "NSUserName()", "NSFullUserName()",
		"NSTemporaryDirectory()", "NSHomeDirectory ()", "String(cString: getenv(\"HOME\")!)"} {
		code := "public func f(_ x: String) -> String {\n    return " + call + " + x\n}"
		if r := reason([]string{"x"}, code); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", call, r)
		}
	}
	for _, call := range []string{"DispatchTime.now().uptimeNanoseconds", "UInt64(arc4random())", "CFAbsoluteTimeGetCurrent()",
		"Int(arc4random_uniform (6)) + 1", "drand48()"} {
		code := "public func f() -> Double {\n    return " + call + "\n}"
		if r := reason(nil, code); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", call, r)
		}
	}
	if r := reason(nil, "public func f() -> Int {\n    return myarc4random()\n}"); r != "" {
		t.Errorf("a longer name: %q", r)
	}
	cases := []struct {
		code string
		risk risks.Risk
	}{
		{"let suits = [\"hearts\", \"spades\"]\npublic func shuffledSuits() -> [String] {\n    return suits.shuffled()\n}\n", risks.ClockAndRandom},
		{"public func roll() -> Int {\n    return Int(arc4random_uniform(6)) + 1\n}\n", risks.ClockAndRandom},
		{"public func stamp() -> Double {\n    return CFAbsoluteTimeGetCurrent()\n}\n", risks.ClockAndRandom},
		{"public func configPath(_ name: String) -> String {\n    return NSHomeDirectory() + \"/\" + name\n}\n", risks.SharedState},
		{"public func home() -> String {\n    guard let value = getenv(\"HOME\") else { return \"\" }\n    return String(cString: value)\n}\n", risks.SharedState},
	}
	for _, c := range cases {
		if facts := scan(c.code); len(facts.Risks[c.risk]) == 0 {
			t.Errorf("%s: %v", c.code, facts.Risks)
		}
	}
	if facts := scan("func f() -> String? { return [\"a\", \"b\"].randomElement() }\n"); len(facts.Risks[risks.ClockAndRandom]) == 0 {
		t.Errorf("randomElement: %v", facts.Risks)
	}
	if facts := scan("func f() -> Date { return Date() }\n"); !reflect.DeepEqual(facts.Risks[risks.ClockAndRandom], []int{1}) {
		t.Errorf("Date() counted %v", facts.Risks[risks.ClockAndRandom])
	}
	for _, body := range []string{
		"let s: Set<String> = []\n    return s.count",
		"let d: Dictionary<String, Int> = [:]\n    return d.count",
		"let s: Swift.Set<Int> = []\n    return s.count",
		"return Array(Set(words)).count",
		"return Set<String>(words).count",
		"return Dictionary(grouping: words, by: { $0 }).count",
		"return Dictionary<String, Int>().count",
	} {
		facts := scan("func f(_ words: [String]) -> Int {\n    " + body + "\n}\n")
		if facts.ParseErrors != 0 || len(facts.Risks[risks.UnorderedIteration]) == 0 {
			t.Errorf("%s: %d errors, %v", body, facts.ParseErrors, facts.Risks)
		}
	}
	for _, body := range []string{
		"let xs: [String] = []\n    return xs.count",
		"let n: Settings = Settings()\n    return n.count",
		"return Array(words).count",
		"let e: Set<Int>.Element = 1\n    return e",
		"let i: Dictionary<String, Int>.Index? = nil\n    return i == nil ? 0 : 1",
	} {
		if facts := scan("func f(_ words: [String]) -> Int {\n    " + body + "\n}\n"); len(facts.Risks[risks.UnorderedIteration]) != 0 {
			t.Errorf("%s: %v", body, facts.Risks)
		}
	}
}
