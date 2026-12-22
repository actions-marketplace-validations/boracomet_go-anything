package gate_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/gate"
)

// The names and lines `bridge` lists a class under are the ones its error paths are found by.
func TestRaiseSitesReadTheClassesBridgeLists(t *testing.T) {
	const ts = `class Inner {
  #sep: string
  constructor(sep: string) {
    if (!sep) throw new Error('empty separator')
    this.#sep = sep
  }
  add(n: number): number {
    if (n < 0) throw new RangeError('negative')
    return n
  }
}
export { Inner as Tally }
`
	for _, c := range []struct{ file, source, want string }{
		{"tally.py", tallyOriginal, "Tally.__init__ tally.py:4"},
		{"tally.ts", ts, "Tally.constructor tally.ts:4|Tally.add tally.ts:8"},
	} {
		repo := t.TempDir()
		if err := os.WriteFile(filepath.Join(repo, c.file), []byte(c.source), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: c.file})
		if err != nil {
			t.Fatal(err)
		}
		sites, err := gate.SourceOriginal{}.RaiseSites(out.Manifest, out.ModuleDir)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range sites {
			got = append(got, fmt.Sprintf("%s %s:%d", s.Export, s.File, s.Line))
		}
		if strings.Join(got, "|") != c.want {
			t.Errorf("%s: got %v, want %s", c.file, got, c.want)
		}
	}
}
