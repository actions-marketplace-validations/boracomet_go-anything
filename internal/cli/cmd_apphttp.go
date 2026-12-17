package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/appshadow"
	"github.com/boracomet/go-anything/internal/core"
)

// Whole-app HTTP subcommands attach under the `app` command added by cmd_app.go.
func init() {
	Register(func(root *cobra.Command) {
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(appCaptureCmd(), appInspectCmd(), appShadowReplayCmd(), appClientCheckCmd())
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

func appInspectCmd() *cobra.Command {
	var (
		method   string
		status   uint16
		minMS    uint64
		limit    int
		showCase int
		asJSON   bool
	)
	cmd := &cobra.Command{
		Use:   "inspect <dir>",
		Short: "Inspect a capture offline. Lists metadata only unless --show-case is given",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f := cmd.Flags()
			filter := apphttp.InspectFilter{
				Method: method,
				MinMS:  minMS,
				Limit:  limit,
			}
			if f.Changed("status") {
				s := int(status)
				filter.Status = &s
			}
			if f.Changed("show-case") {
				if showCase < 1 {
					return fmt.Errorf("--show-case must be at least 1")
				}
				filter.ShowCase = &showCase
			}
			report, err := apphttp.Inspect(args[0], filter)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return printJSON(w, report)
			}
			fmt.Fprintf(w, "%d/%d exchanges selected, %d shown\n", report.Selected, report.Total, len(report.Rows))
			statuses := make([]int, 0, len(report.Statuses))
			for s := range report.Statuses {
				statuses = append(statuses, s)
			}
			sort.Ints(statuses)
			for _, s := range statuses {
				fmt.Fprintf(w, "HTTP %d  %d\n", s, report.Statuses[s])
			}
			outcomes := make([]string, 0, len(report.Outcomes))
			for k := range report.Outcomes {
				outcomes = append(outcomes, k)
			}
			sort.Strings(outcomes)
			for _, k := range outcomes {
				fmt.Fprintf(w, "%s  %d\n", k, report.Outcomes[k])
			}
			if report.SlowestMS != nil {
				fmt.Fprintf(w, "Slowest  %d ms\n", *report.SlowestMS)
			}
			for _, r := range report.Rows {
				st := "-"
				if r.Status != nil {
					st = strconv.Itoa(*r.Status)
				}
				sz := "-"
				if r.ResponseBytes != nil {
					sz = strconv.Itoa(*r.ResponseBytes)
				}
				fmt.Fprintf(w, "#%d %s %s   %d ms   %d / %s bytes   %s\n",
					r.Index, r.Method, st, r.ElapsedMS, r.RequestBytes, sz, r.Result)
			}
			if report.Payload != nil {
				fmt.Fprintln(w, "Saved fixture and response body (plaintext)")
				return printJSON(w, report.Payload)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&method, "method", "", "filter by method category, e.g. GET or OTHER")
	f.Uint16Var(&status, "status", 0, "filter by exact HTTP status")
	f.Uint64Var(&minMS, "min-ms", 0, "include exchanges taking at least this many milliseconds")
	f.IntVar(&limit, "limit", 20, "show the first N rows (0 for totals only); counts cover the whole selection")
	f.IntVar(&showCase, "show-case", 0, "print a saved plaintext fixture and response body for this exchange number")
	f.BoolVar(&asJSON, "json", false, "print the capture inspection report as JSON")
	cmd.MarkFlagsMutuallyExclusive("show-case", "method")
	cmd.MarkFlagsMutuallyExclusive("show-case", "status")
	cmd.MarkFlagsMutuallyExclusive("show-case", "min-ms")
	cmd.MarkFlagsMutuallyExclusive("show-case", "limit")
	return cmd
}

func appShadowReplayCmd() *cobra.Command {
	var (
		build, inputs              string
		expected                   int
		timeout                    uint64
		externallyIsolated, asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "shadow-replay",
		Short: "Replay sampled JSONL requests with recorded dependency replies (reads stdin by default)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if timeout < 1 || timeout > 3600 {
				return fmt.Errorf("--timeout must be between 1 and 3600 seconds")
			}
			var r io.Reader = cmd.InOrStdin()
			if inputs != "" {
				f, err := os.Open(inputs)
				if err != nil {
					return err
				}
				defer f.Close()
				r = f
			}
			opts := appshadow.ShadowReplayOptions{
				Build:              build,
				Timeout:            time.Duration(timeout) * time.Second,
				ExternallyIsolated: externallyIsolated,
			}
			if cmd.Flags().Changed("expected") {
				opts.Expected = &expected
			}
			report, err := appshadow.ShadowReplay(r, opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(w, report); err != nil {
					return err
				}
			} else {
				data, err := json.Marshal(report)
				if err != nil {
					return err
				}
				fmt.Fprintln(w, string(data))
			}
			if len(report.Failures) > 0 {
				return Verdict("%d shadow-replay failure(s)", len(report.Failures))
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&build, "build", "", "adapter command; the default sandbox blocks network access")
	f.StringVar(&inputs, "inputs", "", "JSONL file of sampled traces (reads stdin when omitted)")
	f.IntVar(&expected, "expected", 0, "require exactly this many completed requests")
	f.Uint64Var(&timeout, "timeout", 10, "deadline per adapter in seconds (1..3600)")
	f.BoolVar(&externallyIsolated, "externally-isolated", false, "disable the built-in sandbox only when the adapter is already isolated")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	cmd.MarkFlagRequired("build")
	return cmd
}

func appClientCheckCmd() *cobra.Command {
	var (
		local, asJSON       bool
		original, candidate string
	)
	cmd := &cobra.Command{
		Use:   "client-check <suite>",
		Short: "Print an offline client test plan, or check original and candidate captures against it (suites: sse, retry, cancel, schema, credentials, memory, transport)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			suite, err := apphttp.ParseClientCheckSuite(args[0])
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if local {
				if suite != apphttp.SuiteTransport {
					return fmt.Errorf("--local requires transport")
				}
				data, err := apphttp.LocalTransport()
				if err != nil {
					return err
				}
				fmt.Fprintln(w, string(data))
				return nil
			}
			data, pass, err := apphttp.ClientCheck(suite, original, candidate)
			if err != nil {
				return err
			}
			_ = asJSON
			fmt.Fprintln(w, string(data))
			if !pass {
				return Verdict("client-check %s failed", suite)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&local, "local", false, "probe the built-in HTTP transport on this OS using loopback fixtures")
	f.StringVar(&original, "original", "", "JSON file of observations from the original client")
	f.StringVar(&candidate, "candidate", "", "JSON file of observations from the candidate client")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable plan or report as JSON")
	cmd.MarkFlagsMutuallyExclusive("local", "original")
	cmd.MarkFlagsMutuallyExclusive("local", "candidate")
	return cmd
}
