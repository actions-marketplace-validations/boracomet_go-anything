package gate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// A held-out input of a C unit keeps each integer argument inside its parameter's C type: the C
// driver casts the argument, so 2147483648 for a `char` would reach the original as 0, a call
// the signature does not allow (and for a separator, one that makes strchr read past the string).
func TestHeldOutInputsOfACUnitStayInsideTheirCTypes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "m.c"), []byte("int pick(char sep, int n) { return sep + n; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Language: core.LangC, Unit: "m.c", Exports: []core.Export{{Name: "pick", File: "m.c", Line: 1, Returns: "int",
		Params: []core.Param{{Name: "sep", TSType: "int"}, {Name: "n", TSType: "int"}}}}}
	var cases []core.Case
	for _, sep := range []int64{-2147483648, -128, 5, 127} {
		cases = append(cases, core.Case{Fn: "pick", Args: []jsonv.Value{jsonv.IntValue(sep), jsonv.IntValue(3000)}})
	}
	for seed := uint64(1); seed <= 20; seed++ {
		inputs, _, _ := heldOutInputsIn(m, root, cases, 60, seed)
		if len(inputs) == 0 {
			t.Fatalf("seed %d: no held-out input", seed)
		}
		for _, in := range inputs {
			sep, ok := in.Args[0].Int()
			if !ok || sep < -128 || sep > 127 {
				t.Fatalf("seed %d: pick(%v, ...) has a `char` outside -128..127", seed, in.Args[0])
			}
		}
	}
	// `int` is 32 bits: 3000 and its sign flip stay; without the original's files nothing is judged.
	if !signaturesOf(m, root).allows("pick", []jsonv.Value{jsonv.IntValue(-1), jsonv.IntValue(-3000)}) {
		t.Error("an in-range call was refused")
	}
	if !signaturesOf(m, "").allows("pick", []jsonv.Value{jsonv.IntValue(1 << 40), jsonv.IntValue(0)}) {
		t.Error("without the original's files a call was judged by C types")
	}
}
