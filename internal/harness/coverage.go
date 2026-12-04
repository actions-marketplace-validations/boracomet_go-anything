package harness

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/recording"
)

// coverageDir is where the coverage reports of one run go, inside WorkDir.
const coverageDir = "coverage"

// extras is what Coverage adds to the driver processes a run starts: environment, and
// arguments before the driver's script (Python: a wrapper that runs it under a line tracer).
type extras struct {
	env    []string
	before []string
	// stripOnly: node strips types without transforming them (V8's offsets must be the file's).
	stripOnly bool
}

type extrasKey struct{}

func withExtras(ctx context.Context, e extras) context.Context {
	return context.WithValue(ctx, extrasKey{}, e)
}

func runExtras(ctx context.Context) extras {
	e, _ := ctx.Value(extrasKey{}).(extras)
	return e
}

// Coverage implements core.Harness: the recorded cases, replayed on the original under a line
// coverage tool (Python: `sys.monitoring` or `sys.settrace`; TS/JS: V8's own coverage).
func (Harness) Coverage(ctx context.Context, moduleDir string, files []string, opts core.DiffOptions) (*core.Coverage, error) {
	return Coverage(ctx, moduleDir, files, opts.NodeArgs)
}

// Coverage runs every recorded function case on the original and reports how many lines of files
// they ran. A nil Coverage with a nil error: nothing could be measured (no report was written, or
// the files hold no code).
func Coverage(ctx context.Context, moduleDir string, files []string, nodeArgs []string) (*core.Coverage, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	var inputs []recording.Input
	for _, c := range cases {
		if c.Fn != "" {
			inputs = append(inputs, recording.Input{Fn: c.Fn, Args: c.Args, Kwargs: c.Kwargs})
		}
	}
	if len(inputs) == 0 || len(files) == 0 {
		return nil, nil
	}
	work := filepath.Join(moduleDir, WorkDir)
	dir := filepath.Join(work, coverageDir)
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	cov, ok := coverer(m.Language)
	if !ok {
		return nil, nil
	}
	x, err := cov.CoverageRun(work, dir, files)
	if err != nil {
		return nil, err
	}
	outs, err := runSide(withExtras(ctx, x), moduleDir, m, original, inputs, nodeArgs)
	if err != nil {
		return nil, err
	}
	if x.stripOnly && needsTransform(outs) {
		// The original loads only transformed, as rust-anything retries on
		// ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX; its transformed files are then left out.
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		x.stripOnly = false
		if _, err := runSide(withExtras(ctx, x), moduleDir, m, original, inputs, nodeArgs); err != nil {
			return nil, err
		}
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		real = root
	}
	return cov.CoverageReport(dir, real, files), nil
}

// coverer is the language's Coverer: its Driver, when that measures coverage.
func coverer(lang core.Lang) (Coverer, bool) {
	d, ok := Drivers.Lookup(lang)
	if !ok {
		return nil, false
	}
	c, ok := d.(Coverer)
	return c, ok
}

// relativeTo writes path relative to root with `/`.
func relativeTo(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

func finish(c *core.Coverage) *core.Coverage {
	if len(c.Files) == 0 {
		return nil
	}
	sort.Slice(c.Files, func(i, j int) bool { return c.Files[i].File < c.Files[j].File })
	return c
}

// blockLines are the line numbers (from 1) of every block `enable` put into a source file: they
// are go-anything's, not the original's, so coverage leaves them out. An enabled unit's
// recording runs the original's own functions (its switch is set to `original`), and the block's
// lines are never what the cases are meant to reach.
func blockLines(text string) map[int]bool {
	out := map[int]bool{}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		at := strings.Index(lines[i], block.Start+" ")
		if at < 0 {
			continue
		}
		owner, _, ok := strings.Cut(lines[i][at+len(block.Start)+1:], " is on.")
		if !ok {
			continue
		}
		end := block.End + " " + owner
		for j := i + 1; j < len(lines); j++ {
			if strings.HasSuffix(strings.TrimRight(lines[j], " \t\r\v\f"), end) {
				for n := i; n <= j; n++ {
					out[n+1] = true
				}
				i = j
				break
			}
		}
	}
	return out
}

func blockLinesOf(path string) map[int]bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return blockLines(string(data))
}
