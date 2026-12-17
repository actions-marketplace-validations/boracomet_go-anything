package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/state"
)

// explore: every state a class of the original reaches, as `record` explores it, without
// recording (rust-anything's `Cmd::Explore`).
func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newExploreCmd()) })
}

func newExploreCmd() *cobra.Command {
	var (
		opts        harness.ExploreOptions
		asJSON      bool
		resolveFrom string
	)
	opts.Bounds = explore.DefaultBounds()
	cmd := &cobra.Command{
		Use:   "explore [module]",
		Short: "List every state a class of the original reaches (TS/JS and Python), each by its shortest call sequence",
		Long: `explore calls every method of each TS/JS or Python class of the unit on small shared arguments
("a", "b", "c"; 0, 1, 2; false and true; every literal of a union) in every state found, breadth
first from each constructor, and lists each state by its shortest call sequence with its fields,
the transitions and new states each method has, the states where every call throws, and the pairs
of states no call tells apart. A state is the instance's own fields plus what every call answers
there. It reads explore.json in the module for chosen arguments, fields to ignore and bounds per
class:

  {"Lru": {"ctor": [[2]], "calls": {"get": [["a"], ["b"]]}, "ignore": ["hits"], "states": 200, "depth": 6}}

It changes nothing: record records every transition the same search finds, followed by the
calls that tell the state it reaches from the others. --dot writes the state graph for Graphviz
to a new file.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := withResolveFrom(cmd.Context(), resolveFrom)
			if err != nil {
				return err
			}
			graphs, err := harness.Explore(ctx, moduleArg(args), opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				summaries := make([]explore.Summary, len(graphs))
				lines := make([]string, len(graphs))
				for i, g := range graphs {
					summaries[i] = g.Summary()
					lines[i] = explore.ExploreSummaryLine(summaries[i])
				}
				if graphs == nil {
					graphs = []*explore.Graph{}
				}
				return printJSON(w, map[string]any{"schema": state.Schema("explore"), "classes": graphs, "summaries": summaries, "lines": lines})
			}
			for _, g := range graphs {
				fmt.Fprintln(w, strings.TrimRight(g.Report(), "\n"))
			}
			if opts.Dot != "" {
				fmt.Fprintf(w, "Wrote the state graph to %s\n", opts.Dot)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Class, "class", "", "only this class")
	f.IntVar(&opts.Bounds.States, "states", opts.Bounds.States, "stop after this many distinct states of a class")
	f.IntVar(&opts.Bounds.Depth, "depth", opts.Bounds.Depth, "the longest call sequence to follow")
	f.StringVar(&opts.Dot, "dot", "", "also write the state graph as Graphviz DOT to this new file, in a folder that exists (an existing file is refused)")
	f.BoolVar(&asJSON, "json", false, "print every state, transition and summary as JSON")
	f.StringArrayVar(&opts.NodeArgs, "node-arg", nil, "an extra argument for node, e.g. --node-arg=--import=tsx (repeatable)")
	f.BoolVar(&opts.Sandbox, "sandbox", false, "run the original as record --sandbox does: no network, its repository read-only and a CPU limit")
	resolveFromFlag(f, &resolveFrom)
	return cmd
}
