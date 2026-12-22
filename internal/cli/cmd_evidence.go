package cli

import (
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/appreport"
	"github.com/boracomet/go-anything/internal/confidence"
	"github.com/boracomet/go-anything/internal/explain"
	"github.com/boracomet/go-anything/internal/mutate"
)

func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newMutateCmd(), newConfidenceCmd(), newNextCmd(), newExplainCmd())
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(newAppReportCmd())
				return
			}
		}
		panic("app report: no `app` command to add itself to")
	})
}

func newMutateCmd() *cobra.Command {
	var (
		limit      int
		seed       uint64
		timeoutSec float64
		nodeArgs   []string
		hunt       bool
		asJSON     bool
	)
	cmd := &cobra.Command{
		Use:   "mutate [module]",
		Short: "Test whether the recording catches small deliberate changes to the Go port",
		Long: `Plants small deliberate AST mutations in a temporary copy of the Go port (comparison
operators, +/-1, negation, constants, dropped early returns), builds each mutant, and replays
the recording against it. Refuses to start unless the unchanged port builds and passes diff.
Never modifies the user's port files.

A change that makes the port hang is stopped after five times the time the unchanged port takes
for the recording (5 seconds at least) and counted as inconclusive, not as killed.

--hunt then looks for an input that tells each surviving change from the port (TS/JS and Python
ports), makes it smaller, and prints the command that records those inputs with the original. The
recording is not changed.`,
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
				Hunt:      hunt,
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
	f.BoolVar(&hunt, "hunt", false, "look for an input that tells each surviving change from the port, for up to --timeout more seconds, and print the command that records it; the recording is not changed")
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

func newAppReportCmd() *cobra.Command {
	var (
		outPath string
		asJSON  bool
	)
	cmd := &cobra.Command{
		Use:   "report [repo]",
		Short: "Generate a self-contained printable HTML (or JSON) evidence report for the whole app",
		Long: `Builds a whole-app evidence report from saved artifacts across all units in the repository:
cases, matched counts, accepted differences, dropped cases, stale recordings, gate result and date,
fallback rate, unmet obligations, missing evidence, and rollback steps. Writes self-contained HTML
(no external assets, light/dark and print CSS, fully escaped, no raw recorded inputs) or JSON with --json.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			rep, err := appreport.Build(repo)
			if err != nil {
				return err
			}
			if asJSON {
				if outPath != "" {
					if dir := filepath.Dir(outPath); dir != "" && dir != "." {
						if err := os.MkdirAll(dir, 0o755); err != nil {
							return err
						}
					}
					f, err := os.Create(outPath)
					if err != nil {
						return err
					}
					defer f.Close()
					return printJSON(f, rep)
				}
				return printJSON(cmd.OutOrStdout(), rep)
			}
			htmlText, err := appreport.RenderHTML(rep)
			if err != nil {
				return err
			}
			if outPath != "" {
				if dir := filepath.Dir(outPath); dir != "" && dir != "." {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						return err
					}
				}
				return os.WriteFile(outPath, []byte(htmlText), 0o644)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), htmlText)
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&outPath, "out", "", "write the report to this file instead of stdout")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable evidence report as JSON")
	return cmd
}

func newExplainCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "explain [topic]",
		Short: "Offline guidance on Go porting pitfalls and what to test",
		Long: `Prints offline guidance on common Go mistakes made when porting code from other languages
(shadowed-err, typed-nil, map-order, integer-wrap, goroutine-races, slice-aliasing,
defer-in-loops, bytes-vs-runes, time-zones, float-formatting), each with concrete things to test.
Run without a topic to list all topics.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if len(args) == 0 {
				if asJSON {
					return printJSON(out, explain.ListJSON())
				}
				_, err := fmt.Fprint(out, explain.FormatList())
				return err
			}
			topic, err := explain.Lookup(args[0])
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(out, explain.TopicJSON(topic))
			}
			_, err = fmt.Fprint(out, explain.FormatTopic(topic))
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the topic list or topic guidance as JSON")
	return cmd
}
