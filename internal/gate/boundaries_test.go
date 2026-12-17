package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/boundaries"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func TestBoundariesCheck(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fee.py"), []byte("def fee(cents):\n    return 0 if cents >= 7350 else 500\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Language: core.LangPython, Unit: "fee.py", Exports: []core.Export{{Name: "fee", File: "fee.py", Line: 1, Params: []core.Param{{Name: "cents", TSType: "int"}}}}}
	call := func(n int64) []core.Case { return []core.Case{{Fn: "fee", Args: []jsonv.Value{jsonv.IntValue(n)}}} }
	const key = "fee: cents = 7350"
	for _, c := range []struct {
		name  string
		note  *recording.BoundaryNote
		cases []core.Case
		want  Status
	}{
		{"hit", nil, call(7350), Pass},
		{"a recording from before", nil, call(7351), Warn},
		{"record knew it and did not try it", &recording.BoundaryNote{Scan: boundaries.Version}, call(7351), Fail},
		{"record tried it and the original gave no case", &recording.BoundaryNote{Scan: boundaries.Version, LeftOut: []string{key}}, call(7351), Warn},
		{"recorded by a scan that found other constants", &recording.BoundaryNote{Scan: boundaries.Version - 1}, call(7351), Warn},
	} {
		mod := t.TempDir()
		if err := recording.SaveRecordedFromRaw(mod, &recording.RecordedFrom{Boundaries: c.note}); err != nil {
			t.Fatal(err)
		}
		got := boundariesCheck(mod, m, root, c.cases)
		if got.Status != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
		if c.want != Pass && (!strings.Contains(got.Detail, key+" (fee.py:2)") || !strings.Contains(got.Fix, "--inputs")) {
			t.Errorf("%s does not name the constant and the fix: %+v", c.name, got)
		}
	}
}

// The held-out inputs hold the constants, and stay inside the declared types.
func TestHeldOutInputsDrawTheBoundaries(t *testing.T) {
	root := t.TempDir()
	src := "export function fee(mode: 'a' | 'b', cents: number) { return cents >= 7350 || (mode as string) === 'zzz' }\n"
	if err := os.WriteFile(filepath.Join(root, "fee.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Language: core.LangTS, Unit: "fee.ts", Exports: []core.Export{{Name: "fee", File: "fee.ts", Line: 1,
		Params: []core.Param{{Name: "mode", TSType: "'a' | 'b'"}, {Name: "cents", TSType: "number"}}}}}
	ok := jsonv.BoolValue(true)
	recorded := []core.Case{{Fn: "fee", Args: []jsonv.Value{jsonv.StringValue("a"), jsonv.IntValue(1)}, OK: &ok}}
	inputs, fresh, _ := heldOutInputsIn(m, root, recorded, 50, 3)
	hits := 0
	for _, c := range inputs[:fresh] {
		if f, _ := c.Args[1].Float(); f == 7350 {
			hits++
		}
		if c.Args[0].Str() == "zzz" {
			t.Errorf("an input outside the literal union: %v", c.Args)
		}
	}
	if hits == 0 {
		t.Error("no held-out input is 7350")
	}
}
