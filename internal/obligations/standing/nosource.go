package standing

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/walk"
)

// NoSource refuses a folder where `analyze` finds no source of a supported language, nothing is
// declared (no source file of obligations) and nothing is recorded (no case, no stored fallback,
// no bindings file): an empty folder or a mistyped --repo. `attest` would sign an ADR for code
// that does not exist, and `--check` would print the command that attests every family (upstream
// #1321, #1758). An original with recorded cases and no source, such as a binary, is decided as
// before. It writes nothing.
func NoSource(repo string) error {
	root, err := walk.ResolveRoot(repo)
	if err != nil {
		return err
	}
	for _, rel := range []string{obligations.SourceFile, app.CasesDir, FallbacksFile, evidence.BindingsFile} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			return nil
		}
	}
	rep, err := analyze.Run(root, analyze.Options{})
	if err != nil || rep.Summary.SourceFiles > 0 {
		return nil
	}
	return fmt.Errorf("no source of a supported language in %s and nothing recorded there: nothing to decide, and nothing was written; check the folder (or --repo)", root)
}
