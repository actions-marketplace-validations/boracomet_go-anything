package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/recording"
)

// exploreClasses explores the states of the unit's classes on the original (all of them, or
// only `only`), with the given argument values: rust-anything's `explore_classes`. Nothing is
// explored with States 0 or for a language other than TS/JS and Python.
func exploreClasses(ctx context.Context, moduleDir string, m *core.Manifest, b explore.Bounds, values explore.Values, only string, inputsFile string, nodeArgs []string) ([]*explore.Graph, error) {
	if b.States <= 0 || explore.Unsupported(m.Language) != "" {
		return nil, nil
	}
	var classes []core.Class
	for _, c := range explore.Explorable(m) {
		if only == "" || c.Name == only {
			classes = append(classes, c)
		}
	}
	if len(classes) == 0 {
		return nil, nil
	}
	settings, err := explore.LoadSettings(moduleDir, m.Classes)
	if err != nil {
		return nil, err
	}
	var given []recording.Input
	if inputsFile != "" {
		text, err := os.ReadFile(inputsFile)
		if err != nil {
			return nil, fmt.Errorf("reading --inputs: %w", err)
		}
		given, err = recording.ParseInputs(m, text, func(n int) string { return fmt.Sprintf("%s:%d", inputsFile, n) })
		if err != nil {
			return nil, err
		}
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	run := func(inputs []recording.Input) ([]*explore.Line, error) {
		results, err := runSide(ctx, moduleDir, m, original, inputs, nodeArgs)
		if err != nil {
			return nil, err
		}
		lines := make([]*explore.Line, len(results))
		for i, r := range results {
			if r.Left != "" {
				continue
			}
			if _, missing := r.Result.Get("missing"); missing {
				return nil, fmt.Errorf("`%s` is not a class the original exports from %s", inputs[i].Class, m.Unit)
			}
			steps, _ := r.Result.Get("results")
			line := &explore.Line{Results: steps.Items()}
			if st, ok := r.Result.Get("state"); ok {
				line.State = &st
			}
			lines[i] = line
		}
		return lines, nil
	}
	var graphs []*explore.Graph
	for _, c := range classes {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("state exploration was stopped: %w", err)
		}
		var s *explore.ClassSettings
		if cs, ok := settings[c.Name]; ok {
			s = &cs
		}
		var types []recording.LocalType
		if m.Language == core.LangPython {
			types = recording.PythonTypes(root, c.File)
		}
		domain := explore.BuildDomain(c, types, s, given, values)
		bounds := b
		if s != nil && s.States != nil {
			bounds.States = *s.States
		}
		if s != nil && s.Depth != nil {
			bounds.Depth = *s.Depth
		}
		g, err := explore.Explore(c.Name, domain, bounds, run)
		if err != nil {
			return nil, fmt.Errorf("exploring the states of %s: %w", c.Name, err)
		}
		g.Compare = explore.CompareOf(m)
		graphs = append(graphs, g)
	}
	return graphs, nil
}

// ExploreOptions are the `explore` command's flags.
type ExploreOptions struct {
	Class    string
	Bounds   explore.Bounds
	Dot      string // write the graphs as Graphviz DOT to this new file
	NodeArgs []string
	Sandbox  bool
	// Environ is checked for secrets in the states before anything is shown; os.Environ() when
	// nil.
	Environ []string
}

// Explore is the `explore` command: every state of the unit's classes on the original, with the
// recording left as it was (rust-anything's `explore_crate`).
func Explore(ctx context.Context, moduleDir string, o ExploreOptions) ([]*explore.Graph, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	if why := explore.Unsupported(m.Language); why != "" {
		return nil, errors.New(why)
	}
	classes := explore.Explorable(m)
	if len(classes) == 0 {
		return nil, fmt.Errorf("%s exports no class that crosses the bridge: state exploration calls the methods of the unit's classes", m.Unit)
	}
	if o.Class != "" {
		var names []string
		found := false
		for _, c := range classes {
			names = append(names, c.Name)
			found = found || c.Name == o.Class
		}
		if !found {
			return nil, fmt.Errorf("`%s` is not a class of %s (its classes: %s)", o.Class, m.Unit, strings.Join(names, ", "))
		}
	}
	if o.Bounds.States <= 0 {
		return nil, errors.New("`--states` must be at least 1")
	}
	if o.Bounds.Depth < 0 {
		return nil, errors.New("`--depth` must be 0 or more")
	}
	if o.Dot != "" {
		if err := explore.CheckNewFile(o.Dot); err != nil {
			return nil, err
		}
	}
	if o.Sandbox {
		if ctx, err = Sandboxed(ctx); err != nil {
			return nil, err
		}
	}
	ctx, unlock, err := recording.LockRecording(ctx, moduleDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	graphs, err := exploreClasses(ctx, moduleDir, m, o.Bounds, explore.DefaultValues(), o.Class, "", o.NodeArgs)
	if err != nil {
		return nil, err
	}
	environ := o.Environ
	if environ == nil {
		environ = os.Environ()
	}
	if found := recordedSecrets(explore.Dump(graphs), environ); len(found) > 0 {
		var listed []string
		for _, s := range found {
			listed = append(listed, fmt.Sprintf("%s (in %s)", s.Name, strings.Join(s.Functions, ", ")))
		}
		return nil, fmt.Errorf("the states explored held the value of %s, which `explore` would show: nothing was printed or written. Explore without those variables (`env -u NAME %s explore ...`), or list the fields that hold them under \"ignore\" in %s",
			strings.Join(listed, "; "), core.Name, explore.SettingsFile)
	}
	if o.Dot != "" {
		var dot strings.Builder
		for _, g := range graphs {
			dot.WriteString(g.Dot())
		}
		if err := explore.CreateNewFile(o.Dot, dot.String()); err != nil {
			return nil, err
		}
	}
	return graphs, nil
}

// ExploredInputs are the scenarios that explore each class again with argument values drawn
// from seed, as cases to replay through the original and the port: what every `fuzz` round and
// `gate`'s held-out check add (rust-anything's `run_fresh`). None for a language other than TS/JS
// and Python, or with States 0.
func ExploredInputs(ctx context.Context, moduleDir string, seed uint64, b explore.Bounds, nodeArgs []string) ([]core.Case, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	graphs, err := exploreClasses(ctx, moduleDir, m, b, explore.FreshValues(seed), "", "", nodeArgs)
	if err != nil {
		return nil, err
	}
	var out []core.Case
	for _, g := range graphs {
		for _, in := range g.Scenarios() {
			out = append(out, core.Case{Class: in.Class, Ctor: in.Ctor, Calls: in.Calls})
		}
	}
	return out, nil
}

// ExploredInputs implements gate's held-out exploration (an optional extension of core.Harness).
func (Harness) ExploredInputs(ctx context.Context, moduleDir string, seed uint64, b explore.Bounds, nodeArgs []string) ([]core.Case, error) {
	return ExploredInputs(ctx, moduleDir, seed, b, nodeArgs)
}

// exploredSummaries reads back the recording just written and counts, per class, the scenarios
// it does not hold.
func exploredSummaries(graphs []*explore.Graph, cases []byte) []explore.Summary {
	var recorded []core.Case
	for _, line := range strings.Split(string(cases), "\n") {
		if !strings.Contains(line, `"class"`) {
			continue
		}
		if c, err := core.ParseCase([]byte(line)); err == nil {
			recorded = append(recorded, c)
		}
	}
	return explore.RecordedSummaries(graphs, recorded)
}
