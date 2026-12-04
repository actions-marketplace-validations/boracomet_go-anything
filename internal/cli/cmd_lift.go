package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lift"
)

// `app lift` joins the `app` command cmd_app.go builds (files are initialized in name order).
func init() {
	Register(func(root *cobra.Command) {
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(appLiftCmd())
				return
			}
		}
	})
}

func appLiftCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "lift [repo]",
		Short: "Make go/app a pure Go app, once replay passes with fallback rate 0, every unit passes gate and the obligations are settled; checked on a copy first",
		Long: `app lift refuses, and says what blocks it, while a case fails or falls back to the original
against the front door, a unit's glue is still the stub or calls the original, a unit fails gate,
or ` + "`" + core.Name + ` obligations <repo> --check` + "`" + ` lists anything. Then, on a copy first: it removes the
fallback and the kill switches, turns each port module into a plain Go module (no bindings or
generated wrappers), runs gofmt, go vet and go test on each, checks that nothing starts the
original or reads into its repository, builds the targets named in go/DECISIONS.md, and replays
the pure binary with the original's files moved away. Only when all of it passes are the changes
copied back. The original is never touched. Exits 1 when the lift is refused.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			out, err := lift.Lift(lift.Options{Repo: repo, Version: Version})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				lift.Say(w, out.Checklist)
				if out.Lifted {
					if len(out.Units) == 0 {
						fmt.Fprintf(w, "Lifted: %s is pure Go\n", out.Binary)
					} else {
						fmt.Fprintf(w, "Lifted: %s is pure Go (%s)\n", out.Binary, strings.Join(out.Units, ", "))
					}
					if out.Replay != nil {
						sayReplay(w, out.Replay)
					}
				} else {
					fmt.Fprintln(w, "Not lifted:")
					for _, b := range out.Blockers {
						fmt.Fprintf(w, "- %s\n", b)
					}
					if out.Stage != "" {
						fmt.Fprintf(w, "The checked copy is kept in %s\n", out.Stage)
					}
				}
			}
			if !out.Lifted {
				return Verdict("the lift is refused: %d blocker(s)", len(out.Blockers))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
