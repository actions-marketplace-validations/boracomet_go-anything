package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/askagain"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// drift: whether the original still gives the recorded answers (rust-anything's `Cmd::Drift`).
// `app drift` (cmd_drift.go) asks the same of a whole CLI or server.
func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newDriftCmd()) })
}

func newDriftCmd() *cobra.Command {
	var (
		resolve              string
		nodeArgs             []string
		sandbox, all, asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "drift [module]",
		Short: "Ask the original every recorded input again and list each answer that is different now: the old one, the new one and which of the two the port gives; exits 1 when one changed",
		Long: `drift asks the original every recorded input again, in recorded order, and lists each answer
that is different now, with the old answer, the new one and which of the two the built port gives.
It finds what a check of the source files cannot: a package update, another runtime version, a
data file. An answer that differs is asked twice: two different new answers are an original that
varies by itself (unstable), not a change.

The recording stays as it is, a stale one stale. To follow the original, record again and diff; to
keep the old answers, put back what changed. No change found means no recorded answer changed, not
that the original is the same.

Exits 1 when an answer changed or the original is unstable. gate asks the same for TypeScript,
JavaScript and Python units, for up to 20 seconds; drift has no time limit and takes every
language. For a whole CLI or server use ` + "`" + core.Name + " app drift`.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := moduleArg(args)
			ctx, err := withResolveFrom(cmd.Context(), resolve)
			if err != nil {
				return err
			}
			if sandbox {
				if ctx, err = harness.Sandboxed(ctx); err != nil {
					return err
				}
			}
			out, err := harness.AskAgain(ctx, dir, askagain.Options{NodeArgs: nodeArgs, Port: true})
			if err != nil {
				return err
			}
			if !all {
				out.First(askagain.Shown)
			}
			if asJSON {
				err = printJSON(cmd.OutOrStdout(), out)
			} else {
				var m *core.Manifest
				if m, err = core.ReadManifest(dir); err == nil {
					_, err = fmt.Fprint(cmd.OutOrStdout(), askagain.Text(out, dir, m))
				}
			}
			if err != nil {
				return err
			}
			if !out.Clean() {
				return Verdict("drift: %d of %s changed, %d unstable", out.Changed, plural(out.Asked, "recorded answer"), out.Unstable)
			}
			return nil
		},
	}
	f := cmd.Flags()
	resolveFromFlag(f, &resolve)
	f.StringArrayVar(&nodeArgs, "node-arg", nil, "an extra argument for node, e.g. --node-arg=--import=tsx (repeatable)")
	f.BoolVar(&sandbox, "sandbox", false, "run the original as record --sandbox does: no network, its repository read-only and a CPU limit")
	f.BoolVar(&all, "all", false, "list every case, not only the first 20")
	f.BoolVar(&asJSON, "json", false, "print the outcome as JSON")
	return cmd
}
