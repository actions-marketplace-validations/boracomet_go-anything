package recording

import (
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// Fresh is one round of inputs for `fuzz`: `count` generated argument lists per function from a
// salt, with none of the traps and none of the `--inputs` lines (rust-anything's
// `generate_cases_salted` for a salt other than 0, which gives the recorded inputs). The same
// salt gives the same inputs.
func Fresh(m *core.Manifest, count int, salt uint64) []Input {
	var out []Input
	for _, f := range m.Exports {
		for i, args := range Generate(f.Params, f.Name, count, salt) {
			ShapeArgs(m.Language, i, f.Params, args)
			out = append(out, SplitNamed(m.Language, f, args))
		}
	}
	return out
}

// FreshBoundaries are up to count more inputs per function for `fuzz`: the constants the original
// compares with (found), put into recorded calls and into the fresh argument lists of salt.
func FreshBoundaries(m *core.Manifest, found *Boundaries, recorded []core.Case, count int, salt uint64) []Input {
	var out []Input
	for _, f := range m.Exports {
		if len(found.Functions[f.Name].Constants) == 0 {
			continue
		}
		for _, args := range found.Fresh(f, recorded, Generate(f.Params, f.Name, count, salt), count) {
			out = append(out, SplitNamed(m.Language, f, args))
		}
	}
	return out
}

// RandomValue is a random value of type t, as the generators draw it.
func RandomValue(t codegen.Type, rng *Rng) jsonv.Value { return value(t, rng) }

// JSONValues is the list a `null` leaf of a structured argument is replaced from.
func JSONValues() []jsonv.Value { return mustParse(jsonValues).Items() }

// SplitMix is the seed scrambler `fuzz` derives each round's salt with.
func SplitMix(x uint64) uint64 {
	x += 0x9E3779B97F4A7C15
	x = (x ^ (x >> 30)) * 0xBF58476D1CE4E5B9
	x = (x ^ (x >> 27)) * 0x94D049BB133111EB
	return x ^ (x >> 31)
}
