package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/app"
)

func init() {
	Register(func(root *cobra.Command) {
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(newAppHandoffCmd())
				return
			}
		}
		panic("app handoff: no `app` command to add itself to")
	})
}

func newAppHandoffCmd() *cobra.Command {
	var (
		build   string
		timeout uint64
		asJSON  bool
	)
	cmd := &cobra.Command{
		Use:   "handoff [repo]",
		Short: "Check that a build and the original read the files the other one wrote",
		Long: `Every case of app replay starts from the same files, so no case reads what another build
wrote. Here each recorded case that writes runs in the original and in the build, and the
recorded cases then read what is left with the other program: the build reads the original's
files (a rollout one command at a time), and the original reads the build's (a rollback). Only
pairs where the original's answer shows the write count, and the writes no recorded case reads
back are named. CLIs only, for data inside the folder the cases run in. Run it once without
--build (the original against itself), which must find nothing; exits 1 on any difference.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := app.HandoffOptions{Repo: ".", Build: build}
			if len(args) == 1 {
				opts.Repo = args[0]
			}
			if cmd.Flags().Changed("timeout") {
				opts.TimeoutSecs = &timeout
			}
			out, err := app.Handoff(opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				for _, line := range out.Lines() {
					fmt.Fprintln(w, line)
				}
			}
			if !out.Passed() {
				return Verdict("the two versions do not read each other's files the same way")
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&build, "build", "", "command line of the build to check; the original when omitted")
	f.Uint64Var(&timeout, "timeout", 0, "seconds before a run is killed (default: the one saved by app record, 30 unless it was changed)")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
