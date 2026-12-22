package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/brief"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newBriefCmd()) })
}

func newBriefCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "brief [module]",
		Short: "One screen about a bridged unit: exports on both sides, what is kept, the recording and what is left to port",
		Long: `Prints what someone who comes to a port module has to know: the original's unit and its
files, every export with its signature in the original and in the port, what stays in the
original and why, how results are compared, the recorded cases and errors per function, whether
the recording still describes the original, the last diff, and how many stubs are left in port/.
Reads only: it runs nothing and builds nothing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := brief.Text(moduleArg(args))
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), text)
			return err
		},
	}
}
