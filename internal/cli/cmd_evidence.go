package cli

import (
	"fmt"
	"math"
	"os"
	"os/signal"
	"time"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/mutate"
)

func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newMutateCmd())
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
