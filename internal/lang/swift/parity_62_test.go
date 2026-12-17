package swift

import (
	"strings"
	"testing"
)

// Upstream 5.2.0..6.2.0 Swift (#2203, #2204 family, #1960, #1746, #1570, #1400, #1918): effects,
// typed throws and non-literal defaults keep a function in Swift.
func TestParity62SwiftEffectsTypedThrowsAndDefaults(t *testing.T) {
	src := `import Foundation
let defaultWidth = 80
func a(_ x: Int) -> Int { return x + CommandLine.arguments.count }
func b(_ x: Int) -> Int { return x + Int(Darwin.getpid()) }
func c(_ x: Int) -> Int { return x + Int(getuid()) }
func d(_ x: Int) -> String { return TimeZone.current.identifier + String(x) }
func e(_ x: Int) -> String { return Locale.autoupdatingCurrent.identifier }
func f() -> Double { return CACurrentMediaTime() }
func g() -> Int { return NSDate().hashValue }
func h() -> Int { return time(nil) }
func i() -> Int { return Int(lrand48()) }
func j() -> Double { return ContinuousClock().now.hashValue }
func k(_ x: Int) -> Int { FileHandle.standardOutput.write(Data()); return x }
func l(_ s: String) throws(ParseError) -> Int { return 1 }
func m(_ s: String) throws(any Error) -> Int { return 1 }
func n(_ x: Int, width: Int = defaultWidth) -> Int { return x }
func o(_ x: Int, width: Double = Double.pi * 2) -> Int { return x }
func p(_ x: Int, w: Int = 80, s: String = "a b", z: Double = -1.5, b: Bool = true, o: Int? = nil, a: [Int] = []) -> Int { return x }
func q(_ x: Int) -> Int { return x + 1 }
`
	got := map[string]string{}
	for _, f := range FileExports("a.swift", []byte(src)) {
		got[f.Name] = f.Blocker
	}
	for n, want := range map[string]string{"a": "environment", "b": "environment", "c": "environment", "d": "environment", "e": "environment",
		"f": "clock", "g": "clock", "h": "clock", "i": "clock", "j": "clock", "k": "prints", "l": "typed throws",
		"n": "defaultWidth", "o": "not a literal"} {
		if !strings.Contains(got[n], want) {
			t.Errorf("%s: blocker %q, want %q", n, got[n], want)
		}
	}
	for _, n := range []string{"m", "p", "q"} {
		if got[n] != "" {
			t.Errorf("%s: %q", n, got[n])
		}
	}
}
