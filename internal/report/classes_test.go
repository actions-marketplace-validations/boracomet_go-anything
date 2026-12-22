package report

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The report's fallback share adds up the cases of what the Go module lacks, a class by its name.
func TestAScenarioCountsForItsClass(t *testing.T) {
	dir := t.TempDir()
	cases := `{"fn":"f","args":[],"ok":1,"post":true}
{"class":"Counter","ctor":[],"calls":[],"results":[{"ok":true}]}
{"class":"Counter","ctor":[1],"calls":[],"results":[{"ok":true}]}
`
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(cases), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := casesPerFunction(dir); got["f"] != 1 || got["Counter"] != 2 || len(got) != 2 {
		t.Errorf("cases per function: %v", got)
	}
}
