package gate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// Upstream 5.3.0 (#1773 family, entry "recognize replaced entries ... even when the file
// shrinks"): a known difference swapped for another is an entry added since the last passing gate,
// though the file kept its size or got smaller; a baseline without fingerprints still counts.
func TestGapAReplacedKnownDiffIsAnAddedOneEvenWhenTheFileDoesNotGrow(t *testing.T) {
	_, mod := newPort(t)
	old := `{"fn":"f","args":[1],"actual":2,"reason":"rounding"}`
	swapped := `{"fn":"f","args":[7],"actual":9,"reason":"rounding"}`
	var entries []jsonv.Value
	v, err := jsonv.Parse([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	entries = append(entries, v)
	b := &Baseline{KnownDiffs: ptr(1), KnownDiffEntries: knownDiffFingerprints(entries)}

	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), old+"\n")
	if c := acceptedDiffsCheck(mod, 0, 100, b, Options{}); c == nil || c.Status != Pass {
		t.Fatalf("the same entry was refused: %+v", c)
	}
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), swapped+"\n")
	c := acceptedDiffsCheck(mod, 0, 100, b, Options{})
	if c == nil || c.Status != Fail || !strings.Contains(c.Detail, "1 entry was added") {
		t.Fatalf("a replaced entry went through: %+v", c)
	}
	// The count alone, as an older baseline has it, cannot tell.
	if c := acceptedDiffsCheck(mod, 0, 100, &Baseline{KnownDiffs: ptr(1)}, Options{}); c == nil || c.Status != Pass {
		t.Errorf("%+v", c)
	}
}

func ptr(n int) *int { return &n }
