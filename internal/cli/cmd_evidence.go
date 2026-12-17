package cli

import (
	"fmt"
	"math"
	"os"
	"os/signal"
	"time"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/confidence"
	"github.com/boracomet/go-anything/internal/mutate"
)

func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newMutateCmd(), newConfidenceCmd(), newNextCmd())
	})
}

func newMutateCmd() *cobra.Command {
	var (
		limit      int
		seed       uint64
		timeoutSec float64
		nodeArgs   []string
		asJSON     bool
	)
	cmd := &cobra.Command{
		Use:   "mutate [module]",
		Short: "Test whether the recording catches small deliberate changes to the Go port",
		Long: `Plants small deliberate AST mutations in a temporary copy of the Go port (comparison
operators, +/-1, negation, constants, dropped early returns), builds each mutant, and replays
the recording against it. Refuses to start unless the unchanged port builds and passes diff.
Never modifies the user's port files.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			moduleDir := "."
			if len(args) == 1 {
				moduleDir = args[0]
			}
			if math.IsNaN(timeoutSec) || math.IsInf(timeoutSec, 0) || timeoutSec < 0 {
				return fmt.Errorf("`--timeout` must be positive seconds, not %v", timeoutSec)
			}
			if timeoutSec >= float64(math.MaxInt64)/float64(time.Second) {
				return fmt.Errorf("`--timeout` is too large")
			}
			opts := mutate.Options{
				ModuleDir: moduleDir,
				Limit:     limit,
				NodeArgs:  nodeArgs,
			}
			if cmd.Flags().Changed("seed") {
				opts.Seed = &seed
			}
			if cmd.Flags().Changed("timeout") {
				if timeoutSec == 0 {
					return fmt.Errorf("`--timeout` must be greater than 0")
				}
				opts.Timeout = time.Duration(timeoutSec * float64(time.Second))
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			rep, err := mutate.Run(ctx, opts)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(out, rep); err != nil {
					return err
				}
			} else {
				fmt.Fprint(out, mutate.Text(rep))
				if !rep.Saved {
					fmt.Fprintln(out, "This result was not saved. Check for changed inputs or a storage problem.")
				}
			}
			if rep.Survived > 0 {
				exit(1)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.IntVar(&limit, "limit", mutate.DefaultLimit, "maximum number of mutations to test (1 to 64)")
	f.Uint64Var(&seed, "seed", mutate.DefaultSeed, "seed for deterministic selection of mutation sites")
	f.Float64Var(&timeoutSec, "timeout", mutate.DefaultTimeout.Seconds(), "wall-clock time limit in seconds across all mutations")
	f.StringArrayVar(&nodeArgs, "node-arg", nil, "extra arguments for node, e.g. --node-arg=--import=tsx")
	f.BoolVar(&asJSON, "json", false, "print the mutation report as JSON")
	return cmd
}

func newConfidenceCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "confidence [module]",
		Short: "Summarize saved evidence for a port module without running it",
		Long: `Summarizes saved evidence for a port module: recording freshness, last diff, last gate,
last mutate, fallback rate, and shadow status, then names one concrete next step. Read-only:
never builds or runs the port and never invents a numeric score.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			moduleDir := "."
			if len(args) == 1 {
				moduleDir = args[0]
			}
			rep, err := confidence.Inspect(moduleDir)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return printJSON(out, rep)
			}
			fmt.Fprint(out, confidence.Text(rep))
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the saved evidence summary as JSON")
	return cmd
}

func newNextCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "next [target]",
		Short: "Name the single next migration step for a module or repository",
		Long: `Inspects saved evidence for a port module or a whole repository and names one concrete
next step (with an argument vector or a stop-and-review notice). Read-only: never executes the
suggested command.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := "."
			if len(args) == 1 {
				target = args[0]
			}
			step, err := confidence.Next(target)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return printJSON(out, step)
			}
			fmt.Fprintln(out, step.Text())
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the next step as JSON")
	return cmd
}
