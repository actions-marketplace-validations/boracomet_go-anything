package frontdoor

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// Upstream 5.2.0..6.2.0 #2225: `app front-door` on a library reads each unit's source as `analyze`
// does, so a UTF-16 file with a byte order mark keeps its unit in the public API.
func TestGapFrontDoorLibraryReadsUTF16Units(t *testing.T) {
	dir := t.TempDir()
	text := "def add(a: int, b: int) -> int:\n    return a + b\n"
	units := utf16.Encode([]rune(text))
	data := []byte{0xff, 0xfe}
	for _, u := range units {
		data = append(data, byte(u), byte(u>>8))
	}
	if err := os.WriteFile(filepath.Join(dir, "calc.py"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	got := exportsOf(dir, core.LangPython, "calc.py")
	if len(got) != 1 || got[0] != "add" {
		t.Errorf("exports of a UTF-16 unit: %v", got)
	}
}
