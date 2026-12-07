package recording

import "github.com/boracomet/go-anything/internal/jsonv"

// Shaped is a value that fits a TS shape, drawn from rng: what state exploration falls back to
// for a type it has no small values of (bytes, paths).
func Shaped(s Shape, types []LocalType, rng *Rng) jsonv.Value { return shaped(s, types, rng, 0) }

// Num is a float as the recordings write it (integral floats keep `.0`).
func Num(f float64) jsonv.Value { return num(f) }

// Undefined is the `{"$undefined": true}` marker of an omitted argument.
func Undefined() jsonv.Value { return undefinedValue() }
