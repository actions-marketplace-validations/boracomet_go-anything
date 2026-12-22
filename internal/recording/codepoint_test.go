package recording

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// boundaries.rs `python_code_points_give_the_characters_around_them` (the values' half).
func TestACodePointGivesTheCharactersAroundIt(t *testing.T) {
	source := "def width(wc: str, n: int = 0) -> int:\n    ucs = ord(wc) if wc else 0\n    if ucs and ucs < 32:\n        return -1\n    if 0x7F <= ucs < 0xA0:\n        return -1\n    if ord(wc[0]) == 0x300:\n        return 0\n    return 1\n"
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "unit.py"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	f := core.Export{Name: "width", File: "unit.py", Line: 1, Returns: "int", Params: []core.Param{{Name: "wc", TSType: "string"}, {Name: "n", TSType: "int", Optional: true, Default: "0"}}}
	m := &core.Manifest{Language: core.LangPython, Unit: "unit.py", Exports: []core.Export{f}}
	found := FindBoundaries(m, root)
	if found == nil {
		t.Fatal("no scan")
	}
	var texts []string
	for _, args := range found.Args(f, [][]jsonv.Value{{jsonv.StringValue("x"), jsonv.IntValue(1)}}, 100) {
		texts = append(texts, args[0].Str())
	}
	for _, n := range []rune{31, 32, 33, 0x7E, 0x7F, 0x80, 0x9F, 0xA0, 0xA1, 0x2FF, 0x300, 0x301} {
		if !slices.Contains(texts, string(n)) {
			t.Errorf("%#x is not among %q", n, texts)
		}
	}
	for _, s := range texts {
		if utf8.RuneCountInString(s) != 1 {
			t.Errorf("%q: a code point is no length", s)
		}
	}
}
