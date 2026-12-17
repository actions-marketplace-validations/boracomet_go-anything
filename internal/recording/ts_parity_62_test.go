package recording

import (
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestParity62TSShapeGeneration(t *testing.T) {
	rng := NewRng(42)

	// Date, Set, Map, Uint8Array, bigint never get random JSON (#1735, #1736, #1701, #1829).
	for i := 0; i < 30; i++ {
		args := argsFor([]core.Param{
			{Name: "d", TSType: "Date"},
			{Name: "s", TSType: "Set<string>"},
			{Name: "m", TSType: "Map<string, number>"},
			{Name: "b", TSType: "Uint8Array"},
			{Name: "n", TSType: "bigint"},
		}, nil, rng)
		if _, ok := args[0].Get("$date"); !ok {
			t.Fatalf("iter %d: Date param got %s", i, args[0].String())
		}
		if _, ok := args[1].Get("$set"); !ok {
			t.Fatalf("iter %d: Set param got %s", i, args[1].String())
		}
		if _, ok := args[2].Get("$map"); !ok {
			t.Fatalf("iter %d: Map param got %s", i, args[2].String())
		}
		if _, ok := args[3].Get("$typed"); !ok {
			t.Fatalf("iter %d: Uint8Array param got %s", i, args[3].String())
		}
		if _, ok := args[4].Get("$bigint"); !ok {
			t.Fatalf("iter %d: bigint param got %s", i, args[4].String())
		}
	}

	// Negative number, bigint, and template literal types (#1994).
	if s := ParseShape("-1 | 0 | 1"); s.Kind != ShUnion || s.Items[0].Kind != ShLitNum || s.Items[0].Num != -1 {
		t.Fatalf("negative number union: %+v", s)
	}
	if s := ParseShape("-1n | 2n"); s.Kind != ShUnion || s.Items[0].Kind != ShLitBigInt || s.Items[0].Str != "-1" {
		t.Fatalf("negative bigint union: %+v", s)
	}
	if s := ParseShape("`v${number}`"); s.Kind != ShStr {
		t.Fatalf("template literal shape: %+v", s)
	}

	// String literal union ('kb' | 'mb') generates mostly its literals (#1737).
	hits := 0
	for i := 0; i < 40; i++ {
		args := argsFor([]core.Param{{Name: "u", TSType: "'kb' | 'mb'"}}, nil, rng)
		if args[0].Str() == "kb" || args[0].Str() == "mb" {
			hits++
		}
	}
	if hits < 20 {
		t.Fatalf("string literal union produced only %d/40 literal hits", hits)
	}

	// Local type named Uint8Array takes precedence over JS Uint8Array (#1701).
	local := []LocalType{{Name: "Uint8Array", Text: "{ len: number }", Alias: true}}
	if s := resolveShape("Uint8Array", nil, local); s.Kind != ShObject {
		t.Fatalf("local Uint8Array should resolve to object, got %+v", s)
	}
}
