// Package port is the Go port of `src/go/format.ts` (TypeScript/JavaScript).
//
// Replace each panic with the port of the original function. Where the original raises or
// throws, return an error whose text is "Class: message" (for example
// errors.New("ValueError: size must be positive")): the caller gets that class back. Keep this
// package pure Go: no cgo, no unsafe, no new processes. `go-anything diff` checks the
// port against what the original recorded.
package port

import (
	"format_go/goany"
)

// Format is the port of `format` (src/go/format.ts:7).
func Format(text goany.Value, options goany.Value) (goany.Value, error) {
	panic("go-anything: not ported: format")
}
