package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/drift"
)

// `app drift` registers itself under the `app` command that cmd_app.go adds; files initialize
// in name order, so `app` is there by the time this runs.
func init() {
	Register(func(root *cobra.Command) {
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(appDriftCmd())
				return
			}
		}
		panic("app drift: no `app` command to add itself to")
	})
}

func appDriftCmd() *cobra.Command {
	var (
		build   string
		timeout uint64
		asJSON  bool
	)
	cmd := &cobra.Command{
		Use:   "drift [repo] [-- command that starts the build]",
		Short: "Replay the original and the build against <repo>/go/app-cases/, and list the documented examples no case records; writes go/app-cases/drift-report.md; exits 1 on any change. For CI after a lift",
		Long: `app drift checks both sides at once, after the port starts and after the lift:
- it replays the original against go/app-cases: a case the original no longer matches changed
  upstream (record again, then port what changed);
- it lists the examples in the original's docs (shell lines for a CLI, curl lines for a server)
  that no case records yet (app record adds them);
- it replays the build (--build, ` + "`-- <command>`" + `, or ` + drift.AppDir + ` built with go build when it
  has a go.mod): a case it no longer matches while the original still does is a port regression.
It writes go/app-cases/drift-report.md, leaves replay-report.md as it was, and exits 1 on any
change. For the recorded answers of one unit use ` + "`" + core.Name + " drift <module>`.",
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, command, err := repoAndRun(cmd, args)
			if err != nil {
				return err
			}
			if build != "" && len(command) > 0 {
				return fmt.Errorf("give the build once: --build or `-- <command>`, not both")
			}
			opts := drift.Options{Repo: repo, Build: build, Command: command}
			if cmd.Flags().Changed("timeout") {
				opts.TimeoutSecs = &timeout
			}
			out, err := drift.Drift(opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				b := "none"
				if out.Build != nil {
					b = strings.Join(out.Build, " ")
				}
				fmt.Fprintf(w, "%s; build: %s\n", counted(out.Cases, "case"), b)
				for _, part := range []struct {
					title string
					list  []drift.Drifted
				}{{"Changed upstream", out.Changed}, {"Port failures", out.Failing}} {
					if len(part.list) == 0 {
						continue
					}
					fmt.Fprintf(w, "%s:\n", part.title)
					for _, d := range part.list {
						fmt.Fprintf(w, "- %s: %s (%s)\n", d.Case, strings.Join(d.Fields, ", "), d.Verdict)
					}
				}
				if len(out.New) > 0 {
					fmt.Fprintln(w, "New examples, not recorded:")
					for _, n := range out.New {
						fmt.Fprintf(w, "- %s\n", n)
					}
				}
				if out.LaravelGo != "" {
					fmt.Fprintf(w, "Laravel Go: %s\n", out.LaravelGo)
				}
				if !out.Drifted {
					fmt.Fprintln(w, "No drift.")
				}
				fmt.Fprintf(w, "Report: %s\n", out.Report)
			}
			if out.Drifted {
				return Verdict("drift: %d changed upstream, %d port failures, %d new examples", len(out.Changed), len(out.Failing), len(out.New))
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&build, "build", "", "command line of the build to check; defaults to "+drift.AppDir+", built with go build, when it has a go.mod")
	f.Uint64Var(&timeout, "timeout", 0, "seconds before a run is killed (default: the one saved by app record, 30 unless it was changed)")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
