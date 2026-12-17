package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/appshadow"
	"github.com/boracomet/go-anything/internal/core"
)

// `app shadow` registers itself under the `app` command that cmd_app.go adds; files initialize
// in name order, so `app` is there by the time this runs.
func init() {
	Register(func(root *cobra.Command) {
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(appShadowCmd())
				return
			}
		}
		panic("app shadow: no `app` command to add itself to")
	})
}

func appShadowCmd() *cobra.Command {
	var (
		build, upstream, pathPrefix string
		listen                      uint16
		requests, sampleEvery       int
		timeout                     uint64
		keep, asJSON                bool
	)
	cmd := &cobra.Command{
		Use:   "shadow [repo]",
		Short: "Servers: put a proxy in front of the original and a build. Each request is answered by the original; selected requests are compared against the build. Either sampling flag restricts the build to GET, HEAD and OPTIONS. Mismatches are logged to go/app-cases/shadow/mismatches.jsonl as shapes only (no values)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			w := cmd.OutOrStdout()
			opts := appshadow.Options{
				Repo:       repo,
				Build:      build,
				Listen:     int(listen),
				Upstream:   upstream,
				PathPrefix: pathPrefix,
				Keep:       keep,
				Context:    ctx,
			}
			if cmd.Flags().Changed("sample-every") {
				opts.SampleEvery = &sampleEvery
			}
			if cmd.Flags().Changed("requests") {
				opts.Requests = &requests
			}
			if cmd.Flags().Changed("timeout") {
				opts.TimeoutSecs = &timeout
			}
			if !asJSON {
				opts.Progress = func(e appshadow.Event) {
					if e.Mismatch == nil {
						fmt.Fprintf(w, "Shadowing on http://%s: answers come from the original, `%s` is compared\n", e.Listening, build)
						return
					}
					places := make([]string, 0, len(e.Mismatch.Problems))
					for _, p := range e.Mismatch.Problems {
						if p.At != nil {
							places = append(places, p.At.Label())
						} else {
							places = append(places, p.Field)
						}
					}
					fmt.Fprintf(w, "- %s: %s\n", e.Mismatch.Case, strings.Join(places, ", "))
				}
			}
			out, err := appshadow.Shadow(opts)
			if err != nil {
				return err
			}
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(w, "%d/%d responses matched (%d selected, %d eligible, %d requests)\n",
					out.Matched, out.Compared, out.Selected, out.Eligible, out.Requests)
				if out.Compared == 0 {
					fmt.Fprintln(w, "No response pairs compared. Check the path scope and sample interval.")
				}
				if out.OriginalErrors+out.BuildErrors > 0 {
					fmt.Fprintf(w, "%d original errors, %d build errors\n", out.OriginalErrors, out.BuildErrors)
				}
				if len(out.Groups) > 0 {
					fmt.Fprintf(w, "%s in %s:\n", counted(len(out.Groups), "distinct difference"), counted(len(out.Mismatches), "case"))
					for _, g := range out.Groups {
						fmt.Fprintf(w, "  %4d  %s  %s\n", g.Cases, g.ID, g.Label())
					}
				}
				if len(out.Mismatches) > 0 {
					fmt.Fprintf(w, "Log: %s\n", out.Log)
					if out.Inputs != "" {
						fmt.Fprintf(w, "Kept: %s (`%s app record --inputs %s` makes them cases)\n", out.Inputs, core.Name, app.ShellQuote(out.Inputs))
					}
				}
			}
			if out.Compared == 0 || len(out.Mismatches) > 0 {
				return Verdict("%d mismatches across %d compared responses", len(out.Mismatches), out.Compared)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&build, "build", "", "command line of the build to compare (the front door, the final binary)")
	f.Uint16Var(&listen, "listen", 0, "port the proxy listens on (a free one, printed, when omitted)")
	f.StringVar(&upstream, "upstream", "", "HOST:PORT of an original that is already running; otherwise the saved command starts it")
	f.StringVar(&pathPrefix, "path-prefix", "", "compare only this path and its subpaths (raw path, excluding query); restricts sampling to GET, HEAD and OPTIONS")
	f.IntVar(&sampleEvery, "sample-every", 0, "compare every Nth eligible request, starting with N; never samples writes")
	f.IntVar(&requests, "requests", 0, "stop after this many requests (for tests and CI); runs until Ctrl-C otherwise")
	f.Uint64Var(&timeout, "timeout", 0, "seconds to wait for each answer (default: the one saved by app record, 30 seconds unless it was changed)")
	f.BoolVar(&keep, "keep", false, "append each mismatching request to go/app-cases/shadow/inputs.jsonl in app record --inputs format, so app record --inputs turns it into a case")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	cmd.MarkFlagRequired("build")
	return cmd
}
