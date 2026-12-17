package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/core"
)

// Whole-app HTTP subcommands attach under the `app` command added by cmd_app.go.
func init() {
	Register(func(root *cobra.Command) {
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(appCaptureCmd())
				return
			}
		}
		panic("app capture: no `app` command to add itself to")
	})
}

func appCaptureCmd() *cobra.Command {
	var (
		upstream, outDir  string
		listen            uint16
		requests          int
		timeout           uint64
		saveCases, asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "capture",
		Short: "Capture local HTTP traffic from one running app without a second build. By default only method, status, body sizes and timing go to trace.jsonl",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			w := cmd.OutOrStdout()
			ew := cmd.ErrOrStderr()
			opts := apphttp.CaptureOptions{
				Upstream:  upstream,
				Out:       outDir,
				Listen:    int(listen),
				SaveCases: saveCases,
				Context:   ctx,
			}
			if cmd.Flags().Changed("requests") {
				opts.Requests = &requests
			}
			if cmd.Flags().Changed("timeout") {
				opts.TimeoutSecs = &timeout
			}
			opts.Progress = func(e apphttp.CaptureEvent) {
				if e.Listening != "" {
					fmt.Fprintf(ew, "Capturing on http://%s\n", e.Listening)
					if saveCases {
						fmt.Fprintln(ew, "Saving plaintext cases. Use synthetic data only. Review before sharing or replaying.")
					}
					return
				}
				if e.Recorded != nil && !asJSON {
					status := "upstream error"
					if e.Recorded.Status != nil {
						status = strconv.Itoa(*e.Recorded.Status)
					}
					fmt.Fprintf(w, "#%d %s %s (%d ms, %s)\n",
						e.Recorded.Index, e.Recorded.Method, status, e.Recorded.ElapsedMS, e.Recorded.Result)
				}
			}
			outcome, err := apphttp.Capture(opts)
			if err != nil {
				return err
			}
			if asJSON {
				if err := printJSON(w, outcome); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(w, "%d/%d responses, %d saved, %d skipped, %d upstream errors\n",
					outcome.Responses, outcome.Requests, outcome.Saved, outcome.Skipped, outcome.UpstreamErrors)
				fmt.Fprintf(w, "Trace: %s\n", outcome.Trace)
				if outcome.Saved > 0 {
					fmt.Fprintf(w, "Replay with %s app replay %s --build '<server command>'\n",
						core.Name, app.ShellQuote(outDir))
				}
			}
			if outcome.UpstreamErrors > 0 || outcome.Skipped > 0 {
				return Verdict("%d upstream errors, %d skipped", outcome.UpstreamErrors, outcome.Skipped)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&upstream, "upstream", "", "local server, e.g. 127.0.0.1:3000 (plain HTTP loopback only)")
	f.StringVar(&outDir, "out", "", "new private output directory; existing paths are never overwritten")
	f.Uint16Var(&listen, "listen", 0, "listen on 127.0.0.1 on this port (default picks a free port)")
	f.IntVar(&requests, "requests", 0, "stop after N parsed requests (otherwise run until Ctrl-C)")
	f.Uint64Var(&timeout, "timeout", 30, "seconds allowed for each client request and upstream exchange")
	f.BoolVar(&saveCases, "save-cases", false, "write replay cases in plaintext, including paths, headers and bodies; use only synthetic test data")
	f.BoolVar(&asJSON, "json", false, "print the final counts as JSON (the listening address goes to stderr)")
	cmd.MarkFlagRequired("upstream")
	cmd.MarkFlagRequired("out")
	return cmd
}
