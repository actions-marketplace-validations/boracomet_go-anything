package codegen

import (
	_ "embed"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// An int of any size. A stub takes Python's `int` as an int64, which is what most units need, and
// the wrapper refuses a value outside it. A port that must take such values writes *big.Int in
// port.go; `refresh` then keeps the parameter or the result as `pyint` in the manifest, `record`,
// `gate` and `fuzz` go on giving it integers, some outside int64, and the module carries
// goany/bigint.go. The value crosses the JSON wire: the binary one has no integer of that size.

// BigIntFile is goany/bigint.go, carried by a port module that names a *big.Int.
//
//go:embed goany/bigint.go
var BigIntFile []byte

// BigIntType is the dialect type of Go's *big.Int for lang, "" for a language whose integers have
// a size.
func BigIntType(lang core.Lang) string {
	if lang == core.LangPython {
		return "pyint"
	}
	return ""
}

// WidenInts is the dialect type ts with every int of it a pyint, so `int[]` is `pyint[]` and
// `int | undefined` stays optional: what `refresh` keeps for a port that writes *big.Int where the
// stub had int64.
func WidenInts(lang core.Lang, ts string) string {
	wide := BigIntType(lang)
	if wide == "" {
		return ts
	}
	var b strings.Builder
	word := func(c byte) bool {
		return c == '_' || c == '$' || c == '\'' || c == '"' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c > 127
	}
	for i := 0; i < len(ts); {
		if !word(ts[i]) {
			b.WriteByte(ts[i])
			i++
			continue
		}
		j := i
		for j < len(ts) && word(ts[j]) {
			j++
		}
		if ts[i:j] == "int" {
			b.WriteString(wide)
		} else {
			b.WriteString(ts[i:j])
		}
		i = j
	}
	return b.String()
}

// usesBigInt reports a *big.Int in t.
func usesBigInt(t Type) bool {
	return t.Kind == Big || (t.Elem != nil && usesBigInt(*t.Elem))
}

// namesBigInt reports a *big.Int in the signature of one of the functions, methods and
// constructors.
func namesBigInt(funcs []Func, classes []Class) bool {
	all := append([]Func(nil), funcs...)
	for _, c := range classes {
		all = append(append(all, c.Ctor), c.Methods...)
	}
	for _, f := range all {
		if usesBigInt(f.Ret) {
			return true
		}
		for _, p := range f.Params {
			if usesBigInt(p.Type) {
				return true
			}
		}
	}
	return false
}

// needsBigInt is namesBigInt for a manifest.
func needsBigInt(m *core.Manifest) (bool, error) {
	funcs, err := Plan(m)
	if err != nil {
		return false, err
	}
	classes, err := PlanClasses(m)
	if err != nil {
		return false, err
	}
	return namesBigInt(funcs, classes), nil
}
