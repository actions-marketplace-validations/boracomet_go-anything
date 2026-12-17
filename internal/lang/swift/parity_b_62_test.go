package swift

import (
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

func TestParityBSwiftPackageManifest(t *testing.T) {
	got := PackageDependencies(`.package(url: ##"https://github.com/apple/swift-collections.git"##, from: "1.0.0")`)
	if !reflect.DeepEqual(got, []string{"swift-collections"}) {
		t.Errorf("extended-delimiter url: %v", got)
	}
	if got := PackageDependencies(`.package(url: ##"broken"#)`); len(got) != 0 {
		t.Errorf("unbalanced delimiter: %v", got)
	}
	if got := PackageDependencies("// .package(url: \"https://x/old.git\", from: \"1.0.0\")\n/* .package(name: \"gone\") */\n.package(url: \"https://x/new.git\", from: \"1.0.0\")"); !reflect.DeepEqual(got, []string{"new"}) {
		t.Errorf("commented packages: %v", got)
	}
}

func TestParityBSwiftEffectsRawStringsAndSignatures(t *testing.T) {
	src := `import Foundation
func a() -> String { return FileManager.default.temporaryDirectory.path }
func b() -> String { return NSUserName() }
func c() -> String { return NSFullUserName() }
func d() -> String { return NSHomeDirectory() }
func e() -> String { return NSTemporaryDirectory() }
func f() -> String? { return String(cString: getenv("A")) }
func g() -> String { return FileManager.default.homeDirectoryForCurrentUser.path }
func h() -> Int { return Int(arc4random()) }
func i() -> UInt32 { return arc4random_uniform(5) }
func j() -> Double { return drand48() }
func k() -> Double { return CFAbsoluteTimeGetCurrent() }
func l() -> UInt64 { return mach_absolute_time() }
func m() -> UInt64 { return DispatchTime.now().uptimeNanoseconds }
func n() -> Double { return Date(timeIntervalSinceNow: 0).timeIntervalSince1970 }
func o() -> Double { return Date.timeIntervalSinceReferenceDate }
func p() -> Int { return SuspendingClock.now.hashValue }
func q() -> Int { return ContinuousClock.now.hashValue }
func r(_ x: Int) -> Int { FileHandle.standardError.write(Data()); return x }
func s(_ x: Int) -> Int { return Int(getppid()) + x }
func t(_ x: Int) -> Int { return Int(Glibc.gethostname(nil, 0)) + x }
func u(_ x: Int) -> Int { return Calendar.autoupdatingCurrent.firstWeekday + x }
func v() -> String { return NSUUID().uuidString }
func w(_ x: Int) -> Int { return CommandLine.argc == 0 ? x : 1 }
func x(_ n: Int, // the width
       _ /* inner */ s: String) -> Int { return n }
func y(_ n: Int) -> String { let r = #"quote " inside"#; print(r); return String(n) }
func z(_ n: Int) -> String { return #"print(\(n))"# }
func za(_ n: Int) -> Int { /* a */ return n }
func zb(_ a: String, _ n: Int) -> String { return "a" + a + "/" + String(n) }
func zc(_ n: Double) -> Double { return n / 2.0 }
func zd(_ n: ContiguousArray<Int>) -> ContiguousArray<Int> { return n }
func zf(_ n: Int) -> String { return ##"a "quote" \##(String(cString: getenv("A")))"## }
func zg(_ n: Int) -> String { return ##"\#(getenv("A")) \##(n)"## }
func ze(_ n: UInt64!) -> UInt64! { return n }
`
	got := map[string]string{}
	for _, f := range FileExports("a.swift", []byte(src)) {
		got[f.Name] = f.Blocker
	}
	for n, want := range map[string]string{"a": "environment", "b": "environment", "c": "environment", "d": "environment", "e": "environment",
		"f": "environment", "g": "environment", "h": "clock", "i": "clock", "j": "clock", "k": "clock", "l": "clock", "m": "clock", "n": "clock",
		"o": "clock", "p": "clock", "q": "clock", "r": "prints", "s": "environment", "t": "environment", "u": "environment", "v": "clock", "w": "environment",
		"y": "prints", "zf": "environment"} {
		if !strings.Contains(got[n], want) {
			t.Errorf("%s: blocker %q, want %q", n, got[n], want)
		}
	}
	for _, n := range []string{"x", "z", "za", "zb", "zc", "zd", "ze", "zg"} {
		if _, ok := got[n]; !ok {
			t.Errorf("%s: not exported", n)
		} else if got[n] != "" {
			t.Errorf("%s: unexpected blocker %q", n, got[n])
		}
	}
	protos := Prototypes([]byte(src))
	if p := protos["x"]; strings.Contains(p, "//") || strings.Contains(p, "/*") {
		t.Errorf("comments left in the prototype: %q", p)
	}
	// Unordered collections by full or generic spelling.
	for _, body := range []string{"let s = Set<String>()", "let s: Swift.Set<Int> = []", "let d = Dictionary<String, Int>()", "let s = Set(words)", "let s = Set<String>(words)", "let d = Dictionary(grouping: words, by: { $0 })"} {
		facts := scan("func f(words: [String]) { " + body + "; for x in s { print(x) } }\n")
		if len(facts.Risks[risks.UnorderedIteration]) == 0 {
			t.Errorf("%s: no UnorderedIteration %+v", body, facts.Risks)
		}
	}
	// Concatenation and float-literal arithmetic cannot trap.
	for _, body := range []string{`let s = "a" + name`, `let s = dir + "/" + file`, `let y = x / 2.0`} {
		facts := scan("func f(name: String, dir: String, file: String, x: Double) { " + body + " }\n")
		if len(facts.Risks[risks.NumberSemantics]) != 0 || len(facts.Risks[risks.DivisionSemantics]) != 0 {
			t.Errorf("%s flagged: %+v", body, facts.Risks)
		}
	}
}

func TestParityBSwiftOptionalsAndUnnamedParameters(t *testing.T) {
	fns := FileExports("a.swift", []byte("func a(_ n: UInt64!) -> UInt64! { return n }\nfunc pick(_: Int, _ value: Int) -> Int { return value }\n"))
	by := map[string]string{}
	rets := map[string]string{}
	for _, f := range fns {
		by[f.Name] = f.Blocker
		rets[f.Name] = f.Returns
		t.Logf("%s: %q %q %+v", f.Name, f.Blocker, f.Returns, f.Params)
	}
	if rets["a"] != "uint | undefined" || fns[0].Params[0].TSType != "uint | undefined" {
		t.Errorf("`UInt64!` should be optional: %+v", fns[0])
	}
	if by["pick"] != "" {
		t.Errorf("a parameter with no internal binding: %q", by["pick"])
	}
}
