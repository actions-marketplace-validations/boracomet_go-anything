package pack

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// built_from.rs `package_ships_only_a_binary_of_the_current_sources`: a library that was not built
// from the port as it is now stays out of the package, whatever the files' dates say.
func TestPackageShipsOnlyALibraryOfTheCurrentSources(t *testing.T) {
	if _, ok := Host(); !ok {
		t.Skip("no package is built for this machine")
	}
	module := fresh(t, "py-textkit")
	left := func() string {
		t.Helper()
		o, err := Package(context.Background(), Options{ModuleDir: module, Out: filepath.Join(t.TempDir(), "out"), DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range o.Notes {
			if strings.Contains(n, "no library of this machine was put in the package") {
				return n
			}
		}
		return ""
	}
	if note := left(); note != "" {
		t.Fatalf("the library of the current sources was left out: %s", note)
	}
	port := filepath.Join(module, core.PortFile)
	text, err := os.ReadFile(port)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(port, append(text, "\nvar edited int\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1_500_000_000, 0)
	if err := os.Chtimes(port, old, old); err != nil {
		t.Fatal(err)
	}
	if note := left(); !strings.Contains(note, "was built from other contents than the port's sources have now") || !strings.Contains(note, "go-anything build") {
		t.Fatalf("a library of an earlier port is shipped: %q", note)
	}
	if err := os.WriteFile(port, text, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(module, ".go-anything")); err != nil {
		t.Fatal(err)
	}
	if note := left(); !strings.Contains(note, "has no record of the sources it was built from") {
		t.Fatalf("a library without a record is shipped: %q", note)
	}
}
