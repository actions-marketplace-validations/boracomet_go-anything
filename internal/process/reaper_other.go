//go:build !unix

package process

// Track does nothing here: without process groups, a killed go-anything's programs are not
// tracked.
func Track(int) (untrack func()) { return func() {} }
