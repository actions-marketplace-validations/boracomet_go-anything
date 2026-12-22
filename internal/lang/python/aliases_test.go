package python

import (
	"slices"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
)

// python.rs `aliases_inside_module_level_blocks_are_read` (#2756).
func TestAliasesInsideModuleLevelBlocksAreRead(t *testing.T) {
	src := `from typing import TypeAlias
TYPE_CHECKING = False
if TYPE_CHECKING:
    Guarded: TypeAlias = list[int]
    type Stated = list[int]
try:
    Tried: TypeAlias = list[int]
except ImportError:
    pass
if flag:
    Both: TypeAlias = list[int]
else:
    Both: TypeAlias = list[str]
Twice: TypeAlias = list[int]
Twice = dict
Shared = dict
def f(a: Guarded, b: Stated, c: Tried, d: Both, e: Twice) -> Guarded:
    return a
class C:
    def m(self, a: Guarded) -> Guarded:
        return a
def inner() -> None:
    Shared: TypeAlias = list[int]
def g(a: Shared) -> None:
    return None
`
	fns, classes := fileExports("guarded.py", []byte(src))
	byName := map[string]lang.Fn{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	var types []string
	for _, p := range byName["f"].Params {
		types = append(types, p.TSType)
	}
	// A name the module binds twice names no one type.
	if want := []string{"int[]", "int[]", "int[]", "Both", "Twice"}; !slices.Equal(types, want) {
		t.Errorf("f takes %v, want %v", types, want)
	}
	if got := byName["f"].Returns; got != "int[]" {
		t.Errorf("f returns %s", got)
	}
	if len(classes) != 1 || classes[0].Methods[0].Params[0].TSType != "int[]" {
		t.Errorf("a method does not read the alias: %+v", classes)
	}
	// An alias inside a function is not the module's, even when the module binds the name once.
	if got := byName["g"].Params[0].TSType; got != "Shared" {
		t.Errorf("g takes %s", got)
	}
}

// python.rs `parameters_before_a_slash_are_positional_only`.
func TestParametersBeforeASlashArePositionalOnly(t *testing.T) {
	fns, _ := fileExports("m.py", []byte("def f(a, b: int = 1, /, c=2, *, d=3):\n    return a\n\ndef g(a, b=1):\n    return a\n"))
	want := map[string]bool{"f.a": true, "f.b": true, "f.c": false, "f.d": false, "g.a": false, "g.b": false}
	for _, f := range fns {
		for _, p := range f.Params {
			if p.PositionalOnly != want[f.Name+"."+p.Name] {
				t.Errorf("%s.%s: positional-only %v", f.Name, p.Name, p.PositionalOnly)
			}
		}
	}
}
