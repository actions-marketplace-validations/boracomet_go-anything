package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/coverage"
)

// coverage: the inputs a recording lacks (rust-anything's `Cmd::Coverage`).
func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newCoverageCmd()) })
}

func newCoverageCmd() *cobra.Command {
	var (
		selected []string
		asJSON   bool
	)
	cmd := &cobra.Command{
		Use:   "coverage [module]",
		Short: "List the inputs a recording lacks: untested boundaries, constant or repeated arguments, errors only",
		Long: `coverage reads cases.jsonl and the original's source and lists what the recorded inputs leave
out, per function and parameter: constants the original compares a parameter with that no case
hits exactly (a port with > for >= passes there), arguments that never change or are always
omitted, calls that repeat, functions that only threw and class methods no scenario reached.

With --interval it also counts how the values of one argument fall around a range you know
matters: inside it by quarters, on its ends, outside it. The index counts from 0:

  go-anything coverage go/curve-go --interval sampleCurve:0:0:1 --interval sampleCurve:1:0:1

Nothing is replayed, the recording stays as it is, and no argument value is printed. Finding
gaps is not a failure: the exit code is 0. How many lines of the original the cases ran is the
coverage check of gate.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var intervals []coverage.Interval
			for _, s := range selected {
				i, err := coverage.ParseInterval(s)
				if err != nil {
					return fmt.Errorf("--interval %w", err)
				}
				intervals = append(intervals, i)
			}
			r, err := coverage.Audit(cmd.Context(), moduleArg(args), intervals)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), r)
			}
			fmt.Fprint(cmd.OutOrStdout(), coverage.Text(r))
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&selected, "interval", nil, "a range that matters, as FUNCTION:INDEX:LOWER:UPPER (repeatable, at most 16 per function)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the report as JSON, with the shapes of every parameter")
	return cmd
}
