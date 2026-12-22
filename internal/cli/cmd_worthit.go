package cli

import (
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/worthit"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newWorthItCmd()) })
}

func newWorthItCmd() *cobra.Command {
	var (
		asJSON   bool
		language string
		target   float64
	)
	cmd := &cobra.Command{
		Use:   "worth-it <root> -- <workload>",
		Short: "Say from a real workload's profile whether porting to Go is worth it, before anything is ported",
		Long: `Runs the workload once under the language's own profiler, as profile does, and answers whether a
port could reach the speed-up you want (--target, 1.3x by default): keep the original, worth a
closer look, only a larger port could pay off, or not enough evidence. The ceilings are arithmetic
on the shares of this run: how much faster the whole run could get if a function, or all of the
project's own code, took no time at all. A real port lands below them, and the cost of crossing
the bridge is not in them.

A realistic range (10th percentile, median and 90th) comes from ports that were timed: this
project's own, and the ones that bench timed under go/ in the repository, crossing included. It is
given from five recorded functions of the language on; below that the answer is "not enough
evidence", with what is missing. The same goes for what a port costs in tokens, which go --agent
records in go/agent-runs.jsonl.

Nothing is ported or written. The exit status is 0 whatever the answer is.`,
		Example: `  go-anything worth-it . -- node bench.mjs
  go-anything worth-it . --target 2 --json -- python3 bench.py`,
		Args: func(cmd *cobra.Command, args []string) error {
			if at := cmd.ArgsLenAtDash(); at != 1 || len(args) < 2 {
				return fmt.Errorf("`worth-it` takes the repository folder, then the workload after `--`, e.g. `%s worth-it . -- node bench.mjs`", core.Name)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if language != "" && !validLang(language) {
				return fmt.Errorf("invalid value %q for '--lang <LANG>' (supported: ts, python, ruby)", language)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			r, err := worthit.Run(ctx, args[0], args[1:], core.Lang(language), target)
			if err != nil {
				return err
			}
			if !asJSON {
				_, err = fmt.Fprint(cmd.OutOrStdout(), r.Markdown())
				return err
			}
			data, err := r.JSON()
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		},
	}
	f := cmd.Flags()
	f.Float64Var(&target, "target", worthit.DefaultTarget, "the speed-up of the whole run that would be worth a port, above 1 and at most 100")
	f.StringVar(&language, "lang", "", "source language: ts, python or ruby; detected when omitted")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report, with the profile it rests on")
	return cmd
}
