package gate

import "context"

// UnitChecksFailed names the checks that fail on a Go module with no manifest (a unit written by
// hand): gofmt, vet, its tests, and the ported check. rust-anything's lift runs `rust_checks`
// and `ported_check` on such a crate (src/lift.rs:1761-1767) instead of the whole gate, which
// needs a recording. Added for `app lift` by the app-parity session.
func UnitChecksFailed(ctx context.Context, moduleDir string) []string {
	var failed []string
	var notes []string
	add := func(c Check) {
		if c.Status == Fail {
			failed = append(failed, c.Name)
		}
	}
	toolChecks(ctx, ExecRunner{}, moduleDir, &notes, add)
	add(portedCheck(moduleDir, loadGoFiles(moduleDir, nil)))
	return failed
}
