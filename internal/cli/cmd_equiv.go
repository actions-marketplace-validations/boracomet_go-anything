package cli

import (
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/equiv"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newEquivCmd()) })
}

func newEquivCmd() *cobra.Command {
	var (
		opts   = equiv.Options{Cases: equiv.DefaultCases, Seed: equiv.DefaultSeed}
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "equiv [module]",
		Short: "Compare the port with a reference port, for example an optimized one with the plain one it replaces",
		Long: `Builds the port and a reference port in private copies and runs the recorded inputs and new ones
through both: fresh inputs, and inputs around the constants of the original and of both ports.
Shows the smallest input found on which the two differ. TS/JS and Python ports.

The reference is another Go file (--reference; it stands for the file of port/ with the same
name, else for port/port.go), a folder that holds a whole port, or port/ as it was in a commit
(--base). The module itself is only read.

A match is with the reference port only: it says nothing about the original, which diff and gate
compare with. Exits with status 1 when the two differ, or when they could not be compared on
every export.`,
		Example: `  go-anything equiv go/textkit-go --base main
  go-anything equiv go/textkit-go --reference /tmp/old-port.go --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.ModuleDir = "."
			if len(args) == 1 {
				opts.ModuleDir = args[0]
			}
			if opts.Reference.File == "" && !cmd.Flags().Changed("base") {
				return errors.New("give the port to compare with: `--reference <file or folder>`, or `--base <commit, branch or tag>`")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			rep, err := equiv.Run(ctx, opts)
			if err != nil {
				return err
			}
			if asJSON {
				err = printJSON(cmd.OutOrStdout(), rep)
			} else {
				_, err = fmt.Fprint(cmd.OutOrStdout(), equiv.Text(rep))
			}
			if err == nil && !rep.Passed {
				exit(1)
			}
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Reference.File, "reference", "", "the reference: a Go file, a folder with a port's Go files, or another port module")
	f.StringVar(&opts.Reference.Base, "base", "", "the reference: port/ in this commit, branch or tag")
	f.IntVar(&opts.Cases, "cases", equiv.DefaultCases, "new inputs per function, besides those around the constants")
	f.Uint64Var(&opts.Seed, "seed", equiv.DefaultSeed, "seed of the new inputs")
	f.StringArrayVar(&opts.NodeArgs, "node-arg", nil, "extra argument for node, for a TS/JS port (repeatable)")
	f.BoolVar(&asJSON, "json", false, "print the comparison as JSON")
	cmd.MarkFlagsMutuallyExclusive("reference", "base")
	return cmd
}
