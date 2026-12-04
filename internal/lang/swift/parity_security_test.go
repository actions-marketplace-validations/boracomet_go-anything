package swift

import (
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

// Port of rust-anything's tests/security_regressions.rs swift_scan_flags_additive_overflow_trap:
// Swift traps on `+` overflow where Go wraps, and the scan says so.
func TestParitySwiftScanFlagsAdditiveOverflowTrap(t *testing.T) {
	facts := scan("public func add(_ a: Int, _ b: Int) -> Int { return a + b }\n")
	if len(facts.Risks[risks.SwiftTraps]) == 0 {
		t.Fatalf("no SwiftTraps risk: %v", facts.Risks)
	}
}
